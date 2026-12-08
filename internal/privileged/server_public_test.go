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
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	_ "github.com/osapi-io/osapi/internal/behaviors/all/gen"
	"github.com/osapi-io/osapi/internal/privileged"
)

// calls is the behavior of the tests with declared calls: netplan apply,
// netplan get, which reads standard input, netplan with no argument,
// netplan try, whose runtime is 1ms, and motdctl, whose path osapi does not
// know.
var calls = behavior.Register(behavior.Define("privcall", "Declared calls",
	behavior.Node, behavior.Internal,
	behavior.Root("netplan", "apply").Named("apply").Writes("/run/netplan/x").
		Needs("CAP_NET_ADMIN"),
	behavior.Root("netplan", "get").Named("get").Stdin(),
	behavior.Root("netplan", behavior.NoArgs).Named("bare"),
	behavior.Root("netplan", "try").Named("try").MaxRuntime(time.Millisecond),
	behavior.Root("motdctl", "show").Named("unknown"),
))

// privstep is a behavior with a privileged step whose runtime is 1ms.
var _ = behavior.Register(behavior.Define("privstep", "A short step",
	behavior.Node, behavior.Internal,
	behavior.Privileged("slow", func(context.Context, host.Host, struct{}) (string, error) {
		return "", nil
	}).MaxRuntime(time.Millisecond),
))

// privuses is a behavior that requires privtest and privcall, uses the step
// note of privtest and each call of privcall, and has nothing of its own.
var _ = behavior.Register(behavior.Define("privuses", "Uses",
	behavior.Node, behavior.Internal, behavior.Requires(probe), behavior.Requires(calls),
	behavior.UsesSteps(probe, "note"),
	behavior.UsesCalls(calls, "apply", "get", "bare", "try"),
))

// rootInfo is a FileInfo whose owner is root.
type rootInfo struct {
	fs.FileInfo
}

func (rootInfo) Sys() any {
	return &syscall.Stat_t{Uid: 0}
}

// rootStat is os.Lstat, with root as the owner of each file.
func rootStat(
	p string,
) (fs.FileInfo, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}

	return rootInfo{fi}, nil
}

// ran is one run of the Run func of the tests.
type ran struct {
	argv  []string
	stdin string
}

type ServerPublicTestSuite struct {
	suite.Suite

	dir     string
	enabled string
	runs    []ran
	entries []privileged.Entry
	stops   []string
	restore func()
}

func TestServerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServerPublicTestSuite))
}

func (s *ServerPublicTestSuite) SetupTest() {
	s.dir = s.T().TempDir()
	s.Require().NoError(os.Chmod(s.dir, 0o755))
	s.enabled = filepath.Join(s.dir, "enabled")
	s.runs, s.entries, s.stops = nil, nil, nil
	s.restore = privileged.SetStat(rootStat)
}

func (s *ServerPublicTestSuite) TearDownTest() {
	s.restore()
}

func (s *ServerPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *ServerPublicTestSuite) TearDownSubTest() {
	s.TearDownTest()
}

// answers is what the Run and the Stop funcs of the server of a test give.
// It is no double of an interface: Run and Stop are funcs of the Server.
type answers struct {
	out     privileged.Output
	err     error
	block   bool
	stopErr error
}

// server is the broker of the tests, on platform, which answers the user
// ID 1000 and runs each request with f.
func (s *ServerPublicTestSuite) server(
	platform behavior.PlatformName,
	f answers,
) *privileged.Server {
	return &privileged.Server{
		Platform: platform,
		AgentUID: 1000,
		Enabled:  s.enabled,
		Binary:   "/opt/osapi",
		Run: func(ctx context.Context, argv []string, stdin string) (privileged.Output, error) {
			s.runs = append(s.runs, ran{argv: argv, stdin: stdin})
			if f.block {
				<-ctx.Done()
			}

			return f.out, f.err
		},
		Stop: func(unit string) error {
			s.stops = append(s.stops, unit)

			return f.stopErr
		},
		Record: func(e privileged.Entry) { s.entries = append(s.entries, e) },
		Grace:  time.Millisecond,
	}
}

