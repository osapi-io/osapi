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

package verify_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type VerifyPublicTestSuite struct {
	suite.Suite
}

// SetupSubTest makes the files of an upload in memory.
func (s *VerifyPublicTestSuite) SetupSubTest() {
	verify.SetHostFS(memfs.New())
}

func (s *VerifyPublicTestSuite) TearDownSubTest() {
	verify.ResetHostFS()
}

// keyIn is the input of a write of motd, and delIn the input of its get
// and its delete.
type keyIn struct {
	Key    string `json:"key"              validate:"required"`
	Value  string `json:"value,omitempty"`
	Object string `json:"object,omitempty"`
}

type delIn struct {
	Key string `json:"key" validate:"required"`
}

// changedOut is the output of a write, and itemRow a row of the get.
type changedOut struct {
	Changed bool `json:"changed"`
}

type itemRow struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// nameIn is the input of the update of hostname.
type nameIn struct {
	Name string `json:"name"`
}

// liveIn is the input of a read with a field of each kind that Live sets.
type liveIn struct {
	Key string `json:"key"           validate:"required"`
	PID int    `json:"pid,omitempty"`
	On  bool   `json:"on,omitempty"`
}

// linux is the provider of each behavior of the tests.
var linux = []*behavior.PlatformProvider{{Name: behavior.PlatformLinux}}

// motd is a behavior with a list, a get by key, an update and a delete.
// The update has one example, which reads its item back.
func motd() *behavior.Behavior {
	return &behavior.Behavior{
		Name:      "motd",
		CLI:       true,
		Platforms: linux,
		Methods: []*behavior.Method{
			{Name: "list", Verb: types.VerbRead},
			{
				Name: "get", Verb: types.VerbRead, In: reflect.TypeFor[delIn](), KeyField: "key",
				Examples: []behavior.Example{{Doc: "An item", Input: delIn{Key: "k"}}},
			},
			{
				Name: "update", Verb: types.VerbWrite, In: reflect.TypeFor[keyIn](),
				Examples: []behavior.Example{
					{
						Doc:    "An item",
						Input:  keyIn{Key: "k", Value: "v"},
						Output: changedOut{Changed: true},
						ReadBacks: []behavior.ReadBack{
							{Input: delIn{Key: "k"}, Want: itemRow{Key: "k", Value: "v"}},
						},
					},
				},
			},
			{Name: "delete", Verb: types.VerbWrite, In: reflect.TypeFor[delIn]()},
		},
	}
}

// hostname is a behavior with a get and an update and no delete, as the
// name of a host has.
func hostname() *behavior.Behavior {
	return &behavior.Behavior{
		Name:      "hostname",
		CLI:       true,
		Platforms: linux,
		Methods: []*behavior.Method{
			{
				Name: "update", Verb: types.VerbWrite, In: reflect.TypeFor[nameIn](),
				Examples: []behavior.Example{{
					Doc: "A name", Input: nameIn{Name: "web-02"}, Output: changedOut{Changed: true},
				}},
			},
			{Name: "get", Verb: types.VerbRead, In: reflect.TypeFor[nameIn]()},
		},
	}
}

// The command lines of motd and hostname against web-01.
const (
	listLine      = "client node motd list --target web-01 --json"
	getLine       = "client node motd get --target web-01 --json --key k"
	updateLine    = "client node motd update --target web-01 --json --key k --value v"
	deleteLine    = "client node motd delete --target web-01 --json --key k"
	jobLine       = "client job get --id j1 --json"
	agentLine     = "client agent list --json"
	nameGetLine   = "client node hostname get --target web-01 --json"
	nameOwnLine   = "client node hostname update --target web-01 --json --name p-web-02"
	nameBackLine  = "client node hostname update --target web-01 --json --name web-01"
	uploadLine    = "client file upload --name p-obj"
	objDeleteLine = "client file delete --name p-obj"
)

// answer is what a command prints, and its exit code.
type answer struct {
	stdout string
	stderr string
	code   int
}

// result is the answer of a write that changed, or did not.
func result(
	changed bool,
) answer {
	return answer{stdout: fmt.Sprintf(
		`{"job_id":"j1","results":[{"hostname":"web-01","status":"ok","changed":%t}]}`, changed)}
}

// The answers of a job with no failed step, of the get of motd, and of the
// get of hostname.
var (
	jobDone = answer{stdout: `{"responses":[{"hostname":"web-01","steps":[]}]}`}
	item    = answer{
		stdout: `{"results":[{"hostname":"web-01","status":"ok","key":"k","value":"v"}]}`,
	}
	named = answer{stdout: `{"results":[{"hostname":"web-01","status":"ok","name":"web-01"},` +
		`{"hostname":"web-02","status":"skipped"}]}`}
)

// script is a Run that answers each command line with the answers of the
// longest key that starts it, one after the other, and the last one again
// after them. It answers exit 1 to a line that no key starts. calls is each
// line that ran. As Binary, it answers exit -1 to a command whose ctx
// ended. When the line is cancelAt, it calls cancel, as an interrupt during
// that command does.
type script struct {
	answers  map[string][]answer
	calls    []string
	cancelAt string
	cancel   context.CancelFunc
}

func (sc *script) run(
	ctx context.Context,
	_ string,
	args ...string,
) (string, string, int) {
	line := strings.Join(args, " ")
	sc.calls = append(sc.calls, line)
	if line == sc.cancelAt {
		sc.cancel()
	}
	if ctx.Err() != nil {
		return "", ctx.Err().Error(), -1
	}
	key := ""
	for k := range sc.answers {
		if strings.HasPrefix(line, k) && len(k) > len(key) {
			key = k
		}
	}
	as := sc.answers[key]
	if len(as) == 0 {
		return "", "no answer", 1
	}
	if len(as) > 1 {
		sc.answers[key] = as[1:]
	}

	return as[0].stdout, as[0].stderr, as[0].code
}

