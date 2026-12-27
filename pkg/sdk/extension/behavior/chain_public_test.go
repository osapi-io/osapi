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
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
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
		lookup       string
		validateFunc func(b *behavior.Behavior)
	}{
		{
			name:   "when osapi has the behavior, it is the behavior",
			lookup: "acme.base",
			validateFunc: func(b *behavior.Behavior) {
				s.Require().NotNil(b)
				s.Equal("acme.base", b.Name())
			},
		},
		{
			name:   "when osapi does not have the behavior, nil",
			lookup: "acme.none",
			validateFunc: func(b *behavior.Behavior) {
				s.Nil(b)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			base()
			defer internalbehavior.Reset()
			tc.validateFunc(behavior.Lookup(tc.lookup))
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
			name: "when a behavior requires one that osapi does not have, validate reports it",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Requires(behavior.Lookup("acme.none"))}
			},
			validateFunc: func(_ *internalbehavior.Behavior) {
				s.Contains(messages(internalbehavior.ChainProblems()),
					"requires: requires <nil>, which is not registered")
			},
		},
		{
			name: "when a behavior is under one that osapi does not have, validate reports it",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{behavior.Under(behavior.Lookup("acme.none"))}
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Contains(messages(internalbehavior.ValidateBehavior(def)),
					"parent: its parent <nil> is not registered")
			},
		},
		{
			name: "when a behavior is of, or uses, one that osapi does not have, nothing panics",
			opts: func(*behavior.Behavior) []behavior.Option {
				return []behavior.Option{
					behavior.Of(behavior.Lookup("acme.none")),
					behavior.UsesSteps(behavior.Lookup("acme.none"), "write"),
					behavior.UsesCalls(behavior.Lookup("acme.none"), "apply"),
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
			name: "when the behavior is one that osapi does not have, an error and no provider",
			validateFunc: func(*behavior.Behavior) {
				missing := behavior.Lookup("acme.none")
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

func TestChainPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ChainPublicTestSuite))
}
