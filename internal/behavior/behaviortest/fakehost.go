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

// Package behaviortest runs a behavior's examples and refusals against a fake
// host, so a behavior's provider is tested from its definition. A behavior's
// own test calls Check; osapi dsl behavior create writes that line.
package behaviortest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	sourcemocks "github.com/osapi-io/osapi/internal/behavior/behaviortest/mocks"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/exec"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Now is the fake host's time, for each example: an output that reads the
// clock, such as an uptime, is computed from it.
var Now = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

// Hostname is the fake host's name.
const Hostname = "test-host"

// clock is the time of a fake host. It moves only when a provider waits:
// a wait moves it by its duration at once, so an example that waits, such
// as a start that watches a service, takes no time.
type clock struct {
	mu sync.Mutex
	at time.Time
}

// now is the time of the host.
func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.at
}

// after moves the clock by d, and is a channel that has the new time.
func (c *clock) after(
	d time.Duration,
) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	ch := make(chan time.Time, 1)
	ch <- c.at

	return ch
}

// errFault is the error a fault returns.
var errFault = errors.New("injected fault")

// fakeHost is one host for one example: an in-memory filesystem, a command
// runner that records each command line and prints what the example's Prints
// says, and in-memory stores. The runner is the generated host.Exec mock,
// configured here. fakeHost is the second exception of CONTRIBUTING's Test
// doubles: a double with a real implementation of the behavior under test.
// Escalate runs a privileged step as the broker runs it. The files and the
// stores keep what an example writes, so a check reads the host that the
// example leaves, not the calls that it makes.
type fakeHost struct {
	host.Host

	// clock is the time of the host, which starts at Now.
	clock *clock

	// ran is every command line run during the example, in order; history
	// is every one run on the host, the example's setup included. outputs
	// is what a command line prints, and later what it prints once another
	// has run, declared with PrintsAfter.
	ran     []string
	history []string
	outputs map[string]string
	// exits are the exit codes of the commands declared with Exits, by
	// command line.
	exits map[string]int
	later []behavior.Given
	// laterFiles are the files that a command writes when it runs,
	// declared with ExistsAfter.
	laterFiles []behavior.Given

	// values is the store's content, and revision its last revision.
	values   map[string][]byte
	revision uint64

	// objects are the objects of the object store, by name.
	objects map[string]behavior.Given

	// calls counts filesystem, command and store calls; the one numbered
	// failAt fails, counting from 1, and 0 fails none.
	calls  int
	failAt int

	// gets counts store reads; the one numbered corruptAt returns corrupt as
	// the stored value, as a damaged record would read.
	gets      int
	corruptAt int
	corrupt   []byte

	// root and runs are the programs the behavior and the ones it requires
	// declare with behavior.Root and behavior.Runs; undeclared is each
	// program run without its declaration, once.
	root       []*behavior.RootCall
	steps      map[string]*behavior.PrivilegedStep
	runs       []string
	undeclared []string
	// platform is the platform whose shapes check a command line as root.
	platform behavior.PlatformName

	// writes are the paths the behavior under test declares with
	// behavior.Writes. A required behavior's paths do not count: a behavior
	// declares each path it writes, also through managedfile. keepsState is
	// set when it or a behavior it requires declares behavior.KeepsState.
	// setup is set while prepare writes an example's Given files, which are
	// not the behavior's writes.
	writes     []string
	keepsState bool
	setup      bool
	// inStep is set while a privileged step runs, as root.
	inStep bool
	// readFailed is set when the call that failAt fails is a read of a
	// store: the file-state bucket or the object store.
	readFailed bool

	// read is the read under test that must read through gohai: set while
	// a read with no NotAFact runs.
	read bool
	// reading is set while any read under test runs: a read never runs a
	// program as root.
	reading bool
}

// linuxFamily is the family of a fake host for PlatformLinux. A real agent's
// platform is the family that gohai detects, never "linux", and gohai reads
// a family that it does not know as unsupported. RHEL is a Linux family
// with no platform of its own in osapi.
const linuxFamily = behavior.PlatformName(family.RHEL)

// hostPlatform is the platform of the fake host for an example on platform:
// linuxFamily for PlatformLinux, else platform.
func hostPlatform(
	platform behavior.PlatformName,
) behavior.PlatformName {
	if platform == behavior.PlatformLinux {
		return linuxFamily
	}

	return platform
}

