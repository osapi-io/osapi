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

package controllerkey

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/jwt/v2"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of the package.
const tracerName = "github.com/osapi-io/osapi/internal/controllerkey"

// Accounts are the JWTs of the accounts that a NATS server trusts, by the
// public key of each. The resolver of a server in operator mode is one.
type Accounts interface {
	Fetch(name string) (string, error)
}

// Taker takes the key that a controller on a different host from NATS
// sends, with a credential for one use, and gives it to Follower.Take.
type Taker struct {
	Log      *slog.Logger
	Follower Follower
	// Namespace is the namespace of the subject of the key.
	Namespace string
	// Accounts are the accounts of the server, or nil out of operator
	// mode, where no credential expires.
	Accounts Accounts
	// UsedFile keeps the ID of each credential that sent a key, until it
	// expires, so a credential sends one key only.
	UsedFile string
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Reply is the answer to the request in data, which came with the reply
// subject inbox, in a controller_key.request span: the fingerprint of the
// key that the server took, or why it refused. It is false when the server
// answers nothing: a request that does not decode, or whose inbox is not
// the inbox of the user of its credential. The server takes the key only
// from the user of a credential for one use that has not expired and has
// not sent a key, which the account signed with the permissions of
// bus.ControllerKeyPermissions and no other, and whose user nkey signed the
// request. It refuses each other sender.
func (t Taker) Reply(
	ctx context.Context,
	data []byte,
	inbox string,
) (pki.ControllerKeyReply, bool) {
	ctx, span := opspan.Root(ctx, tracerName, "controller_key.request")
	var err error
	//nolint:errcheck // End returns err, which the reply has
	defer func() { _ = opspan.End(span, err) }()
	var req pki.ControllerKeyRequest
	if json.Unmarshal(data, &req) != nil {
		err = errNoAnswer

		return pki.ControllerKeyReply{}, false
	}
	claims, derr := jwt.DecodeUserClaims(req.JWT)
	if derr != nil || !strings.HasPrefix(inbox, pki.ControllerKeyInbox(claims.Subject)+".") {
		err = errNoAnswer
		t.Log.Warn("the server answers a controller key only with a credential, " +
			"on the inbox of its user")

		return pki.ControllerKeyReply{}, false
	}
	reply := t.reply(ctx, req, claims)
	if reply.Error != "" {
		err = errors.New(reply.Error)
		span.SetAttributes(attribute.String("osapi.controller_key.refused", reply.Error))
		t.Log.Warn("refused a controller key", slog.String("reason", reply.Error))
	}

	return reply, true
}

// errNoAnswer is a request that the server does not answer.
var errNoAnswer = errors.New(
	"the request has no credential, or its reply is not the inbox of the credential",
)

// reply is the answer to req, whose credential has claims.
func (t Taker) reply(
	ctx context.Context,
	req pki.ControllerKeyRequest,
	claims *jwt.UserClaims,
) pki.ControllerKeyReply {
	if refused := t.check(req, claims); refused != "" {
		return pki.ControllerKeyReply{Error: refused}
	}
	used, err := t.used()
	if err != nil {
		return pki.ControllerKeyReply{Error: "the used credentials do not read: " + err.Error()}
	}
	if _, ok := used[claims.ID]; ok {
		return pki.ControllerKeyReply{Error: "the credential sent a key already"}
	}
	// The credential is used before the take, so a take that a record of
	// it did not precede does not happen.
	used[claims.ID] = claims.Expires
	if err := t.keep(ctx, used); err != nil {
		return pki.ControllerKeyReply{Error: "the used credential is not kept: " + err.Error()}
	}
	if err := t.Follower.Take(ctx, req.Key, req.MachineID); err != nil {
		return pki.ControllerKeyReply{Error: "the server did not take the key: " + err.Error()}
	}

	return pki.ControllerKeyReply{Fingerprint: pki.FingerprintOf(req.Key)}
}

// check is why the server refuses the credential of req, with claims, or
// "".
func (t Taker) check(
	req pki.ControllerKeyRequest,
	claims *jwt.UserClaims,
) string {
	if t.Accounts == nil {
		return "the server takes a controller key only in operator mode"
	}
	switch {
	case claims.Expires == 0:
		return "the credential does not expire"
	case !t.now().Before(time.Unix(claims.Expires, 0)):
		return "the credential expired"
	case claims.Name != pki.ControllerKeyUser:
		return "the credential is not of a controller key"
	}
	account := claims.IssuerAccount
	if account == "" {
		account = claims.Issuer
	}
	token, err := t.Accounts.Fetch(account)
	if err != nil {
		return "the credential is not of an account of the server"
	}
	ac, err := jwt.DecodeAccountClaims(token)
	if err != nil {
		return "the credential is not of an account of the server"
	}
	if refused := t.signer(ac, claims); refused != "" {
		return refused
	}
	if !req.SignedBy(claims.Subject) {
		return "the request is not signed by the user of the credential"
	}

	return ""
}

// signer is why the server refuses the key that signed claims, or "": the
// scoped signing key of a controller key, whose template sets the
// permissions, or a key of the account that gave the permissions of a
// controller key and no other.
func (t Taker) signer(
	ac *jwt.AccountClaims,
	claims *jwt.UserClaims,
) string {
	scope, ok := ac.SigningKeys.GetScope(claims.Issuer)
	if !ok && claims.Issuer != ac.Subject {
		return "the credential is not signed by a key of its account"
	}
	if user, scoped := scope.(*jwt.UserScope); scoped {
		if user.Role != pki.ControllerKeyUser {
			return "the credential is not signed by the key of a controller key"
		}

		return ""
	}
	want := bus.ControllerKeyPermissions(t.Namespace, claims.Subject)
	if !slices.Equal(claims.Pub.Allow, want.Publish) ||
		!slices.Equal(claims.Sub.Allow, want.Subscribe) ||
		len(claims.Pub.Deny) > 0 || len(claims.Sub.Deny) > 0 || claims.Resp != nil {
		return "the credential has other permissions than a controller key"
	}

	return ""
}

// now is the time of the clock of t.
func (t Taker) now() time.Time {
	if t.Now == nil {
		return time.Now()
	}

	return t.Now()
}

// used is the ID and the expiry of each credential that sent a key and has
// not expired.
func (t Taker) used() (map[string]int64, error) {
	out := map[string]int64{}
	data, err := avfs.ReadFile(t.Follower.FS, t.UsedFile)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	maps.DeleteFunc(out, func(_ string, expires int64) bool {
		return !t.now().Before(time.Unix(expires, 0))
	})

	return out, nil
}

// keep writes used to UsedFile.
func (t Taker) keep(
	ctx context.Context,
	used map[string]int64,
) error {
	//nolint:errcheck // a map of strings to numbers always marshals
	data, _ := json.Marshal(used)

	return atomicfile.Write(ctx, t.Follower.FS, t.UsedFile, data, 0o600)
}
