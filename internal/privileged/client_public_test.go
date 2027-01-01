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
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ClientPublicTestSuite struct {
	suite.Suite

	dir      string
	socket   string
	enabled  string
	ln       net.Listener
	out      privileged.Output
	argv     [][]string
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	entries  []privileged.Entry
}

func TestClientPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClientPublicTestSuite))
}

func (s *ClientPublicTestSuite) SetupTest() {
	// A short path: a Unix socket path has a limit of about 100 bytes.
	dir, err := os.MkdirTemp("", "pv")
	s.Require().NoError(err)
	s.Require().NoError(os.Chmod(dir, 0o755))
	s.dir = dir
	s.socket = filepath.Join(dir, "s")
	s.enabled = filepath.Join(dir, "enabled")
	s.Require().NoError(os.WriteFile(s.enabled,
		privileged.FormatEnabled([]string{"privuses", "privtest", "install"}), 0o644))
	privileged.SetStat(rootStat)
	s.out, s.argv, s.entries = privileged.Output{}, nil, nil
	s.recorder = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.ln, err = net.Listen("unix", s.socket)
	s.Require().NoError(err)
	srv := &privileged.Server{
		ReadTimeout: privileged.RequestTimeout,
		Grace:       privileged.StopGrace,
		Runtime:     5 * time.Minute,
		Platform:    behavior.PlatformDebian,
		AgentUID:    uint32(os.Getuid()),
		Enabled:     s.enabled,
		Binary:      "/opt/osapi",
		Staging:     "/var/lib/osapi/agent/staging",
		Run: func(_ context.Context, argv []string, _ string) (privileged.Output, error) {
			s.argv = append(s.argv, argv)

			return s.out, nil
		},
		Record: func(e privileged.Entry) { s.entries = append(s.entries, e) },
	}
	go func(ln net.Listener) {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = srv.Serve(context.Background(), conn, uint32(os.Getuid()))
			_ = conn.Close()
		}
	}(s.ln)
}

func (s *ClientPublicTestSuite) TearDownTest() {
	_ = s.ln.Close()
	otel.SetTracerProvider(s.previous)
	_ = os.RemoveAll(s.dir)
	privileged.ResetStat()
}

func (s *ClientPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *ClientPublicTestSuite) TearDownSubTest() {
	s.TearDownTest()
}

// client is a Client of the socket of the tests.
func (s *ClientPublicTestSuite) client() *privileged.Client {
	return &privileged.Client{Platform: behavior.PlatformDebian, Socket: s.socket}
}

// span is the one span of the client that the recorder ended, with its
// attributes. The spans that the client makes from the times of the broker
// are left out.
func (s *ClientPublicTestSuite) span() (sdktrace.ReadOnlySpan, map[string]string) {
	var ended []sdktrace.ReadOnlySpan
	for _, sp := range s.recorder.Ended() {
		if sp.Name() != "privileged.serve" && sp.Name() != "privileged.unit" {
			ended = append(ended, sp)
		}
	}
	s.Require().Len(ended, 1)
	attrs := map[string]string{}
	for _, kv := range ended[0].Attributes() {
		attrs[string(kv.Key)] = kv.Value.String()
	}

	return ended[0], attrs
}

// fakeBroker is a Client of the socket name, whose server answers each
// connection with answer.
func (s *ClientPublicTestSuite) fakeBroker(
	name string,
	answer func(net.Conn),
) *privileged.Client {
	sock := filepath.Join(s.dir, name)
	ln, err := net.Listen("unix", sock)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			answer(conn)
			_ = conn.Close()
		}
	}()

	return &privileged.Client{Socket: sock}
}

func (s *ClientPublicTestSuite) TestNewClient() {
	tests := []struct {
		name     string
		platform behavior.PlatformName
		want     string
	}{
		{
			name: "when the host is Linux", platform: behavior.PlatformDebian,
			want: "/run/osapi/privileged.sock",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, privileged.NewClient(tc.platform).Socket)
		})
	}
}

