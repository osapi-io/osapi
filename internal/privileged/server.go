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

package privileged

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/rootpath"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// SystemdRun is the path of systemd-run, which starts the transient unit
// of each call and step on Linux.
const SystemdRun = "/usr/bin/systemd-run"

// Systemctl is the path of systemctl, which stops a transient unit that ran
// too long, or whose agent went away.
const Systemctl = "/usr/bin/systemctl"

// Runner runs argv as root with stdin, and gives its output. An exit code
// other than 0 is not an error: err is a failure to run it. It ends the run
// when ctx ends.
type Runner func(
	ctx context.Context,
	argv []string,
	stdin string,
) (Output, error)

// StopUnit is the Stop of a Server that runs systemctl stop with run. When
// the stop fails, it writes the failure to the log of the host with record,
// and kills each process of the unit with SIGKILL. It gives an error only
// when the kill fails too. A unit that the manager does not have ended
// already: the stop and the kill take it as stopped.
func StopUnit(
	run Runner,
	record func(Entry),
) func(unit string) error {
	return func(unit string) error {
		out, stopErr := systemctl(run, "stop", "--", unit)
		if stopErr == nil || out.Exit == stopNotLoaded {
			return nil
		}
		record(Entry{
			Behavior: "broker",
			What:     "systemctl stop " + unit,
			Result:   "failed: " + stopErr.Error() + "; the broker kills it with SIGKILL",
		})
		out, err := systemctl(run, "kill", "--signal=SIGKILL", "--", unit)
		if err != nil && !strings.Contains(out.Stderr, "not loaded") {
			return errors.Join(stopErr, err)
		}

		return nil
	}
}

// stopNotLoaded is the exit of systemctl stop for a unit that the manager
// does not have. systemctl kill exits 1 for it, and says "not loaded".
const stopNotLoaded = 5

// systemctl runs systemctl with args, with run, in StopGrace. A run that
// exits with a code other than 0 is an error, with its output.
func systemctl(
	run Runner,
	args ...string,
) (Output, error) {
	ctx, cancel := context.WithTimeout(context.Background(), StopGrace)
	defer cancel()
	out, err := run(ctx, append([]string{Systemctl}, args...), "")
	if err == nil && out.Exit != 0 {
		err = fmt.Errorf("systemctl %s: exit %d: %s", strings.Join(args, " "), out.Exit,
			strings.TrimSpace(out.Stderr))
	}

	return out, err
}

// Server is the root broker: it runs one request of the agent, when the
// declarations compiled into it permit the request, in a transient unit.
type Server struct {
	// Platform is the platform of the host.
	Platform behavior.PlatformName
	// AgentUID is the user ID of the agent, the only peer it answers.
	AgentUID uint32
	// Enabled is the path of the enabled list.
	Enabled string
	// Binary is the path of osapi, which runs each privileged step.
	Binary string
	// Run runs each call and step.
	Run Runner
	// Stop stops a transient unit on Linux, when its call or step ran past
	// its runtime, or the agent closed the connection. Nil stops nothing.
	Stop func(unit string) error
	// Record writes the record of each request.
	Record func(Entry)
	// Unmountable reports a path that systemd cannot hide in the unit of a
	// call on this host, such as SELinuxRefuses. Nil is none.
	Unmountable func(path string) bool
	// ReadTimeout is the longest that it waits for the request. Zero is
	// RequestTimeout.
	ReadTimeout time.Duration
	// Grace is how long it waits past the runtime of a call or a step,
	// before it stops the run. Zero is StopGrace.
	Grace time.Duration
}

// errClosed is the cause of the end of a run whose agent closed the
// connection.
var errClosed = errors.New("the agent closed the connection")

// Entry is the record of one request: what ran, with a secret as its
// length, and its result.
type Entry struct {
	Behavior string
	// What is the call, the program with its arguments, or the step.
	What string
	// Input is the input of a step, with each secret as its length, or the
	// length of the standard input of a call.
	Input  string
	Result string
	// JobID, RequestedBy and TraceID are the job, the person and the
	// trace that the agent states in the request. The broker cannot check
	// them.
	JobID       string
	RequestedBy string
	TraceID     string
	// PeerUID is the user ID of the peer, from SO_PEERCRED.
	PeerUID string
	// Unit is the transient unit of the call or the step, if one ran.
	Unit string
	// Duration is the time from the read of the request to the response.
	Duration time.Duration
}

