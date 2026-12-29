// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package signer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of the client.
const tracerName = "osapi-signer"

// The attributes of the span of a request, and of signer.adopt. None holds
// a key or data.
const (
	AttrOp      = "osapi.signer.op"
	AttrKey     = "osapi.signer.key"
	AttrCode    = "osapi.signer.code"
	AttrPeerUID = "osapi.signer.peer_uid"
	AttrMoved   = "osapi.signer.moved"
)

// Client asks the signer on Socket. It is the pki.Holder of the
// controller key and of the build key, and the vault.Sealer of the vaults.
// Each request has its span and its audit entry.
type Client struct {
	// Socket is the socket of the signer.
	Socket string
	// Timeout bounds one request.
	Timeout time.Duration
	// Audit writes the entry of each request, or nil.
	Audit audit.Writer
	// Logger logs an entry that does not write.
	Logger *slog.Logger
}

// auditUser is the user of the audit entry of a request: the controller,
// which asks the signer.
const auditUser = "controller"

// Load loads the keys of prefix, or makes them when create is true and the
// signer has none, and gives the public key.
func (c *Client) Load(
	ctx context.Context,
	prefix string,
	create bool,
) (pki.PublicKey, error) {
	resp, err := c.call(ctx, Request{Op: OpLoad, Key: prefix, Create: create})

	return resp.PublicKey, err
}

// Sign signs data with the private key of prefix.
func (c *Client) Sign(
	ctx context.Context,
	prefix string,
	data []byte,
) ([]byte, error) {
	resp, err := c.call(ctx, Request{Op: OpSign, Key: prefix, Data: data})

	return resp.Signature, err
}

// Promote moves the keys of from in place of the keys of prefix.
func (c *Client) Promote(
	ctx context.Context,
	prefix string,
	from string,
) error {
	_, err := c.call(ctx, Request{Op: OpPromote, Key: prefix, From: from})

	return err
}

// KeepReplaced keeps the public key of prefix, which a Promote replaces.
func (c *Client) KeepReplaced(
	ctx context.Context,
	prefix string,
) error {
	_, err := c.call(ctx, Request{Op: OpKeepReplaced, Key: prefix})

	return err
}

// Replaced is the public key that KeepReplaced kept, or nil.
func (c *Client) Replaced(
	ctx context.Context,
	prefix string,
) (pki.PublicKey, error) {
	resp, err := c.call(ctx, Request{Op: OpReplaced, Key: prefix})

	return resp.PublicKey, err
}

// ForgetReplaced removes the public key that KeepReplaced kept.
func (c *Client) ForgetReplaced(
	ctx context.Context,
	prefix string,
) error {
	_, err := c.call(ctx, Request{Op: OpForgetReplaced, Key: prefix})

	return err
}

// Resume finishes a Promote of the keys of prefix that stopped between its
// renames, to the public key want, and reports whether it moved a key.
func (c *Client) Resume(
	ctx context.Context,
	prefix string,
	want pki.PublicKey,
) (bool, error) {
	resp, err := c.call(ctx, Request{Op: OpResume, Key: prefix, Want: want})

	return resp.Moved, err
}

// ResumeNext is Resume to the next public key on the host.
func (c *Client) ResumeNext(
	ctx context.Context,
	prefix string,
) (bool, error) {
	resp, err := c.call(ctx, Request{Op: OpResumeNext, Key: prefix})

	return resp.Moved, err
}

// Drop removes the keys of prefix.
func (c *Client) Drop(
	ctx context.Context,
	prefix string,
) error {
	_, err := c.call(ctx, Request{Op: OpDrop, Key: prefix})

	return err
}

// VaultKey makes the key of the vault name when the signer has none, and
// gives the ID of its current key and whether it made it.
func (c *Client) VaultKey(
	ctx context.Context,
	name string,
) (string, bool, error) {
	resp, err := c.call(ctx, Request{Op: OpVaultKey, Key: name})

	return resp.KeyID, resp.Created, err
}