// runner is the runner of sc against web-01, a Debian host, with the
// writes on.
func (s *VerifyPublicTestSuite) runner(
	sc *script,
) verify.Runner {
	return verify.Runner{
		Run: sc.run, Target: "web-01", Platform: behavior.PlatformDebian, Prefix: "p-",
		Writes: true, Wait: time.Millisecond,
	}
}

// passing are the answers of the example of motd that passes.
func passing() map[string][]answer {
	return map[string][]answer{
		deleteLine: {result(false)},
		updateLine: {result(true), result(false)},
		jobLine:    {jobDone},
		getLine:    {item},
	}
}

func (s *VerifyPublicTestSuite) TestBinary() {
	tests := []struct {
		name         string
		path         string
		flags        []string
		stdin        string
		args         []string
		validateFunc func(stdout string, stderr string, code int, spans []sdktrace.ReadOnlySpan)
	}{
		{
			name:  "when the command exits 0, it gives its output and a span of its words",
			path:  "sh",
			flags: []string{"-c", "cat; echo err >&2"},
			stdin: "in",
			args:  []string{"client", "node", "--json"},
			validateFunc: func(stdout string, stderr string, code int, spans []sdktrace.ReadOnlySpan) {
				s.Equal("in", stdout)
				s.Equal("err\n", stderr)
				s.Zero(code)
				s.Require().Len(spans, 2)
				s.Equal("behavior.verify.command", spans[0].Name())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.Contains(spans[0].Attributes(), attribute.String("osapi.command", "client node"))
			},
		},
		{
			name:  "when the command exits 3, the code is 3",
			path:  "sh",
			flags: []string{"-c", "exit 3"},
			args:  []string{"client"},
			validateFunc: func(_ string, _ string, code int, spans []sdktrace.ReadOnlySpan) {
				s.Equal(3, code)
				s.Require().Len(spans, 2)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Contains(spans[0].Attributes(), attribute.Int("osapi.exit_code", 3))
			},
		},
		{
			name: "when the binary is not there, the code is -1 with the error",
			path: "/nonexistent/osapi",
			validateFunc: func(_ string, stderr string, code int, spans []sdktrace.ReadOnlySpan) {
				s.Equal(-1, code)
				s.Contains(stderr, "no such file")
				s.Require().Len(spans, 2)
				s.Equal(codes.Error, spans[0].Status().Code)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			spans := tracetest.NewSpanRecorder()
			before := otel.GetTracerProvider()
			defer otel.SetTracerProvider(before)
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			ctx, root := otel.Tracer("test").Start(context.Background(), "root")
			stdout, stderr, code := verify.Binary(tt.path, tt.flags...)(ctx, tt.stdin, tt.args...)
			root.End()
			tt.validateFunc(stdout, stderr, code, spans.Ended())
		})
	}
}

func (s *VerifyPublicTestSuite) TestString() {
	tests := []struct {
		name string
		call verify.Call
		want string
	}{
		{
			name: "when the call has words and flags, it is the command line",
			call: verify.Call{Args: []string{"client", "node", "--json"}},
			want: "client node --json",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.call.String())
		})
	}
}

func (s *VerifyPublicTestSuite) TestCommandLine() {
	tests := []struct {
		name  string
		input any
		want  verify.Call
	}{
		{
			name:  "when the input has fields, they are flags after the target",
			input: keyIn{Key: "k", Value: "v"},
			want: verify.Call{Args: []string{
				"client", "node", "motd", "update", "--target", "web-01", "--json",
				"--key", "k", "--value", "v",
			}},
		},
		{
			name: "when there is no input, it is the command and the target",
			want: verify.Call{Args: []string{
				"client", "node", "motd", "update", "--target", "web-01", "--json",
			}},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := motd()
			s.Equal(tt.want, verify.CommandLine(b, b.Method("update"), "web-01", tt.input))
		})
	}
}

// names are the names of methods.
func names(
	methods []*behavior.Method,
) []string {
	out := make([]string, 0, len(methods))
	for _, m := range methods {
		out = append(out, m.Name)
	}

	return out
}

// noCLI is motd with no commands, and needy motd with a read that needs an
// input and names no item, and a reboot that takes the host down.
func noCLI() *behavior.Behavior {
	b := motd()
	b.CLI = false

	return b
}

func needy() *behavior.Behavior {
	b := motd()
	b.Methods = append(b.Methods,
		&behavior.Method{Name: "status", Verb: types.VerbRead, In: reflect.TypeFor[delIn]()},
		&behavior.Method{Name: "count", Verb: types.VerbRead, In: reflect.TypeFor[changedOut]()},
		&behavior.Method{Name: "reboot", Verb: types.VerbWrite, Disruptive: true},
	)

	return b
}

func (s *VerifyPublicTestSuite) TestReads() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when a read names no item and needs no input, it is a read",
			b:    needy(),
			want: []string{"list", "count"},
		},
		{
			name: "when the behavior has no commands, it has none",
			b:    noCLI(),
			want: []string{},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, names(verify.Reads(tt.b)))
		})
	}
}

func (s *VerifyPublicTestSuite) TestKeyedReads() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when a read names an item or needs an input, it is a keyed read",
			b:    needy(),
			want: []string{"get", "status"},
		},
		{
			name: "when the behavior has no commands, it has none",
			b:    noCLI(),
			want: []string{},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, names(verify.KeyedReads(tt.b)))
		})
	}
}

func (s *VerifyPublicTestSuite) TestWrites() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when a write does not take the host down, it is a write",
			b:    needy(),
			want: []string{"update", "delete"},
		},
		{
			name: "when the behavior has no commands, it has none",
			b:    noCLI(),
			want: []string{},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, names(verify.Writes(tt.b)))
		})
	}
}