// enable writes the enabled list of the tests, with the mode 0644 or mode.
func (s *ServerPublicTestSuite) enable(
	names []string,
	mode os.FileMode,
) {
	if mode == 0 {
		mode = 0o644
	}
	s.Require().NoError(os.WriteFile(s.enabled, privileged.FormatEnabled(names), 0o644))
	s.Require().NoError(os.Chmod(s.enabled, mode))
}

// held reads its body, then waits for done to close, as an agent that
// keeps the connection open for the response.
type held struct {
	body *strings.Reader
	done chan struct{}
}

func (h held) Read(
	p []byte,
) (int, error) {
	if h.body.Len() > 0 {
		return h.body.Read(p)
	}
	<-h.done

	return 0, io.EOF
}

// closes reads its body, then ends, as an agent that closes the connection
// after its request.
type closes struct {
	body *strings.Reader
}

func (c closes) Read(
	p []byte,
) (int, error) {
	if c.body.Len() > 0 {
		return c.body.Read(p)
	}

	return 0, io.EOF
}

// failReader is a reader that fails.
type failReader struct{}

func (failReader) Read([]byte) (int, error) {
	return 0, errors.New("read fails")
}

// serve sends the request body on a connection that conn makes, or one
// that stays open, to srv, and decodes its response.
func (s *ServerPublicTestSuite) serve(
	srv *privileged.Server,
	body string,
	peer uint32,
	conn func(body string, done chan struct{}) io.Reader,
) privileged.Response {
	var out strings.Builder
	done := make(chan struct{})
	defer close(done)
	var r io.Reader = held{strings.NewReader(body + "\n"), done}
	if conn != nil {
		r = conn(body+"\n", done)
	}
	s.Require().NoError(srv.Serve(context.Background(), struct {
		io.Reader
		*strings.Builder
	}{r, &out}, peer))
	var resp privileged.Response
	s.Require().NoError(json.Unmarshal([]byte(out.String()), &resp))

	return resp
}

// hash is the declarations hash of the tests.
func hash() string {
	return behavior.DeclarationsHash()
}

// body is the JSON of req, with the hash of the tests.
func body(
	req privileged.Request,
) string {
	req.Hash = hash()
	data, _ := json.Marshal(req)

	return string(data)
}

// at is a pointer to the index i of a call.
func at(
	i int,
) *int {
	return &i
}

// callReq is the request of the call i of owner, for requester.
func callReq(
	requester string,
	owner string,
	i int,
	args ...string,
) privileged.Request {
	return privileged.Request{Requester: requester, Owner: owner, Call: at(i), Args: args}
}

// noteReq is the request of the step note of privtest, for requester.
func noteReq(
	requester string,
	input string,
) privileged.Request {
	return privileged.Request{
		Requester: requester, Owner: "privtest", Step: "note", Input: json.RawMessage(input),
	}
}

// traceparentOK is a valid W3C traceparent.
const traceparentOK = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

// originReq is req with the job, the person and the trace that the agent
// states.
func originReq(
	req privileged.Request,
	jobID string,
	requestedBy string,
	traceparent string,
) privileged.Request {
	req.JobID, req.RequestedBy, req.Traceparent = jobID, requestedBy, traceparent

	return req
}

// serveCase is a row of TestServe.
type serveCase struct {
	name         string
	platform     behavior.PlatformName
	enabled      []string
	mode         os.FileMode
	body         string
	peer         uint32
	answers      answers
	conn         func(string, chan struct{}) io.Reader
	noRecord     bool
	readTimeout  time.Duration
	want         *privileged.Response
	wantErr      string
	wantRuns     int
	wantArgvTail []string
	wantArgvHas  []string
	wantUnit     string
	wantStdin    string
	wantEntries  []privileged.Entry
	wantStops    int
}

