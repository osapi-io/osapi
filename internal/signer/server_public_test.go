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

package signer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/signer"
)

// controllerUID is the user ID of the controller in the tests, the only
// peer that the server answers.
const controllerUID = 990

type ServerPublicTestSuite struct {
	suite.Suite

	dir string
	log *bytes.Buffer
}

func TestServerPublicTestSuite(t *testing.T) { suite.Run(t, new(ServerPublicTestSuite)) }

func (s *ServerPublicTestSuite) SetupSubTest() {
	s.dir = s.T().TempDir()
	s.log = &bytes.Buffer{}
}

// server is a server of the keys in s.dir, with its record in s.log.
func (s *ServerPublicTestSuite) server() *signer.Server {
	return &signer.Server{
		FS: osfs.NewWithNoIdm(), Dir: s.dir, Peer: controllerUID,
		PeerOf:  func(net.Conn) (uint32, error) { return controllerUID, nil },
		Timeout: 5 * time.Second,
		Logger:  slog.New(slog.NewJSONHandler(s.log, nil)),
	}
}

// ask is the answer of srv to req, from the controller.
func (s *ServerPublicTestSuite) ask(
	srv *signer.Server,
	req signer.Request,
) signer.Response {
	data, err := json.Marshal(req)
	s.Require().NoError(err)

	return srv.Answer(context.Background(), bytes.NewReader(data), controllerUID, nil)
}

// socketDir is a short directory for a socket: a socket path has at most
// 104 bytes on some hosts.
func (s *ServerPublicTestSuite) socketDir() string {
	dir, err := os.MkdirTemp("", "sg")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(os.RemoveAll(dir)) })

	return dir
}