// findingNames are the names of findings.
func findingNames(
	findings []*verify.Finding,
) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.Name)
	}

	return out
}

func (s *VerifyPublicTestSuite) TestBehavior() {
	tests := []struct {
		name     string
		b        func() *behavior.Behavior
		writes   bool
		canceled bool
		cancelAt string
		want     []string
	}{
		{
			name: "when the run has no writes, it runs the reads and the keyed reads",
			b:    motd,
			want: []string{"motd list", "motd get An item"},
		},
		{
			name:   "when the run has writes, it runs the write examples too",
			b:      motd,
			writes: true,
			want:   []string{"motd list", "motd get An item", "motd update An item"},
		},
		{
			name: "when a method does not run on the platform, it runs none of its examples",
			b: func() *behavior.Behavior {
				b := motd()
				b.Method("get").Platforms = []behavior.PlatformName{"fedora"}

				return b
			},
			want: []string{"motd list"},
		},
		{
			name:     "when the run is interrupted, it starts no read or example",
			b:        motd,
			writes:   true,
			canceled: true,
			want:     []string{},
		},
		{
			name:     "when the run is interrupted during a read, it starts no keyed read",
			b:        motd,
			writes:   true,
			cancelAt: listLine,
			want:     []string{"motd list"},
		},
		{
			name:     "when the run is interrupted during a keyed read, it starts no write example",
			b:        motd,
			writes:   true,
			cancelAt: getLine,
			want:     []string{"motd list", "motd get An item"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			answers := passing()
			answers[listLine] = []answer{{stdout: `{"results":[]}`}}
			answers[getLine] = []answer{item}
			r := s.runner(&script{answers: answers, cancelAt: tt.cancelAt, cancel: cancel})
			r.Writes = tt.writes
			s.Equal(tt.want, findingNames(r.Behavior(ctx, tt.b())))
		})
	}
}

func (s *VerifyPublicTestSuite) TestRead() {
	tests := []struct {
		name         string
		answers      map[string][]answer
		validateFunc func(f *verify.Finding)
	}{
		{
			name:    "when the read answers, it passes",
			answers: map[string][]answer{listLine: {{stdout: `{"results":[]}`}}},
			validateFunc: func(f *verify.Finding) {
				s.Equal("motd list", f.Name)
				s.Empty(f.Problems)
				s.False(f.End.Before(f.Start))
			},
		},
		{
			name: "when the read fails, it is a problem",
			validateFunc: func(f *verify.Finding) {
				s.Equal([]string{listLine + ": exit 1: no answer"}, f.Problems)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := motd()
			r := s.runner(&script{answers: tt.answers})
			tt.validateFunc(r.Read(context.Background(), b, b.Method("list")))
		})
	}
}

// agents is the answer of agent list, with the primary interface of
// web-01.
func agents(
	primary string,
) answer {
	return answer{stdout: `{"items":[{"hostname":"web-01","machine_id":"m1",` +
		`"primary_interface":"` + primary + `","os_info":{"family":"debian"}}]}`}
}