func newHost(
	b *behavior.Behavior,
	platform behavior.PlatformName,
) *fakeHost {
	h := &fakeHost{
		clock:   &clock{at: Now},
		outputs: map[string]string{},
		exits:   map[string]int{},
		values:  map[string][]byte{},
		objects: map[string]behavior.Given{},
		steps:   map[string]*behavior.PrivilegedStep{},
		writes:  slices.Clone(b.Writes),
	}
	// A step of the behavior writes as root, through the same host.
	for _, s := range b.Steps {
		h.writes = append(h.writes, s.AllWrites()...)
	}
	h.platform = platform
	h.declare(b, platform)
	ctrl := gomock.NewController(h)
	h.Host = host.Host{
		Platform: hostPlatform(platform),
		Hostname: func() string { return Hostname },
		// The examples run on a host that enables command, as the hosts of
		// the integration test do; docker exec needs it.
		CommandEnabled: func() bool { return true },
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		FS:             h.filesystem(),
		Exec:           h.commands(ctrl),
		FileState:      fileState{h: h, ctrl: ctrl},
		Objects:        objects{h: h},
		Now:            h.clock.now,
		After:          h.clock.after,
		Resolver:       noNames(ctrl),
		Escalator:      h,
		ListenICMP:     listenEcho,
		BuildInfo:      osapiBuild,
	}

	return h
}

// Escalate runs a privileged step on the fake host, as the broker runs one:
// the input goes through JSON, the step makes its checks, and its
// filesystem writes only the paths that it declares.
func (h *fakeHost) Escalate(
	ctx context.Context,
	behaviorName string,
	stepName string,
	in any,
) ([]byte, error) {
	step := h.steps[behaviorName+" "+stepName]
	if step == nil {
		h.report(behavior.TestFailure(behavior.TestRuns, fmt.Sprintf(
			"escalates to %s %s but does not declare it with behavior.Privileged",
			behaviorName, stepName)))

		return nil, fmt.Errorf("no privileged step %s %s", behaviorName, stepName)
	}
	if h.reading && !h.setup && !step.ReadOnly {
		h.report(behavior.TestFailure(behavior.TestRuns, fmt.Sprintf(
			"a read runs the privileged step %s %s, which is not a read step; a read "+
				"runs as root only through a step marked Read()", behaviorName, stepName)))
	}
	if err := h.next(); err != nil {
		return nil, err
	}
	// The run of a step is a command line of the host: the command that
	// the broker runs for it, which an example checks with Ran.
	line := strings.Join(append([]string{"osapi"},
		behavior.PrivilegedArgs(behaviorName, stepName)...), " ")
	h.ran = append(h.ran, line)
	h.history = append(h.history, line)
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	decoded, err := step.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	root := h.Host
	root.Escalator = nil
	root.FS = privileged.Guard(h.FS, step.AllWrites())
	h.inStep = true
	out, err := step.Run(ctx, root, decoded)
	h.inStep = false
	if err != nil {
		return nil, err
	}

	return json.Marshal(out)
}

// declare adds the programs b declares for the methods platform's provider
// serves, and every program of each behavior b requires. An empty platform
// is every method.
func (h *fakeHost) declare(
	b *behavior.Behavior,
	platform behavior.PlatformName,
) {
	for _, c := range b.RootCallsOn(platform) {
		if c.Method == "" {
			h.root = append(h.root, c)
		}
	}
	_, runs := b.Programs(platform)
	h.runs = append(append(h.runs, runs...), b.RunsIfPresent...)
	for _, m := range b.Methods {
		if platform == "" || b.Serves(m, platform) {
			h.root = append(h.root, m.RootCalls...)
			h.runs = append(h.runs, m.RunsPrograms...)
		}
	}
	for _, s := range b.StepsOn(platform) {
		h.steps[b.Name+" "+s.Name] = s
		h.runs = append(h.runs, s.RunsPrograms...)
	}
	h.keepsState = h.keepsState || b.KeepsState
	for _, r := range b.Requires {
		h.declare(r, "")
	}
}