func (s *ClientPublicTestSuite) TestPing() {
	tests := []struct {
		name    string
		socket  string
		wantErr string
	}{
		{name: "when the broker answers"},
		{
			name: "when no broker answers", socket: "none",
			wantErr: "the root broker does not answer at",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			if tc.socket != "" {
				c.Socket = filepath.Join(s.dir, tc.socket)
			}
			staging, err := c.Ping(context.Background())
			s.Empty(s.argv)
			span, _ := s.span()
			s.Equal("privileged.ping", span.Name())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Equal(codes.Error, span.Status().Code)

				return
			}
			s.NoError(err)
			s.Equal("/var/lib/osapi/agent/staging", staging)
			s.Equal(codes.Unset, span.Status().Code)
		})
	}
}

func (s *ClientPublicTestSuite) TestOrigin() {
	tests := []struct {
		name       string
		job        bool
		trace      bool
		wantJob    string
		wantBy     string
		wantTraced bool
	}{
		{
			name:       "when a job runs in a trace, the broker records the job, the person and the trace",
			job:        true,
			trace:      true,
			wantJob:    "6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50",
			wantBy:     "ops@example.com",
			wantTraced: true,
		},
		{name: "when no job runs and no trace is sampled, the broker records neither"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx := context.Background()
			if tc.job {
				ctx = behavior.WithJob(ctx, tc.wantJob, tc.wantBy, time.Time{})
			}
			var parent trace.Span
			if tc.trace {
				ctx, parent = otel.Tracer("test").Start(ctx, "job.process")
			}
			s.out = privileged.Output{Stdout: "{}"}
			_, err := s.client().
				Do(ctx, noteReq("privtest", `{"path":"/etc/note","text":"on","hash":"abc"}`))
			if parent != nil {
				parent.End()
			}
			s.Require().NoError(err)
			s.Require().Len(s.entries, 1)
			e := s.entries[0]
			s.Equal(tc.wantJob, e.JobID)
			s.Equal(tc.wantBy, e.RequestedBy)
			s.Equal(strconv.Itoa(os.Getuid()), e.PeerUID)
			s.Contains(e.Unit, "osapi-privileged-privtest-")
			byName := map[string]sdktrace.ReadOnlySpan{}
			for _, sp := range s.recorder.Ended() {
				byName[sp.Name()] = sp
			}
			client, serve, unit := byName["privileged.step"], byName["privileged.serve"],
				byName["privileged.unit"]
			s.Require().NotNil(client)
			s.Require().NotNil(serve)
			s.Require().NotNil(unit)
			s.Equal(client.SpanContext().SpanID(), serve.Parent().SpanID())
			s.Equal(serve.SpanContext().SpanID(), unit.Parent().SpanID())
			s.False(unit.StartTime().Before(serve.StartTime()))
			if tc.wantTraced {
				s.Equal(parent.SpanContext().TraceID().String(), e.TraceID)

				return
			}
			s.Equal(client.SpanContext().TraceID().String(), e.TraceID)
		})
	}
}

