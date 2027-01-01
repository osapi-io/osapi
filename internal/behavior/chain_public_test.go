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
	"math"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ChainPublicTestSuite struct {
	suite.Suite
}

func (s *ChainPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *ChainPublicTestSuite) TestRecord() {
	b := top()

	s.Run("a call under Record adds its step, with its input and output", func() {
		root := &behavior.Step{Behavior: "other", Method: "create"}
		out, err := behavior.Call(behavior.Record(context.Background(), root), b, get,
			testProvider{prefix: "v-"}, getIn{Key: "k"})
		s.Require().NoError(err)
		s.Require().Len(root.Steps, 1)
		s.Equal("sysctl", root.Steps[0].Behavior)
		s.Equal("list", root.Steps[0].Method)
		s.Equal(getIn{Key: "k"}, root.Steps[0].Input)
		s.Equal(out, root.Steps[0].Output)
		s.Empty(root.Steps[0].Error)
	})

	s.Run("a failed call records its error, and no output", func() {
		root := &behavior.Step{}
		_, err := behavior.Call(behavior.Record(context.Background(), root), b, get,
			testProvider{}, getIn{Key: "boom"})
		s.Require().Error(err)
		s.Equal("boom", root.Steps[0].Error)
		s.Nil(root.Steps[0].Output)
	})

	s.Run("Wire gives the calls as a job's response carries them", func() {
		root := &behavior.Step{}
		ctx := behavior.Record(context.Background(), root)
		_, err := behavior.Call(ctx, b, get, testProvider{prefix: "v-"}, getIn{Key: "k"})
		s.Require().NoError(err)
		_, err = behavior.Call(ctx, b, get, testProvider{}, getIn{Key: "boom"})
		s.Require().Error(err)
		root.Steps[0].Steps = []*behavior.Step{
			{Behavior: "inner", Method: "update", Output: result{Changed: true}},
		}
		root.Steps[1].Output = "not an object"
		root.Steps = append(
			root.Steps,
			&behavior.Step{Behavior: "x", Method: "y", Output: make(chan int)},
		)

		wire := root.Wire()
		s.Require().Len(wire, 3)
		s.Equal("sysctl", wire[0].Behavior)
		s.Equal("list", wire[0].Method)
		s.Nil(wire[0].Changed)
		s.GreaterOrEqual(wire[0].DurationMS, int64(0))
		s.Require().Len(wire[0].Steps, 1)
		s.Require().NotNil(wire[0].Steps[0].Changed)
		s.True(*wire[0].Steps[0].Changed)
		s.Equal("boom", wire[1].Error)
		s.Nil(wire[1].Changed)
		s.Nil(wire[2].Changed)
		s.Nil((&behavior.Step{}).Wire())
	})

	s.Run("a call without Record records nothing", func() {
		_, err := behavior.Call(context.Background(), b, get, testProvider{}, getIn{Key: "k"})
		s.NoError(err)
	})

	s.Run("calls at the same time each add their step", func() {
		root := &behavior.Step{}
		ctx := behavior.Record(context.Background(), root)
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				_, err := behavior.Call(ctx, b, get, testProvider{}, getIn{Key: "k"})
				s.NoError(err)
			})
		}
		wg.Wait()
		s.Len(root.Steps, 20)
	})
}

type loginIn struct {
	User     string       `json:"user"`
	Password secret.Value `json:"password,omitempty"`
}

