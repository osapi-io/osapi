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

package behavior_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/secret"
)

type PrivilegedPublicTestSuite struct {
	suite.Suite
}

func TestPrivilegedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PrivilegedPublicTestSuite))
}

func (s *PrivilegedPublicTestSuite) TearDownSubTest() {
	behavior.ResetRootOnlyReads()
}

// signalIn is the input of a step that signals a process.
type signalIn struct {
	PID    int    `json:"pid"`
	Signal string `json:"signal"`
	Hash   string `json:"hash"`
	Body   []byte `json:"body"`
	hidden string
	Skip   string `json:"-"`
	Plain  string
}

// signal is a step function that answers with the PID.
func signal(
	_ context.Context,
	_ string,
	in signalIn,
) (int, error) {
	if in.Signal == "BOOM" {
		return 0, errors.New("boom")
	}

	return in.PID, nil
}

// signalStep is the step, with a check of each field.
func signalStep() *behavior.PrivilegedStep {
	return behavior.Privileged("signal", signal).
		Describe("Send a signal").
		Arg("pid", `[0-9]{1,10}`).
		Arg("signal", `[A-Z]{1,8}`).
		Refuses("KILL").
		Arg("hash", `[a-z]{0,8}`).Secret().
		Data("body", 4).
		Arg("Plain", `[a-z]{0,4}`).
		Writes("/run/x").Runs("kill").Bus("org.freedesktop.login1").Needs("CAP_KILL").
		RootEquivalent()
}

