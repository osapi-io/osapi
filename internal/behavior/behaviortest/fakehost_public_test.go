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

package behaviortest_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// probe reaches the fake host one way per op, and reports what it saw, so
// each part of the fake host is checked through Check as a provider uses it.
type probe struct{ h host.Host }

type probeIn struct {
	Op string `json:"op"`
}

type probeOut struct {
	Seen string `json:"seen"`
}

func (p probe) run(
	ctx context.Context,
	op string,
) (string, error) {
	kv := p.h.FileState
	switch op {
	case "stdin":
		return p.h.Exec.RunPrivilegedCmdWithStdin(ctx, "tee", []string{"/x"}, "secret")
	case "full":
		out, _, code, err := p.h.Exec.RunPrivilegedCmdFull(ctx, "tee", []string{"/y"}, "")

		return fmt.Sprintf("%s code=%d", out, code), err
	case "fullcmd":
		out, err := p.h.Exec.RunCmdFull(ctx, "any-program", []string{"x"}, "/tmp", 5)
		if err != nil {
			return "", err
		}

		return fmt.Sprintf("%s exit=%d", out.Stdout, out.ExitCode), nil
	case "object", "noobject":
		name := map[string]string{"object": "a.conf", "noobject": "nosuch"}[op]
		r, size, ct, err := p.h.Objects.Open(ctx, name)
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(r)

		return fmt.Sprintf("%s size=%d %s", data, size, ct), err
	case "name":
		return p.h.Name(), nil
	case "commands":
		return fmt.Sprint(p.h.RunsCommands()), nil
	case "build":
		info, err := p.h.ReadBuildInfo(strings.NewReader("osapi 1.1.0"))
		if err != nil {
			return "", err
		}

		return info.Path, nil
	case "shadow":
		_, _ = p.h.FS.ReadFile("/etc/shadow")

		return "", nil
	case "users":
		// gohai's users collector reads /etc/shadow when it can.
		_, err := users.Key.Collect(ctx, p.h.Sources(), nil)

		return "", err
	case "store":
		if _, err := kv.KVPut(ctx, "file-state", "a", []byte("1")); err != nil {
			return "", err
		}
		if _, err := kv.KVPut(ctx, "file-state", "a", []byte("2")); err != nil {
			return "", err
		}
		e, err := kv.KVGet(ctx, "file-state", "a")
		if err != nil {
			return "", err
		}

		return fmt.Sprintf("%s=%s rev=%d zero=%t", e.Key(), e.Value(), e.Revision(),
			e.Created().IsZero()), nil
	default:
		_, err := kv.KVGet(ctx, "file-state", "missing")
		if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			return "", err
		}

		return fmt.Sprintf("missing=%t", errors.Is(err, jetstream.ErrKeyNotFound)), nil
	}
}

func probeHost(
	ctx context.Context,
	p probe,
	in probeIn,
) (probeOut, error) {
	seen, err := p.run(ctx, in.Op)

	return probeOut{Seen: seen}, err
}

type FakeHostPublicTestSuite struct {
	suite.Suite
}

