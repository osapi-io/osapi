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
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/secret"
)

type echoIn struct {
	Text string `json:"text"`
}

type echoOut struct {
	Text string `json:"text"`
}

type echoP struct{}

func echoGet(
	_ context.Context,
	_ echoP,
	in echoIn,
) (echoOut, error) {
	if in.Text == "fail" {
		return echoOut{}, errors.New("refused")
	}

	return echoOut(in), nil
}

// echo is a building block that answers with its input.
var echo = behavior.Define("echo", "Answers with its input", behavior.Node, behavior.Internal,
	behavior.Platform("debian", func(host.Host) (echoP, error) { return echoP{}, nil }),
	behavior.Read("get", echoGet),
)

// callerP calls echo, or does not, as its behavior's test needs.
type callerP struct{ calls bool }

func callerGet(
	ctx context.Context,
	p callerP,
	in echoIn,
) (echoOut, error) {
	if !p.calls {
		return echoOut(in), nil
	}

	return behavior.Call(ctx, echo, echoGet, echoP{}, in)
}

// keyIn has a secret, which leakyGet gives to echo as its text.
type keyIn struct {
	Key secret.Value `json:"key"`
}

func leakyGet(
	ctx context.Context,
	p echoP,
	in keyIn,
) (echoOut, error) {
	return behavior.Call(ctx, echo, echoGet, p, echoIn{Text: in.Key.Reveal()})
}

// lenientGet reads "fail" through echo and answers its failure as "none":
// an error used as an answer.
func lenientGet(
	ctx context.Context,
	p echoP,
	_ echoIn,
) (echoOut, error) {
	if _, err := behavior.Call(ctx, echo, echoGet, p, echoIn{Text: "fail"}); err != nil {
		return echoOut{Text: "none"}, nil
	}

	return echoOut{}, nil
}

func caller(
	name string,
	calls bool,
	opts ...behavior.Option,
) *behavior.Behavior {
	return behavior.Define(name, "Calls echo", append([]behavior.Option{
		behavior.Node,
		behavior.Platform(
			"debian",
			func(host.Host) (callerP, error) { return callerP{calls: calls}, nil },
		),
		behavior.Read("get", callerGet).
			Example("A text", echoIn{Text: "hi"}, echoOut{Text: "hi"}).
			Example("Not on this platform", echoIn{Text: "suse"}, echoOut{Text: "suse"},
				behavior.OnPlatform(behavior.PlatformSUSE)).
			Example("An example the fake host cannot set up", echoIn{Text: "x"}, echoOut{Text: "x"},
				behavior.After(42)),
	}, opts...)...)
}

type ChainPublicTestSuite struct {
	suite.Suite
}

func (s *ChainPublicTestSuite) SetupTest() {
	behavior.Reset()
	behavior.Register(echo)
}