func (s *PrivilegedPublicTestSuite) TestDeclare() {
	step := signalStep()
	b := behavior.Define("process", "Processes", behavior.Node, onDebian, step,
		behavior.Write("update", set).Describe("Set"))
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the behavior declares the step, it finds it by its name",
			validateFunc: func() {
				s.Equal(step, b.PrivilegedStep("signal"))
				s.Nil(b.PrivilegedStep("other"))
			},
		},
		{
			name: "when the step is declared, it holds each refinement",
			validateFunc: func() {
				s.Equal("process", step.Behavior)
				s.Equal("Send a signal", step.Description)
				s.Equal([]string{"/run/x"}, step.WritePaths)
				s.Equal([]string{"kill"}, step.RunsPrograms)
				s.Equal([]string{"org.freedesktop.login1"}, step.BusNames)
				s.Equal([]string{"CAP_KILL"}, step.Caps)
				s.True(step.RootEq)
			},
		},
		{
			name: "when the step is named, its arguments run it through the broker",
			validateFunc: func() {
				s.Equal([]string{"agent", "privileged", "run", "process", "signal"},
					behavior.PrivilegedArgs("process", "signal"))
			},
		},
		{
			name: "when a platform has providers, StepsOn gives its steps",
			validateFunc: func() {
				s.Len(b.StepsOn(behavior.PlatformDebian), 1)
				s.Empty(b.StepsOn("fedora"))
				s.Len(b.StepsOn(""), 1)
			},
		},
		{
			name: "when Secret has no Arg before it, it does nothing",
			validateFunc: func() {
				s.Empty(behavior.Privileged("x", signal).Secret().Args)
			},
		},
		{
			name: "when the step sets its runtime",
			validateFunc: func() {
				s.Equal(
					time.Minute,
					behavior.Privileged("x", signal).MaxRuntime(time.Minute).Runtime,
				)
			},
		},
		{
			name: "when the step is a read",
			validateFunc: func() {
				s.True(behavior.Privileged("x", signal).Read().ReadOnly)
			},
		},
		{
			name: "when the step has no WritesOf, AllWrites is its Writes",
			validateFunc: func() {
				s.Equal([]string{"/run/x"}, step.AllWrites())
			},
		},
		{
			name: "when the step has WritesOf, AllWrites reads its paths at each call, after Writes",
			validateFunc: func() {
				late := []string{"/var/lib/a"}
				w := behavior.Privileged("x", signal).Writes("/run/x").
					WritesOf(func() []string { return late })
				s.Equal([]string{"/run/x", "/var/lib/a"}, w.AllWrites())
				late = []string{"/var/lib/b"}
				s.Equal([]string{"/run/x", "/var/lib/b"}, w.AllWrites())
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *PrivilegedPublicTestSuite) TestCheck() {
	step := behavior.Privileged("exec", func(context.Context, string, listIn) (int, error) {
		return 0, nil
	}).Arg("words", `[a-z]{1,4}`).Refuses("rm").Data("env", 8).Secret()
	tests := []struct {
		name    string
		in      listIn
		wantErr string
	}{
		{name: "when each element of a list matches", in: listIn{Words: []string{"ls", "cat"}}},
		{
			name:    "when an element of a list does not match",
			in:      listIn{Words: []string{"ls", "ABC"}},
			wantErr: "words",
		},
		{
			name:    "when an element of a list is refused",
			in:      listIn{Words: []string{"ls", "rm"}},
			wantErr: "refuses rm",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := step.Check(tc.in)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestDecode() {
	tests := []struct {
		name    string
		input   string
		want    any
		wantErr string
	}{
		{
			name:  "when the input is one value",
			input: `{"pid":42,"signal":"TERM"}`,
			want:  signalIn{PID: 42, Signal: "TERM"},
		},
		{
			name: "when the input has a field the step does not take", input: `{"pid":1,"x":1}`,
			wantErr: "unknown field",
		},
		{
			name: "when the input has two values", input: `{"pid":1}{"pid":2}`,
			wantErr: "more than one JSON value",
		},
		{
			name: "when the input is too long", input: strings.Repeat(" ", behavior.MaxStepInput+1),
			wantErr: "longer than",
		},
		{name: "when the input cannot be read", input: "", wantErr: "read the input"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var r interface{ Read([]byte) (int, error) } = strings.NewReader(tc.input)
			if tc.wantErr == "read the input" {
				r = failReader{}
			}
			got, err := signalStep().Decode(r)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
	_, err := signalStep().Decode(strings.NewReader("{"))
	s.ErrorContains(err, "decode the input")
}

// failReader fails each read.
type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("closed") }

func (s *PrivilegedPublicTestSuite) TestRun() {
	tests := []struct {
		name    string
		h       any
		in      any
		want    any
		wantErr string
	}{
		{
			name: "when each check passes, the step runs", h: "root",
			in: signalIn{PID: 42, Signal: "TERM", Body: []byte("ab")}, want: 42,
		},
		{
			name: "when the step fails", h: "root", in: signalIn{PID: 1, Signal: "BOOM"},
			wantErr: "boom",
		},
		{
			name: "when the host is not the type of the step", h: 1,
			in: signalIn{PID: 1, Signal: "TERM"}, wantErr: "takes a string, not a int",
		},
		{
			name: "when the input is another type", h: "root", in: 1,
			wantErr: "is a behavior_test.signalIn, not a int",
		},
		{
			name: "when a value does not match", h: "root", in: signalIn{PID: 1, Signal: "term"},
			wantErr: "signal: the value does not match",
		},
		{
			name: "when a value starts with -", h: "root", in: signalIn{PID: -1},
			wantErr: "pid: a value never starts with -",
		},
		{
			name:    "when a value holds ..",
			h:       "root",
			in:      signalIn{PID: 1, Signal: "TERM", Plain: "a..b"},
			wantErr: `Plain: a value never holds ".."`,
		},
		{
			name: "when a value is refused", h: "root", in: signalIn{PID: 1, Signal: "KILL"},
			wantErr: "signal: the step refuses KILL",
		},
		{
			name: "when data is too long", h: "root",
			in:      signalIn{PID: 1, Signal: "TERM", Body: []byte("abcde")},
			wantErr: "body: longer than 4 bytes",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := signalStep().Run(context.Background(), tc.h, tc.in)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
	noArg := behavior.Privileged("signal", signal).Arg("pid", `[0-9]+`)
	_, err := noArg.Run(context.Background(), "root", signalIn{PID: 1})
	s.ErrorContains(err, "has no Arg")
	badPattern := behavior.Privileged("signal", signal).Arg("pid", `(`).Arg("signal", "").
		Arg("hash", "").Data("body", 1).Arg("Plain", "")
	_, err = badPattern.Run(context.Background(), "root", signalIn{PID: 1})
	s.ErrorContains(err, "pid: error parsing regexp")
}

func (s *PrivilegedPublicTestSuite) TestRecord() {
	list := behavior.Privileged("exec", func(context.Context, string, listIn) (int, error) {
		return 0, nil
	}).Arg("words", `[a-z]{1,4}`).Data("env", 8).Secret()
	chmod := behavior.Privileged("chmod", func(context.Context, string, modeIn) (int, error) {
		return 0, nil
	}).Arg("mode", `[0-7]{4}`)
	argv := behavior.Privileged("run", func(context.Context, string, listIn) (int, error) {
		return 0, nil
	}).Data("words", 64).Data("env", 8)
	tests := []struct {
		name string
		step *behavior.PrivilegedStep
		in   any
		want map[string]string
	}{
		{
			name: "when the input has a secret, data and a field with no tag",
			step: signalStep(),
			in: signalIn{
				PID: 42, Signal: "TERM", Hash: "abc", Body: []byte("ab"), hidden: "not a field",
			},
			want: map[string]string{
				"pid": "42", "signal": "TERM", "hash": "(secret, 3 bytes)", "Plain": "",
				"body": "(2 bytes, sha256 " +
					"fb8e20fc2e4c3f248c60c39bd652f3c1347298bb977b8b4d5903b85055620603)",
			},
		},
		{
			name: "when a field is a list",
			step: list,
			in:   listIn{Words: []string{"ls", "cat"}, Env: []byte("A=1")},
			want: map[string]string{"words": "[ls, cat]", "env": "(secret, 3 bytes)"},
		},
		{
			name: "when a list is data, it is one digest of its JSON, not a digest of each item",
			step: argv,
			in:   listIn{Words: []string{"hi", "there"}, Env: []byte("A=1")},
			want: map[string]string{
				"words": "(14 bytes, sha256 " +
					"26f11752635611b723aa38ccecd776526391eecaa05ff6199d2a3c2bc80e5373)",
				"env": "(3 bytes, sha256 " +
					"f1d316d330440dea46d96ad43f6562ff9411c1b84700794dcd584f18146a18f6)",
			},
		},
		{
			name: "when a field is a mode, it is octal, as chmod takes it",
			step: chmod,
			in:   modeIn{Mode: 0o644},
			want: map[string]string{"mode": "0644"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.step.Record(tc.in))
		})
	}
}

// modeIn is the input of a step with the mode of a file.
type modeIn struct {
	Mode behavior.FileMode `json:"mode"`
}

// listIn is the input of a step with a list of words.
type listIn struct {
	Words []string `json:"words"`
	Env   []byte   `json:"env"`
}

// keysOut is the output of a read step, with only fields that hold no
// secret.
type keysOut struct {
	Keys []struct {
		Fingerprint string `json:"fingerprint"`
	} `json:"keys"`
}

// leakOut is the output of a read step with fields that can hold a secret.
type leakOut struct {
	Users []struct {
		PasswordHash string `json:"password_hash"`
	} `json:"users"`
	Value secret.Value `json:"value"`
}

func (s *PrivilegedPublicTestSuite) TestRootOnly() {
	tests := []struct {
		name string
		// rootOnly, when set, replaces RootOnlyReads.
		rootOnly []string
		path     string
		want     bool
	}{
		{name: "when the path is the shadow file", path: "/etc/shadow", want: true},
		{name: "when the path is the shadow file of the groups", path: "/etc/gshadow", want: true},
		{
			name: "when the path is a private host key of SSH",
			path: "/etc/ssh/ssh_host_ed25519_key",
			want: true,
		},
		{
			name: "when the path is a public host key of SSH",
			path: "/etc/ssh/ssh_host_ed25519_key.pub",
		},
		{name: "when the path is the home of root", path: "/root", want: true},
		{
			name: "when the path is under the home of root",
			path: "/root/.ssh/id_ed25519",
			want: true,
		},
		{name: "when the path is a backup of the shadow file", path: "/etc/shadow-", want: true},
		{name: "when the path is the rules of sudo", path: "/etc/sudoers", want: true},
		{
			name: "when the path is a file of the rules of sudo",
			path: "/etc/sudoers.d/ops",
			want: true,
		},
		{
			name: "when the path is a private key of TLS",
			path: "/etc/ssl/private/web.key",
			want: true,
		},
		{name: "when the path is a certificate of TLS", path: "/etc/ssl/certs/web.pem"},
		{name: "when the path only starts with /root", path: "/rootfs/etc"},
		{name: "when everyone can read the path", path: "/etc/passwd"},
		{
			name:     "when an entry does not parse, each path is refused",
			rootOnly: []string{"/etc/[bad"},
			path:     "/etc/passwd",
			want:     true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.rootOnly != nil {
				behavior.SetRootOnlyReads(tc.rootOnly)
			}
			s.Equal(tc.want, behavior.RootOnly(tc.path))
		})
	}
}

func (s *PrivilegedPublicTestSuite) TestProblems() {
	type mapIn struct {
		M map[string]string `json:"m"`
	}
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{name: "when each step keeps the rule", b: rootBehavior(signalStep())},
		{
			name: "when a field is a list",
			b: rootBehavior(behavior.Privileged(
				"exec",
				func(context.Context, string, listIn) (int, error) { return 0, nil },
			).WritesNothing().
				Arg("words", `[a-z]{1,4}`).Data("env", 8)),
		},
		{
			name: "when a read step returns fields that hold no secret",
			b: rootBehavior(behavior.Privileged("keys",
				func(context.Context, string, struct{}) (keysOut, error) { return keysOut{}, nil }).
				Read()),
		},
		{
			name: "when a read step writes and returns secrets",
			b: rootBehavior(behavior.Privileged("leak",
				func(context.Context, string, struct{}) (leakOut, error) { return leakOut{}, nil }).
				Writes("/x").Read()),
			want: []string{
				"the step leak: a read step writes nothing, so it has no Writes",
				"the step leak: the output.Users has the field PasswordHash, whose name says " +
					"that it holds a secret, which a read step never returns",
				"the step leak: the output.Value is a secret.Value, which a read step never returns",
			},
		},
		{
			name: "when two steps have one name, and a name is not a word",
			b: rootBehavior(
				signalStep(),
				signalStep(),
				behavior.Privileged("Bad_Name", signal).WritesNothing(),
			),
			want: []string{
				"the step signal is declared twice",
				"the step Bad_Name: the field Plain has no Arg, so root does not check it",
				"the step Bad_Name: the field body has no Arg, so root does not check it",
				"the step Bad_Name: the field hash has no Arg, so root does not check it",
				"the step Bad_Name: the field pid has no Arg, so root does not check it",
				"the step Bad_Name: the field signal has no Arg, so root does not check it",
				"the step Bad_Name: the name is not lowercase letters, digits and -, " +
					"starting with a letter",
			},
		},
		{
			name: "when a write step declares no writes, both, or a path that is not absolute",
			b: rootBehavior(
				behavior.Privileged("none", signal).Arg("pid", `[0-9]+`).Arg("signal", `TERM`).
					Arg("body", `x`).Arg("hash", `x`).Arg("Plain", `x`),
				behavior.Privileged("both", signal).Arg("pid", `[0-9]+`).Arg("signal", `TERM`).
					Arg("body", `x`).Arg("hash", `x`).Arg("Plain", `x`).
					Writes("/run/x").WritesNothing(),
				behavior.Privileged("rel", signal).Arg("pid", `[0-9]+`).Arg("signal", `TERM`).
					Arg("body", `x`).Arg("hash", `x`).Arg("Plain", `x`).Writes("run/x", "/[x"),
				behavior.Privileged("all", signal).Arg("pid", `[0-9]+`).Arg("signal", `TERM`).
					Arg("body", `x`).Arg("hash", `x`).Arg("Plain", `x`).
					Relaxes(behavior.ProtectSystem).RootEquivalent(),
			),
			want: []string{
				"the step none: it declares no writes; name each file that it writes itself " +
					"with .Writes(paths...), or declare .WritesNothing()",
				"the step both: it declares Writes and WritesNothing; keep one",
				`the step rel: it writes "run/x", which is not "*" or an absolute path.Match ` +
					`pattern`,
				`the step rel: it writes "/[x", which is not "*" or an absolute path.Match ` +
					`pattern`,
			},
		},
		{
			name: "when the input is not a struct",
			b: rootBehavior(
				behavior.Privileged("n", func(context.Context, string, int) (int, error) {
					return 0, nil
				}).WritesNothing(),
			),
			want: []string{"the step n: the input is a int, not a struct"},
		},
		{
			name: "when a field is a map, an Arg names no field, a pattern and a Refuses do not compile",
			b: rootBehavior(
				behavior.Privileged("m", func(context.Context, string, mapIn) (int, error) {
					return 0, nil
				}).WritesNothing().Arg("m", "(").Arg("x", "").Refuses("["),
			),
			want: []string{
				"the step m: the Arg m: error parsing regexp: missing closing ): `(`",
				"the step m: the Arg x names no field of the input",
				"the step m: the field M is a map[string]string; a field of a step is a " +
					"string, a list of strings, a bool or an integer",
				`the step m: the pattern "[" of Refuses: syntax error in pattern`,
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range behavior.ValidateBehavior(tc.b) {
				if p.Rule == behavior.RuleRoot {
					got = append(got, p.Message)
				}
			}
			s.Equal(tc.want, got)
		})
	}
}
