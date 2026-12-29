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
	"io"
	"io/fs"
	"log/slog"
	"net"
	"path/filepath"
	"time"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

// The prefixes of the keys that the signer holds: the controller key and
// the build key, and the next keys of a rotation of each.
const (
	ControllerKey     = "controller"
	ControllerNextKey = "controller.next"
	BuildKey          = "build"
	BuildNextKey      = "build.next"
)

// held are the prefixes that a request of pki.Holder can name.
var held = map[string]bool{
	ControllerKey: true, ControllerNextKey: true, BuildKey: true, BuildNextKey: true,
}

// maxRequest is the most bytes of a request that the signer reads: the
// largest data that it signs is a job, 1 MiB at most, in base64.
const maxRequest = 4 << 20

// socketMode lets the group of the socket connect to it: the controller,
// which has the group of the signer.
const socketMode fs.FileMode = 0o660

// Listen makes the socket of the server at path, in place of a socket that
// an earlier start left there, with socketMode.
func (s *Server) Listen(
	path string,
) error {
	if err := s.FS.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the old socket %s: %w", path, err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	if err := s.FS.Chmod(path, socketMode); err != nil {
		//nolint:errcheck // the listen failed already: the close changes nothing
		_ = ln.Close()

		return fmt.Errorf("set the mode of %s: %w", path, err)
	}
	s.Listener = ln

	return nil
}

// Start answers each connection to the socket of Listen, and does not
// block.
func (s *Server) Start() error {
	if s.Listener == nil {
		return errors.New("the signer has no socket: Listen first")
	}
	s.done = make(chan struct{})
	s.wg.Add(1)
	go s.accept()

	return nil
}

// Stop closes the socket, and waits for the requests that it answers, in
// the time that ctx gives.
func (s *Server) Stop(
	ctx context.Context,
) {
	close(s.done)
	//nolint:errcheck // the server stops: a close that fails changes nothing
	_ = s.Listener.Close()
	stopped := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-ctx.Done():
	}
}

// accept answers each connection until Stop.
func (s *Server) accept() {
	defer s.wg.Done()
	for {
		conn, err := s.Listener.Accept()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			s.Logger.Warn("the signer did not accept a connection",
				slog.String("error", err.Error()))

			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.serve(conn)
		}()
	}
}

// serve answers the one request of conn.
func (s *Server) serve(
	conn net.Conn,
) {
	//nolint:errcheck // the answer is written: a close that fails changes nothing
	defer func() { _ = conn.Close() }()
	//nolint:errcheck // a socket of the kernel always takes a deadline
	_ = conn.SetDeadline(time.Now().Add(s.Timeout))
	peer, err := s.PeerOf(conn)
	resp := s.Answer(context.Background(), conn, peer, err)
	if err := json.NewEncoder(conn).Encode(resp); err != nil {
		s.Logger.Warn("the signer did not write its answer",
			slog.String("error", err.Error()))
	}
}

// Answer is the answer to the request that r holds, of the process with the
// user ID peer, or peerErr when the kernel did not give it. It refuses each
// process but the controller before it reads the request, and writes the
// record of each request, with no key and no data.
func (s *Server) Answer(
	ctx context.Context,
	r io.Reader,
	peer uint32,
	peerErr error,
) Response {
	var req Request
	resp := s.answer(ctx, r, peer, peerErr, &req)
	resp.PeerUID = peer
	attrs := []any{
		slog.String("op", req.Op),
		slog.String("key", req.Key),
		slog.Uint64("peer_uid", uint64(peer)),
		slog.String("code", resp.Code),
	}
	if req.TraceID != "" {
		attrs = append(attrs, slog.String("trace_id", req.TraceID))
	}
	if resp.Error != "" {
		attrs = append(attrs, slog.String("error", resp.Error))
	}
	if resp.Code == CodeOK {
		s.Logger.Info("signer request", attrs...)
	} else {
		s.Logger.Warn("signer request", attrs...)
	}

	return resp
}