// Serve reads one request from conn, from the peer with the user ID peer,
// runs it, and writes the response to conn. The request is one line. The
// agent sends nothing after it: when the agent closes the connection, or
// sends more, Serve ends the run.
func (s *Server) Serve(
	ctx context.Context,
	conn io.ReadWriter,
	peer uint32,
) error {
	resp := s.handle(ctx, conn, peer)

	return json.NewEncoder(conn).Encode(resp)
}

// handle is the response to the request on r.
func (s *Server) handle(
	ctx context.Context,
	r io.Reader,
	peer uint32,
) Response {
	if peer != s.AgentUID {
		return refuse("the peer is the user ID %d, not the agent", peer)
	}
	received := time.Now()
	br := bufio.NewReader(r)
	req, err := s.readRequest(br)
	if err != nil {
		return refuse("%v", err)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		// The agent sends nothing more: a byte, the end of the connection
		// or an error ends the run.
		_, _ = br.ReadByte()
		cancel(errClosed)
	}()
	entry := Entry{
		Behavior:    req.Requester,
		JobID:       req.JobID,
		RequestedBy: req.RequestedBy,
		TraceID:     traceID(req.Traceparent),
		PeerUID:     strconv.FormatUint(uint64(peer), 10),
	}
	resp := s.request(ctx, req, &entry)
	resp.Received, resp.PeerUID = received, peer
	entry.Unit = resp.Unit
	entry.Duration = time.Since(received)
	entry.Result = "ok"
	switch {
	case resp.Error != "":
		entry.Result = "error: " + resp.Error
	case resp.Exit != 0:
		entry.Result = fmt.Sprintf("exit %d", resp.Exit)
	}
	if s.Record != nil && entry.What != "ping" {
		s.Record(entry)
	}

	return resp
}

// readRequest reads one request, within the read timeout: one line of at
// most MaxRequest bytes, which holds one JSON value and no field that a
// Request does not have.
func (s *Server) readRequest(
	br *bufio.Reader,
) (Request, error) {
	timeout := s.ReadTimeout
	if timeout <= 0 {
		timeout = RequestTimeout
	}
	type line struct {
		data []byte
		err  error
	}
	got := make(chan line, 1)
	go func() {
		data, err := readLine(br)
		got <- line{data, err}
	}()
	select {
	case l := <-got:
		if l.err != nil {
			return Request{}, l.err
		}

		return decodeRequest(l.data)
	case <-time.After(timeout):
		return Request{}, fmt.Errorf("no request in %s", timeout)
	}
}

// readLine reads up to a newline, at most MaxRequest bytes with it.
func readLine(
	br *bufio.Reader,
) ([]byte, error) {
	var data []byte
	for {
		chunk, err := br.ReadSlice('\n')
		data = append(data, chunk...)
		switch {
		case len(data) > MaxRequest:
			return nil, fmt.Errorf("the request is longer than %d bytes", MaxRequest)
		case err == nil:
			return data, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return nil, fmt.Errorf("read the request: %w", err)
		}
	}
}

// decodeRequest decodes one request from data.
func decodeRequest(
	data []byte,
) (Request, error) {
	var req Request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, fmt.Errorf("decode the request: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return req, errors.New("the request has more than one JSON value")
	}

	return req, nil
}