func (s *ServerPublicTestSuite) TestAnswer() {
	tests := []struct {
		name string
		// peer and peerErr are the peer of the connection; body is the request,
		// or req as JSON.
		peer         uint32
		peerErr      error
		body         string
		req          signer.Request
		setup        func(srv *signer.Server)
		validateFunc func(srv *signer.Server, resp signer.Response)
	}{
		{
			name:    "when the kernel gives no peer, it refuses the connection",
			peer:    controllerUID,
			peerErr: errors.New("no peer"),
			req:     signer.Request{Op: signer.OpSign, Key: signer.ControllerKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeRefused, resp.Code)
				s.Equal("the peer of the socket: no peer", resp.Error)
			},
		},
		{
			name: "when the peer is not the controller, it refuses it and reads no request",
			peer: 1000,
			req:  signer.Request{Op: signer.OpLoad, Key: signer.ControllerKey, Create: true},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeRefused, resp.Code)
				s.Equal(uint32(1000), resp.PeerUID)
				s.Contains(resp.Error, "the peer is the user ID 1000, not the controller")
				s.NoFileExists(filepath.Join(s.dir, "controller.skey"))
				s.Contains(s.log.String(), `"level":"WARN"`)
				s.Contains(s.log.String(), `"code":"refused"`)
			},
		},
		{
			name: "when the request does not read, it is invalid",
			peer: controllerUID,
			body: "{",
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeInvalid, resp.Code)
				s.Contains(resp.Error, "the request does not read")
			},
		},
		{
			name: "when the operation is not one of the signer, it is invalid",
			peer: controllerUID,
			req:  signer.Request{Op: "export", Key: signer.ControllerKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeInvalid, resp.Code)
				s.Contains(resp.Error, `the operation "export"`)
			},
		},
		{
			name: "when the key is not one that the signer holds, it is invalid",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpLoad, Key: "agent", Create: true},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeInvalid, resp.Code)
				s.Contains(resp.Error, `the key "agent"`)
			},
		},
		{
			name: "when a load makes the key, it is the public key and created, in the directory",
			peer: controllerUID,
			req: signer.Request{
				Op: signer.OpLoad, Key: signer.ControllerKey, Create: true, TraceID: "abc",
			},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.True(resp.Created)
				s.NoError(pki.CheckPublicKey(resp.PublicKey))
				info, err := os.Stat(filepath.Join(s.dir, "controller.skey"))
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o640), info.Mode().Perm())
				s.Contains(s.log.String(), `"trace_id":"abc"`)
				s.Contains(s.log.String(), `"level":"INFO"`)
			},
		},
		{
			name: "when a load finds no key and makes none, it fails",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpLoad, Key: signer.BuildKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
				s.Contains(resp.Error, pki.ErrNoKeys.Error())
			},
		},
		{
			name: "when it signs, the public key of the load verifies the signature",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpLoad, Key: signer.ControllerKey, Create: true,
				}).Code)
			},
			req: signer.Request{Op: signer.OpSign, Key: signer.ControllerKey, Data: []byte("job")},
			validateFunc: func(srv *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				pub := s.ask(
					srv,
					signer.Request{Op: signer.OpLoad, Key: signer.ControllerKey},
				).PublicKey
				s.True(pki.Verified(pub, []byte("job"), resp.Signature))
				s.NotContains(s.log.String(), "job")
			},
		},
		{
			name: "when it signs after its restart, it loads the key from the directory",
			peer: controllerUID,
			setup: func(*signer.Server) {
				s.Require().NoError(pki.New(osfs.NewWithNoIdm(), s.dir, "build").
					LoadOrGenerate(context.Background()))
			},
			req: signer.Request{Op: signer.OpSign, Key: signer.BuildKey, Data: []byte("x")},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.NotEmpty(resp.Signature)
			},
		},
		{
			name: "when a sign finds no key, it fails",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpSign, Key: signer.BuildKey, Data: []byte("x")},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
			},
		},
		{
			name: "when it promotes the next key, the next key is the key, and next is gone",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				for _, k := range []string{signer.ControllerKey, signer.ControllerNextKey} {
					s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
						Op: signer.OpLoad, Key: k, Create: true,
					}).Code)
				}
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpKeepReplaced, Key: signer.ControllerKey,
				}).Code)
			},
			req: signer.Request{
				Op: signer.OpPromote, Key: signer.ControllerKey, From: signer.ControllerNextKey,
			},
			validateFunc: func(srv *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.NoFileExists(filepath.Join(s.dir, "controller.next.skey"))
				replaced := s.ask(
					srv,
					signer.Request{Op: signer.OpReplaced, Key: signer.ControllerKey},
				)
				s.Equal(signer.CodeOK, replaced.Code)
				s.NoError(pki.CheckPublicKey(replaced.PublicKey))
				s.Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpForgetReplaced, Key: signer.ControllerKey,
				}).Code)
				s.NoFileExists(filepath.Join(s.dir, "controller.replaced.pub"))
			},
		},
		{
			name: "when the key that a promote moves is not one that the signer holds, it is invalid",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpPromote, Key: signer.BuildKey, From: "agent"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeInvalid, resp.Code)
			},
		},
		{
			name: "when the key that a promote moves is not there, it fails",
			peer: controllerUID,
			req: signer.Request{
				Op: signer.OpPromote, Key: signer.BuildKey, From: signer.BuildNextKey,
			},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
			},
		},
		{
			name: "when the renames of a promote fail, it fails",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpLoad, Key: signer.BuildNextKey, Create: true,
				}).Code)
				srv.FS = failing(osfs.NewWithNoIdm(), avfs.FnRename)
			},
			req: signer.Request{
				Op: signer.OpPromote, Key: signer.BuildKey, From: signer.BuildNextKey,
			},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
			},
		},
		{
			name: "when a keep of the replaced key finds no key, it fails",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpKeepReplaced, Key: signer.ControllerKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
			},
		},
		{
			name: "when no switch stopped, a resume moves nothing",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpResume, Key: signer.ControllerKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.False(resp.Moved)
			},
		},
		{
			name: "when no make of the build key stopped, a resume of the next moves nothing",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpResumeNext, Key: signer.BuildKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.False(resp.Moved)
			},
		},
		{
			name: "when it drops the next key, its files are gone",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpLoad, Key: signer.BuildNextKey, Create: true,
				}).Code)
			},
			req: signer.Request{Op: signer.OpDrop, Key: signer.BuildNextKey},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.NoFileExists(filepath.Join(s.dir, "build.next.skey"))
			},
		},
		{
			name: "when a vault has no key, vault_key makes it with mode 0640",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpVaultKey, Key: "default"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.True(resp.Created)
				s.Len(resp.KeyID, 16)
				info, err := os.Stat(natsvault.KeyFile(s.dir, "default"))
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o640), info.Mode().Perm())
			},
		},
		{
			name: "when a vault has its key, vault_key keeps it",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpVaultKey, Key: "default",
				}).Code)
			},
			req: signer.Request{Op: signer.OpVaultKey, Key: "default"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				s.False(resp.Created)
				s.Len(resp.KeyID, 16)
			},
		},
		{
			name: "when the signer cannot read the key of a vault, it fails and keeps it",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				srv.FS = failing(osfs.NewWithNoIdm(), avfs.FnStat)
			},
			req: signer.Request{Op: signer.OpVaultKey, Key: "default"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
				s.Contains(resp.Error, `read the key of vault "default"`)
			},
		},
		{
			name: "when the key file of a vault is not a key, it fails and keeps it",
			peer: controllerUID,
			setup: func(*signer.Server) {
				s.Require().NoError(os.WriteFile(natsvault.KeyFile(s.dir, "default"),
					[]byte("x\n"), 0o640))
			},
			req: signer.Request{Op: signer.OpVaultKey, Key: "default"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
				data, err := os.ReadFile(natsvault.KeyFile(s.dir, "default"))
				s.Require().NoError(err)
				s.Equal("x\n", string(data))
			},
		},
		{
			name: "when the key of a vault cannot be made, it fails",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				srv.FS = failing(osfs.NewWithNoIdm(), avfs.FnMkdirAll)
			},
			req: signer.Request{Op: signer.OpVaultKey, Key: "default"},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeFailed, resp.Code)
			},
		},
		{
			name: "when the name of a vault could leave the directory, it is invalid",
			peer: controllerUID,
			req:  signer.Request{Op: signer.OpSeal, Key: "../controller", Data: []byte("x")},
			validateFunc: func(_ *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeInvalid, resp.Code)
			},
		},
		{
			name: "when it seals a value, open with the same aad gives it back",
			peer: controllerUID,
			setup: func(srv *signer.Server) {
				s.Require().Equal(signer.CodeOK, s.ask(srv, signer.Request{
					Op: signer.OpVaultKey, Key: "default",
				}).Code)
			},
			req: signer.Request{
				Op:   signer.OpSeal,
				Key:  "default",
				Data: []byte("hunter2"),
				AAD:  []byte("default/db"),
			},
			validateFunc: func(srv *signer.Server, resp signer.Response) {
				s.Equal(signer.CodeOK, resp.Code)
				opened := s.ask(srv, signer.Request{
					Op: signer.OpOpen, Key: "default", KeyID: resp.KeyID, Data: resp.Data,
					AAD: []byte("default/db"),
				})
				s.Equal(signer.CodeOK, opened.Code)
				s.Equal("hunter2", string(opened.Data))
				s.NotContains(s.log.String(), "hunter2")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := s.server()
			if tc.setup != nil {
				tc.setup(srv)
			}
			body := tc.body
			if body == "" {
				data, err := json.Marshal(tc.req)
				s.Require().NoError(err)
				body = string(data)
			}

			resp := srv.Answer(context.Background(), strings.NewReader(body), tc.peer, tc.peerErr)

			tc.validateFunc(srv, resp)
		})
	}
}

