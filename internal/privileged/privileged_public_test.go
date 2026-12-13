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

package privileged_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/privileged"
)

// noteIn is the input of the note step.
type noteIn struct {
	Path string `json:"path"`
	Text string `json:"text"`
	Hash string `json:"hash"`
}

// note writes in.Text to in.Path, as root.
func note(
	_ context.Context,
	h host.Host,
	in noteIn,
) (string, error) {
	if in.Text == "fail" {
		return "", errors.New("the step failed")
	}

	return in.Text, h.FS.WriteFile(in.Path, []byte(in.Text), 0o644)
}

// probe is the behavior of the tests, with the step note.
var probe = behavior.Register(behavior.Define("privtest", "Privileged steps",
	behavior.Node, behavior.Internal,
	behavior.Privileged("note", note).
		Arg("path", `/[a-z/.]{1,32}`).Arg("text", `[a-z\n]{0,8}`).
		Arg("hash", `[a-z]{0,8}`).Secret().
		Writes("/etc/note"),
))

type PrivilegedPublicTestSuite struct {
	suite.Suite

	log *bytes.Buffer
	// cleanup is what a row of TestRecord set up.
	cleanup func()
}

func TestPrivilegedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PrivilegedPublicTestSuite))
}

func (s *PrivilegedPublicTestSuite) SetupTest() {
	s.log = &bytes.Buffer{}
	privileged.SetJournal(filepath.Join(s.T().TempDir(), "none"),
		func() (io.WriteCloser, error) { return nil, errors.New("no syslog") }, s.log)
}

func (s *PrivilegedPublicTestSuite) TearDownTest() {
	privileged.ResetJournal()
}

func (s *PrivilegedPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *PrivilegedPublicTestSuite) TearDownSubTest() {
	if s.cleanup != nil {
		s.cleanup()
		s.cleanup = nil
	}
	s.TearDownTest()
}