func (s *ChainPublicTestSuite) TestAddRootStep() {
	changed := true
	tests := []struct {
		name   string
		record bool
		step   behavior.RootStep
		want   []types.Step
	}{
		{
			name:   "when a step runs, the root step is its leaf",
			record: true,
			step: behavior.RootStep{
				Requester: "dns", Owner: "managedfile", Name: "write",
				Target: "/etc/netplan/60-osapi.yaml",
				Output: []byte(`{"changed":true}`),
			},
			want: []types.Step{{
				Behavior: "managedfile", Method: "write", Changed: &changed, Root: true,
				Requester: "dns", Target: "/etc/netplan/60-osapi.yaml",
			}},
		},
		{
			name:   "when the broker refuses, the root step failed",
			record: true,
			step: behavior.RootStep{
				Requester: "dns", Owner: "netplan", Name: "netplan", Target: "apply",
				Error: "refused",
			},
			want: []types.Step{{
				Behavior: "netplan", Method: "netplan", Error: "refused", Root: true,
				Requester: "dns", Target: "apply",
			}},
		},
		{
			name: "when no step runs, nothing is recorded",
			step: behavior.RootStep{Owner: "netplan", Name: "netplan"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			root := behavior.NewStep("dns", "update", nil)
			ctx := context.Background()
			if tc.record {
				ctx = behavior.Record(ctx, root)
			}
			behavior.AddRootStep(ctx, tc.step)
			s.Equal(tc.want, root.Wire())
		})
	}
}

func (s *ChainPublicTestSuite) TestRedact() {
	tests := []struct {
		name string
		in   any
		want any
	}{
		{
			name: "a secret is redacted",
			in:   loginIn{User: "ops", Password: "hunter2"},
			want: map[string]any{"user": "ops", "password": "[redacted]"},
		},
		{
			name: "an empty secret that the JSON leaves out stays out",
			in:   loginIn{User: "ops"},
			want: map[string]any{"user": "ops"},
		},
		{name: "a struct with no secret is unchanged", in: getIn{Key: "k"}, want: getIn{Key: "k"}},
		{name: "a value that is not a struct is unchanged", in: "text", want: "text"},
		{name: "nil is nil"},
		{
			name: "a value with a secret that JSON cannot encode records nothing",
			in: struct {
				Password secret.Value `json:"password"`
				Ratio    float64      `json:"ratio"`
			}{Password: "hunter2", Ratio: math.NaN()},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Redact(tc.in))
		})
	}
}

type keyIn struct {
	Key   secret.Value `json:"key"`
	Token secret.Value `json:"token"`
	Name  string       `json:"name"`
}

type fileIn struct {
	Path    string            `json:"path"`
	Content string            `json:"content"`
	Data    []byte            `json:"data"`
	Env     map[string]string `json:"env"`
	Any     any               `json:"any"`
	Nested  *struct {
		Lines []string `json:"lines"`
	} `json:"nested"`
	Kept   secret.Value `json:"kept"`
	hidden string
}

func (s *ChainPublicTestSuite) TestSecretLeaks() {
	parent := behavior.NewStep("certificate", "create", keyIn{
		Key: "PRIVATE-KEY", Token: "secret://default/token", Name: "web",
	})
	s.Equal(map[string]any{"key": "[redacted]", "token": "secret://default/token", "name": "web"},
		parent.Input)

	tests := []struct {
		name  string
		child any
		want  []string
	}{
		{
			name: "when the child gets the secret in a secret.Value, nothing leaks",
			child: fileIn{
				Path: "/etc/key", Kept: "PRIVATE-KEY", Content: "secret://default/token",
				hidden: "PRIVATE-KEY",
			},
		},
		{
			name: "when the child gets the secret in a field of another type, it leaks",
			child: fileIn{
				Content: "-----BEGIN-----\nPRIVATE-KEY\n",
				Data:    []byte("PRIVATE-KEY"),
				Env:     map[string]string{"KEY": "PRIVATE-KEY"},
				Any:     "PRIVATE-KEY",
				Nested: &struct {
					Lines []string `json:"lines"`
				}{Lines: []string{"PRIVATE-KEY"}},
			},
			want: []string{
				"certificate create gives its secret key to managedfile update field content, which is not a secret.Value",
				"certificate create gives its secret key to managedfile update field data, which is not a secret.Value",
				"certificate create gives its secret key to managedfile update field env.KEY, which is not a secret.Value",
				"certificate create gives its secret key to managedfile update field any, which is not a secret.Value",
				"certificate create gives its secret key to managedfile update field nested.lines, which is not a secret.Value",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			child := behavior.NewStep("managedfile", "update", tc.child)
			s.Equal(tc.want, behavior.SecretLeaks(parent, child))
		})
	}
	s.Empty(behavior.SecretLeaks(behavior.NewStep("a", "b", nil), behavior.NewStep("c", "d", nil)))
}