// check records a program run without the declaration it needs: a
// declared call whose shape matches the whole command line for one run as
// root, Runs or Root for one run as the agent.
func (h *fakeHost) check(
	name string,
	args []string,
	privileged bool,
) {
	var problem string
	switch {
	case privileged && h.reading && !h.setup:
		problem = behavior.TestFailure(behavior.TestRuns,
			fmt.Sprintf("a read runs %s as root; a read never runs a program as root", name))
	case privileged && !slices.ContainsFunc(h.root, func(c *behavior.RootCall) bool {
		return c.Program == name
	}):
		problem = behavior.TestFailure(behavior.TestRuns,
			fmt.Sprintf("runs %s as root but does not declare it with behavior.Root", name))
	case privileged && !slices.ContainsFunc(h.root, func(c *behavior.RootCall) bool {
		return c.Program == name && c.Matches(args)
	}):
		problem = behavior.TestFailure(behavior.TestRuns,
			fmt.Sprintf("runs %q as root, which no declared call of %s matches",
				strings.Join(append([]string{name}, args...), " "), name))
	case !privileged && !slices.Contains(h.runs, name) &&
		!slices.ContainsFunc(h.root, func(c *behavior.RootCall) bool { return c.Program == name }) &&
		!slices.Contains(h.runs, behavior.AnyProgram):
		problem = behavior.TestFailure(behavior.TestRuns,
			fmt.Sprintf("runs %s but does not declare it with behavior.Runs", name))
	}
	h.report(problem)
}

// report records problem once. An empty problem is none.
func (h *fakeHost) report(
	problem string,
) {
	if problem != "" && !slices.Contains(h.undeclared, problem) {
		h.undeclared = append(h.undeclared, problem)
	}
}

// tempSuffix is the suffix atomicfile.Write gives the temporary file beside
// its target, which is a write of the target.
var tempSuffix = pattern.New(`\.osapi-\d+-\d+-[0-9a-f]{16}$`)

// checkWrite records a change to p, a write, a removal or a mode change,
// that is not under a path the behavior declares with behavior.Writes.
func (h *fakeHost) checkWrite(
	p string,
) {
	if h.setup {
		return
	}
	p = tempSuffix.ReplaceAllString(p, "")
	if !calledFrom("/internal/atomicfile.") {
		h.report(behavior.TestFailure(behavior.TestFileSpan, fmt.Sprintf(
			"changes %s through h.FS, so the trace has no file span for it", p)))
	}
	if !h.inStep && !agentWritable(p) {
		h.report(behavior.TestFailure(behavior.TestWrites, fmt.Sprintf(
			"writes %s as the agent, which the agent's unit keeps read-only; "+
				"write it in a privileged step, such as the steps of managedfile.Steps", p)))
	}
	for _, pattern := range h.writes {
		if behavior.MatchWrite(pattern, p) {
			return
		}
	}
	h.report(behavior.TestFailure(behavior.TestWrites,
		fmt.Sprintf("writes %s but does not declare it with behavior.Writes", p)))
}

// privilegedCollectors are the packages of the collectors of gohai that
// declare what they read that only root can read, with
// collector.NeedsPrivilege, and read it only when they can: the users
// collector and /etc/shadow, the ssh collector and the authorized_keys of
// other users.
var privilegedCollectors = sync.OnceValues(func() ([]string, error) {
	specs, err := collectors.List()
	var out []string
	for _, s := range specs {
		if s.Privilege.Needs != "" {
			out = append(out, s.Package+".")
		}
	}

	return out, err
})

// checkRead records a read, as the agent, of a file that only root can
// read. A read in a privileged step runs as root, and a collector of gohai
// that declares what it reads that only root can read reads it only when
// it can.
func (h *fakeHost) checkRead(
	p string,
) {
	p = path.Clean(p)
	if h.setup || h.inStep || !behavior.RootOnly(p) {
		return
	}
	privileged, err := privilegedCollectors()
	if err != nil {
		h.report(behavior.TestFailure(behavior.TestReads, fmt.Sprintf(
			"reads %s, and the collectors of gohai do not list: %v", p, err)))

		return
	}
	if slices.ContainsFunc(privileged, calledFrom) {
		return
	}
	h.report(behavior.TestFailure(behavior.TestReads, fmt.Sprintf(
		"reads %s as the agent, which only root can read", p)))
}

// agentDirs are the directories that the agent, as osapi, writes under its
// unit: its StateDirectory and its private temporary directories.
var agentDirs = []string{"/var/lib/osapi/agent/", "/tmp/", "/var/tmp/"}

// agentWritable reports whether the agent can write p under its unit.
func agentWritable(
	p string,
) bool {
	for _, d := range agentDirs {
		if strings.HasPrefix(p, d) {
			return true
		}
	}

	return false
}

// calledFrom reports whether the filesystem call in progress comes from a
// package whose path holds pkg. The atomicfile package opens the
// file.write, file.remove and file.chmod spans: a provider that changes a
// file through h.FS directly makes no span. A collector of gohai declares
// each file that only root can read, and reads it only when it can.
func calledFrom(
	pkg string,
) bool {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, pkg) {
			return true
		}
		if !more {
			return false
		}
	}
}