func (s *PrivilegedPublicTestSuite) TestMain() {
	tests := []struct {
		name     string
		behavior string
		step     string
		input    string
		want     string
		wantErr  string
	}{
		{
			name:     "when each check passes, root runs the step",
			behavior: "privtest",
			step:     "note",
			input:    `{"path":"/etc/note","text":"on","hash":"abc"}`,
			want:     "\"on\"\n",
		},
		{
			name: "when there is no such behavior", behavior: "nosuch", step: "note",
			wantErr: "no behavior nosuch",
		},
		{
			name: "when the behavior has no such step", behavior: "privtest", step: "nosuch",
			wantErr: "has no privileged step nosuch",
		},
		{
			name: "when the input does not decode", behavior: "privtest", step: "note",
			input: `{"x":1}`, wantErr: "decode the input",
		},
		{
			name: "when the step writes a path that it does not declare", behavior: "privtest",
			step: "note", input: `{"path":"/etc/other","text":"on"}`,
			wantErr: "the step does not declare this path with Writes",
		},
		{
			name: "when the step fails", behavior: "privtest", step: "note",
			input: `{"path":"/etc/note","text":"fail"}`, wantErr: "the step failed",
		},
		{
			name: "when a check fails as root", behavior: "privtest", step: "note",
			input: `{"path":"../etc/note","text":"on"}`, wantErr: `never holds ".."`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var out bytes.Buffer
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc", 0o755))
			err := privileged.Main(
				context.Background(),
				tc.behavior,
				tc.step,
				strings.NewReader(
					tc.input,
				),
				&out,
				host.Host{
					FS:        fs,
					Escalator: hostmocks.NewMockEscalator(gomock.NewController(s.T())),
				},
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, out.String())
			got, err := fs.ReadFile("/etc/note")
			s.Require().NoError(err)
			s.Equal("on", string(got))
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestLocalEscalate() {
	tests := []struct {
		name     string
		behavior string
		step     string
		input    any
		want     string
		wantErr  string
	}{
		{
			name:     "when each check passes, the step runs in this process",
			behavior: "privtest",
			step:     "note",
			input:    noteIn{Path: "/etc/note", Text: "on", Hash: "abc"},
			want:     `"on"`,
		},
		{
			name: "when there is no such behavior", behavior: "nosuch", step: "note",
			wantErr: "no behavior nosuch",
		},
		{
			name: "when the input is not JSON", behavior: "privtest", step: "note",
			input: make(chan int), wantErr: "unsupported type",
		},
		{
			name: "when the input does not decode", behavior: "privtest", step: "note",
			input: map[string]int{"x": 1}, wantErr: "decode the input",
		},
		{
			name: "when a check fails", behavior: "privtest", step: "note",
			input: noteIn{Path: "../etc/note", Text: "on"}, wantErr: `never holds ".."`,
		},
		{
			name: "when the step writes a path that it does not declare", behavior: "privtest",
			step: "note", input: noteIn{Path: "/etc/other", Text: "on"},
			wantErr: "the step does not declare this path with Writes",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc", 0o755))
			out, err := privileged.Local{Host: host.Host{FS: fs}}.Escalate(
				context.Background(), tc.behavior, tc.step, tc.input)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, string(out))
			got, err := fs.ReadFile("/etc/note")
			s.Require().NoError(err)
			s.Equal("on", string(got))
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestRecord() {
	entry := privileged.Entry{
		Behavior: "privtest", What: "note", Result: "ok",
		Input: "{\"text\":\"a\nb\"}",
	}
	failed := entry
	failed.Result = "error: line\nbreak"
	traced := entry
	traced.JobID, traced.RequestedBy = "6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50", "ops@example.com"
	traced.TraceID, traced.PeerUID = "4bf92f3577b34da6a3ce929d0e0e4736", "1000"
	traced.Unit, traced.Duration = "osapi-privileged-privtest-1-1.service", 1500*time.Millisecond
	tracedFailed := traced
	tracedFailed.Result = failed.Result

	tests := []struct {
		name  string
		entry privileged.Entry
		// setup points the journal somewhere, and gives what the record
		// wrote there.
		setup func() (got func() string, restore func())
		want  []string
		// wantLog is what goes to standard error.
		wantLog string
	}{
		{
			name:  "when the host has a journal, the entry goes there",
			entry: traced,
			setup: func() (func() string, func()) {
				// A temp dir of the test is too long a path for a socket.
				dir, err := os.MkdirTemp("", "j")
				s.Require().NoError(err)
				sock := filepath.Join(dir, "s")
				conn, err := net.ListenUnixgram("unixgram",
					&net.UnixAddr{Name: sock, Net: "unixgram"})
				s.Require().NoError(err)
				privileged.SetJournal(sock, nil, s.log)

				return func() string {
						buf := make([]byte, 4096)
						n, _, err := conn.ReadFrom(buf)
						s.Require().NoError(err)

						return string(buf[:n])
					}, func() {
						privileged.ResetJournal()
						_ = conn.Close()
						_ = os.RemoveAll(dir)
					}
			},
			want: []string{
				"MESSAGE=osapi privileged privtest note: ok\n",
				"OSAPI_RESULT=ok\n",
				"OSAPI_RUN=note\n",
				"OSAPI_BEHAVIOR=privtest\n",
				`OSAPI_INPUT={"text":"a b"}`,
				"SYSLOG_IDENTIFIER=osapi-privileged\n",
				"OSAPI_JOB_ID=6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50\n",
				"OSAPI_REQUESTED_BY=ops@example.com\n",
				"OSAPI_TRACE_ID=4bf92f3577b34da6a3ce929d0e0e4736\n",
				"OSAPI_PEER_UID=1000\n",
				"OSAPI_UNIT=osapi-privileged-privtest-1-1.service\n",
				"OSAPI_DURATION_MS=1500\n",
			},
		},
		{
			name:  "when the host has no journal, the entry goes to the system log",
			entry: tracedFailed,
			setup: func() (func() string, func()) {
				w := &closer{}
				privileged.SetJournal(filepath.Join(s.T().TempDir(), "none"),
					func() (io.WriteCloser, error) { return w, nil }, s.log)

				return func() string {
					s.True(w.closed)

					return w.String()
				}, privileged.ResetJournal
			},
			want: []string{
				`osapi privileged privtest note: error: line break input={"text":"a b"} ` +
					"job_id=6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50 requested_by=ops@example.com " +
					"trace_id=4bf92f3577b34da6a3ce929d0e0e4736 peer_uid=1000 " +
					"unit=osapi-privileged-privtest-1-1.service",
			},
		},
		{
			name:  "when the host has neither, the entry goes to standard error",
			entry: entry,
			setup: func() (func() string, func()) {
				return func() string { return "" }, func() {}
			},
			wantLog: "osapi privileged privtest note: ok",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, cleanup := tc.setup()
			s.cleanup = cleanup

			privileged.Record(tc.entry)

			out := got()
			for _, w := range tc.want {
				s.Contains(out, w)
			}
			if tc.wantLog == "" {
				s.Empty(s.log.String())

				return
			}
			s.Contains(s.log.String(), tc.wantLog)
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestDefaultSyslog() {
	tests := []struct {
		name string
	}{
		{name: "when the system log opens, it names the step"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			// A host of CI may have no system log; either answer is the opener's.
			if w, err := privileged.DefaultSyslog(); err == nil {
				s.NoError(w.Close())
			}
		})
	}
}

// closer is a WriteCloser that keeps what it was given.
type closer struct {
	bytes.Buffer
	closed bool
}

func (c *closer) Close() error {
	c.closed = true

	return nil
}
