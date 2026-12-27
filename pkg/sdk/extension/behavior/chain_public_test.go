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
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ChainPublicTestSuite struct {
	suite.Suite
}

func (s *ChainPublicTestSuite) SetupTest() {
	internalbehavior.Reset()
}

func (s *ChainPublicTestSuite) TearDownTest() {
	internalbehavior.Reset()
}

// messages are the rules and the messages of the problems of acme.options.
func messages(
	problems []internalbehavior.Problem,
) []string {
	var out []string
	for _, p := range problems {
		if p.Behavior == "acme.options" {
			out = append(out, p.Rule+": "+p.Message)
		}
	}

	return out
}

// base is a behavior that another one requires.
func base() *behavior.Behavior {
	return behavior.Register(behavior.Define("acme.base", "x",
		behavior.Node,
		behavior.Internal,
		behavior.Platform(behavior.PlatformLinux, newGreeter),
		behavior.Read("get", greet),
	))
}

func (s *ChainPublicTestSuite) TestLookup() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when osapi has the behavior, it is the behavior",
			validateFunc: func() {
				base()
				b := behavior.Lookup("acme.base")
				s.Equal("acme.base", b.Name())
				out, err := behavior.Call(context.Background(), b, greet, &greeter{}, greetIn{})
				s.Require().NoError(err)
				s.Equal(greetOut{}, out)
			},
		},
		{
			name: "when the behavior registers after the lookup, the start resolves it",
			validateFunc: func() {
				b := behavior.Lookup("acme.base")
				top := behavior.Register(behavior.Define("acme.top", "x",
					behavior.Node, behavior.Requires(b), behavior.Under(b)))
				base()
				s.NoError(wiring.Take())
				def := internalbehavior.Lookup(top.Name())
				s.Same(internalbehavior.Lookup("acme.base"), def.Requires[0])
				s.Same(internalbehavior.Lookup("acme.base"), def.Parent)
				_, err := behavior.Call(context.Background(), b, greet, &greeter{}, greetIn{})
				s.NoError(err)
			},
		},
		{
			name: "when no package registers the behavior, the start stops with an error",
			validateFunc: func() {
				b := behavior.Lookup("acme.none")
				behavior.Register(behavior.Define("acme.top", "x",
					behavior.Node, behavior.Requires(b), behavior.Of(b)))
				err := wiring.Take()
				s.ErrorContains(err, `behavior "acme.top" requires "acme.none", which no package `+
					`of this binary registers: build the binary with the extension of "acme.none"`)
				s.ErrorContains(err, `behavior "acme.top" is under "acme.none"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			internalbehavior.Reset()
			defer internalbehavior.Reset()
			//nolint:errcheck // it clears the mistakes of an earlier test
			_ = wiring.Take()
			tc.validateFunc()
		})
	}
}

func (s *ChainPublicTestSuite) TestChain() {
	tests := []struct {
		name         string
		opts         func(b *behavior.Behavior) []behavior.Option
		validateFunc func(def *internalbehavior.Behavior)
	}{
		{
			name: "when a behavior requires another and uses its steps and calls",
			opts: func(b *behavior.Behavior) []behavior.Option {
				return []behavior.Option{
					behavior.Requires(b),
					behavior.UsesSteps(b, "write"),
					behavior.UsesCalls(b, "apply"),
				}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Require().Len(def.Requires, 1)
				s.Equal("acme.base", def.Requires[0].Name)
				s.Equal([]internalbehavior.Use{
					{Owner: "acme.base", Steps: []string{"write"}},
					{Owner: "acme.base", Calls: []string{"apply"}},
				}, def.Uses)
			},
		},
		{
			name: "when a behavior is of an item of another",
			opts: func(b *behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Of(b)}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal("acme.base", def.Parent.Name)
				s.False(def.UnderCollection)
			},
		},
		{
			name: "when a behavior is under the collection of another",
			opts: func(b *behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Under(b)}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal("acme.base", def.Parent.Name)
				s.True(def.UnderCollection)
			},
		},
		{
			name: "when a behavior requires a nil behavior, validate reports it",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Requires(nil)}
			},
			validateFunc: func(_ *internalbehavior.Behavior) {
				s.Contains(messages(internalbehavior.ChainProblems()),
					"requires: requires <nil>, which is not registered")
			},
		},
		{
			name: "when a behavior is under a nil behavior, validate reports it",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Under(nil)}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Contains(messages(internalbehavior.ValidateBehavior(def)),
					"parent: its parent <nil> is not registered")
			},
		},
		{
			name: "when a behavior is of, or uses, a nil behavior, nothing panics",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{
					behavior.Of(nil),
					behavior.UsesSteps(nil, "write"),
					behavior.UsesCalls(nil, "apply"),
				}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Equal("<nil>", def.Parent.Name)
				s.Equal([]internalbehavior.Use{
					{Owner: "<nil>", Steps: []string{"write"}},
					{Owner: "<nil>", Calls: []string{"apply"}},
				}, def.Uses)
				s.NotEmpty(internalbehavior.ValidateBehavior(def))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Reset()
			tc.validateFunc(defOf(tc.opts(base())...))
		})
	}
}

func (s *ChainPublicTestSuite) TestCall() {
	tests := []struct {
		name         string
		validateFunc func(b *behavior.Behavior)
	}{
		{
			name: "when a provider calls a method of a required behavior, the method runs",
			validateFunc: func(b *behavior.Behavior) {
				out, err := behavior.Call(context.Background(), b, greet, &greeter{}, greetIn{})
				s.Require().NoError(err)
				s.Equal(greetOut{}, out)
			},
		},
		{
			name: "when the builder reads the provider of a required behavior",
			validateFunc: func(b *behavior.Behavior) {
				g := &greeter{}
				h := behavior.Host{Required: map[string]any{"acme.base": g}}
				s.Same(g, behavior.Require[*greeter](h, b))
				s.Nil(behavior.Require[*greeter](behavior.Host{}, b))
			},
		},
		{
			name: "when a reconciler allows a method of the behavior, it is the permission of the behavior",
			validateFunc: func(b *behavior.Behavior) {
				s.Equal(types.Permission("acme.base:write"), b.Permission(types.VerbWrite))
			},
		},
		{
			name: "when the behavior is nil, an error and no provider",
			validateFunc: func(*behavior.Behavior) {
				var missing *behavior.Behavior
				s.Equal("<nil>", missing.Name())
				_, err := behavior.Call(context.Background(), missing, greet, &greeter{}, greetIn{})
				s.ErrorContains(err, "is not a method of behavior <nil>")
				s.Nil(behavior.Require[*greeter](behavior.Host{}, missing))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Reset()
			tc.validateFunc(base())
		})
	}
}

// TestExtensionChain: a behavior of one extension requires and calls a
// behavior of another extension, which it names by its name, and which
// registers after it, as the package of a later import path does.
func (s *ChainPublicTestSuite) TestExtensionChain() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when acme.a calls acme.b, the record of the job has the call of acme.b",
			validateFunc: func() {
				parent := internalbehavior.NewStep("acme.a", "get", greetIn{})
				ctx := internalbehavior.Record(context.Background(), parent)
				_, err := behavior.Call(ctx, behavior.Lookup("acme.b"), greet, &greeter{},
					greetIn{})
				s.Require().NoError(err)
				s.Require().Len(parent.Steps, 1)
				s.Equal("acme.b", parent.Steps[0].Behavior)
				s.Equal("get", parent.Steps[0].Method)
			},
		},
		{
			name: "when the agent builds acme.a, the builder gets the provider of acme.b",
			validateFunc: func() {
				p, err := behavior.Build(behavior.Lookup("acme.a"),
					behavior.Host{Platform: behavior.PlatformLinux})
				s.Require().NoError(err)
				s.IsType(&greeter{}, p.(*greeter).host.Required["acme.b"])
			},
		},
		{
			name: "when acme.a is enabled, the broker grants acme.b and only the step that acme.a uses",
			validateFunc: func() {
				s.Equal(map[string]bool{"acme.a": true, "acme.b": true},
					internalbehavior.Granted([]string{"acme.a"}))
				granted := internalbehavior.Lookup("acme.a").
					GrantedSteps(internalbehavior.PlatformLinux)
				steps := make([]string, 0, len(granted))
				for _, g := range granted {
					steps = append(steps, g.Owner+" "+g.Step.Name)
				}
				s.Equal([]string{"acme.b write"}, steps)
			},
		},
		{
			name: "when the policy of the agent is made, it has what acme.b declares",
			validateFunc: func() {
				rules := securitypolicy.Model(internalbehavior.All(), nil, securitypolicy.Agent{},
					internalbehavior.PlatformDebian)
				s.Contains(rules, securitypolicy.Rule{
					Access: securitypolicy.Run, Target: "hello", From: "behavior acme.b",
				})
				s.Contains(rules, securitypolicy.Rule{
					Access: securitypolicy.Read, Target: "/etc/acme/hello.conf",
					From: "behavior acme.b",
				})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			internalbehavior.Reset()
			defer internalbehavior.Reset()
			//nolint:errcheck // it clears the mistakes of an earlier test
			_ = wiring.Take()
			b := behavior.Lookup("acme.b")
			behavior.Register(behavior.Define("acme.a", "x",
				behavior.Node,
				behavior.Requires(b),
				behavior.UsesSteps(b, "write"),
				behavior.Platform(behavior.PlatformLinux, newGreeter),
				behavior.Read("get", greet),
			))
			behavior.Register(behavior.Define("acme.b", "x",
				behavior.Node,
				behavior.Internal,
				behavior.Runs("hello"),
				behavior.ReadsFiles("/etc/acme/hello.conf"),
				behavior.Writes("/etc/acme/*"),
				behavior.Privileged("write", write).
					Arg("name", `[a-z]+`).Arg("mode", `[0-7]{4}`).Data("content", 64),
				behavior.Privileged("remove", write).
					Arg("name", `[a-z]+`).Arg("mode", `[0-7]{4}`).Data("content", 64),
				behavior.Platform(behavior.PlatformLinux, newGreeter),
				behavior.Read("get", greet),
			))
			s.Require().NoError(wiring.Take())
			tc.validateFunc()
		})
	}
}

func TestChainPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ChainPublicTestSuite))
}
