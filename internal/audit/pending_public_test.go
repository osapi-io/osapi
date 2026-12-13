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
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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
		noDir bool
		// breakFile makes the pending file a directory during the write,
		// so the mark after it cannot read it.
		breakFile    bool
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
			name: "when the write fails, its entry goes, over two starts",
			setup: func(store string) string {
				return filepath.Join(store, "made")
			},
			writeErr: errors.New("disk full"),
			validateFunc: func(err error, store string, writes int) {
				s.EqualError(err, "disk full")
				s.Equal(2, writes)
				s.Equal(codes.Error, s.span("test.create").Status().Code)
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when the write fails after one that succeeded, the entry stays",
			setup: func(store string) string {
				path := filepath.Join(store, "made")
				s.pending(store, "made", true)
				return path
			},
			writeErr: errors.New("disk full"),
			validateFunc: func(err error, store string, _ int) {
				s.EqualError(err, "disk full")
				pending := fileText(s.T(), pendingIn(store).File())
				s.Equal(1, strings.Count(pending, `"written":true`))
			},
		},
		{
			name: "when the write fails beside another entry, only its entry goes",
			setup: func(store string) string {
				s.pending(store, "other", true)
				return filepath.Join(store, "made")
			},
			writeErr: errors.New("disk full"),
			validateFunc: func(_ error, store string, _ int) {
				pending := fileText(s.T(), pendingIn(store).File())
				s.Contains(pending, filepath.Join(store, "other"))
				s.NotContains(pending, filepath.Join(store, "made\""))
			},
		},
		{
			name: "when the entry cannot be marked after the write, the write stands",
			setup: func(store string) string {
				return filepath.Join(store, "made")
			},
			breakFile: true,
			validateFunc: func(err error, _ string, writes int) {
				s.Require().NoError(err)
				s.Equal(1, writes)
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
				if tc.breakFile {
					s.Require().NoError(os.Remove(pendingIn(store).File()))
					s.Require().NoError(os.Mkdir(pendingIn(store).File(), 0o700))
				}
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

func (s *PendingPublicTestSuite) TestRewrite() {
	const certA, certB = "-----BEGIN CERTIFICATE-----\nA\n", "-----BEGIN CERTIFICATE-----\nB\n"

	tests := []struct {
		name string
		// steps writes the file with each content, and sends after the
		// write when send is true, to an audit log that is down when down
		// is true.
		steps []struct {
			content string
			send    bool
			down    bool
		}
		validateFunc func(entries []audit.Entry, store string)
	}{
		{
			name: "when a process writes the file two times and sends after each, each write has one entry",
			steps: []struct {
				content string
				send    bool
				down    bool
			}{{certA, true, false}, {certB, true, false}},
			validateFunc: func(entries []audit.Entry, store string) {
				s.Require().Len(entries, 2)
				for _, e := range entries {
					s.Equal("cert.create", e.Action)
					s.NotContains(e.RequestSummary, "BEGIN")
				}
				s.NoFileExists(pendingIn(store).File())
				for _, sp := range s.spans.Ended() {
					for _, kv := range sp.Attributes() {
						s.NotContains(kv.Value.String(), "BEGIN")
					}
				}
			},
		},
		{
			name: "when two writes wait for a start, the start sends the entry of each",
			steps: []struct {
				content string
				send    bool
				down    bool
			}{{certA, false, false}, {certB, false, false}},
			validateFunc: func(entries []audit.Entry, store string) {
				s.Require().Len(entries, 2)
				s.Equal("file=next "+audit.Fingerprint([]byte(certA)), entries[0].RequestSummary)
				s.Equal("file=next "+audit.Fingerprint([]byte(certB)), entries[1].RequestSummary)
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when the log is down at the first write and up at the second, each entry is logged",
			steps: []struct {
				content string
				send    bool
				down    bool
			}{{certA, true, true}, {certB, true, false}},
			validateFunc: func(entries []audit.Entry, store string) {
				s.Require().Len(entries, 2)
				s.Equal("file=next "+audit.Fingerprint([]byte(certA)), entries[0].RequestSummary)
				s.Equal("file=next "+audit.Fingerprint([]byte(certB)), entries[1].RequestSummary)
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when the same write runs two times, it keeps one entry",
			steps: []struct {
				content string
				send    bool
				down    bool
			}{{certA, false, false}, {certA, false, false}},
			validateFunc: func(entries []audit.Entry, _ string) {
				s.Len(entries, 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := s.T().TempDir()
			path := filepath.Join(store, "nats.next.crt")
			var entries []audit.Entry
			w := mocks.NewMockWriter(gomock.NewController(s.T()))
			w.EXPECT().Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, e audit.Entry) error {
					entries = append(entries, e)
					return nil
				}).AnyTimes()
			j := pendingIn(store)
			for _, step := range tc.steps {
				fp := audit.Fingerprint([]byte(step.content))
				s.Require().NoError(j.Rewrite(context.Background(), "test.next", path, fp,
					"cert.create", "nats", "file=next "+fp,
					func(context.Context) error {
						return os.WriteFile(path, []byte(step.content), 0o600)
					}))
				if step.send && step.down {
					down := mocks.NewMockWriter(gomock.NewController(s.T()))
					down.EXPECT().
						Write(gomock.Any(), gomock.Any()).
						Return(errors.New("stream down"))
					j.Send(context.Background(), down)
				} else if step.send {
					j.Send(context.Background(), w)
				}
			}
			j.Send(context.Background(), w)

			tc.validateFunc(entries, store)
		})
	}
}

func (s *PendingPublicTestSuite) TestConcurrent() {
	tests := []struct {
		name string
		// writes is how many writes run, each beside a Send.
		writes int
	}{
		{
			name:   "when writes and sends run at the same time, each entry is sent once",
			writes: 8,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := s.T().TempDir()
			j := pendingIn(store)
			var mu sync.Mutex
			var got []string
			w := mocks.NewMockWriter(gomock.NewController(s.T()))
			w.EXPECT().Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, e audit.Entry) error {
					mu.Lock()
					defer mu.Unlock()
					got = append(got, e.RequestSummary)
					return nil
				}).AnyTimes()
			var want []string
			var wg sync.WaitGroup
			for i := range tc.writes {
				path := filepath.Join(store, strconv.Itoa(i))
				content := []byte(strconv.Itoa(i))
				want = append(want, "file="+path)
				wg.Go(func() {
					s.NoError(j.Rewrite(context.Background(), "test.next", path,
						audit.Fingerprint(content), "cert.create", "nats", "file="+path,
						func(context.Context) error {
							// A write that takes time leaves room for a Send
							// between the keep and the write.
							time.Sleep(5 * time.Millisecond)
							return os.WriteFile(path, content, 0o600)
						}))
				})
				wg.Go(func() { j.Send(context.Background(), w) })
			}
			wg.Wait()
			j.Send(context.Background(), w)

			s.ElementsMatch(want, got)
			s.NoFileExists(j.File())
		})
	}
}