func (s *VerifyPublicTestSuite) TestKeyedRead() {
	tests := []struct {
		name         string
		ex           behavior.Example
		b            func() *behavior.Behavior
		answers      map[string][]answer
		setup        func(r *verify.Runner)
		validateFunc func(f *verify.Finding, calls []string)
	}{
		{
			name:    "when the read finds its item, it passes",
			ex:      behavior.Example{Doc: "An item", Input: delIn{Key: "k"}},
			answers: map[string][]answer{getLine: {item}},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal("motd get An item", f.Name)
				s.Empty(f.Problems)
				s.Equal([]string{getLine}, calls)
			},
		},
		{
			name: "when the example is not live, it skips",
			ex:   behavior.Example{Input: delIn{Key: "k"}, NotLive: "it needs a disk"},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal("runs on the fake host only: it needs a disk", f.Skipped)
				s.Empty(calls)
			},
		},
		{
			name: "when a call before it takes an input of no method, it fails",
			ex: behavior.Example{
				Input: delIn{Key: "k"}, Given: []behavior.Given{behavior.After(nameIn{})},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"no method of motd takes verify_test.nameIn"}, f.Problems)
			},
		},
		{
			name: "when a call before it does not run on the platform, it skips",
			ex: behavior.Example{
				Input: delIn{Key: "k"}, Given: []behavior.Given{behavior.After(keyIn{Key: "k"})},
			},
			b: func() *behavior.Behavior {
				b := motd()
				b.Method("update").Platforms = []behavior.PlatformName{"fedora"}
				b.Method("update").LimitReason = "fedora only"

				return b
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal("makes its item with motd update, which does not run on debian: "+
					"fedora only", f.Skipped)
			},
		},
		{
			name: "when a call before it is a write and the run has no writes, it skips",
			ex: behavior.Example{
				Input: delIn{Key: "k"}, Given: []behavior.Given{behavior.After(keyIn{Key: "k"})},
			},
			setup: func(r *verify.Runner) { r.Writes = false },
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal("makes its item with a write, and the run has no writes", f.Skipped)
			},
		},
		{
			name: "when a call before it makes the item, it runs first and the item goes after",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Given: []behavior.Given{behavior.After(keyIn{Key: "k", Value: "v"})},
			},
			answers: map[string][]answer{
				updateLine: {result(true)}, getLine: {item}, deleteLine: {result(true)},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Equal([]string{updateLine, getLine, deleteLine, deleteLine}, calls)
			},
		},
		{
			name: "when a call before it fails, the read does not run",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Given: []behavior.Given{behavior.After(keyIn{Key: "k", Value: "v"})},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Contains(f.Problems, updateLine+": exit 1: no answer")
				s.Equal([]string{updateLine, deleteLine, deleteLine}, calls)
			},
		},
		{
			name: "when a field is the user, it is root",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactUser}},
			},
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal([]string{"client node motd get --target web-01 --json --key root"}, calls)
			},
		},
		{
			name: "when a field is the admin group, it is root",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactAdminGroup}},
			},
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal([]string{"client node motd get --target web-01 --json --key root"}, calls)
			},
		},
		{
			name: "when a field is the SSH service of Debian, it is ssh",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactSSHService}},
			},
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal([]string{"client node motd get --target web-01 --json --key ssh"}, calls)
			},
		},
		{
			name: "when a field is the SSH unit of another platform, it is sshd.service",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactSSHUnit}},
			},
			setup: func(r *verify.Runner) { r.Platform = "suse" },
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal(
					[]string{"client node motd get --target web-01 --json --key sshd.service"},
					calls,
				)
			},
		},
		{
			name: "when a field is the PID, an int field is 1",
			ex: behavior.Example{
				Input: liveIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "pid", Fact: behavior.FactPID}},
			},
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal(
					[]string{"client node motd get --target web-01 --json --key k --pid 1"},
					calls,
				)
			},
		},
		{
			name: "when a field is the interface, it is the primary interface of the target",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactInterface}},
			},
			answers: map[string][]answer{agentLine: {agents("eth0")}},
			validateFunc: func(_ *verify.Finding, calls []string) {
				s.Equal(
					[]string{agentLine, "client node motd get --target web-01 --json --key eth0"},
					calls,
				)
			},
		},
		{
			name: "when the target reports no primary interface, it fails",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactInterface}},
			},
			answers: map[string][]answer{agentLine: {agents("")}},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"the agent web-01 reports no primary interface"}, f.Problems)
			},
		},
		{
			name: "when agent list fails, the interface fails",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "key", Fact: behavior.FactInterface}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"client agent list: exit 1: no answer"}, f.Problems)
			},
		},
		{
			name: "when a live field is not in the input, it fails",
			ex: behavior.Example{
				Input: delIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "port", Fact: behavior.FactPID}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"verify_test.delIn has no field port"}, f.Problems)
			},
		},
		{
			name: "when a fact has no value, it fails",
			ex: behavior.Example{
				Input: delIn{Key: "k"}, Live: []behavior.LiveField{{Field: "key", Fact: "disk"}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"no value for the fact disk"}, f.Problems)
			},
		},
		{
			name: "when the fact of an int field is not a number, it fails",
			ex: behavior.Example{
				Input: liveIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "pid", Fact: behavior.FactUser}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "the fact user is not a number")
			},
		},
		{
			name: "when a live field is not a string or an int, it fails",
			ex: behavior.Example{
				Input: liveIn{
					Key: "k",
				},
				Live: []behavior.LiveField{{Field: "on", Fact: behavior.FactUser}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal(
					[]string{"the live field on of verify_test.liveIn is not a string or an int"},
					f.Problems,
				)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := motd()
			if tt.b != nil {
				b = tt.b()
			}
			sc := &script{answers: tt.answers}
			r := s.runner(sc)
			if tt.setup != nil {
				tt.setup(&r)
			}
			tt.validateFunc(r.KeyedRead(context.Background(), b, b.Method("get"), tt.ex), sc.calls)
		})
	}
}

// listRow is a row of a get with a list, and objRow a row that names an
// object.
type listRow struct {
	Key   string   `json:"key"`
	Addrs []string `json:"addrs"`
	Count int      `json:"count"`
}

type objRow struct {
	Key    string `json:"key"`
	Object string `json:"object"`
}

// readBack is the example of update of motd with rb as its read back.
func readBack(
	rb behavior.ReadBack,
) behavior.Example {
	return behavior.Example{
		Doc: "An item", Input: keyIn{Key: "k", Value: "v"}, Output: changedOut{Changed: true},
		ReadBacks: []behavior.ReadBack{rb},
	}
}

// written are the answers of the update of motd, with get as the answers
// of its read back.
func written(
	get ...answer,
) map[string][]answer {
	return map[string][]answer{
		deleteLine: {result(false)}, updateLine: {result(true), result(false)},
		jobLine: {jobDone}, getLine: get,
	}
}

// gone is the read back of motd that no row answers.
var gone = behavior.ReadBack{Input: delIn{Key: "k"}, Want: itemRow{Key: "k"}, None: true}

// object is the example of motd that stores an object and names it.
var object = behavior.Example{
	Doc: "An object", Input: keyIn{Key: "k", Value: "v", Object: "obj"},
	Output: changedOut{Changed: true},
	Given:  []behavior.Given{behavior.Stored("obj", "data", types.ContentRaw)},
}

// objectLine is the update of object, with the name of the run.
const objectLine = updateLine + " --object p-obj"

// objectAnswers are the answers of object that passes.
func objectAnswers() map[string][]answer {
	return map[string][]answer{
		deleteLine:    {result(false)},
		objectLine:    {result(true), result(false)},
		jobLine:       {jobDone},
		uploadLine:    {{stdout: `{"changed":true}`}},
		objDeleteLine: {{stderr: "not found", code: 1}},
	}
}