func (s *FakeHostPublicTestSuite) TestFakeHost() {
	tests := []struct {
		name    string
		in      probeIn
		want    string
		options []behavior.HostOption
		// declared, when set, are the packages of the collectors of gohai
		// that declare what they read that only root can read.
		declared []string
		listErr  error
		wantErr  string
	}{
		{
			name: "a file of the host has the build info of osapi",
			in:   probeIn{Op: "build"},
			want: "github.com/osapi-io/osapi",
		},
		{
			name: "when a method asks, the fake host runs a caller's command",
			in:   probeIn{Op: "commands"},
			want: "true",
		},
		{
			name:    "when a command is given input, it is recorded",
			in:      probeIn{Op: "stdin"},
			options: []behavior.HostOption{behavior.Ran("tee", "/x")},
		},
		{
			name:    "when a command's output is given apart, it is recorded",
			in:      probeIn{Op: "full"},
			want:    " code=0",
			options: []behavior.HostOption{behavior.Ran("tee", "/y")},
		},
		{
			name: "when a privileged command's exit code is given, it answers",
			in:   probeIn{Op: "full"},
			want: "denied code=3",
			options: []behavior.HostOption{
				behavior.Prints("tee /y", "denied"),
				behavior.Exits("tee /y", 3),
				behavior.Ran("tee", "/y"),
			},
		},
		{
			name: "when a program of Runs(AnyProgram) runs in full, its output and exit code answer",
			in:   probeIn{Op: "fullcmd"},
			want: "out exit=2",
			options: []behavior.HostOption{
				behavior.Prints("any-program x", "out"),
				behavior.Exits("any-program x", 2),
				behavior.Ran("any-program", "x"),
			},
		},
		{
			name:    "when the provider streams a stored object, it reads its content",
			in:      probeIn{Op: "object"},
			want:    "x size=1 raw",
			options: []behavior.HostOption{behavior.Stored("a.conf", "x", types.ContentRaw)},
		},
		{
			name:    "when the provider streams an object that is not stored, it is not found",
			in:      probeIn{Op: "noobject"},
			wantErr: "not found",
		},
		{
			name: "when the provider reads the name of the host, it is the name of the examples",
			in:   probeIn{Op: "name"},
			want: behaviortest.Hostname,
		},
		{
			name: "when a value is put, put again and read",
			in:   probeIn{Op: "store"},
			want: "a=2 rev=2 zero=true",
		},
		{
			name:    "when the agent reads a file that only root can read",
			in:      probeIn{Op: "shadow"},
			wantErr: "reads /etc/shadow as the agent, which only root can read",
		},
		{
			name: "when a collector of gohai reads it, the collector declares it",
			in:   probeIn{Op: "users"},
		},
		{
			name:     "when a collector of gohai reads it and does not declare it",
			in:       probeIn{Op: "users"},
			declared: []string{"github.com/osapi-io/gohai/pkg/gohai/collectors/ssh."},
			wantErr:  "reads /etc/shadow as the agent, which only root can read",
		},
		{
			name:     "when the collectors of gohai do not list, the read says so",
			in:       probeIn{Op: "users"},
			declared: []string{},
			listErr:  errors.New("no gohai"),
			wantErr:  "reads /etc/shadow, and the collectors of gohai do not list: no gohai",
		},
		{
			name: "when a key is not there, the read says so",
			in:   probeIn{Op: "missing"},
			want: "missing=true",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.declared != nil {
				behaviortest.SetPrivilegedCollectors(tc.declared, tc.listErr)
			}
			b := behavior.Define("probe", "Reaches the fake host", behavior.Node,
				behavior.Platform("debian", func(h host.Host) (probe, error) {
					if h.FileState == nil {
						return probe{}, behavior.ErrUnsupported
					}

					return probe{h: h}, nil
				}),
				behavior.Root("tee", behavior.OneOf("/x", "/y")).RootEquivalent(),
				behavior.Runs(behavior.AnyProgram),
				behavior.KeepsState,
				behavior.Write("update", probeHost).Describe("Probe").
					Example("A probe", tc.in, probeOut{Seen: tc.want}, tc.options...),
			)

			problems := behaviortest.Problems(b)

			if tc.wantErr != "" {
				s.Require().NotEmpty(problems)
				s.Contains(problems[0], tc.wantErr)

				return
			}
			s.Empty(problems)
		})
	}
}

func TestFakeHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FakeHostPublicTestSuite))
}

func (s *FakeHostPublicTestSuite) TestClock() {
	tests := []struct {
		name string
		// wait is how long a provider waits on the host; 0 is no wait.
		wait      time.Duration
		want      time.Time
		wantFired time.Time
	}{
		{
			name: "the clock of the fake host is the fixed time of the examples",
			want: behaviortest.Now,
		},
		{
			name:      "when a provider waits an hour, the clock moves an hour at once",
			wait:      time.Hour,
			want:      behaviortest.Now.Add(time.Hour),
			wantFired: behaviortest.Now.Add(time.Hour),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			start := time.Now()
			got, fired := behaviortest.ExportClock(tc.wait)
			s.Equal(tc.want, got)
			s.Equal(tc.wantFired, fired)
			s.Less(time.Since(start), time.Minute)
		})
	}
}

func (s *FakeHostPublicTestSuite) TestReport() {
	for _, fatal := range []bool{false, true} {
		s.Equal(
			[]string{"the fake host has no answer for a call: Exec.Unknown"},
			behaviortest.ExportReport(fatal),
		)
	}
}

