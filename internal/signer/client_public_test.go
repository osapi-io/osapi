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
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/signer"
	"github.com/osapi-io/osapi/internal/signer/signertest"
)

type ClientPublicTestSuite struct {
	suite.Suite

	dir string
	// writer is the audit log of the client. It keeps each entry in
	// entries, and fails each write with auditErr.
	writer   *auditmocks.MockWriter
	entries  []audit.Entry
	auditErr error
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestClientPublicTestSuite(t *testing.T) { suite.Run(t, new(ClientPublicTestSuite)) }

func (s *ClientPublicTestSuite) SetupSubTest() {
	s.dir = s.T().TempDir()
	s.entries, s.auditErr = nil, nil
	s.writer = auditmocks.NewMockWriter(gomock.NewController(s.T()))
	s.writer.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.entries = append(s.entries, e)

			return s.auditErr
		}).AnyTimes()
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *ClientPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// client is a client of a signer of s.dir, which answers this process.
func (s *ClientPublicTestSuite) client() *signer.Client {
	return &signer.Client{
		Socket: signertest.Start(s.T(), s.dir), Timeout: 5 * time.Second,
		Audit: s.writer, Logger: slog.New(slog.DiscardHandler),
	}
}

// secrets are the private key of prefix in s.dir, as hex and as base64,
// and each vault key: the forms that a leak of a key has.
func (s *ClientPublicTestSuite) secrets(
	prefix string,
) string {
	data, err := os.ReadFile(filepath.Join(s.dir, prefix+".skey"))
	s.Require().NoError(err)
	out := hex.EncodeToString(data) + "\n" + base64.StdEncoding.EncodeToString(data)
	if ring, err := os.ReadFile(natsvault.KeyFile(s.dir, "default")); err == nil {
		out += "\n" + string(ring)
	}

	return out
}

// span is the one span of the name that the client ended.
func (s *ClientPublicTestSuite) span(
	name string,
) sdktrace.ReadOnlySpan {
	for _, sp := range s.spans.Ended() {
		if sp.Name() == name {
			return sp
		}
	}
	s.FailNow("no span " + name)

	return nil
}

func (s *ClientPublicTestSuite) TestLoad() {
	tests := []struct {
		name         string
		key          string
		create       bool
		validateFunc func(pub pki.PublicKey, err error)
	}{
		{
			name:   "when the signer makes the key, it is key.create, with a span, and no key",
			key:    signer.ControllerKey,
			create: true,
			validateFunc: func(pub pki.PublicKey, err error) {
				s.Require().NoError(err)
				s.NoError(pki.CheckPublicKey(pub))
				s.Require().Len(s.entries, 1)
				e := s.entries[0]
				s.Equal("key.create", e.Action)
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("controller", e.User)
				s.Equal(signer.ControllerKey, e.Target)
				s.Equal(http.StatusOK, e.ResponseCode)
				sp := s.span("signer.load")
				s.Contains(sp.Attributes(), attr(signer.AttrOp, signer.OpLoad))
				s.Contains(sp.Attributes(), attr(signer.AttrKey, signer.ControllerKey))
				s.Contains(sp.Attributes(), attr(signer.AttrCode, signer.CodeOK))
				s.Empty(audittest.Leaks(s.secrets(signer.ControllerKey), s.entries,
					s.spans.Ended()))
			},
		},
		{
			name: "when the signer has no key and makes none, it is a 500 and the reason",
			key:  signer.BuildKey,
			validateFunc: func(_ pki.PublicKey, err error) {
				s.ErrorIs(err, signer.ErrRefused)
				s.ErrorContains(err, "load build: failed: ")
				s.Equal(http.StatusInternalServerError, s.entries[0].ResponseCode)
				s.Equal("signer.load", s.entries[0].Action)
			},
		},
		{
			name:   "when the key is not one that the signer holds, it is a 400",
			key:    "agent",
			create: true,
			validateFunc: func(_ pki.PublicKey, err error) {
				s.ErrorIs(err, signer.ErrRefused)
				s.Equal(http.StatusBadRequest, s.entries[0].ResponseCode)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(s.client().Load(context.Background(), tc.key, tc.create))
		})
	}
}