// checkState records a use of the file-state bucket by a behavior that does
// not declare behavior.KeepsState.
func (h *fakeHost) checkState() {
	if !h.keepsState {
		h.report(behavior.TestFailure(behavior.TestKeepsState,
			"keeps state in the file-state bucket but does not declare behavior.KeepsState"))
	}
}

// Errorf is the reporter of the mock controller. The command mock answers
// each method of host.Exec, so a report is a fault of the fake host itself.
// It joins the problems that the check of the behavior reports.
func (h *fakeHost) Errorf(
	format string,
	args ...any,
) {
	h.report(fmt.Sprintf("the fake host has no answer for a call: "+format, args...))
}

// Fatalf is Errorf, for the mock controller.
func (h *fakeHost) Fatalf(
	format string,
	args ...any,
) {
	h.Errorf(format, args...)
}

// given makes the file or the link that g declares. It is the setup of an
// example, not a write of the behavior.
func (h *fakeHost) given(
	g behavior.Given,
) error {
	h.setup = true
	defer func() { h.setup = false }()
	if err := h.FS.MkdirAll(filepath.Dir(g.Path), 0o755); err != nil {
		return err
	}
	if g.Kind == behavior.GivenLink {
		return h.FS.Symlink(g.Content, g.Path)
	}

	return h.FS.WriteFile(g.Path, []byte(g.Content), 0o644)
}

// next counts a call and fails the one numbered failAt.
func (h *fakeHost) next() error {
	h.calls++
	if h.calls == h.failAt {
		return errFault
	}

	return nil
}

// filesystem is an in-memory filesystem whose calls count, and fail, with the
// commands and the store's.
func (h *fakeHost) filesystem() avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, fp *failfs.FailParam) error {
		switch fn {
		case avfs.FnOpenFile:
			if fp.Flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
				h.checkWrite(fp.Path)
			} else {
				h.checkRead(fp.Path)
			}
		case avfs.FnWriteFile, avfs.FnRemove, avfs.FnRemoveAll, avfs.FnChmod, avfs.FnTruncate,
			avfs.FnChown, avfs.FnLchown, avfs.FnChtimes:
			h.checkWrite(fp.Path)
		case avfs.FnRename, avfs.FnSymlink, avfs.FnLink:
			h.checkWrite(fp.NewPath)
		}
		// MkdirAll, Mkdir and CreateTemp are not checked: a parent directory
		// is not a file that behavior.Writes names, and a temp file is made
		// for the rename onto the path, which is checked.

		return h.next()
	})

	return vfs
}

// commands is the generated host.Exec mock, answering every method from
// outputs and recording each command line.
func (h *fakeHost) commands(
	ctrl *gomock.Controller,
) host.Exec {
	run := func(_ context.Context, name string, args []string) (string, error) {
		line := strings.Join(append([]string{name}, args...), " ")
		if err := h.next(); err != nil {
			return "", err
		}
		out := h.outputs[line]
		for _, g := range h.later {
			if g.Command == line && slices.Contains(h.history, g.After) {
				out = g.Content
			}
		}
		h.ran = append(h.ran, line)
		h.history = append(h.history, line)
		for _, g := range h.laterFiles {
			if g.After != line {
				continue
			}
			if err := h.given(g); err != nil {
				h.report(fmt.Sprintf(
					"no Given file %s on the fake host after %q: %v", g.Path, line, err))
			}
		}

		return out, nil
	}

	m := hostmocks.NewMockExec(ctrl)
	m.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string) (string, error) {
			h.check(name, args, false)
			if h.read && !h.setup && !host.FromGohai(ctx) {
				h.report(behavior.TestFailure(behavior.TestGohai,
					fmt.Sprintf("a read runs %s outside gohai", name)))
			}

			return run(ctx, name, args)
		}).
		AnyTimes()
	// gohai's reads run through RunReadCmd, as the agent runs them.
	m.EXPECT().RunReadCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string) ([]byte, error) {
			h.check(name, args, false)
			out, err := run(ctx, name, args)

			return []byte(out), err
		}).
		AnyTimes()
	m.EXPECT().RunCmdFull(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string, _ string, _ int) (*exec.CmdResult, error) {
			h.check(name, args, false)
			out, err := run(ctx, name, args)
			if err != nil {
				return nil, err
			}

			line := strings.Join(append([]string{name}, args...), " ")

			return &exec.CmdResult{Stdout: out, ExitCode: h.exits[line]}, nil
		}).
		AnyTimes()
	m.EXPECT().RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string) (string, error) {
			h.check(name, args, !h.inStep)

			return run(ctx, name, args)
		}).
		AnyTimes()
	m.EXPECT().RunPrivilegedCmdWithStdin(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string, _ string) (string, error) {
			h.check(name, args, !h.inStep)

			return run(ctx, name, args)
		}).
		AnyTimes()

	m.EXPECT().RunPrivilegedCmdFull(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, name string, args []string, _ string) (string, string, int, error) {
			h.check(name, args, !h.inStep)
			out, err := run(ctx, name, args)
			line := strings.Join(append([]string{name}, args...), " ")

			return out, "", h.exits[line], err
		}).
		AnyTimes()

	return m
}