// request checks req and runs it.
func (s *Server) request(
	ctx context.Context,
	req Request,
	entry *Entry,
) Response {
	if req.Hash != behavior.DeclarationsHash() {
		return refuse("the declarations of the agent are not those of the broker; " +
			"restart the agent")
	}
	if err := checkOrigin(req); err != nil {
		return refuse("%v", err)
	}
	if req.Requester == "" && req.Owner == "" && req.Call == nil && req.Step == "" &&
		req.Args == nil && req.Stdin == "" && req.Input == nil {
		// A ping: the agent checks that the broker answers.
		entry.What = "ping"

		return Response{}
	}
	b := behavior.Lookup(req.Requester)
	if b == nil {
		return refuse("no behavior %s", req.Requester)
	}
	enabled, err := ReadEnabled(s.Enabled)
	if err != nil {
		return refuse("%v", err)
	}
	// The enabled list itself names the requester: a behavior that it
	// requires is not enabled with it.
	if !slices.Contains(enabled, b.Name) {
		return refuse("the behavior %s is not enabled; enable it with osapi agent "+
			"privileged enable --name %s", b.Name, b.Name)
	}
	switch {
	case req.Call != nil && req.Step == "" && req.Input == nil:
		return s.call(ctx, b, req, entry)
	case req.Call == nil && req.Step != "" && req.Args == nil && req.Stdin == "":
		return s.step(ctx, b, req, entry)
	default:
		return refuse("a request names one call with its arguments, or one step with " +
			"its input")
	}
}

// call runs the declared call that req names, of those that enabling b
// grants.
func (s *Server) call(
	ctx context.Context,
	b *behavior.Behavior,
	req Request,
	entry *Entry,
) Response {
	calls := b.GrantedCalls(s.Platform)
	if *req.Call < 0 || *req.Call >= len(calls) || calls[*req.Call].Owner != req.Owner {
		return refuse("the behavior %s grants no call %d of %s", b.Name, *req.Call,
			req.Owner)
	}
	g := calls[*req.Call]
	c := g.Call
	entry.What = strings.Join(append([]string{c.Program}, req.Args...), " ")
	entry.Input = fmt.Sprintf("stdin: %d bytes", len(req.Stdin))
	if !c.Matches(req.Args) {
		return refuse("the arguments do not match the call %s", c)
	}
	if req.Stdin != "" && !c.ReadsStdin {
		return refuse("the call %s reads no standard input", c.Program)
	}
	path, ok := rootpath.Path(c.Program)
	if !ok {
		return refuse("osapi has no path for %s", c.Program)
	}

	return s.run(ctx, b.Name, behavior.RuntimeOf(c.Runtime),
		g.From.CallUnit(c, s.Unmountable), append([]string{path}, req.Args...), req.Stdin)
}

// step runs the privileged step that req names, of those that enabling b
// grants.
func (s *Server) step(
	ctx context.Context,
	b *behavior.Behavior,
	req Request,
	entry *Entry,
) Response {
	entry.What = req.Owner + " " + req.Step
	var g *behavior.GrantedStep
	for _, gs := range b.GrantedSteps(s.Platform) {
		if gs.Owner == req.Owner && gs.Step.Name == req.Step {
			g = &gs

			break
		}
	}
	if g == nil {
		return refuse("the behavior %s grants no privileged step %s of %s", b.Name,
			req.Step, req.Owner)
	}
	in, err := g.Step.Decode(bytes.NewReader(req.Input))
	if err != nil {
		return refuse("%v", err)
	}
	record, _ := json.Marshal(g.Step.Record(in))
	entry.Input = string(record)
	if err := g.Step.Check(in); err != nil {
		return refuse("%v", err)
	}
	resp := s.run(ctx, b.Name, behavior.RuntimeOf(g.Step.Runtime),
		g.From.Unit(g.Step.WritePaths, g.Step.Caps, g.Step.Relaxed...),
		append([]string{s.Binary}, behavior.PrivilegedArgs(g.Owner, g.Step.Name)...),
		string(req.Input))
	if resp.Error == "" && resp.Exit == 0 {
		if resp.Truncated {
			return withRun(resp, Response{Error: fmt.Sprintf("the step %s gave more "+
				"than %d bytes of output", g.Step.Name, MaxOutput)})
		}
		// The response is JSON, so output that is not JSON would make it
		// fail to encode.
		if !json.Valid([]byte(resp.Stdout)) {
			return withRun(resp, Response{Error: fmt.Sprintf("the step %s gave output "+
				"that is not JSON", g.Step.Name)})
		}
		resp.Output, resp.Stdout = json.RawMessage(resp.Stdout), ""
	}

	return resp
}