func (s *ServerPublicTestSuite) TestListen() {
	tests := []struct {
		name         string
		fs           func() avfs.VFS
		setup        func(path string)
		validateFunc func(srv *signer.Server, path string, err error)
	}{
		{
			name: "when it listens, the socket has mode 0660, in place of an old socket",
			fs:   func() avfs.VFS { return osfs.NewWithNoIdm() },
			setup: func(path string) {
				s.Require().NoError(os.WriteFile(path, nil, 0o600))
			},
			validateFunc: func(srv *signer.Server, path string, err error) {
				s.Require().NoError(err)
				s.T().Cleanup(func() { s.Require().NoError(srv.Listener.Close()) })
				info, err := os.Stat(path)
				s.Require().NoError(err)
				s.Equal(fs.ModeSocket, info.Mode().Type())
				s.Equal(fs.FileMode(0o660), info.Mode().Perm())
			},
		},
		{
			name: "when the old socket cannot be removed, it is the error",
			fs:   func() avfs.VFS { return failing(osfs.NewWithNoIdm(), avfs.FnRemove) },
			validateFunc: func(_ *signer.Server, _ string, err error) {
				s.ErrorContains(err, "remove the old socket")
			},
		},
		{
			name: "when the directory of the socket is not there, it is the error",
			fs:   func() avfs.VFS { return osfs.NewWithNoIdm() },
			setup: func(path string) {
				s.Require().NoError(os.Remove(filepath.Dir(path)))
			},
			validateFunc: func(_ *signer.Server, _ string, err error) {
				s.ErrorContains(err, "listen on ")
			},
		},
		{
			name: "when the mode of the socket cannot be set, it is the error and it stops",
			fs:   func() avfs.VFS { return failing(osfs.NewWithNoIdm(), avfs.FnChmod) },
			validateFunc: func(srv *signer.Server, _ string, err error) {
				s.ErrorContains(err, "set the mode of ")
				s.Nil(srv.Listener)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := s.server()
			srv.FS = tc.fs()
			path := filepath.Join(s.socketDir(), "s.sock")
			if tc.setup != nil {
				tc.setup(path)
			}

			err := srv.Listen(path)

			tc.validateFunc(srv, path, err)
		})
	}
}