func (s *VerifyPublicTestSuite) TestExample() {
	tests := []struct {
		name string
		b    func() *behavior.Behavior
		// ex is the example, or the one of update when it has no input.
		ex           behavior.Example
		answers      map[string][]answer
		setup        func(r *verify.Runner)
		cancelAt     string
		canceled     bool
		validateFunc func(f *verify.Finding, calls []string)
	}{
		{
			name:    "when the example changes, runs again with no change and reads back, it passes",
			answers: passing(),
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal("motd update An item", f.Name)
				s.Empty(f.Problems)
				s.Len(f.Rows, 1)
				s.Equal(keyIn{Key: "k", Value: "v"}, f.Made.Items[0].Input)
				s.Equal([]string{
					deleteLine, updateLine, jobLine, updateLine, jobLine, getLine, deleteLine,
				}, calls)
			},
		},
		{
			name: "when the example is not live, it skips",
			ex:   behavior.Example{Input: keyIn{Key: "k"}, NotLive: "it reboots"},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal("runs on the fake host only: it reboots", f.Skipped)
				s.Empty(calls)
			},
		},
		{
			name:  "when the target is of another platform, it skips",
			setup: func(r *verify.Runner) { r.Platform = "darwin" },
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal("an example of [], and the target is darwin", f.Skipped)
			},
		},
		{
			name: "when the first run fails, nothing reads back",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {{stderr: "refused", code: 1}},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{updateLine + ": exit 1: refused"}, f.Problems)
				s.Equal([]string{deleteLine, updateLine, deleteLine}, calls)
			},
		},
		{
			name: "when the first run does not change, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(false)}, jobLine: {jobDone},
				getLine: {item},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{updateLine + ": changed is false, and the example gives true"},
					f.Problems)
			},
		},
		{
			name: "when the method always changes, it runs once, and a write with no job has no steps",
			b: func() *behavior.Behavior {
				b := motd()
				b.Method("update").AlwaysChanges = true

				return b
			},
			answers: map[string][]answer{
				deleteLine: {result(false)},
				updateLine: {
					{stdout: `{"results":[{"hostname":"web-01","status":"ok","changed":true}]}`},
				},
				getLine: {item},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Equal([]string{deleteLine, updateLine, getLine, deleteLine}, calls)
			},
		},
		{
			name: "when the second run fails, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true), {stderr: "busy", code: 1}},
				jobLine: {jobDone}, getLine: {item},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{updateLine + ": exit 1: busy"}, f.Problems)
			},
		},
		{
			name: "when the second run changes, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true)}, jobLine: {jobDone},
				getLine: {item},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal(
					[]string{updateLine + ": run again, changed is true, not false"},
					f.Problems,
				)
			},
		},
		{
			name: "when a step of the job failed, at a depth, it is evidence",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true), result(false)},
				getLine: {item},
				jobLine: {{stdout: `{"responses":[{"hostname":"web-01","steps":[{"behavior":` +
					`"managedfile","method":"write","steps":[{"behavior":"sysctl","method":"apply",` +
					`"error":"the guard of the step refuses it"}]}]}]}`}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{
					"web-01: sysctl apply: the guard of the step refuses it",
					"web-01: sysctl apply: the guard of the step refuses it",
				}, f.Evidence)
				s.Len(f.Problems, 2)
			},
		},
		{
			name: "when the job does not answer, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true), result(false)},
				getLine: {item}, jobLine: {{stderr: "no job", code: 1}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Contains(f.Problems, "client job get --id j1: exit 1: no job")
			},
		},
		{
			name: "when the job prints no JSON, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true), result(false)},
				getLine: {item}, jobLine: {{stdout: "nope"}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Contains(f.Problems, "client job get --id j1: no JSON: nope")
			},
		},
		{
			name: "when the job has no response in the wait, it has no failed step",
			answers: map[string][]answer{
				deleteLine: {result(false)}, updateLine: {result(true), result(false)},
				getLine: {item}, jobLine: {{stdout: `{"responses":[]}`}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name: "when the rows failed, each error is evidence, and not_found is not",
			answers: map[string][]answer{
				deleteLine: {result(false)},
				updateLine: {{stdout: `{"results":[{"hostname":"web-01","status":"failed",` +
					`"error":"exit status 226"},{"hostname":"web-02","status":"not_found"}]}`}},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal(
					[]string{"web-01: failed: exit status 226", "web-01: failed: exit status 226"},
					f.Evidence,
				)
				s.Len(f.Problems, 4)
			},
		},
		{
			name: "when the reset prints no JSON, it fails",
			answers: map[string][]answer{
				deleteLine: {
					{stdout: "nope"},
					result(false),
				},
				updateLine: {result(true), result(false)},
				jobLine:    {jobDone},
				getLine:    {item},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{deleteLine + ": no JSON: nope"}, f.Problems)
			},
		},
		{
			name: "when the read back does not show the want, it fails",
			answers: map[string][]answer{
				deleteLine: {result(false)},
				updateLine: {result(true), result(false)},
				jobLine:    {jobDone},
				getLine: {
					{
						stdout: `{"results":[{"hostname":"web-01","status":"ok","key":"k","value":"x"}]}`,
					},
				},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "the read of the result of the example: no row has")
			},
		},
		{
			name: "when the want of a read back does not encode, it fails",
			ex: readBack(behavior.ReadBack{
				Input: delIn{Key: "k"}, Want: struct{ Ratio float64 }{Ratio: math.NaN()},
			}),
			answers: written(),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "the want of the read: json: unsupported value: NaN")
			},
		},
		{
			name: "when no read takes the input of a read back, it fails",
			ex: behavior.Example{
				Doc:       "An item",
				Input:     keyIn{Key: "k", Value: "v"},
				Output:    changedOut{Changed: true},
				ReadBacks: []behavior.ReadBack{{Input: nameIn{}, Want: nameIn{Name: "x"}}},
			},
			answers: passing(),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{"no read of motd takes verify_test.nameIn"}, f.Problems)
			},
		},
		{
			name: "when the behavior is hostname, the names are the run's, and the name goes back",
			b:    hostname,
			answers: map[string][]answer{
				nameGetLine: {named}, nameOwnLine: {result(true), result(false)},
				nameBackLine: {result(true)}, jobLine: {jobDone},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Equal([]string{
					nameGetLine,
					nameOwnLine,
					jobLine,
					nameOwnLine,
					jobLine,
					nameBackLine,
					nameGetLine,
				}, calls)
			},
		},
		{
			name: "when the name is not back after the example, it fails",
			b:    hostname,
			answers: map[string][]answer{
				nameGetLine: {
					named,
					{stdout: `{"results":[{"hostname":"web-01","status":"ok","name":"x"}]}`},
				},
				nameOwnLine:  {result(true), result(false)},
				nameBackLine: {result(true)},
				jobLine:      {jobDone},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "hostname is not back as the example found it")
			},
		},
		{
			name: "when a row of the get is not an input of update, it fails",
			b:    hostname,
			answers: map[string][]answer{
				nameGetLine: {
					{stdout: `{"results":[{"hostname":"web-01","status":"ok","name":5}]}`},
				},
				nameOwnLine: {result(true), result(false)},
				jobLine:     {jobDone},
			},
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().NotEmpty(f.Problems)
				s.Contains(f.Problems[0], "hostname get: a row is not an input of update")
			},
		},
		{
			name: "when the behavior has neither a delete nor a get, nothing resets or goes back",
			b: func() *behavior.Behavior {
				return &behavior.Behavior{
					Name:      "power",
					CLI:       true,
					Platforms: linux,
					Methods: []*behavior.Method{{
						Name: "update", Verb: types.VerbWrite, In: reflect.TypeFor[nameIn](),
						AlwaysChanges: true,
						Examples: []behavior.Example{
							{
								Doc:    "A mode",
								Input:  nameIn{Name: "eco"},
								Output: changedOut{Changed: true},
							},
						},
					}},
				}
			},
			answers: map[string][]answer{
				"client node power update": {
					{stdout: `{"results":[{"status":"ok","changed":true}]}`},
				},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Equal(
					[]string{"client node power update --target web-01 --json --name eco"},
					calls,
				)
			},
		},
		{
			name: "when a call before it makes an item, it runs first, and the item goes after",
			ex: behavior.Example{
				Doc:    "An item",
				Input:  keyIn{Key: "k", Value: "v"},
				Output: changedOut{Changed: true},
				Given:  []behavior.Given{behavior.After(keyIn{Key: "base"})},
			},
			answers: map[string][]answer{
				deleteLine: {result(false)},
				updateLine: {result(true), result(false)},
				jobLine: {
					jobDone,
				},
				"client node motd update --target web-01 --json --key base": {result(true)},
				"client node motd delete --target web-01 --json --key base": {result(true)},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Len(f.Made.Items, 2)
				s.Contains(calls, "client node motd delete --target web-01 --json --key base")
			},
		},
		{
			name: "when a call before it takes an input of no method, it fails",
			ex: behavior.Example{
				Input: keyIn{Key: "k"}, Given: []behavior.Given{behavior.After(nameIn{})},
			},
			answers: map[string][]answer{deleteLine: {result(false)}},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{"no method of motd takes verify_test.nameIn"}, f.Problems)
				s.NotContains(calls, updateLine)
			},
		},
		{
			name:    "when the example stores an object, it uploads it with the run's name, and deletes it after",
			ex:      object,
			answers: objectAnswers(),
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Contains(calls, objectLine)
				s.Contains(calls[1], uploadLine+" --file ")
				s.Equal(objDeleteLine, calls[len(calls)-1])
			},
		},
		{
			name: "when the example stores an object, each name of it is the run's",
			ex: behavior.Example{
				Doc: "An object", Input: keyIn{Key: "k", Value: "v", Object: "obj"},
				Output: changedOut{Changed: true},
				Given: []behavior.Given{
					behavior.Stored("obj", "data", types.ContentRaw),
					behavior.After(keyIn{Key: "base", Object: "obj"}),
					{Kind: behavior.GivenFile, Path: "/etc/motd"},
				},
				ReadBacks: []behavior.ReadBack{
					{Input: delIn{Key: "k"}, Want: objRow{Key: "k", Object: "obj"}},
				},
			},
			answers: func() map[string][]answer {
				a := objectAnswers()
				a["client node motd update --target web-01 --json --key base --object p-obj"] = []answer{
					result(true),
				}
				a[getLine] = []answer{
					{stdout: `{"results":[{"status":"ok","key":"k","object":"p-obj"}]}`},
				}
				a["client node motd delete --target web-01 --json --key base"] = []answer{
					result(true),
				}

				return a
			}(),
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Contains(
					calls,
					"client node motd update --target web-01 --json --key base --object p-obj",
				)
			},
		},
		{
			name: "when the example of hostname has a call and a read back, their names are the run's",
			b:    hostname,
			ex: behavior.Example{
				Doc:    "A name",
				Input:  nameIn{Name: "web-02"},
				Output: changedOut{Changed: true},
				Given:  []behavior.Given{behavior.After(nameIn{Name: "web-03"})},
				ReadBacks: []behavior.ReadBack{
					{Input: nameIn{Name: "web-02"}, Want: nameIn{Name: "web-02"}},
				},
			},
			answers: map[string][]answer{
				nameGetLine:  {named},
				nameOwnLine:  {result(true), result(false)},
				nameBackLine: {result(true)},
				jobLine:      {jobDone},
				"client node hostname update --target web-01 --json --name p-web-03": {
					result(true),
				},
				"client node hostname get --target web-01 --json --name p-web-02": {{
					stdout: `{"results":[{"status":"ok","name":"p-web-02"}]}`,
				}},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Contains(calls, "client node hostname get --target web-01 --json --name p-web-02")
			},
		},
		{
			name:    "when the run has no wait of its own, a result that is there at once passes",
			answers: passing(),
			setup:   func(r *verify.Runner) { r.Wait = 0 },
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name:    "when the read back fails, it fails",
			answers: written(answer{stderr: "down", code: 1}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "the read failed: down")
			},
		},
		{
			name:    "when the read back prints no JSON, it fails",
			answers: written(answer{stdout: "nope"}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "no JSON: nope")
			},
		},
		{
			name:    "when a row of the read back failed, it fails",
			answers: written(answer{stdout: `{"results":[{"status":"failed","error":"busy"}]}`}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "a row failed")
			},
		},
		{
			name:    "when the item is gone and the read is not_found, it passes",
			ex:      readBack(gone),
			answers: written(answer{stderr: `{"error":"not_found"}`, code: 1}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name: "when the item is gone and a row is not found, it passes",
			ex:   readBack(gone),
			answers: written(
				answer{stdout: `{"results":[{"status":"failed","error":"key not found"}]}`},
			),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name: "when the item is gone and the rows that answer have others, it passes",
			ex:   readBack(gone),
			answers: written(answer{stdout: `{"results":[{"status":"skipped"},` +
				`{"status":"ok","key":"j"}]}`}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name:    "when the item should be gone and a row still has it, it fails",
			ex:      readBack(gone),
			answers: written(item),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "a row still has")
			},
		},
		{
			name: "when a read back wants a list, a row with each of its values matches",
			ex: readBack(behavior.ReadBack{
				Input: delIn{Key: "k"}, Want: listRow{Key: "k", Addrs: []string{"192.0.2.1"}},
				Fields: []string{"key", "addrs", "count"},
			}),
			answers: written(answer{stdout: `{"results":[{"status":"ok","key":"k",` +
				`"addrs":["192.0.2.1","2001:db8::1"]}]}`}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Empty(f.Problems)
			},
		},
		{
			name: "when a row lacks a value of the list, it does not match",
			ex: readBack(behavior.ReadBack{
				Input: delIn{Key: "k"}, Want: listRow{Key: "k", Addrs: []string{"192.0.2.1"}},
			}),
			answers: written(
				answer{stdout: `{"results":[{"status":"ok","key":"k","addrs":["2001:db8::1"]}]}`},
			),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "no row has")
			},
		},
		{
			name: "when a row has no list, it does not match",
			ex: readBack(behavior.ReadBack{
				Input: delIn{Key: "k"}, Want: listRow{Key: "k", Addrs: []string{"192.0.2.1"}},
			}),
			answers: written(answer{stdout: `{"results":[{"status":"ok","key":"k"}]}`}),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "no row has")
			},
		},
		{
			name:     "when the run is interrupted during the example, the item still goes",
			answers:  passing(),
			cancelAt: updateLine,
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{updateLine + ": exit -1: context canceled"}, f.Problems)
				s.Equal([]string{deleteLine, updateLine, deleteLine}, calls)
			},
		},
		{
			name:     "when the run was interrupted before the example, the reset still runs",
			answers:  passing(),
			canceled: true,
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{updateLine + ": exit -1: context canceled"}, f.Problems)
				s.Equal([]string{deleteLine, updateLine, deleteLine}, calls)
			},
		},
		{
			name:     "when the run is interrupted, the read back does not wait before the cleanup",
			answers:  passing(),
			cancelAt: jobLine,
			setup:    func(r *verify.Runner) { r.Wait = 0 },
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Contains(f.Problems, updateLine+": exit -1: context canceled")
				s.Equal(
					[]string{deleteLine, updateLine, jobLine, updateLine, getLine, deleteLine},
					calls,
				)
			},
		},
		{
			name: "when the run is interrupted during the example of hostname, the name goes back",
			b:    hostname,
			answers: map[string][]answer{
				nameGetLine: {named}, nameBackLine: {result(true)},
			},
			cancelAt: nameOwnLine,
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{nameOwnLine + ": exit -1: context canceled"}, f.Problems)
				s.Equal([]string{nameGetLine, nameOwnLine, nameBackLine, nameGetLine}, calls)
			},
		},
		{
			name: "when the upload fails, the example does not run",
			ex:   object,
			answers: map[string][]answer{
				deleteLine: {result(false)}, objDeleteLine: {{stdout: "{}"}},
			},
			validateFunc: func(f *verify.Finding, calls []string) {
				s.Equal([]string{uploadLine + ": exit 1: no answer"}, f.Problems)
				s.NotContains(calls, objectLine)
				s.Equal([]string{deleteLine, objDeleteLine}, calls[len(calls)-2:])
			},
		},
		{
			name: "when the delete of the object fails, it fails",
			ex:   object,
			answers: func() map[string][]answer {
				a := objectAnswers()
				a[objDeleteLine] = []answer{{stderr: "denied", code: 1}}

				return a
			}(),
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Equal([]string{objDeleteLine + ": exit 1: denied"}, f.Problems)
			},
		},
		{
			name:    "when the file of the upload cannot be made, it fails",
			ex:      object,
			answers: objectAnswers(),
			setup:   func(*verify.Runner) { verify.SetHostFS(failing(avfs.FnCreateTemp)) },
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "store p-obj:")
				s.Contains(f.Problems[0], "no space")
			},
		},
		{
			name:    "when the file of the upload cannot be written, it fails",
			ex:      object,
			answers: objectAnswers(),
			setup:   func(*verify.Runner) { verify.SetHostFS(failing(avfs.FnFileWrite)) },
			validateFunc: func(f *verify.Finding, _ []string) {
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "store p-obj:")
				s.Contains(f.Problems[0], "no space")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := motd()
			if tt.b != nil {
				b = tt.b()
			}
			m := b.Method("update")
			ex := m.Examples[0]
			if tt.ex.Input != nil {
				ex = tt.ex
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			sc := &script{answers: tt.answers, cancelAt: tt.cancelAt, cancel: cancel}
			r := s.runner(sc)
			if tt.setup != nil {
				tt.setup(&r)
			}
			tt.validateFunc(r.Example(ctx, b, m, ex), sc.calls)
		})
	}
}