// fileState is the file-state store of the fake host, holding values in
// memory. Each call can fail in turn, and a read can return a damaged record,
// as next and corruptAt say. The bucket is not used: the host has one.
type fileState struct {
	h    *fakeHost
	ctrl *gomock.Controller
}

// KVGet returns the value of key, or jetstream.ErrKeyNotFound.
func (s fileState) KVGet(
	_ context.Context,
	_ string,
	key string,
) (jetstream.KeyValueEntry, error) {
	h := s.h
	h.checkState()
	if err := h.next(); err != nil {
		h.readFailed = true

		return nil, err
	}
	h.gets++
	value, ok := h.values[key]
	if h.gets == h.corruptAt {
		value, ok = h.corrupt, true
	}
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}

	return h.entry(s.ctrl, key, value), nil
}

// KVPut stores value at key, and returns the new revision.
func (s fileState) KVPut(
	_ context.Context,
	_ string,
	key string,
	value []byte,
) (uint64, error) {
	h := s.h
	h.checkState()
	if err := h.next(); err != nil {
		return 0, err
	}
	h.revision++
	h.values[key] = append([]byte(nil), value...)

	return h.revision, nil
}

// entry is the generated jetstream.KeyValueEntry mock for one stored value.
func (h *fakeHost) entry(
	ctrl *gomock.Controller,
	key string,
	value []byte,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(ctrl)
	e.EXPECT().Key().Return(key).AnyTimes()
	e.EXPECT().Value().Return(value).AnyTimes()
	e.EXPECT().Revision().Return(h.revision).AnyTimes()
	e.EXPECT().Created().Return(time.Time{}).AnyTimes()

	return e
}

// osapiBuild is the build info of each file of the fake host: osapi for Linux
// and for the CPU of the test. The binaries of an example are text.
func osapiBuild(
	io.ReaderAt,
) (*debug.BuildInfo, error) {
	return &debug.BuildInfo{
		Path: "github.com/osapi-io/osapi",
		Settings: []debug.BuildSetting{
			{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: runtime.GOARCH},
		},
	}, nil
}

// noNames is a generated resolver of gohai's source.Resolver, answering that no name resolves,
// so an example makes no DNS lookup.
func noNames(
	ctrl *gomock.Controller,
) *sourcemocks.MockResolver {
	m := sourcemocks.NewMockResolver(ctrl)
	notFound := &net.DNSError{Err: "no such host", IsNotFound: true}
	m.EXPECT().LookupHost(gomock.Any(), gomock.Any()).Return(nil, notFound).AnyTimes()
	m.EXPECT().LookupAddr(gomock.Any(), gomock.Any()).Return(nil, notFound).AnyTimes()

	return m
}

// objects is the object store of the fake host. A read counts, and fails,
// with the filesystem, command and store calls.
type objects struct {
	h *fakeHost
}

// Object is the object name that the example stores with Stored.
func (o objects) Object(
	_ context.Context,
	name string,
) ([]byte, types.ContentType, error) {
	if err := o.h.next(); err != nil {
		o.h.readFailed = true

		return nil, "", err
	}
	g, ok := o.h.objects[name]
	if !ok {
		return nil, "", fmt.Errorf("object %q: %w", name, behavior.ErrNotFound)
	}

	return []byte(g.Content), g.ContentType, nil
}

// Open streams the object name, as Object reads it.
func (o objects) Open(
	ctx context.Context,
	name string,
) (io.ReadCloser, int64, types.ContentType, error) {
	content, contentType, err := o.Object(ctx, name)
	if err != nil {
		return nil, 0, "", err
	}

	return io.NopCloser(bytes.NewReader(content)), int64(len(content)), contentType, nil
}