func (s *ClientPublicTestSuite) TestRunRoot() {
	tests := []struct {
		name       string
		requester  string
		behavior   string
		program    string
		args       []string
		stdin      string
		out        privileged.Output
		wantStderr string
		wantCode   int
		wantArgv   []string
		wantAttrs  map[string]string
		wantChain  string
		wantErr    string
	}{
		{
			name: "when a declared call of a required behavior matches", behavior: "privuses",
			program: "netplan", args: []string{"apply"},
			out:        privileged.Output{Stdout: "out", Stderr: "err", Exit: 2},
			wantStderr: "err", wantCode: 2,
			wantChain: "root: netplan apply (failed)",
			wantArgv:  []string{"--", "/usr/sbin/netplan", "apply"},
			wantAttrs: map[string]string{
				"osapi.privileged.requester": "privuses", "osapi.privileged.owner": "privcall",
				"osapi.privileged.call": "0", "process.executable.name": "netplan",
				"osapi.privileged.domain": "osapi_call_privcall_netplan_t",
				"process.exit.code":       "2",
			},
		},

		{
			name:      "when the method of the requester runs the call of its provider",
			requester: "privuses", behavior: "privcall", program: "netplan",
			args: []string{"get"}, stdin: "x",
			wantArgv:  []string{"--", "/usr/sbin/netplan", "get"},
			wantChain: "root: netplan get",
			wantAttrs: map[string]string{
				"osapi.privileged.requester": "privuses", "osapi.privileged.owner": "privcall",
			},
		},
		{
			name:      "when the requester of the context is not a behavior",
			requester: "nosuch", behavior: "privuses", program: "netplan",
			wantArgv: []string{"--", "/usr/sbin/netplan"},
		},
		{
			name: "when the output is cut, the standard error says so", behavior: "privuses",
			program: "netplan", args: []string{"apply"},
			out:        privileged.Output{Stderr: "err", Truncated: true},
			wantStderr: "err" + privileged.TruncatedMark,
			wantArgv:   []string{"--", "/usr/sbin/netplan", "apply"},
		},
		{
			name: "when there is no such behavior", behavior: "nosuch", program: "netplan",
			wantErr: "no behavior nosuch",
		},
		{
			name: "when no call matches", behavior: "privuses", program: "netplan",
			args: []string{"apply", "x"},
			wantErr: `"netplan apply x": no declared call of privuses that privuses grants ` +
				"matches it; declare it with behavior.Root in privuses, with the shape of its " +
				"arguments, or grant it to privuses with behavior.UsesCalls",
			wantChain: "root: netplan apply x (failed)",
		},
		{
			name: "when the call reads no standard input", behavior: "privuses",
			program: "netplan", args: []string{"apply"}, stdin: "x",
			wantErr: "no declared call of privuses that privuses grants matches it",
		},
		{
			name: "when the broker refuses", behavior: "privcall", program: "netplan",
			args: []string{"apply"}, wantErr: "the behavior privcall is not enabled",
			wantChain: "root: netplan apply (failed)",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.out = tc.out
			root := behavior.NewStep("privuses", "update", nil)
			ctx := behavior.Record(
				behavior.WithRequester(context.Background(), tc.requester), root)
			stdout, stderr, code, err := s.client().RunRoot(ctx, tc.behavior, tc.program,
				tc.args, tc.stdin)
			if tc.wantChain != "" {
				s.Equal(tc.wantChain, types.FormatSteps(root.Wire()))
			}
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.out.Stdout, stdout)
			s.Equal(tc.wantStderr, stderr)
			s.Equal(tc.wantCode, code)
			s.Require().Len(s.argv, 1)
			s.Equal(tc.wantArgv, s.argv[0][len(s.argv[0])-len(tc.wantArgv):])
			span, attrs := s.span()
			s.Equal("privileged.call", span.Name())
			for k, v := range tc.wantAttrs {
				s.Equal(v, attrs[k])
			}
		})
	}
}