func (s *ChainPublicTestSuite) TestChainProblems() {
	missing := behavior.Define("missing", "x", behavior.Node)
	behavior.Register(behavior.Define("orphan", "x", behavior.Node, behavior.Internal))
	// A local behavior has no behavior that requires it, and no problem.
	behavior.Register(behavior.Define("setup", "x", behavior.Node, behavior.Local))
	behavior.Register(behavior.Define("user", "x", behavior.Node, behavior.Requires(missing),
		behavior.Writes("relative")))

	rules := map[string]bool{}
	for _, p := range behavior.ChainProblems() {
		rules[p.Rule] = true
	}
	for _, p := range behavior.ChainProblems() {
		s.NotEqual("setup", p.Behavior)
	}
	s.Equal(map[string]bool{behavior.RuleRequires: true, behavior.RuleInternal: true}, rules)
	for _, p := range behavior.ChainProblems() {
		s.Equal(behavior.ChainChecks.Fix(p.Rule), p.Fix)
	}
}

func (s *ChainPublicTestSuite) TestRunChainChecks() {
	rules := map[string]bool{}
	for _, c := range behavior.RunChainChecks() {
		rules[c.Rule] = true
	}
	tests := []struct {
		name         string
		rule         string
		validateFunc func(in bool)
	}{
		{
			name:         "when a provider calls a behavior, the run shows it",
			rule:         behavior.RuleCalled,
			validateFunc: func(in bool) { s.True(in) },
		},
		{
			name:         "when an example calls each required behavior, the run shows it",
			rule:         behavior.RuleUsed,
			validateFunc: func(in bool) { s.True(in) },
		},
		{
			name:         "when a call gives a secret, the run shows it",
			rule:         behavior.RuleSecret,
			validateFunc: func(in bool) { s.True(in) },
		},
		{
			name:         "when a call fails in an example that succeeds, the run shows it",
			rule:         behavior.RuleAnswer,
			validateFunc: func(in bool) { s.True(in) },
		},
		{
			name:         "when a required behavior is not registered, the build shows it",
			rule:         behavior.RuleRequires,
			validateFunc: func(in bool) { s.False(in) },
		},
		{
			name:         "when no behavior requires an internal one, the build shows it",
			rule:         behavior.RuleInternal,
			validateFunc: func(in bool) { s.False(in) },
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(rules[tt.rule])
		})
	}
}

func (s *ChainPublicTestSuite) TestTree() {
	files := behavior.Define("files", "x")
	netcfg := behavior.Define("netcfg", "x", behavior.Requires(files))
	disk := behavior.Define("disk", "x")
	tests := []struct {
		name string
		b    *behavior.Behavior
		want string
	}{
		{name: "a behavior that requires nothing is its name", b: files, want: "files"},
		{
			name: "a chain is one line",
			b:    behavior.Define("dns", "x", behavior.Requires(netcfg)),
			want: "dns → netcfg → files",
		},
		{
			name: "two requirements are in parentheses",
			b:    behavior.Define("status", "x", behavior.Requires(disk, netcfg)),
			want: "status → (disk, netcfg → files)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Tree(tc.b))
		})
	}
}

func (s *ChainPublicTestSuite) TestRequires() {
	files := behavior.Define("files", "x")
	state := behavior.Define("state", "x")
	tests := []struct {
		name string
		opts []behavior.Option
		want []*behavior.Behavior
	}{
		{
			name: "each Requires adds to the list, in order",
			opts: []behavior.Option{behavior.Requires(files), behavior.Requires(state)},
			want: []*behavior.Behavior{files, state},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Define("sysctl", "x", tc.opts...).Requires)
		})
	}
}

