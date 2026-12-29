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
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/signer"
)

type AdoptPublicTestSuite struct {
	suite.Suite

	// controller, keys and dir are the state of the controller, its key
	// directory, and the key directory of the signer.
	controller string
	keys       string
	dir        string
	// entries are the audit entries that Adopt wrote, and spans its spans.
	entries  []audit.Entry
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestAdoptPublicTestSuite(t *testing.T) { suite.Run(t, new(AdoptPublicTestSuite)) }

func (s *AdoptPublicTestSuite) SetupSubTest() {
	root := s.T().TempDir()
	s.controller = filepath.Join(root, "controller")
	s.keys = filepath.Join(s.controller, "pki")
	s.dir = filepath.Join(root, "signer")
	for _, d := range []string{s.keys, s.dir} {
		s.Require().NoError(os.MkdirAll(d, 0o700))
	}
	s.entries = nil
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *AdoptPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// record is the audit log of the suite: it keeps each entry.
func (s *AdoptPublicTestSuite) record(
	_ context.Context,
	e audit.Entry,
) error {
	s.entries = append(s.entries, e)

	return nil
}

// adoptSpan is the one span that Adopt ended.
func (s *AdoptPublicTestSuite) adoptSpan() sdktrace.ReadOnlySpan {
	ended := s.spans.Ended()
	s.Require().Len(ended, 1)
	s.Equal("signer.adopt", ended[0].Name())

	return ended[0]
}

// write writes a file at path, with its path as its content.
func (s *AdoptPublicTestSuite) write(
	path string,
) {
	s.Require().NoError(os.WriteFile(path, []byte(path), 0o640))
}

func (s *AdoptPublicTestSuite) TestMoves() {
	tests := []struct {
		name string
		want []signer.Move
	}{
		{
			name: "when the controller kept its keys, each goes to the signer, the vault key by name",
			want: []signer.Move{
				{From: "/c/pki/controller.skey", To: "/s/controller.skey"},
				{From: "/c/pki/controller.pub", To: "/s/controller.pub"},
				{From: "/c/pki/controller.next.skey", To: "/s/controller.next.skey"},
				{From: "/c/pki/controller.next.pub", To: "/s/controller.next.pub"},
				{From: "/c/pki/build.skey", To: "/s/build.skey"},
				{From: "/c/pki/build.pub", To: "/s/build.pub"},
				{From: "/c/pki/build.next.skey", To: "/s/build.next.skey"},
				{From: "/c/pki/build.next.pub", To: "/s/build.next.pub"},
				{From: "/c/pki/controller.replaced.pub", To: "/s/controller.replaced.pub"},
				{From: "/c/secrets.key", To: "/s/vault-default.key"},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, signer.Moves("/c", "/c/pki", "/s"))
		})
	}
}

func (s *AdoptPublicTestSuite) TestAdopt() {
	tests := []struct {
		name         string
		setup        func()
		fs           func() avfs.VFS
		validateFunc func(moved []string, err error)
	}{
		{
			name: "when the controller kept its keys, they move to the signer, with nothing left, " +
				"in a span and an entry",
			setup: func() {
				s.write(filepath.Join(s.keys, "controller.skey"))
				s.write(filepath.Join(s.keys, "controller.pub"))
				s.write(filepath.Join(s.controller, "secrets.key"))
			},
			validateFunc: func(moved []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					filepath.Join(s.dir, "controller.skey"),
					filepath.Join(s.dir, "controller.pub"),
					filepath.Join(s.dir, "vault-default.key"),
				}, moved)
				s.NoFileExists(filepath.Join(s.keys, "controller.skey"))
				s.NoFileExists(filepath.Join(s.controller, "secrets.key"))
				data, err := os.ReadFile(filepath.Join(s.dir, "controller.skey"))
				s.Require().NoError(err)
				s.Equal(filepath.Join(s.keys, "controller.skey"), string(data))
				s.Require().Len(s.entries, 1)
				s.Equal("signer.adopt", s.entries[0].Action)
				s.Equal("signer", s.entries[0].Target)
				s.Equal(http.StatusOK, s.entries[0].ResponseCode)
				s.Equal("files="+filepath.Join(s.dir, "controller.skey")+","+
					filepath.Join(s.dir, "controller.pub")+","+
					filepath.Join(s.dir, "vault-default.key"), s.entries[0].RequestSummary)
				span := s.adoptSpan()
				s.Equal(codes.Unset, span.Status().Code)
				s.Contains(span.Attributes(), attribute.Int(signer.AttrMoved, 3))
			},
		},
		{
			name: "when the signer has each key, nothing moves, and no entry is written",
			setup: func() {
				s.write(filepath.Join(s.dir, "controller.skey"))
			},
			validateFunc: func(moved []string, err error) {
				s.Require().NoError(err)
				s.Empty(moved)
				s.Empty(s.entries)
				s.Contains(s.adoptSpan().Attributes(), attribute.Int(signer.AttrMoved, 0))
			},
		},
		{
			name: "when a key is in both places, it stops, and the key of the controller stays",
			setup: func() {
				s.write(filepath.Join(s.keys, "build.skey"))
				s.write(filepath.Join(s.dir, "build.skey"))
			},
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "are both there: remove the one that is not the key")
				s.FileExists(filepath.Join(s.keys, "build.skey"))
				s.Require().Len(s.entries, 1)
				s.Equal(http.StatusInternalServerError, s.entries[0].ResponseCode)
				s.Contains(s.entries[0].RequestSummary, "files= error=")
			},
		},
		{
			name:  "when a key cannot be read, it is the error",
			setup: func() {},
			fs:    func() avfs.VFS { return failing(osfs.New(), avfs.FnLstat) },
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "read ")
			},
		},
		{
			name: "when a key of the signer cannot be read, it is the error",
			setup: func() {
				s.write(filepath.Join(s.keys, "controller.skey"))
			},
			fs: func() avfs.VFS { return failingAt(osfs.New(), avfs.FnLstat, 2) },
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "read "+filepath.Join(s.dir, "controller.skey"))
			},
		},
		{
			name: "when a key does not move, it is the error",
			setup: func() {
				s.write(filepath.Join(s.keys, "controller.skey"))
			},
			fs: func() avfs.VFS { return failing(osfs.New(), avfs.FnRename) },
			validateFunc: func(moved []string, err error) {
				s.ErrorContains(err, "move ")
				s.Empty(moved)
			},
		},
		{
			name: "when the signer cannot get a key that moved, it is the error, and the move " +
				"counts in the entry of the failure",
			setup: func() {
				s.write(filepath.Join(s.keys, "controller.skey"))
			},
			fs: func() avfs.VFS { return failing(osfs.New(), avfs.FnLchown) },
			validateFunc: func(moved []string, err error) {
				s.ErrorContains(
					err,
					"give "+filepath.Join(s.dir, "controller.skey")+" to the signer",
				)
				s.Equal([]string{filepath.Join(s.dir, "controller.skey")}, moved)
				s.Require().Len(s.entries, 1)
				s.Equal("signer.adopt", s.entries[0].Action)
				s.Equal(http.StatusInternalServerError, s.entries[0].ResponseCode)
				s.Contains(s.entries[0].RequestSummary,
					"files="+filepath.Join(s.dir, "controller.skey")+" error=give ")
				span := s.adoptSpan()
				s.Equal(codes.Error, span.Status().Code)
				s.Contains(span.Attributes(), attribute.Int(signer.AttrMoved, 1))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			vfs := avfs.VFS(osfs.New())
			if tc.fs != nil {
				vfs = tc.fs()
			}

			moved, err := signer.Adopt(context.Background(), vfs,
				signer.Moves(s.controller, s.keys, s.dir), os.Getuid(), os.Getgid(), s.record)

			tc.validateFunc(moved, err)
		})
	}
}
