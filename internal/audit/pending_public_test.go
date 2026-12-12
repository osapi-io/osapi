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

package audit_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/mocks"
)

type PendingPublicTestSuite struct {
	suite.Suite

	// spans are the spans that a row ended.
	spans *tracetest.SpanRecorder
	// previous is the tracer provider before the row.
	previous trace.TracerProvider
}

func (s *PendingPublicTestSuite) SetupSubTest() {
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *PendingPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// pendingIn is the pending entries of the user nats in store, which log
// nothing.
func pendingIn(
	store string,
) audit.Pending {
	return audit.Pending{Dir: store, User: "nats", Log: slog.New(slog.DiscardHandler)}
}

// fileText is the content of file, with no space at its ends.
func fileText(
	t *testing.T,
	file string,
) string {
	b, err := os.ReadFile(file)
	require.NoError(t, err)

	return strings.TrimSpace(string(b))
}

// span is the span name that the row ended.
func (s *PendingPublicTestSuite) span(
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

func (s *PendingPublicTestSuite) TestMake() {
	tests := []struct {
		name string
		// setup makes the store directory, and is the file that the write
		// makes.
		setup    func(store string) string
		writeErr error
		// noDir is Pending with no directory, of a process with no audit
		// log.
		noDir        bool
		validateFunc func(err error, store string, writes int)
	}{
		{
			name: "when the write runs, its entry waits in the pending file of mode 0600, and its span names the file",
			setup: func(store string) string {
				return filepath.Join(store, "made")
			},
			validateFunc: func(err error, store string, writes int) {
				s.Require().NoError(err)
				s.Equal(1, writes)
				info, err := os.Stat(pendingIn(store).File())
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
				pending := fileText(s.T(), pendingIn(store).File())
				s.Contains(pending, `"action":"key.create"`)
				s.Contains(pending, `"user":"nats"`)
				span := s.span("test.create")
				s.Contains(span.Attributes(),
					attribute.String("osapi.path", filepath.Join(store, "made")))
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name: "when Pending has no directory, the write runs with its span and keeps no entry",
			setup: func(store string) string {
				return filepath.Join(store, "made")
			},
			noDir: true,
			validateFunc: func(err error, store string, writes int) {
				s.Require().NoError(err)
				s.Equal(1, writes)
				s.NoFileExists(pendingIn(store).File())
				s.span("test.create")
			},
		},
		{
			name: "when the write fails, its entry is kept once over two starts",
			setup: func(store string) string {
				return filepath.Join(store, "made")
			},
			writeErr: errors.New("disk full"),
			validateFunc: func(err error, store string, writes int) {
				s.EqualError(err, "disk full")
				s.Equal(2, writes)
				s.Equal(codes.Error, s.span("test.create").Status().Code)
				pending := fileText(s.T(), pendingIn(store).File())
				s.Equal(1, strings.Count(pending, `"action":"key.create"`))
			},
		},
		{
			name: "when the pending file does not parse, it goes to audit.pending.bad, and the write runs",
			setup: func(store string) string {
				s.Require().NoError(os.WriteFile(pendingIn(store).File(), []byte("{"), 0o600))
				return filepath.Join(store, "made")
			},
			validateFunc: func(err error, store string, writes int) {
				s.Require().NoError(err)
				s.Equal(1, writes)
				s.Equal("{", fileText(s.T(), pendingIn(store).File()+".bad"))
				s.Contains(fileText(s.T(), pendingIn(store).File()), `"action":"key.create"`)
			},
		},
		{
			name: "when the pending file cannot be read, the write does not run",
			setup: func(store string) string {
				s.Require().NoError(os.Mkdir(pendingIn(store).File(), 0o700))
				return filepath.Join(store, "made")
			},
			validateFunc: func(err error, _ string, writes int) {
				s.ErrorContains(err, "read the pending audit entries")
				s.Zero(writes)
			},
		},
		{
			name: "when the entry cannot be kept, the write does not run",
			setup: func(store string) string {
				// The store is a link to a directory that is gone: no
				// pending file is there, and none can be written.
				s.Require().NoError(os.RemoveAll(store))
				s.Require().NoError(os.Symlink(store+".gone", store))
				return filepath.Join(store, "made")
			},
			validateFunc: func(err error, _ string, writes int) {
				s.ErrorContains(err, "keep the audit entry of")
				s.Zero(writes)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := s.T().TempDir()
			path := tc.setup(store)
			writes := 0
			write := func(context.Context) error {
				writes++
				return tc.writeErr
			}
			j := pendingIn(store)
			if tc.noDir {
				j.Dir = ""
			}
			first := func() error {
				return j.Make(context.Background(),
					"test.create", path, "key.create", "jetstream", "file="+path, write)
			}

			err := first()
			if tc.writeErr != nil {
				err = first()
			}

			tc.validateFunc(err, store, writes)
		})
	}
}

func (s *PendingPublicTestSuite) TestSend() {
	tests := []struct {
		name string
		// setup keeps the pending entries in store, and makes their files.
		setup func(store string)
		// writer is the audit log, or nil for none.
		writer func(w *mocks.MockWriter) audit.Writer
		// noDir sends with Pending that has no directory.
		noDir        bool
		validateFunc func(store string, logs string)
	}{
		{
			name: "when Pending has no directory, it sends nothing",
			setup: func(store string) {
				s.pending(store, "made", true)
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				return w
			},
			noDir: true,
			validateFunc: func(store string, _ string) {
				s.FileExists(pendingIn(store).File())
			},
		},
		{
			name: "when the entries are written, the pending file goes, and the span audit.pending counts them",
			setup: func(store string) {
				s.pending(store, "first", true)
				s.pending(store, "second", true)
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						s.Equal("key.create", e.Action)
						return nil
					}).Times(2)
				return w
			},
			validateFunc: func(store string, logs string) {
				s.NoFileExists(pendingIn(store).File())
				s.Empty(logs)
				span := s.span("audit.pending")
				s.Contains(span.Attributes(), attribute.Int("osapi.audit.count", 2))
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name: "when an entry is not written, the file stays for the next start",
			setup: func(store string) {
				s.pending(store, "made", true)
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(errors.New("stream down"))
				return w
			},
			validateFunc: func(store string, logs string) {
				s.FileExists(pendingIn(store).File())
				s.Contains(logs, "a pending audit entry is not in the audit log yet")
				s.Contains(logs, "stream down")
				s.Equal(codes.Error, s.span("audit.pending").Status().Code)
			},
		},
		{
			name: "when the write did not make its file, its entry is dropped",
			setup: func(store string) {
				s.pending(store, "made", false)
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				return w
			},
			validateFunc: func(store string, _ string) {
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when there is no audit log, the entries are dropped",
			setup: func(store string) {
				s.pending(store, "made", true)
			},
			writer: func(*mocks.MockWriter) audit.Writer {
				return nil
			},
			validateFunc: func(store string, _ string) {
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when the second entry is not written, the file keeps only it",
			setup: func(store string) {
				s.pending(store, "first", true)
				s.pending(store, "second", true)
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				gomock.InOrder(
					w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil),
					w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(errors.New("stream down")),
				)
				return w
			},
			validateFunc: func(store string, logs string) {
				pending := fileText(s.T(), pendingIn(store).File())
				s.NotContains(pending, filepath.Join(store, "first"))
				s.Contains(pending, filepath.Join(store, "second"))
				s.Contains(logs, "stream down")
			},
		},
		{
			name: "when the pending file does not parse, it goes to audit.pending.bad",
			setup: func(store string) {
				s.Require().NoError(os.WriteFile(pendingIn(store).File(), []byte("{"), 0o600))
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				return w
			},
			validateFunc: func(store string, logs string) {
				s.NoFileExists(pendingIn(store).File())
				s.FileExists(pendingIn(store).File() + ".bad")
				s.Contains(logs, "the pending audit entries do not parse")
			},
		},
		{
			name: "when the pending file cannot be read, it warns",
			setup: func(store string) {
				s.Require().NoError(os.Mkdir(pendingIn(store).File(), 0o700))
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				return w
			},
			validateFunc: func(store string, logs string) {
				s.DirExists(pendingIn(store).File())
				s.Contains(logs, "the pending audit entries are not in the audit log")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := s.T().TempDir()
			tc.setup(store)
			w := tc.writer(mocks.NewMockWriter(gomock.NewController(s.T())))
			var buf bytes.Buffer

			j := pendingIn(store)
			j.Log = slog.New(slog.NewTextHandler(&buf, nil))
			if tc.noDir {
				j.Dir = ""
			}
			j.Send(context.Background(), w)

			tc.validateFunc(store, buf.String())
		})
	}
}

// pending keeps in store the entry of a write of the file name
// in store, and makes the file when made is true.
func (s *PendingPublicTestSuite) pending(
	store string,
	name string,
	made bool,
) {
	path := filepath.Join(store, name)
	s.Require().NoError(pendingIn(store).Make(context.Background(),
		"test.create", path, "key.create", "jetstream", "file="+path,
		func(context.Context) error {
			if !made {
				return nil
			}
			return os.WriteFile(path, nil, 0o600)
		}))
}

func TestPendingPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PendingPublicTestSuite))
}