// esc asks for a privileged step of its behavior.
type esc struct{ h host.Host }

type escIn struct {
	Step string `json:"step"`
	Text string `json:"text"`
	// Send is what goes to the step: the text, a field that the step does
	// not take, or a value that JSON cannot hold. ignore drops the error.
	Send string `json:"send"`
}

type escOut struct {
	Text string `json:"text"`
}

// saveIn is the input of the step save.
type saveIn struct {
	Text string `json:"text"`
}

// save writes in.Text to /etc/esc as root, or fails on "fail".
func save(
	ctx context.Context,
	h host.Host,
	in saveIn,
) (string, error) {
	if in.Text == "fail" {
		return "", errors.New("the step failed")
	}
	_ = h.FS.MkdirAll("/etc", 0o755)

	return in.Text, atomicfile.Write(ctx, h.FS, "/etc/esc", []byte(in.Text), 0o644)
}

// peek answers with in.Text, as a read step does. It reads /etc/shadow,
// which only root can read, as a read step can.
func peek(
	_ context.Context,
	h host.Host,
	in saveIn,
) (string, error) {
	_, _ = h.FS.ReadFile("/etc/shadow")

	return in.Text, nil
}

// escalate asks for in.Step with what in.Send says.
func escalate(
	ctx context.Context,
	e esc,
	in escIn,
) (escOut, error) {
	var send any = saveIn{Text: in.Text}
	switch in.Send {
	case "extra":
		send = struct {
			Text  string `json:"text"`
			Extra string `json:"extra"`
		}{in.Text, "x"}
	case "func":
		send = func() {}
	}
	out, err := host.Escalate[string](ctx, e.h, "esc", in.Step, send)
	if in.Send == "ignore" {
		return escOut{}, nil
	}

	return escOut{Text: out}, err
}

func (s *FakeHostPublicTestSuite) TestEscalate() {
	saveStep := behavior.Privileged("save", save).Arg("text", `[a-z]{0,8}`).Writes("/etc/esc")
	tests := []struct {
		name   string
		method behavior.Option
		want   []string
	}{
		{
			name: "when the step is declared, it runs as root",
			method: behavior.Write("set", escalate).Describe("Set").
				Example("Save", escIn{Step: "save", Text: "hi"}, escOut{Text: "hi"},
					behavior.Wrote("/etc/esc", "hi")).
				Fails("A step that fails", escIn{Step: "save", Text: "fail"}, "the step failed").
				Fails("A field the step does not take",
					escIn{Step: "save", Text: "hi", Send: "extra"}, "unknown field").
				Fails("A value JSON cannot hold", escIn{Step: "save", Send: "func"},
					"unsupported type"),
		},
		{
			name: "when the step is not declared",
			method: behavior.Write("set", escalate).Describe("Set").
				Example("No step", escIn{Step: "nosuch", Send: "ignore"}, escOut{}),
			want: []string{"escalates to esc nosuch but does not declare it with " +
				"behavior.Privileged"},
		},
		{
			name: "when a read runs a step",
			method: behavior.Read("get", escalate).Describe("Get").
				Example("Save", escIn{Step: "save", Text: "hi"}, escOut{Text: "hi"}).
				NotAFact("it asks for a step"),
			want: []string{"a read runs the privileged step esc save, which is not a read step"},
		},
		{
			name: "when a read runs a read step, which reads a file that only root can read",
			method: behavior.Read("get", escalate).Describe("Get").
				Example("Peek", escIn{Step: "peek", Text: "hi"}, escOut{Text: "hi"}).
				NotAFact("it asks for a step"),
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define(
				"esc",
				"Escalates",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (esc, error) { return esc{h: h}, nil },
				),
				saveStep,
				behavior.Privileged("peek", peek).Arg("text", `[a-z]{0,8}`).Read(),
				tc.method,
			)

			got := behaviortest.Problems(b)

			s.Require().Len(got, len(tc.want))
			for i, want := range tc.want {
				s.Contains(got[i], want)
			}
		})
	}
}

func (s *FakeHostPublicTestSuite) TearDownSubTest() {
	behaviortest.ResetPrivilegedCollectors()
}