// withRun is resp with the unit and the times of the run of ran, so a step
// that ran and then failed keeps them for the record and the spans.
func withRun(
	ran Response,
	resp Response,
) Response {
	resp.Unit, resp.RunStart, resp.RunEnd = ran.Unit, ran.RunStart, ran.RunEnd

	return resp
}

// run runs argv with stdin for the behavior, in a transient unit with props
// and a RuntimeMaxSec of runtime. It stops the run after runtime and StopGrace, and
// when the agent closes the connection.
func (s *Server) run(
	ctx context.Context,
	behaviorName string,
	runtime time.Duration,
	props []string,
	argv []string,
	stdin string,
) Response {
	unit := UnitName(behaviorName)
	props = append(slices.Clone(props),
		"RuntimeMaxSec="+strconv.FormatInt(runtime.Milliseconds(), 10)+"ms")
	argv = UnitArgv(unit, props, argv)
	grace := s.Grace
	if grace <= 0 {
		grace = StopGrace
	}
	runCtx, cancel := context.WithTimeout(ctx, runtime+grace)
	defer cancel()
	runStart := time.Now()
	out, err := s.Run(runCtx, argv, stdin)
	ran := func(resp Response) Response {
		resp.Unit, resp.RunStart, resp.RunEnd = unit, runStart, time.Now()

		return resp
	}
	if runCtx.Err() != nil {
		reason := fmt.Sprintf("it ran longer than %s", runtime)
		if errors.Is(context.Cause(ctx), errClosed) {
			reason = errClosed.Error()
		}
		if unit != "" && s.Stop != nil {
			if stopErr := s.Stop(unit); stopErr != nil {
				reason += fmt.Sprintf(", and the broker could not stop %s: %v", unit, stopErr)
			}
		}

		return ran(Response{Error: "stopped: " + reason})
	}
	if err != nil {
		return ran(Response{Error: err.Error()})
	}

	return ran(Response{
		Stdout: out.Stdout, Stderr: out.Stderr, Exit: out.Exit,
		Truncated: out.Truncated,
	})
}

// unitCount counts the transient units of this broker.
var unitCount atomic.Int64

// unitChars are the characters of a behavior name that a unit name keeps.
var unitChars = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// UnitName is the name of the next transient unit of this broker for the
// behavior: osapi-privileged-<behavior>-<pid>-<n>. The process ID keeps
// the units of two brokers apart, and n the units of one.
func UnitName(
	behaviorName string,
) string {
	return fmt.Sprintf("osapi-privileged-%s-%d-%d.service",
		unitChars.ReplaceAllString(behaviorName, "-"), os.Getpid(), unitCount.Add(1))
}

// UnitArgv is the command line of systemd-run that runs argv in the
// transient unit with props: it waits for argv to end, gives its exit
// code, and leaves no unit behind. The unit gets the environment of
// systemd, not of the broker, and props add only HOME=/tmp. UnitRun
// connects its standard input, output and error to files.
func UnitArgv(
	unit string,
	props []string,
	argv []string,
) []string {
	out := []string{
		SystemdRun, "--unit=" + unit, "--wait", "--collect", "--quiet",
		"--service-type=exec",
	}
	for _, p := range props {
		out = append(out, "--property="+p)
	}

	return append(append(out, "--"), argv...)
}

// refuse is the response that refuses a request for the reason.
func refuse(
	format string,
	args ...any,
) Response {
	return Response{Error: "refused: " + fmt.Sprintf(format, args...)}
}

// SELinuxRefuses reports whether SELinux keeps systemd from mounting over
// path: SELinux enforces, and path has the type shadow_t, as /etc/shadow
// and /etc/gshadow have on Fedora and openSUSE.
func SELinuxRefuses(
	path string,
) bool {
	data, err := avfs.ReadFile(hostFS, selinuxEnforce)
	if err != nil || strings.TrimSpace(string(data)) != "1" {
		return false
	}
	label := make([]byte, 256)
	n, err := getxattr(path, "security.selinux", label)

	return err == nil && strings.Contains(string(label[:n]), ":shadow_t:")
}

// selinuxEnforce is the file that holds 1 when SELinux enforces.
var selinuxEnforce = "/sys/fs/selinux/enforce"

// getxattr reads an extended attribute of a file.
var getxattr = unix.Getxattr