func (s *ChainPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *ChainPublicTestSuite) TestChains() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "only the example that runs on a platform it serves, and that sets up, runs, with its call",
			validateFunc: func() {
				b := behavior.Register(caller("user", true, behavior.Requires(echo)))

				runs := behaviortest.Chains(b)

				s.Require().
					Len(runs, 1)
				s.Equal("get", runs[0].Method)
				s.Equal("A text", runs[0].Example)
				s.Equal(behavior.PlatformDebian, runs[0].Platform)
				root := runs[0].Root
				s.Equal("user", root.Behavior)
				s.Equal(echoIn{Text: "hi"}, root.Input)
				s.Equal(echoOut{Text: "hi"}, root.Output)
				s.Require().Len(root.Steps, 1)
				s.Equal("echo", root.Steps[0].Behavior)
				s.Equal("get", root.Steps[0].Method)
				s.Empty(behaviortest.ChainProblems(b))
			},
		},
		{
			// A run of the examples runs on no host, so it makes no span, also
			// for the calls that it makes.
			name: "a run records the call and no span",
			validateFunc: func() {
				spans := tracetest.NewSpanRecorder()
				prev := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
				)
				defer otel.SetTracerProvider(prev)
				b := behavior.Register(caller("user", true, behavior.Requires(echo)))

				runs := behaviortest.Chains(b)

				s.Require().Len(runs, 1)
				s.Require().Len(runs[0].Root.Steps, 1)
				s.Empty(spans.Ended())
			},
		},
		{
			name: "a call that fails is the error of the run and of its step",
			validateFunc: func() {
				b := behavior.Register(behavior.Define(
					"user",
					"Calls echo",
					behavior.Node,
					behavior.Requires(echo),
					behavior.Platform(
						"debian",
						func(host.Host) (callerP, error) { return callerP{calls: true}, nil },
					),
					behavior.Read("get", callerGet).
						Example("A refused text", echoIn{Text: "fail"}, echoOut{}),
				))

				runs := behaviortest.Chains(b)

				s.Require().Len(runs, 1)
				s.Equal("refused", runs[0].Root.Error)
				s.Nil(runs[0].Root.Output)
				s.Equal("refused", runs[0].Root.Steps[0].Error)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ChainPublicTestSuite) TestChainProblems() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		// known are the known cases of the answer rule for the row.
		known map[string]string
		want  []behavior.Problem
	}{
		{
			name: "when a requirement is never called, it is the used rule",
			b:    caller("unused", false, behavior.Requires(echo)),
			want: []behavior.Problem{{
				Behavior: "unused", Rule: behavior.RuleUsed,
				Message: "unused requires echo, and no example calls it",
				Fix:     behavior.ChainChecks.Fix(behavior.RuleUsed),
			}},
		},
		{
			name: "when a call gives a secret to a field that is not a secret, it is the secret rule",
			b: behavior.Define("leaky", "Gives its key to echo", behavior.Node,
				behavior.Requires(echo),
				behavior.Platform("debian", func(host.Host) (echoP, error) { return echoP{}, nil }),
				behavior.Read("get", leakyGet).
					Example("A key", keyIn{Key: "PRIVATE-KEY"}, echoOut{Text: "PRIVATE-KEY"}),
			),
			want: []behavior.Problem{
				{
					Behavior: "leaky",
					Method:   "get",
					Rule:     behavior.RuleSecret,
					Message:  `example "A key": leaky get gives its secret key to echo get field text, which is not a secret.Value`,
					Fix:      behavior.ChainChecks.Fix(behavior.RuleSecret),
				},
			},
		},
		{
			name: "when a call fails in an example that succeeds, it is the answer rule",
			b: behavior.Define("lenient", "Answers a failure of echo", behavior.Node,
				behavior.Requires(echo),
				behavior.Platform("debian", func(host.Host) (echoP, error) { return echoP{}, nil }),
				behavior.Read("get", lenientGet).
					Example("No text", echoIn{}, echoOut{Text: "none"}),
			),
			want: []behavior.Problem{{
				Behavior: "lenient",
				Method:   "get",
				Rule:     behavior.RuleAnswer,
				Message: `example "No text": lenient get calls echo get, which fails with ` +
					`"refused", and the example succeeds`,
				Fix: behavior.ChainChecks.Fix(behavior.RuleAnswer),
			}},
		},
		{
			name: "when a known case of the answer rule occurs, it is not a problem",
			b: behavior.Define("lenient", "Answers a failure of echo", behavior.Node,
				behavior.Requires(echo),
				behavior.Platform("debian", func(host.Host) (echoP, error) { return echoP{}, nil }),
				behavior.Read("get", lenientGet).
					Example("No text", echoIn{}, echoOut{Text: "none"}),
			),
			known: map[string]string{"lenient get → echo get: refused": "osapi-io/osapi#1"},
		},
		{
			name:  "when a known case of the answer rule no longer occurs, it is a problem",
			b:     caller("user", true, behavior.Requires(echo)),
			known: map[string]string{"user get → echo get: refused": "osapi-io/osapi#1"},
			want: []behavior.Problem{{
				Behavior: "user", Rule: behavior.RuleAnswer,
				Message: "user get → echo get: refused is a known case of the answer rule " +
					"(osapi-io/osapi#1), and no example makes it now",
				Fix: "Remove it from knownAnswers in internal/behavior/behaviortest/chain.go.",
			}},
		},
		{
			name: "when a call goes to a behavior that is not required, it is the called rule",
			b:    caller("rogue", true),
			want: []behavior.Problem{{
				Behavior: "rogue", Method: "get", Rule: behavior.RuleCalled,
				Message: `example "A text": rogue get calls echo get, which rogue does not require`,
				Fix:     behavior.ChainChecks.Fix(behavior.RuleCalled),
			}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Register(tc.b)
			if tc.known != nil {
				defer behaviortest.SetKnownAnswers(tc.known)()
			}
			s.Equal(tc.want, behaviortest.ChainProblems(tc.b))
		})
	}

	s.Run("Run fails the tests on each one, with its fix", func() {
		b := behavior.Register(caller("lazy", false, behavior.Requires(echo)))
		r := &recorder{}
		behaviortest.Run(r, b)
		s.Contains(r.errs, "lazy requires echo, and no example calls it. Fix: "+
			behavior.ChainChecks.Fix(behavior.RuleUsed))
	})
}

func TestChainPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ChainPublicTestSuite))
}