func (s *ServerPublicTestSuite) TestServe() {
	note := `{"path":"/etc/note","text":"on","hash":"abc"}`
	// full is note with the most bytes that a step reads.
	full := note[:len(note)-1] + strings.Repeat(" ", behavior.MaxStepInput-len(note)) + "}"
	tests := append([]serveCase{
		{
			name: "when the peer is not the agent", body: `{}`, peer: 0,
			wantErr: "refused: the peer is the user ID 0, not the agent",
		},
		{
			name: "when the request does not come", body: ``, peer: 1000,
			conn: func(_ string, done chan struct{}) io.Reader {
				return held{strings.NewReader(""), done}
			},
			readTimeout: 10 * time.Millisecond,
			wantErr:     "refused: no request in 10ms",
		},
		{
			name: "when the request does not read", body: `{}`, peer: 1000,
			conn:    func(string, chan struct{}) io.Reader { return failReader{} },
			wantErr: "read the request: read fails",
		},
		{
			name: "when the request is not JSON", body: `{`, peer: 1000,
			wantErr: "refused: decode the request",
		},
		{
			name: "when the request has a field that a request does not have",
			body: `{"program":"/bin/sh"}`, peer: 1000,
			wantErr: `unknown field "program"`,
		},
		{
			name: "when the request has two JSON values", body: `{} {}`, peer: 1000,
			wantErr: "the request has more than one JSON value",
		},
		{
			name: "when the request is too long",
			body: `{"stdin":"` + strings.Repeat("a", privileged.MaxRequest) + `"}`, peer: 1000,
			wantErr: "the request is longer than",
		},
		{
			name: "when the declarations differ", body: `{"hash":"x"}`, peer: 1000,
			wantErr: "the declarations of the agent are not those of the broker",
		},
		{
			name: "when the request is a ping", body: body(privileged.Request{}), peer: 1000,
			want: &privileged.Response{}, wantEntries: []privileged.Entry{},
		},
		{
			name: "when there is no such behavior", peer: 1000,
			body:    body(callReq("nosuch", "nosuch", 0)),
			wantErr: "refused: no behavior nosuch",
		},
		{
			name: "when the enabled list does not name the requester", peer: 1000,
			enabled: []string{"privuses"}, body: body(callReq("privcall", "privcall", 0, "apply")),
			wantErr: "refused: the behavior privcall is not enabled; enable it with osapi " +
				"agent privileged enable --name privcall",
			wantEntries: []privileged.Entry{{
				Behavior: "privcall",
				Result: "error: refused: the behavior privcall is not enabled; enable it " +
					"with osapi agent privileged enable --name privcall",
			}},
		},
		{
			name: "when a group or others may write the enabled list", peer: 1000,
			enabled: []string{"privcall"}, mode: 0o666,
			body:    body(callReq("privcall", "privcall", 0, "apply")),
			wantErr: "a group or others may write it",
		},
		{
			name: "when the request names a call and a step", peer: 1000,
			enabled: []string{"privuses"},
			body: body(privileged.Request{
				Requester: "privuses", Owner: "privcall", Call: at(0), Step: "note",
			}),
			wantErr: "a request names one call with its arguments, or one step",
		},
		{
			name: "when the call is out of range", peer: 1000, enabled: []string{"privuses"},
			body:    body(callReq("privuses", "privcall", 9)),
			wantErr: "the behavior privuses grants no call 9 of privcall",
		},
		{
			name: "when the call index is negative", peer: 1000, enabled: []string{"privuses"},
			body:    body(callReq("privuses", "privcall", -1)),
			wantErr: "the behavior privuses grants no call -1 of privcall",
		},
		{
			name: "when the call is of another owner", peer: 1000, enabled: []string{"privuses"},
			body:    body(callReq("privuses", "privuses", 0, "apply")),
			wantErr: "the behavior privuses grants no call 0 of privuses",
		},
		{
			name: "when the arguments do not match the call", peer: 1000,
			enabled: []string{"privuses"}, body: body(callReq("privuses", "privcall", 0,
				"apply", "x")),
			wantErr: "the arguments do not match the call netplan apply",
		},
		{
			name: "when a call that reads no standard input gets some", peer: 1000,
			enabled: []string{"privuses"},
			body: body(privileged.Request{
				Requester: "privuses", Owner: "privcall", Call: at(0), Args: []string{"apply"},
				Stdin: "x",
			}),
			wantErr: "the call netplan reads no standard input",
		},
		{
			name: "when the requester does not grant the step", peer: 1000,
			enabled: []string{"privcall"}, body: body(noteReq("privcall", note)),
			wantErr: "the behavior privcall grants no privileged step note of privtest",
		},
		{
			name: "when the input of the step does not decode", peer: 1000,
			enabled: []string{"privtest"}, body: body(noteReq("privtest", `{"x":1}`)),
			wantErr: "decode the input",
		},
		{
			name: "when the input of the step fails its checks", peer: 1000,
			enabled: []string{"privtest"}, body: body(noteReq("privtest", `{"path":"../x"}`)),
			wantErr: `never holds ".."`,
		},
		{
			name: "when a call of a required behavior runs", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privuses"},
			body: body(privileged.Request{
				Requester: "privuses", Owner: "privcall", Call: at(1), Args: []string{"get"},
				Stdin: "data",
			}),
			answers:  answers{out: privileged.Output{Stdout: "out", Stderr: "err", Exit: 3}},
			want:     &privileged.Response{Stdout: "out", Stderr: "err", Exit: 3},
			wantRuns: 1, wantArgvTail: []string{"--", "/usr/sbin/netplan", "get"},
			wantArgvHas: []string{privileged.SystemdRun, "--property=CapabilityBoundingSet="},
			wantStdin:   "data",
			wantEntries: []privileged.Entry{{
				Behavior: "privuses", What: "netplan get", Input: "stdin: 4 bytes",
				Result: "exit 3",
			}},
		},
		{
			name: "when a call runs, its unit has its sandbox and runtime", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body: body(callReq("privcall", "privcall", 0, "apply")),
			want: &privileged.Response{}, wantRuns: 1,
			wantArgvHas: []string{
				"--property=ReadWritePaths=-/run/netplan",
				"--property=CapabilityBoundingSet=CAP_NET_ADMIN",
				"--property=RuntimeMaxSec=300000ms",
			},
			wantUnit: "--unit=osapi-privileged-privcall-",
			wantEntries: []privileged.Entry{{
				Behavior: "privcall", What: "netplan apply", Input: "stdin: 0 bytes",
				Result: "ok",
			}},
		},
		{
			name: "when the server records nothing", peer: 1000, noRecord: true,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body: body(callReq("privcall", "privcall", 0, "apply")),
			want: &privileged.Response{}, wantRuns: 1,
		},
		{
			name: "when osapi has no path for the program", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body:    body(callReq("privcall", "privcall", 4, "show")),
			wantErr: "refused: osapi has no path for motdctl",
		},
		{
			name: "when the output of a call is cut", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body:    body(callReq("privcall", "privcall", 0, "apply")),
			answers: answers{out: privileged.Output{Truncated: true}},
			want:    &privileged.Response{Truncated: true}, wantRuns: 1,
		},
		{
			name: "when the input of a step has the most bytes that a step reads",
			peer: 1000, platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:      strings.Replace(body(noteReq("privtest", note)), note, full, 1),
			answers:   answers{out: privileged.Output{Stdout: `"on"` + "\n"}},
			want:      &privileged.Response{Output: json.RawMessage(`"on"`)},
			wantRuns:  1,
			wantStdin: full,
			wantEntries: []privileged.Entry{{
				Behavior: "privtest", What: "privtest note",
				Input:  `{"hash":"(secret, 3 bytes)","path":"/etc/note","text":"on"}`,
				Result: "ok",
			}},
		},
		{
			name: "when a step of a required behavior that the requester uses runs",
			peer: 1000, platform: behavior.PlatformDebian, enabled: []string{"privuses"},
			body:    body(noteReq("privuses", note)),
			answers: answers{out: privileged.Output{Stdout: `"on"`}},
			want:    &privileged.Response{Output: json.RawMessage(`"on"`)}, wantRuns: 1,
		},
		{
			name: "when a step fails, it keeps its output", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:     body(noteReq("privtest", note)),
			answers:  answers{out: privileged.Output{Stdout: `"on"`, Stderr: "refused\n", Exit: 1}},
			want:     &privileged.Response{Stdout: `"on"`, Stderr: "refused\n", Exit: 1},
			wantRuns: 1,
		},
		{
			name: "when a step gives output that is not JSON", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:    body(noteReq("privtest", note)),
			answers: answers{out: privileged.Output{Stdout: `{"cut`}},
			wantErr: "the step note gave output that is not JSON", wantRuns: 1,
		},
		{
			name: "when the output of a step is cut", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:    body(noteReq("privtest", note)),
			answers: answers{out: privileged.Output{Stdout: `"on"`, Truncated: true}},
			wantErr: "the step note gave more than 1048576 bytes of output", wantRuns: 1,
		},
		{
			name: "when the step does not run", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:    body(noteReq("privtest", note)),
			answers: answers{err: errors.New("no systemd-run")},
			wantErr: "no systemd-run", wantRuns: 1,
			wantEntries: []privileged.Entry{{
				Behavior: "privtest", What: "privtest note",
				Input:  `{"hash":"(secret, 3 bytes)","path":"/etc/note","text":"on"}`,
				Result: "error: no systemd-run",
			}},
		},
		{
			name: "when a call runs past its runtime, the broker stops its unit", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body:    body(callReq("privcall", "privcall", 3, "try")),
			answers: answers{block: true}, wantRuns: 1, wantStops: 1,
			wantErr: "stopped: it ran longer than 1ms",
		},
		{
			name: "when the unit does not stop, the response says so", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privcall"},
			body:     body(callReq("privcall", "privcall", 3, "try")),
			answers:  answers{block: true, stopErr: errors.New("no systemctl")},
			wantRuns: 1, wantStops: 1,
			wantErr: "and the broker could not stop osapi-privileged-privcall-",
		},
		{
			name:     "when the request names its job, its person and its trace, the entry has them",
			peer:     1000,
			platform: behavior.PlatformDebian,
			enabled:  []string{"privtest"},
			body: body(originReq(noteReq("privtest", note), "6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50",
				"ops@example.com", traceparentOK)),
			answers:  answers{out: privileged.Output{Stdout: "{}"}},
			wantRuns: 1,
			wantEntries: []privileged.Entry{{
				Behavior: "privtest", What: "privtest note",
				Input:  "{\"hash\":\"(secret, 3 bytes)\",\"path\":\"/etc/note\",\"text\":\"on\"}",
				Result: "ok", JobID: "6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50",
				RequestedBy: "ops@example.com", TraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			}},
		},
		{
			name: "when the job ID is not a UUID", peer: 1000, platform: behavior.PlatformDebian,
			enabled: []string{"privtest"},
			body:    body(originReq(noteReq("privtest", note), "job-1", "", "")),
			wantErr: `the job ID "job-1" is not a UUID`,
		},
		{
			name: "when the person is too long", peer: 1000, platform: behavior.PlatformDebian,
			enabled: []string{"privtest"},
			body: body(originReq(noteReq("privtest", note), "",
				strings.Repeat("a", privileged.MaxRequestedBy+1), "")),
			wantErr: "the requester has more than 256 bytes",
		},
		{
			name: "when the person has a control character", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:    body(originReq(noteReq("privtest", note), "", "ops\x1b[2J", "")),
			wantErr: "the requester has a control character",
		},
		{
			name: "when the traceparent is not W3C Trace Context", peer: 1000,
			platform: behavior.PlatformDebian, enabled: []string{"privtest"},
			body:    body(originReq(noteReq("privtest", note), "", "", "00-bad")),
			wantErr: "the traceparent is not W3C Trace Context",
		},
		{
			name:      "when the agent closes the connection, the broker stops the unit",
			peer:      1000,
			platform:  behavior.PlatformDebian,
			enabled:   []string{"privcall"},
			body:      body(callReq("privcall", "privcall", 0, "apply")),
			conn:      func(b string, _ chan struct{}) io.Reader { return closes{strings.NewReader(b)} },
			answers:   answers{block: true},
			wantRuns:  1,
			wantStops: 1,
			wantErr:   "stopped: the agent closed the connection",
		},
	}, authorizationCases()...)
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.enable(tc.enabled, tc.mode)
			srv := s.server(tc.platform, tc.answers)
			srv.ReadTimeout = tc.readTimeout
			if tc.noRecord {
				srv.Record = nil
			}
			if tc.conn != nil && tc.wantStops > 0 {
				srv.Grace = time.Hour
			}
			resp := s.serve(srv, tc.body, tc.peer, tc.conn)
			resp = s.origin(tc, resp)
			if tc.want != nil {
				s.Equal(*tc.want, resp)
			}
			s.Contains(resp.Error, tc.wantErr)
			s.Len(s.runs, tc.wantRuns)
			s.Len(s.stops, tc.wantStops)
			switch {
			case tc.wantEntries == nil:
			case len(tc.wantEntries) == 0:
				s.Empty(s.entries)
			default:
				s.Equal(tc.wantEntries, s.entries)
			}
			if tc.wantRuns == 0 {
				return
			}
			argv := s.runs[0].argv
			if tc.wantStdin != "" {
				s.Equal(tc.wantStdin, s.runs[0].stdin)
			}
			if tc.wantArgvTail != nil {
				s.Equal(tc.wantArgvTail, argv[len(argv)-len(tc.wantArgvTail):])
			}
			for _, a := range tc.wantArgvHas {
				s.Contains(argv, a)
			}
			if tc.wantUnit != "" {
				s.Contains(argv[1], tc.wantUnit)
			}
		})
	}
}