func (s *VerifyPublicTestSuite) TestConfirmed() {
	pending := []map[string]any{{"status": "pending", "error": "not yet"}, {"status": "ok"}}
	tests := []struct {
		name     string
		stdout   string
		rows     []map[string]any
		answers  map[string][]answer
		canceled bool
		want     []map[string]any
	}{
		{
			name: "when no row is pending, it does nothing",
			rows: []map[string]any{{"status": "ok"}},
			want: []map[string]any{{"status": "ok"}},
		},
		{
			name:   "when a row is pending and there is no job, it does nothing",
			stdout: `{}`,
			rows:   []map[string]any{{"status": "pending"}},
			want:   []map[string]any{{"status": "pending"}},
		},
		{
			name:   "when the job completes, a pending row is ok, with no error",
			stdout: `{"job_id":"j1"}`,
			rows:   pending,
			answers: map[string][]answer{
				jobLine: {{stdout: `{"status":"running"}`}, {stdout: `{"status":"completed"}`}},
			},
			want: []map[string]any{{"status": "ok"}, {"status": "ok"}},
		},
		{
			name:    "when the job fails, a pending row failed",
			stdout:  `{"job_id":"j1"}`,
			rows:    []map[string]any{{"status": "pending", "error": "rolled back"}},
			answers: map[string][]answer{jobLine: {{stdout: `{"status":"failed"}`}}},
			want:    []map[string]any{{"status": "failed", "error": "rolled back"}},
		},
		{
			name:     "when the run is interrupted, it does not wait, and a pending row failed",
			stdout:   `{"job_id":"j1"}`,
			rows:     []map[string]any{{"status": "pending"}},
			answers:  map[string][]answer{jobLine: {{stdout: `{"status":"running"}`}}},
			canceled: true,
			want:     []map[string]any{{"status": "failed"}},
		},
		{
			name:    "when the job does not end in the wait, a pending row failed",
			stdout:  `{"job_id":"j1"}`,
			rows:    []map[string]any{{"status": "pending"}},
			answers: map[string][]answer{jobLine: {{stdout: `{"status":"running"}`}}},
			want:    []map[string]any{{"status": "failed"}},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			rows := make([]map[string]any, 0, len(tt.rows))
			for _, r := range tt.rows {
				rows = append(rows, maps.Clone(r))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := s.runner(&script{answers: tt.answers})
			if tt.canceled {
				// The wait of the job is two minutes then, which a test
				// that waits fails.
				r.Wait = 0
				cancel()
			}
			start := time.Now()
			r.Confirmed(ctx, tt.stdout, rows)
			s.Less(time.Since(start), 5*time.Second)
			s.Equal(tt.want, rows)
		})
	}
}