func (s *ClientPublicTestSuite) TestSign() {
	tests := []struct {
		name         string
		validateFunc func(pub pki.PublicKey, sig []byte, err error)
	}{
		{
			name: "when it signs, the key verifies it, and no entry and no span has the key",
			validateFunc: func(pub pki.PublicKey, sig []byte, err error) {
				s.Require().NoError(err)
				s.True(pki.Verified(pub, []byte("the job"), sig))
				s.Equal("signer.sign", s.entries[1].Action)
				s.Equal("peer_uid="+uid()+" bytes=7", s.entries[1].RequestSummary)
				s.Empty(audittest.Leaks(s.secrets(signer.ControllerKey), s.entries,
					s.spans.Ended()))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			pub, err := c.Load(context.Background(), signer.ControllerKey, true)
			s.Require().NoError(err)

			sig, err := c.Sign(context.Background(), signer.ControllerKey, []byte("the job"))

			tc.validateFunc(pub, sig, err)
		})
	}
}

func (s *ClientPublicTestSuite) TestPromote() {
	tests := []struct {
		name         string
		from         string
		validateFunc func(c *signer.Client, next pki.PublicKey, err error)
	}{
		{
			name: "when it promotes the next key, the key is the next key",
			from: signer.ControllerNextKey,
			validateFunc: func(c *signer.Client, next pki.PublicKey, err error) {
				s.Require().NoError(err)
				pub, err := c.Load(context.Background(), signer.ControllerKey, false)
				s.Require().NoError(err)
				s.Equal(next, pub)
				s.Contains(s.entries[len(s.entries)-2].RequestSummary,
					"from="+signer.ControllerNextKey)
			},
		},
		{
			name: "when the next key is not one that the signer holds, it is the error",
			from: "agent",
			validateFunc: func(_ *signer.Client, _ pki.PublicKey, err error) {
				s.ErrorIs(err, signer.ErrRefused)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			next, err := c.Load(context.Background(), signer.ControllerNextKey, true)
			s.Require().NoError(err)

			err = c.Promote(context.Background(), signer.ControllerKey, tc.from)

			tc.validateFunc(c, next, err)
		})
	}
}

func (s *ClientPublicTestSuite) TestKeepReplaced() {
	tests := []struct {
		name    string
		load    bool
		wantErr bool
	}{
		{name: "when the signer has the key, it keeps its public key", load: true},
		{name: "when the signer has no key, it is the error", wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			if tc.load {
				_, err := c.Load(context.Background(), signer.ControllerKey, true)
				s.Require().NoError(err)
			}

			err := c.KeepReplaced(context.Background(), signer.ControllerKey)

			if tc.wantErr {
				s.ErrorIs(err, signer.ErrRefused)

				return
			}
			s.Require().NoError(err)
			s.FileExists(filepath.Join(s.dir, "controller.replaced.pub"))
		})
	}
}

func (s *ClientPublicTestSuite) TestReplaced() {
	tests := []struct {
		name string
		keep bool
	}{
		{name: "when the signer kept the replaced key, it is that key", keep: true},
		{name: "when the signer kept none, it is nil"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			pub, err := c.Load(context.Background(), signer.ControllerKey, true)
			s.Require().NoError(err)
			if tc.keep {
				s.Require().NoError(c.KeepReplaced(context.Background(), signer.ControllerKey))
			}

			got, err := c.Replaced(context.Background(), signer.ControllerKey)

			s.Require().NoError(err)
			if tc.keep {
				s.Equal(pub, got)

				return
			}
			s.Nil(got)
		})
	}
}

func (s *ClientPublicTestSuite) TestForgetReplaced() {
	tests := []struct {
		name string
	}{
		{name: "when the signer kept the replaced key, it removes it"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, err := c.Load(context.Background(), signer.ControllerKey, true)
			s.Require().NoError(err)
			s.Require().NoError(c.KeepReplaced(context.Background(), signer.ControllerKey))

			s.Require().NoError(c.ForgetReplaced(context.Background(), signer.ControllerKey))

			s.NoFileExists(filepath.Join(s.dir, "controller.replaced.pub"))
		})
	}
}