// origin checks the fields of the response and of each entry that come
// from the broker's own clock and the peer, and returns resp with them
// cleared, so a row compares only what it asks for: the time that the
// broker read the request, the run and the unit, and the peer.
func (s *ServerPublicTestSuite) origin(
	tc serveCase,
	resp privileged.Response,
) privileged.Response {
	if resp.PeerUID != 0 {
		s.Equal(tc.peer, resp.PeerUID)
		s.False(resp.Received.IsZero())
	}
	if tc.wantRuns > 0 {
		s.Contains(resp.Unit, "osapi-privileged-")
		s.False(resp.RunStart.After(resp.RunEnd))
	}
	for i := range s.entries {
		s.Equal(strconv.FormatUint(uint64(tc.peer), 10), s.entries[i].PeerUID)
		s.Equal(resp.Unit, s.entries[i].Unit)
		s.Positive(s.entries[i].Duration)
		s.entries[i].PeerUID, s.entries[i].Unit, s.entries[i].Duration = "", "", 0
	}
	resp.Received, resp.RunStart, resp.RunEnd = time.Time{}, time.Time{}, time.Time{}
	resp.Unit, resp.PeerUID = "", 0

	return resp
}

// authorizationCases are the rows of TestServe that hold that the broker
// authorizes only the enabled list itself: for each behavior, the broker
// with only it enabled refuses each call and step of each other behavior
// that it does not grant, as the other behavior's own request, and as a
// request of the enabled one.
func authorizationCases() []serveCase {
	var cases []serveCase
	all := behavior.All()
	for _, b := range all {
		granted := map[string]bool{}
		for _, g := range b.GrantedSteps(behavior.PlatformDebian) {
			granted[g.Owner+" "+g.Step.Name] = true
		}
		calls := b.GrantedCalls(behavior.PlatformDebian)
		row := func(what string, req privileged.Request, wantErr string) {
			cases = append(cases, serveCase{
				name: "when only " + b.Name + " is enabled and " + req.Requester +
					" asks for " + what,
				platform: behavior.PlatformDebian, enabled: []string{b.Name}, peer: 1000,
				body: body(req), wantErr: wantErr,
			})
		}
		for _, other := range all {
			if other == b {
				continue
			}
			for _, st := range other.StepsOn(behavior.PlatformDebian) {
				req := privileged.Request{
					Requester: other.Name, Owner: other.Name, Step: st.Name,
					Input: json.RawMessage(`{}`),
				}
				what := "the step " + st.Name + " of " + other.Name
				row(what, req, "is not enabled")
				if granted[other.Name+" "+st.Name] {
					continue
				}
				req.Requester = b.Name
				row(what, req, "grants no privileged step")
			}
			for i := range other.GrantedCalls(behavior.PlatformDebian) {
				req := callReq(other.Name, other.Name, i)
				row("the call "+strconv.Itoa(i)+" of "+other.Name, req, "is not enabled")
			}
			// Each index of the calls of b, and one past them, as a call of
			// other: only a call of other that b names with UsesCalls is in
			// the calls of b.
			for i := 0; i <= len(calls); i++ {
				if i < len(calls) && calls[i].Owner == other.Name {
					continue
				}
				req := callReq(b.Name, other.Name, i)
				row("the call "+strconv.Itoa(i)+" of "+b.Name+" as one of "+other.Name,
					req, "grants no call")
			}
		}
	}

	return cases
}