func (s *ChainPublicTestSuite) TestChildSpans() {
	tests := []struct {
		name string
		b    func() *behavior.Behavior
		want []string
	}{
		{
			name: "when it declares nothing, there are none",
			b:    func() *behavior.Behavior { return behavior.Define("motd", "x") },
		},
		{
			name: "when it requires a behavior, each declaration of the two counts once",
			b: func() *behavior.Behavior {
				files := behavior.Define(
					"files",
					"x",
					behavior.Internal,
					behavior.Root("chown", "root", "/etc/x").
						RootEquivalent(),
					behavior.Runs("stat"),
					behavior.Writes("*"),
					behavior.KeepsState,
				)

				return behavior.Define(
					"sysctl",
					"x",
					behavior.Requires(files, files),
					behavior.Root("sysctl", "--system").
						RootEquivalent(),
					behavior.Runs("stat"),
					behavior.Writes("/etc/sysctl.d/osapi-*.conf"),
				)
			},
			want: []string{
				"behavior.files.<method>",
				"exec sysctl", "exec stat", "exec chown",
				"file.write", "file.remove", "file.chmod",
				"kv.get", "kv.put",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.ChildSpans(tc.b()))
		})
	}
}

func (s *ChainPublicTestSuite) TestWrites() {
	tests := []struct {
		name string
		opts []behavior.Option
		want []string
	}{
		{
			name: "each Writes adds a path, in order",
			opts: []behavior.Option{behavior.Writes("/etc/a"), behavior.Writes("/etc/b")},
			want: []string{"/etc/a", "/etc/b"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Define("conf", "x", tc.opts...).Writes)
		})
	}
}

func (s *ChainPublicTestSuite) TestKeepsState() {
	tests := []struct {
		name string
		opts []behavior.Option
		want bool
	}{
		{
			name: "a behavior with KeepsState keeps state",
			opts: []behavior.Option{behavior.KeepsState},
			want: true,
		},
		{name: "a behavior with no option keeps no state"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Define("files", "x", tc.opts...).KeepsState)
		})
	}
}

func (s *ChainPublicTestSuite) TestFunc() {
	tests := []struct {
		name string
		m    *behavior.Method
		want string
	}{
		{
			name: "a method names its function with its package",
			m:    behavior.Read("get", get),
			want: "github.com/osapi-io/osapi/internal/behavior_test.get",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define("sysctl", "x", tc.m)
			s.Equal(tc.want, b.Methods[0].Func())
		})
	}
}

func (s *ChainPublicTestSuite) TestInternal() {
	tests := []struct {
		name         string
		opts         []behavior.Option
		wantInternal bool
		wantLocal    bool
	}{
		{
			name:         "an internal behavior",
			opts:         []behavior.Option{behavior.Internal},
			wantInternal: true,
		},
		{name: "a behavior with no option is served"},
		{
			name:         "a local behavior is internal too",
			opts:         []behavior.Option{behavior.Local},
			wantInternal: true,
			wantLocal:    true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define("setup", "x", tc.opts...)
			s.Equal(tc.wantInternal, b.Internal)
			s.Equal(tc.wantLocal, b.Local)
		})
	}
}

func (s *ChainPublicTestSuite) TestRequiredBy() {
	tests := []struct {
		name  string
		setup func() *behavior.Behavior
		want  []string
	}{
		{
			name: "when behaviors require it, each is listed once",
			setup: func() *behavior.Behavior {
				files := behavior.Register(behavior.Define("files", "x"))
				behavior.Register(behavior.Define("sysctl", "x", behavior.Requires(files, files)))
				behavior.Register(behavior.Define("cron", "x", behavior.Requires(files)))
				behavior.Register(behavior.Define("dns", "x"))

				return files
			},
			want: []string{"cron", "sysctl"},
		},
		{
			name: "when nothing requires it",
			setup: func() *behavior.Behavior {
				return behavior.Register(behavior.Define("files", "x"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Reset()
			b := tc.setup()

			var got []string
			for _, r := range behavior.RequiredBy(b) {
				got = append(got, r.Name)
			}
			s.Equal(tc.want, got)
		})
	}
}

func TestChainPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ChainPublicTestSuite))
}