// Seal encrypts value under the current key of the vault name, with aad as
// its additional data, and gives the ID of the key.
func (c *Client) Seal(
	ctx context.Context,
	name string,
	value []byte,
	aad []byte,
) (string, []byte, error) {
	resp, err := c.call(ctx, Request{Op: OpSeal, Key: name, Data: value, AAD: aad})

	return resp.KeyID, resp.Data, err
}

// Open decrypts data, which the key keyID of the vault name encrypted with
// aad as its additional data.
func (c *Client) Open(
	ctx context.Context,
	name string,
	keyID string,
	data []byte,
	aad []byte,
) ([]byte, error) {
	resp, err := c.call(ctx, Request{
		Op: OpOpen, Key: name, KeyID: keyID, Data: data, AAD: aad,
	})

	return resp.Data, err
}

// call sends req to the signer, and is its answer: an answer that is not
// CodeOK is ErrRefused, with the reason. The request has its span and its
// audit entry, which name the operation and the key, and never a key, a
// signature or a value.
func (c *Client) call(
	ctx context.Context,
	req Request,
) (resp Response, err error) {
	ctx, span := opspan.Root(ctx, tracerName, "signer."+req.Op,
		attribute.String(AttrOp, req.Op),
		attribute.String(AttrKey, req.Key),
	)
	defer func() {
		span.SetAttributes(
			attribute.String(AttrCode, resp.Code),
			attribute.Int64(AttrPeerUID, int64(resp.PeerUID)),
		)
		//nolint:errcheck // End gives back err, which the call returns
		_ = opspan.End(span, err)
		c.record(ctx, req, resp, err)
	}()
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		req.TraceID = sc.TraceID().String()
	}
	resp, err = c.exchange(ctx, req)
	if err != nil {
		return Response{}, err
	}
	if resp.Code != CodeOK {
		return resp, fmt.Errorf(
			"%w: %s %s: %s: %s",
			ErrRefused,
			req.Op,
			req.Key,
			resp.Code,
			resp.Error,
		)
	}

	return resp, nil
}

// exchange writes req on a connection of its own, and reads the answer.
func (c *Client) exchange(
	ctx context.Context,
	req Request,
) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return Response{}, fmt.Errorf("reach the signer on %s: %w", c.Socket, err)
	}
	//nolint:errcheck // the answer is read: a close that fails changes nothing
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		//nolint:errcheck // a socket of the kernel always takes a deadline
		_ = conn.SetDeadline(deadline)
	}
	//nolint:errcheck // a request of strings and bytes always marshals
	data, _ := json.Marshal(req)
	var resp Response
	// The signer refuses a peer before it reads the request, and closes the
	// socket. Thus the write can fail after the answer came: read it still.
	_, werr := conn.Write(append(data, '\n'))
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return Response{}, fmt.Errorf("ask the signer: %w", errors.Join(werr, err))
	}

	return resp, nil
}

// record writes the audit entry of req: who asked, the operation, the key,
// and the result. A load or a vault_key that made its key is key.create.
// An entry that does not write is logged: the request is done.
func (c *Client) record(
	ctx context.Context,
	req Request,
	resp Response,
	failed error,
) {
	if c.Audit == nil {
		return
	}
	action := "signer." + req.Op
	if resp.Created {
		action = "key.create"
	}
	target := req.Key
	switch req.Op {
	case OpVaultKey, OpSeal, OpOpen:
		target = "vault:" + req.Key
	}
	summary := fmt.Sprintf("peer_uid=%d bytes=%d", resp.PeerUID, len(req.Data))
	if req.From != "" {
		summary += " from=" + req.From
	}
	code := http.StatusOK
	switch {
	case resp.Code == CodeRefused:
		code = http.StatusForbidden
	case resp.Code == CodeInvalid:
		code = http.StatusBadRequest
	case failed != nil:
		code = http.StatusInternalServerError
	}
	if failed != nil {
		summary += " error=" + failed.Error()
	}
	e := audit.Change(ctx, audit.ActorSystem, auditUser, action, target, code, summary)
	if err := c.Audit.Write(ctx, e); err != nil {
		c.Logger.WarnContext(ctx, "the audit entry of a request of the signer was not written",
			slog.String("action", action), slog.String("error", err.Error()))
	}
}