func (s *ServerPublicTestSuite) TestUnitArgv() {
	tests := []struct {
		name  string
		unit  string
		props []string
		argv  []string
		want  []string
	}{
		{
			name:  "when the unit has a property, systemd-run runs the program in it",
			unit:  "u.service",
			props: []string{"NoNewPrivileges=yes"},
			argv:  []string{"/bin/x", "a"},
			want: []string{
				privileged.SystemdRun, "--unit=u.service", "--wait", "--collect",
				"--quiet", "--service-type=exec", "--property=NoNewPrivileges=yes", "--",
				"/bin/x", "a",
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, privileged.UnitArgv(tc.unit, tc.props, tc.argv))
		})
	}
}

func (s *ServerPublicTestSuite) TestUnitName() {
	pid := strconv.Itoa(os.Getpid())
	tests := []struct {
		name     string
		behavior string
		want     string
	}{
		{
			name:     "when the name of the behavior has characters a unit does not allow",
			behavior: "a b/c",
			want:     `^osapi-privileged-a-b-c-` + pid + `-[0-9]+\.service$`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			first := privileged.UnitName(tc.behavior)
			second := privileged.UnitName(tc.behavior)
			s.Regexp(tc.want, first)
			s.NotEqual(first, second)
		})
	}
}

func (s *ServerPublicTestSuite) TestSELinuxRefuses() {
	dir := s.T().TempDir()
	enforcing := filepath.Join(dir, "enforcing")
	s.Require().NoError(os.WriteFile(enforcing, []byte("1\n"), 0o600))
	permissive := filepath.Join(dir, "permissive")
	s.Require().NoError(os.WriteFile(permissive, []byte("0\n"), 0o600))
	label := func(l string, err error) func(string, string, []byte) (int, error) {
		return func(_ string, _ string, dest []byte) (int, error) {
			return copy(dest, l), err
		}
	}
	tests := []struct {
		name    string
		enforce string
		get     func(string, string, []byte) (int, error)
		want    bool
	}{
		{
			name:    "when SELinux enforces and the file is shadow_t, SELinux refuses the mount",
			enforce: enforcing,
			get:     label("system_u:object_r:shadow_t:s0", nil),
			want:    true,
		},
		{
			name:    "when the file has another type, systemd can hide it",
			enforce: enforcing,
			get:     label("system_u:object_r:etc_t:s0", nil),
		},
		{
			name:    "when SELinux does not enforce, systemd can hide it",
			enforce: permissive,
			get:     label("system_u:object_r:shadow_t:s0", nil),
		},
		{
			name:    "when the host has no SELinux, systemd can hide it",
			enforce: filepath.Join(dir, "none"),
			get:     label("system_u:object_r:shadow_t:s0", nil),
		},
		{
			name:    "when the label cannot be read, systemd can hide it",
			enforce: enforcing,
			get:     label("", errors.New("no attribute")),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			defer privileged.SetSELinux(tt.enforce, tt.get)()

			s.Equal(tt.want, privileged.SELinuxRefuses("/etc/shadow"))
		})
	}
}