func (s *VerifyPublicTestSuite) TestAgents() {
	tests := []struct {
		name         string
		answers      map[string][]answer
		validateFunc func(got []verify.Agent, err error)
	}{
		{
			name:    "when agent list answers, it is each agent",
			answers: map[string][]answer{agentLine: {agents("eth0")}},
			validateFunc: func(got []verify.Agent, err error) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal("m1", got[0].MachineID)
				s.Equal("debian", got[0].OSInfo.Family)
			},
		},
		{
			name: "when agent list fails, it is the error",
			validateFunc: func(_ []verify.Agent, err error) {
				s.EqualError(err, "client agent list: exit 1: no answer")
			},
		},
		{
			name:    "when agent list prints no JSON, it is the error",
			answers: map[string][]answer{agentLine: {{stdout: "nope"}}},
			validateFunc: func(_ []verify.Agent, err error) {
				s.ErrorContains(err, "client agent list: no JSON")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(s.runner(&script{answers: tt.answers}).Agents(context.Background()))
		})
	}
}

func (s *VerifyPublicTestSuite) TestAgent() {
	tests := []struct {
		name         string
		target       string
		answers      map[string][]answer
		validateFunc func(got verify.Agent, err error)
	}{
		{
			name:    "when the target is the machine ID of an agent, it is that agent",
			target:  "m1",
			answers: map[string][]answer{agentLine: {agents("eth0")}},
			validateFunc: func(got verify.Agent, err error) {
				s.Require().NoError(err)
				s.Equal("web-01", got.Hostname)
			},
		},
		{
			name:    "when the target is _any, it is the first agent",
			target:  "_any",
			answers: map[string][]answer{agentLine: {agents("eth0")}},
			validateFunc: func(got verify.Agent, err error) {
				s.Require().NoError(err)
				s.Equal("m1", got.MachineID)
			},
		},
		{
			name:    "when no agent is the target, it is an error",
			target:  "web-09",
			answers: map[string][]answer{agentLine: {agents("eth0")}},
			validateFunc: func(_ verify.Agent, err error) {
				s.EqualError(
					err,
					"no agent of the controller is web-09: client agent list has the agents",
				)
			},
		},
		{
			name:   "when agent list fails, it is the error",
			target: "m1",
			validateFunc: func(_ verify.Agent, err error) {
				s.EqualError(err, "client agent list: exit 1: no answer")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(
				s.runner(&script{answers: tt.answers}).Agent(context.Background(), tt.target),
			)
		})
	}
}

func TestVerifyPublicTestSuite(t *testing.T) { suite.Run(t, new(VerifyPublicTestSuite)) }

// failing is a file system in memory on which each call of fn fails, as on
// a full disk.
func failing(
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("no space")
		}

		return nil
	})

	return vfs
}