func (s *ClientPublicTestSuite) TestResume() {
	tests := []struct {
		name      string
		half      bool
		wantMoved bool
	}{
		{
			name: "when a switch stopped between its renames, it finishes them",
			half: true, wantMoved: true,
		},
		{name: "when no switch stopped, it moves nothing"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, err := c.Load(context.Background(), signer.ControllerKey, true)
			s.Require().NoError(err)
			next, err := c.Load(context.Background(), signer.ControllerNextKey, true)
			s.Require().NoError(err)
			if tc.half {
				halfPromote(s.T(), s.dir, "controller")
			}

			moved, err := c.Resume(context.Background(), signer.ControllerKey, next)

			s.Require().NoError(err)
			s.Equal(tc.wantMoved, moved)
		})
	}
}

func (s *ClientPublicTestSuite) TestResumeNext() {
	tests := []struct {
		name      string
		half      bool
		wantMoved bool
	}{
		{
			name: "when a make of the build key stopped between its renames, it finishes them",
			half: true, wantMoved: true,
		},
		{name: "when no make stopped, it moves nothing"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, err := c.Load(context.Background(), signer.BuildKey, true)
			s.Require().NoError(err)
			_, err = c.Load(context.Background(), signer.BuildNextKey, true)
			s.Require().NoError(err)
			if tc.half {
				halfPromote(s.T(), s.dir, "build")
			}

			moved, err := c.ResumeNext(context.Background(), signer.BuildKey)

			s.Require().NoError(err)
			s.Equal(tc.wantMoved, moved)
		})
	}
}

func (s *ClientPublicTestSuite) TestDrop() {
	tests := []struct {
		name string
	}{
		{name: "when it drops the next build key, its files are gone"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, err := c.Load(context.Background(), signer.BuildNextKey, true)
			s.Require().NoError(err)

			s.Require().NoError(c.Drop(context.Background(), signer.BuildNextKey))

			s.NoFileExists(filepath.Join(s.dir, "build.next.skey"))
		})
	}
}

func (s *ClientPublicTestSuite) TestVaultKey() {
	tests := []struct {
		name        string
		twice       bool
		wantCreated bool
	}{
		{
			name:        "when the vault has no key, the signer makes it, and it is key.create",
			wantCreated: true,
		},
		{name: "when the vault has its key, the signer keeps it", twice: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			if tc.twice {
				_, _, err := c.VaultKey(context.Background(), "default")
				s.Require().NoError(err)
			}

			id, created, err := c.VaultKey(context.Background(), "default")

			s.Require().NoError(err)
			s.Len(id, 16)
			s.Equal(tc.wantCreated, created)
			last := s.entries[len(s.entries)-1]
			s.Equal("vault:default", last.Target)
			if tc.wantCreated {
				s.Equal("key.create", last.Action)
			}
		})
	}
}

func (s *ClientPublicTestSuite) TestSeal() {
	tests := []struct {
		name         string
		validateFunc func(c *signer.Client, id string, data []byte, err error)
	}{
		{
			name: "when it seals a value, no entry and no span has the value or the key",
			validateFunc: func(c *signer.Client, id string, data []byte, err error) {
				s.Require().NoError(err)
				value, err := c.Open(context.Background(), "default", id, data, []byte("aad"))
				s.Require().NoError(err)
				s.Equal(secretValue, string(value))
				s.Equal("signer.seal", s.entries[1].Action)
				s.Equal("vault:default", s.entries[1].Target)
				s.Empty(audittest.Leaks(secretValue, s.entries, s.spans.Ended()))
				ring, err := os.ReadFile(natsvault.KeyFile(s.dir, "default"))
				s.Require().NoError(err)
				s.Empty(audittest.Leaks(string(ring), s.entries, s.spans.Ended()))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, _, err := c.VaultKey(context.Background(), "default")
			s.Require().NoError(err)

			id, data, err := c.Seal(context.Background(), "default", []byte(secretValue),
				[]byte("aad"))

			tc.validateFunc(c, id, data, err)
		})
	}
}

func (s *ClientPublicTestSuite) TestOpen() {
	tests := []struct {
		name    string
		aad     string
		wantErr string
	}{
		{name: "when the aad is the aad of the seal, it is the value", aad: "aad"},
		{
			name:    "when the aad is not the aad of the seal, it is the error",
			aad:     "other",
			wantErr: "the value does not decrypt",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			_, _, err := c.VaultKey(context.Background(), "default")
			s.Require().NoError(err)
			id, data, err := c.Seal(context.Background(), "default", []byte("x"), []byte("aad"))
			s.Require().NoError(err)

			value, err := c.Open(context.Background(), "default", id, data, []byte(tc.aad))

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal("x", string(value))
		})
	}
}