// answer is Answer, before the record, with the request that it read in
// req.
func (s *Server) answer(
	ctx context.Context,
	r io.Reader,
	peer uint32,
	peerErr error,
	req *Request,
) Response {
	switch {
	case peerErr != nil:
		return Response{Code: CodeRefused, Error: "the peer of the socket: " + peerErr.Error()}
	case peer != s.Peer:
		return Response{Code: CodeRefused, Error: fmt.Sprintf(
			"the peer is the user ID %d, not the controller: the signer answers only %d",
			peer, s.Peer,
		)}
	}
	if err := json.NewDecoder(io.LimitReader(r, maxRequest)).Decode(req); err != nil {
		return Response{Code: CodeInvalid, Error: "the request does not read: " + err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	resp, err := s.do(ctx, *req)
	if errors.Is(err, errInvalid) {
		return Response{Code: CodeInvalid, Error: err.Error()}
	}
	if err != nil {
		return Response{Code: CodeFailed, Error: err.Error()}
	}
	resp.Code = CodeOK

	return resp
}

// errInvalid is a request that names an operation or a key that the signer
// does not know.
var errInvalid = errors.New("the signer does not take the request")

// do runs req.
func (s *Server) do(
	ctx context.Context,
	req Request,
) (Response, error) {
	switch req.Op {
	case OpVaultKey, OpSeal, OpOpen:
		return s.vault(ctx, req)
	}
	m, err := s.manager(req.Key)
	if err != nil {
		return Response{}, err
	}
	switch req.Op {
	case OpLoad:
		return s.load(ctx, m, req)
	case OpSign:
		if err := s.loaded(m); err != nil {
			return Response{}, err
		}
		sig, err := m.SignContext(ctx, req.Data)

		return Response{Signature: sig}, err
	case OpPromote:
		return Response{}, s.promote(ctx, m, req)
	case OpKeepReplaced:
		if err := s.loaded(m); err != nil {
			return Response{}, err
		}

		return Response{}, m.KeepReplaced(ctx)
	case OpReplaced:
		pub, err := m.Replaced(ctx)

		return Response{PublicKey: pub}, err
	case OpForgetReplaced:
		return Response{}, m.ForgetReplaced(ctx)
	case OpResume:
		moved, err := m.Resume(ctx, req.Want)

		return Response{Moved: moved}, err
	case OpResumeNext:
		moved, err := m.ResumeNext(ctx)

		return Response{Moved: moved}, err
	case OpDrop:
		delete(s.keys, req.Key)

		return Response{}, m.Drop(ctx)
	}

	return Response{}, fmt.Errorf("%w: the operation %q", errInvalid, req.Op)
}

// manager is the manager of the keys of prefix.
func (s *Server) manager(
	prefix string,
) (*pki.Manager, error) {
	if !held[prefix] {
		return nil, fmt.Errorf("%w: the key %q", errInvalid, prefix)
	}
	if s.keys == nil {
		s.keys = map[string]*pki.Manager{}
	}
	m, ok := s.keys[prefix]
	if !ok {
		// The admin reads each key through the group osapi-admin, which the
		// controller is not in.
		m = pki.New(s.FS, s.Dir, prefix, pki.WithAdminRead())
		s.keys[prefix] = m
	}

	return m, nil
}

// loaded loads the keys of m when the signer did not load them yet, as
// after its restart.
func (s *Server) loaded(
	m *pki.Manager,
) error {
	if m.PublicKey() != nil {
		return nil
	}

	return m.Load()
}

// load loads the keys of req, or makes them when req says so and the host
// has none, and gives the public key.
func (s *Server) load(
	ctx context.Context,
	m *pki.Manager,
	req Request,
) (Response, error) {
	_, err := s.FS.Stat(filepath.Join(s.Dir, req.Key+".pub"))
	created := errors.Is(err, fs.ErrNotExist) && req.Create
	if req.Create {
		err = m.LoadOrGenerate(ctx)
	} else {
		err = m.Load()
	}
	if err != nil {
		return Response{}, err
	}

	return Response{PublicKey: m.PublicKey(), Created: created}, nil
}

// promote moves the keys of req.From in place of the keys of m.
func (s *Server) promote(
	ctx context.Context,
	m *pki.Manager,
	req Request,
) error {
	from, err := s.manager(req.From)
	if err != nil {
		return err
	}
	if err := s.loaded(from); err != nil {
		return err
	}
	if err := m.Promote(ctx, from); err != nil {
		return err
	}
	// The files of from are the keys of m now.
	delete(s.keys, req.From)

	return nil
}

// vault runs a request on the key of the vault req.Key.
func (s *Server) vault(
	ctx context.Context,
	req Request,
) (Response, error) {
	// The name of a vault is in the name of its file: it has no dot and no
	// slash.
	if err := vault.CheckKey(req.Key); err != nil {
		return Response{}, fmt.Errorf("%w: the vault %q: %w", errInvalid, req.Key, err)
	}
	keys := natsvault.Keys{FS: s.FS, Dir: s.Dir}
	switch req.Op {
	case OpSeal:
		id, data, err := keys.Seal(ctx, req.Key, req.Data, req.AAD)

		return Response{KeyID: id, Data: data}, err
	case OpOpen:
		value, err := keys.Open(ctx, req.Key, req.KeyID, req.Data, req.AAD)

		return Response{Data: value}, err
	}
	file := natsvault.KeyFile(s.Dir, req.Key)
	_, err := s.FS.Stat(file)
	if err == nil {
		ring, err := keys.Load(req.Key)
		if err != nil {
			return Response{}, err
		}

		return Response{KeyID: ring.ID()}, nil
	}
	// A key that the signer cannot read is not replaced: each value under
	// it would then not decrypt.
	if !errors.Is(err, fs.ErrNotExist) {
		return Response{}, fmt.Errorf("read the key of vault %q: %w", req.Key, err)
	}
	ring, err := natsvault.CreateKey(ctx, s.FS, file)
	if err != nil {
		return Response{}, err
	}

	return Response{KeyID: ring.ID(), Created: true}, nil
}