func (s *ClientPublicTestSuite) TestEscalate() {
	changed := true
	in := noteIn{Path: "/etc/note", Text: "on"}
	tests := []struct {
		name      string
		requester string
		// owner is the behavior of the step, privtest when empty.
		owner     string
		step      string
		in        any
		out       privileged.Output
		want      string
		wantAttrs map[string]string
		wantChain []types.Step
		wantErr   string
		// wantIs is the error of behavior that the error wraps, and notIs
		// one that it does not.
		wantIs error
		notIs  error
	}{
		{
			name: "when the step runs, its root step holds its secret as a length", step: "note",
			in:  noteIn{Path: "/etc/note", Text: "on", Hash: "abc"},
			out: privileged.Output{Stdout: `{"changed":true}`}, want: `{"changed":true}`,
			wantChain: []types.Step{{
				Behavior: "privtest", Method: "note", Changed: &changed, Root: true,
				Requester: "privtest",
				Target:    "hash=(secret, 3 bytes) path=/etc/note text=on",
			}},
		},
		{
			name: "when the step runs", step: "note", in: in,
			out: privileged.Output{Stdout: `"on"`}, want: `"on"`,
			wantAttrs: map[string]string{
				"osapi.privileged.requester": "privtest", "osapi.privileged.owner": "privtest",
				"osapi.privileged.step":   "note",
				"osapi.privileged.domain": "osapi_step_privtest_note_t",
			},
		},
		{
			name: "when the step compare of install runs, its span names its domain, and its " +
				"root step has only the components",
			requester: "install", owner: "install", step: "compare",
			in:  install.CompareStepInput{Components: []string{"nats", "controller"}},
			out: privileged.Output{Stdout: `{"files":[]}`}, want: `{"files":[]}`,
			wantAttrs: map[string]string{
				"osapi.privileged.requester": "install", "osapi.privileged.owner": "install",
				"osapi.privileged.step":   "compare",
				"osapi.privileged.domain": "osapi_step_install_compare_t",
			},
			wantChain: []types.Step{{
				Behavior: "install", Method: "compare", Root: true,
				Requester: "install", Target: "components=[nats, controller]",
			}},
		},
		{
			name:      "when the requester uses the step of a required behavior",
			requester: "privuses", step: "note", in: in,
			out: privileged.Output{Stdout: `"on"`}, want: `"on"`,
			wantAttrs: map[string]string{
				"osapi.privileged.requester": "privuses", "osapi.privileged.owner": "privtest",
			},
		},
		{
			name: "when the step fails", step: "note", in: in,
			out:     privileged.Output{Stderr: "refused\n", Exit: 1},
			wantErr: "privtest note: refused",
			wantChain: []types.Step{{
				Behavior: "privtest", Method: "note", Error: "refused", Root: true,
				Requester: "privtest", Target: "hash=(secret, 0 bytes) path=/etc/note text=on",
			}},
		},
		{
			name: "when the step refuses its input, the error is behavior.ErrInvalid", step: "note",
			in:      in,
			out:     privileged.Output{Stderr: "/etc/note: a directory: invalid input\n", Exit: 3},
			wantErr: "privtest note: /etc/note: a directory: invalid input",
			wantIs:  behavior.ErrInvalid,
		},
		{
			name: "when the step finds no item, the error is behavior.ErrNotFound", step: "note",
			in:      in,
			out:     privileged.Output{Stderr: "user \"x\": not found\n", Exit: 4},
			wantErr: `privtest note: user "x": not found`,
			wantIs:  behavior.ErrNotFound,
		},
		{
			name: "when the step fails with no kind, the error has none", step: "note", in: in,
			out:     privileged.Output{Stderr: "invalid input\n", Exit: 1},
			wantErr: "privtest note: invalid input",
			notIs:   behavior.ErrInvalid,
		},
		{
			name: "when the requester grants no such step", step: "nosuch", in: in,
			wantErr: "privtest nosuch: refused: the behavior privtest grants no privileged " +
				"step nosuch of privtest; declare the step with behavior.Privileged in " +
				"privtest, or grant it to privtest with behavior.UsesSteps",
			wantChain: []types.Step{
				{
					Behavior:  "privtest",
					Method:    "nosuch",
					Root:      true,
					Requester: "privtest",
					Error: "refused: the behavior privtest grants no privileged step nosuch " +
						"of privtest; declare the step with behavior.Privileged in privtest, or " +
						"grant it to privtest with behavior.UsesSteps",
				},
			},
		},
		{
			name: "when the input does not encode", step: "note", in: func() {},
			wantErr: "encode the input of privtest note",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.out = tc.out
			root := behavior.NewStep("privtest", "update", nil)
			ctx := behavior.Record(
				behavior.WithRequester(context.Background(), tc.requester), root)
			owner := cmp.Or(tc.owner, "privtest")
			got, err := s.client().Escalate(ctx, owner, tc.step, tc.in)
			if tc.wantChain != nil {
				wire := root.Wire()
				for i := range wire {
					wire[i].DurationMS = 0
				}
				s.Equal(tc.wantChain, wire)
			}
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				if tc.wantIs != nil {
					s.ErrorIs(err, tc.wantIs)
				}
				if tc.notIs != nil {
					s.NotErrorIs(err, tc.notIs)
				}

				return
			}
			s.NoError(err)
			s.JSONEq(tc.want, string(got))
			// The broker names its staging directory to each step.
			s.Equal([]string{
				"/opt/osapi", "agent", "privileged", "run", owner, tc.step,
				privileged.StagingFlag, "/var/lib/osapi/agent/staging",
			}, s.argv[0][len(s.argv[0])-8:])
			span, attrs := s.span()
			s.Equal("privileged.step", span.Name())
			for k, v := range tc.wantAttrs {
				s.Equal(v, attrs[k])
			}
		})
	}
}