// TestCall: each failure of a request has its entry and its span, with its
// code.
func (s *ClientPublicTestSuite) TestCall() {
	tests := []struct {
		name         string
		client       func() *signer.Client
		validateFunc func(err error)
	}{
		{
			name: "when the peer is not the controller, the signer refuses it: a 403",
			client: func() *signer.Client {
				c := s.client()
				c.Socket = s.serve(func(net.Conn) (uint32, error) { return 1000, nil })

				return c
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, signer.ErrRefused)
				s.ErrorContains(err, "refused: the peer is the user ID 1000, not the controller")
				s.Equal(http.StatusForbidden, s.entries[0].ResponseCode)
				s.Contains(
					s.span("signer.sign").Attributes(),
					attr(signer.AttrCode, signer.CodeRefused),
				)
			},
		},
		{
			name: "when nothing listens on the socket, it is a 500",
			client: func() *signer.Client {
				c := s.client()
				c.Socket = filepath.Join(s.T().TempDir(), "none.sock")

				return c
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "reach the signer on ")
				s.Equal(http.StatusInternalServerError, s.entries[0].ResponseCode)
				s.Contains(s.entries[0].RequestSummary, "error=reach the signer")
			},
		},
		{
			name: "when the answer does not read, it is the error",
			client: func() *signer.Client {
				c := s.client()
				c.Socket = s.garbage()

				return c
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "ask the signer: ")
			},
		},
		{
			name: "when the entry does not write, the request is done, and it is logged",
			client: func() *signer.Client {
				c := s.client()
				s.auditErr = errors.New("no stream")

				return c
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, signer.ErrRefused)
				s.Len(s.entries, 1)
			},
		},
		{
			name: "when no audit log is kept, the request writes no entry",
			client: func() *signer.Client {
				c := s.client()
				c.Audit = nil

				return c
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, signer.ErrRefused)
				s.Empty(s.entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.client().Sign(context.Background(), signer.ControllerKey, []byte("x"))

			tc.validateFunc(err)
		})
	}
}

// serve is the socket of a signer of s.dir whose peer of each connection is
// what peerOf gives.
func (s *ClientPublicTestSuite) serve(
	peerOf func(net.Conn) (uint32, error),
) string {
	dir, err := os.MkdirTemp("", "sg")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(os.RemoveAll(dir)) })
	srv := &signer.Server{
		FS: osfs.NewWithNoIdm(), Dir: s.dir, Peer: uint32(os.Getuid()), PeerOf: peerOf,
		Timeout: 5 * time.Second, Logger: slog.New(slog.DiscardHandler),
	}
	socket := filepath.Join(dir, "s.sock")
	s.Require().NoError(srv.Listen(socket))
	s.Require().NoError(srv.Start())
	s.T().Cleanup(func() { srv.Stop(context.Background()) })

	return socket
}

// garbage is the socket of a server whose answer is not JSON.
func (s *ClientPublicTestSuite) garbage() string {
	dir, err := os.MkdirTemp("", "sg")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(os.RemoveAll(dir)) })
	socket := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", socket)
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(ln.Close()) })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		//nolint:errcheck // a test server whose write fails fails the row
		_, _ = conn.Write([]byte("not json\n"))
		//nolint:errcheck // the row reads the answer before the close
		_ = conn.Close()
	}()

	return socket
}

// secretValue is a value of a vault that no entry and no span has.
const secretValue = "hunter2-not-in-a-span"

// attr is the attribute of a span of a string.
func attr(
	key string,
	value string,
) attribute.KeyValue {
	return attribute.String(key, value)
}

// uid is the user ID of this process, the peer of each request of a test.
func uid() string {
	return strconv.Itoa(os.Getuid())
}

// halfPromote leaves the keys of prefix in dir as a promote that stopped
// after its first rename: the private key of the next keys is in place,
// and the public key is not.
func halfPromote(
	t *testing.T,
	dir string,
	prefix string,
) {
	t.Helper()
	require.NoError(t, os.Rename(filepath.Join(dir, prefix+".next.skey"),
		filepath.Join(dir, prefix+".skey")))
}