func (s *PendingPublicTestSuite) TestFingerprint() {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{
			name: "when the content is set, its SHA256 in hex",
			data: []byte("abc"),
			want: "SHA256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, audit.Fingerprint(tc.data))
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
			name: "when the pending file does not go, the log says that its entries are sent again",
			setup: func(store string) {
				s.pending(store, "made", true)
				s.Require().NoError(os.Chmod(store, 0o555))
				s.T().Cleanup(func() { s.NoError(os.Chmod(store, 0o755)) })
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
				return w
			},
			validateFunc: func(store string, logs string) {
				s.FileExists(pendingIn(store).File())
				s.Contains(logs, "the pending audit file stays, so its entries are sent again")
			},
		},
		{
			name: "when a write stopped before its mark and its file is there, its entry is sent",
			setup: func(store string) {
				path := filepath.Join(store, "stopped")
				s.Require().NoError(os.WriteFile(path, nil, 0o600))
				s.unmarked(store, path, "")
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
				return w
			},
			validateFunc: func(store string, _ string) {
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when a write stopped before its mark and its file has its content, its entry is sent",
			setup: func(store string) {
				path := filepath.Join(store, "stopped")
				s.Require().NoError(os.WriteFile(path, []byte("B"), 0o600))
				s.unmarked(store, path, audit.Fingerprint([]byte("B")))
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
				return w
			},
			validateFunc: func(store string, _ string) {
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when a write stopped before its mark and its file is not there, its entry is dropped",
			setup: func(store string) {
				s.unmarked(store, filepath.Join(store, "stopped"), "")
			},
			writer: func(w *mocks.MockWriter) audit.Writer {
				return w
			},
			validateFunc: func(store string, _ string) {
				s.NoFileExists(pendingIn(store).File())
			},
		},
		{
			name: "when a write stopped before its mark and its file has another content, its entry is dropped",
			setup: func(store string) {
				path := filepath.Join(store, "stopped")
				s.Require().NoError(os.WriteFile(path, []byte("A"), 0o600))
				s.unmarked(store, path, audit.Fingerprint([]byte("B")))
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

// unmarked keeps in store the entry of a write of path with fingerprint
// that is not marked, as a stop between the write and its mark leaves it.
func (s *PendingPublicTestSuite) unmarked(
	store string,
	path string,
	fingerprint string,
) {
	data, err := json.Marshal([]map[string]any{{
		"path":        path,
		"fingerprint": fingerprint,
		"entry":       audit.Entry{Action: "key.create"},
	}})
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(pendingIn(store).File(), data, 0o600))
}

// pending keeps in store the entry of a write of the file name in store:
// a write that makes the file when made is true, and that fails when it is
// false.
func (s *PendingPublicTestSuite) pending(
	store string,
	name string,
	made bool,
) {
	path := filepath.Join(store, name)
	err := pendingIn(store).Make(context.Background(),
		"test.create", path, "key.create", "jetstream", "file="+path,
		func(context.Context) error {
			if !made {
				return errors.New("disk full")
			}
			return os.WriteFile(path, nil, 0o600)
		})
	s.Equal(made, err == nil)
}

func TestPendingPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PendingPublicTestSuite))
}