func (s *ServerPublicTestSuite) TestStopUnit() {
	stop := []string{privileged.Systemctl, "stop", "--", "u.service"}
	kill := []string{privileged.Systemctl, "kill", "--signal=SIGKILL", "--", "u.service"}
	tests := []struct {
		name string
		// outs and errs are what each run of systemctl gives, in order.
		outs       []privileged.Output
		errs       []error
		wantArgv   [][]string
		wantRecord string
		wantErr    string
	}{
		{
			name:     "when systemctl stops the unit",
			outs:     []privileged.Output{{}},
			errs:     []error{nil},
			wantArgv: [][]string{stop},
		},
		{
			name: "when the unit is not loaded, it ended, and the broker does not kill it",
			outs: []privileged.Output{{
				Exit: 5, Stderr: "Failed to stop u.service: Unit u.service not loaded.\n",
			}},
			errs:     []error{nil},
			wantArgv: [][]string{stop},
		},
		{
			name:       "when the stop fails, the broker records it and kills the unit",
			outs:       []privileged.Output{{Exit: 1, Stderr: "timed out\n"}, {}},
			errs:       []error{nil, nil},
			wantArgv:   [][]string{stop, kill},
			wantRecord: "failed: systemctl stop -- u.service: exit 1: timed out; the broker kills it with SIGKILL",
		},
		{
			name: "when the unit ended before the kill, the kill takes it as stopped",
			outs: []privileged.Output{{Exit: 1, Stderr: "timed out\n"}, {
				Exit: 1, Stderr: "Failed to kill unit u.service: Unit u.service not loaded.\n",
			}},
			errs:       []error{nil, nil},
			wantArgv:   [][]string{stop, kill},
			wantRecord: "failed: systemctl stop -- u.service: exit 1: timed out; the broker kills it with SIGKILL",
		},
		{
			name:       "when systemctl does not run, the kill fails too",
			outs:       []privileged.Output{{}, {}},
			errs:       []error{errors.New("no systemctl"), errors.New("no systemctl")},
			wantArgv:   [][]string{stop, kill},
			wantRecord: "failed: no systemctl; the broker kills it with SIGKILL",
			wantErr:    "no systemctl\nno systemctl",
		},
		{
			name:       "when the kill exits with an error, the stop fails",
			outs:       []privileged.Output{{Exit: 1}, {Exit: 1, Stderr: "denied"}},
			errs:       []error{nil, nil},
			wantArgv:   [][]string{stop, kill},
			wantRecord: "failed: systemctl stop -- u.service: exit 1: ; the broker kills it with SIGKILL",
			wantErr:    "systemctl kill --signal=SIGKILL -- u.service: exit 1: denied",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var argv [][]string
			var records []privileged.Entry
			err := privileged.StopUnit(func(_ context.Context, a []string, _ string) (
				privileged.Output, error,
			) {
				i := len(argv)
				argv = append(argv, a)

				return tc.outs[i], tc.errs[i]
			}, func(e privileged.Entry) { records = append(records, e) })("u.service")
			s.Equal(tc.wantArgv, argv)
			if tc.wantRecord == "" {
				s.Empty(records)
			} else {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "systemctl stop u.service", Result: tc.wantRecord,
				}}, records)
			}
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}