func (s *ServerPublicTestSuite) TestStart() {
	tests := []struct {
		name         string
		listen       bool
		validateFunc func(srv *signer.Server, path string, err error)
	}{
		{
			name:   "when it listens, it answers a connection until it stops",
			listen: true,
			validateFunc: func(srv *signer.Server, path string, err error) {
				s.Require().NoError(err)
				c := &signer.Client{Socket: path, Timeout: 5 * time.Second}
				_, _, err = c.VaultKey(context.Background(), "default")
				s.Require().NoError(err)
				srv.Stop(context.Background())
				_, _, err = c.VaultKey(context.Background(), "default")
				s.ErrorContains(err, "reach the signer")
			},
		},
		{
			name: "when it does not listen, it does not start",
			validateFunc: func(_ *signer.Server, _ string, err error) {
				s.ErrorContains(err, "the signer has no socket: Listen first")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := s.server()
			path := filepath.Join(s.socketDir(), "s.sock")
			if tc.listen {
				s.Require().NoError(srv.Listen(path))
			}

			err := srv.Start()

			tc.validateFunc(srv, path, err)
		})
	}
}

func (s *ServerPublicTestSuite) TestStop() {
	tests := []struct {
		name string
		// errs are the errors of the first accepts, and conn the connection
		// after them.
		errs         []error
		conn         net.Conn
		validateFunc func(l *fakeListener)
	}{
		{
			name: "when an accept fails before the stop, it warns, and accepts again",
			errs: []error{errors.New("too many files")},
			validateFunc: func(l *fakeListener) {
				s.Contains(s.log.String(), "the signer did not accept a connection")
				s.True(l.isClosed())
			},
		},
		{
			name: "when an answer does not write, it warns",
			conn: brokenConn{},
			validateFunc: func(*fakeListener) {
				s.Contains(s.log.String(), "the signer did not write its answer")
			},
		},
		{
			name: "when a request does not end before the ctx of the stop, it does not wait",
			conn: stuckConn{release: make(chan struct{})},
			validateFunc: func(l *fakeListener) {
				s.True(l.isClosed())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := s.server()
			l := &fakeListener{
				errs: tc.errs, sent: tc.conn, idle: make(chan struct{}),
				done: make(chan struct{}),
			}
			srv.Listener = l
			s.Require().NoError(srv.Start())
			<-l.idle
			// A connection that is served runs until its answer is written.
			if _, ok := tc.conn.(brokenConn); ok {
				time.Sleep(50 * time.Millisecond)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			srv.Stop(ctx)

			tc.validateFunc(l)
			if c, ok := tc.conn.(stuckConn); ok {
				close(c.release)
			}
		})
	}
}

// failing is fs, where each call of fn fails.
func failing(
	fs avfs.VFS,
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

// fakeListener is a socket that fails each accept of errs, then gives sent,
// then waits for its close: a double of net.Listener, an interface of the
// standard library.
type fakeListener struct {
	net.Listener

	mu     sync.Mutex
	errs   []error
	sent   net.Conn
	closed bool
	// idle closes when the accepts of errs and sent are done, and done when
	// the listener closes.
	idle chan struct{}
	done chan struct{}
}

func (l *fakeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if len(l.errs) > 0 {
		err := l.errs[0]
		l.errs = l.errs[1:]
		l.mu.Unlock()

		return nil, err
	}
	if l.sent != nil {
		c := l.sent
		l.sent = nil
		l.mu.Unlock()

		return c, nil
	}
	l.mu.Unlock()
	close(l.idle)
	<-l.done

	return nil, net.ErrClosed
}

func (l *fakeListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.closed = true
		close(l.done)
	}

	return nil
}

// isClosed is whether the server closed l.
func (l *fakeListener) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.closed
}

// brokenConn is a connection with no request, whose writes fail.
type brokenConn struct{ net.Conn }

func (brokenConn) Read(
	[]byte,
) (int, error) {
	return 0, io.EOF
}

func (brokenConn) Write(
	[]byte,
) (int, error) {
	return 0, errors.New("broken pipe")
}

func (brokenConn) SetDeadline(
	time.Time,
) error {
	return nil
}

func (brokenConn) Close() error { return nil }

// stuckConn is a connection whose request does not end until release.
type stuckConn struct {
	net.Conn

	release chan struct{}
}

func (c stuckConn) Read(
	[]byte,
) (int, error) {
	<-c.release

	return 0, io.EOF
}

func (stuckConn) Write(
	b []byte,
) (int, error) {
	return len(b), nil
}

func (stuckConn) SetDeadline(
	time.Time,
) error {
	return nil
}

func (stuckConn) Close() error { return nil }

// failingAt is fs, where the call fn fails from its nth call on.
func failingAt(
	fs avfs.VFS,
	fn avfs.FnVFS,
	nth int,
) avfs.VFS {
	vfs := failfs.New(fs)
	calls := 0
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got != fn {
			return nil
		}
		calls++
		if calls >= nth {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}