func (s *ClientPublicTestSuite) TestDo() {
	tests := []struct {
		name      string
		answer    func(net.Conn)
		timeout   time.Duration
		req       privileged.Request
		wantSpan  string
		wantAttrs map[string]string
		wantErr   string
	}{
		{
			name: "when the call is out of the range of the requester",
			req: privileged.Request{
				Requester: "privuses", Owner: "privcall", Call: at(9),
				Args: []string{},
			},
			wantSpan: "privileged.call",
			wantAttrs: map[string]string{
				"osapi.privileged.call": "9", "process.executable.name": "",
			},
			wantErr: "grants no call 9 of privcall",
		},
		{
			name: "when the program of the call has its own domain, its span names it",
			req: privileged.Request{
				Requester: "privcall", Owner: "privcall", Call: at(5), Args: []string{"ps"},
			},
			wantSpan: "privileged.call",
			wantAttrs: map[string]string{
				"process.executable.name": "docker",
				"osapi.privileged.domain": "container_runtime_t",
			},
			wantErr: "the behavior privcall is not enabled",
		},
		{
			name:     "when the requester is not a behavior",
			req:      privileged.Request{Requester: "nosuch", Call: at(0), Args: []string{}},
			wantSpan: "privileged.call",
			wantErr:  "refused: no behavior nosuch",
		},
		{
			name:     "when the request does not encode",
			req:      privileged.Request{Input: json.RawMessage("{")},
			wantSpan: "privileged.ping",
			wantErr:  "send the request",
		},
		{
			name: "when the response is not JSON",
			answer: func(conn net.Conn) {
				// Read the request line first, as the broker does, so the
				// client's write does not meet a closed socket.
				_, err := bufio.NewReader(conn).ReadString('\n')
				s.NoError(err)
				_, _ = io.WriteString(conn, "not json")
			},
			wantSpan: "privileged.ping",
			wantErr:  "decode the response",
		},
		{
			name:     "when no response comes",
			answer:   func(net.Conn) { time.Sleep(time.Second) },
			timeout:  100 * time.Millisecond,
			wantSpan: "privileged.ping",
			wantErr:  "read the response",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := s.client()
			if tc.answer != nil {
				c = s.fakeBroker("fake", tc.answer)
			}
			ctx := context.Background()
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}
			_, err := c.Do(ctx, tc.req)
			s.ErrorContains(err, tc.wantErr)
			span, attrs := s.span()
			s.Equal(tc.wantSpan, span.Name())
			s.Equal(codes.Error, span.Status().Code)
			for k, v := range tc.wantAttrs {
				s.Equal(v, attrs[k])
			}
		})
	}
}
