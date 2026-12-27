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

package extensiontest_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ExtensiontestPublicTestSuite struct {
	suite.Suite
}

type (
	reader  struct{}
	readIn  struct{}
	readOut struct {
		Text string `json:"text"`
	}
)

func read(
	_ context.Context,
	_ reader,
	_ readIn,
) (readOut, error) {
	return readOut{Text: "hello"}, nil
}

func newReader(
	_ behavior.Host,
) (reader, error) {
	return reader{}, nil
}

// define registers a behavior named name, whose one example wants want.
func define(
	name string,
	doc string,
	want string,
) *behavior.Behavior {
	return behavior.Register(behavior.Define(name, doc,
		behavior.Node,
		behavior.Area(types.AreaConfig),
		behavior.Platform(behavior.PlatformLinux, newReader),
		behavior.Read("get", read).
			Describe("Get the greeting").
			Example("The greeting", readIn{}, readOut{Text: want}),
	))
}

// recorder is a testing.TB that keeps each failure.
type recorder struct {
	testing.TB

	errs  []string
	fatal string
}

func (r *recorder) Helper() {}

func (r *recorder) Error(
	args ...any,
) {
	r.errs = append(r.errs, args[0].(string))
}

func (r *recorder) Fatal(
	args ...any,
) {
	r.fatal = args[0].(string)
}

func (s *ExtensiontestPublicTestSuite) SetupTest() {
	internalbehavior.Reset()
}

func (s *ExtensiontestPublicTestSuite) TearDownTest() {
	internalbehavior.Reset()
	s.NoError(wiring.Take())
}

// TearDownSubTest empties the registry after each case, so that a behavior
// that requires a missing one does not stay for the next case.
func (s *ExtensiontestPublicTestSuite) TearDownSubTest() {
	internalbehavior.Reset()
}

func (s *ExtensiontestPublicTestSuite) TestCheck() {
	tests := []struct {
		name         string
		b            func() *behavior.Behavior
		validateFunc func(r *recorder)
	}{
		{
			name: "when the behavior is valid and its example holds",
			b:    func() *behavior.Behavior { return define("acme.good", "The greeting", "hello") },
			validateFunc: func(r *recorder) {
				s.Empty(r.errs)
				s.Empty(r.fatal)
			},
		},
		{
			name: "when the behavior is not registered",
			b:    func() *behavior.Behavior { return behavior.Define("acme.lost", "x") },
			validateFunc: func(r *recorder) {
				s.Equal("acme.lost is not registered: define it with behavior.Register "+
					"in a package variable", r.fatal)
			},
		},
		{
			name: "when the definition breaks a rule and the example does not hold",
			b:    func() *behavior.Behavior { return define("acme.bad", "", "bye") },
			validateFunc: func(r *recorder) {
				s.Require().Len(r.errs, 2)
				s.True(strings.HasPrefix(r.errs[0], "acme.bad: doc: "))
				s.Contains(r.errs[0], ". Fix: ")
				s.Contains(r.errs[1], "acme.bad get on linux")
			},
		},
		{
			name: "when the behavior requires a behavior that no package registers",
			b: func() *behavior.Behavior {
				return behavior.Register(behavior.Define("acme.top", "x",
					behavior.Node, behavior.Requires(behavior.Lookup("acme.none"))))
			},
			validateFunc: func(r *recorder) {
				s.Contains(r.fatal, `behavior "acme.top" requires "acme.none"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := &recorder{TB: s.T()}
			extensiontest.Check(r, tc.b())
			tc.validateFunc(r)
		})
	}
}

func (s *ExtensiontestPublicTestSuite) TestProblems() {
	tests := []struct {
		name         string
		b            func() *behavior.Behavior
		validateFunc func(problems []string)
	}{
		{
			name: "when the behavior is valid and its example holds",
			b:    func() *behavior.Behavior { return define("acme.good", "The greeting", "hello") },
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when the behavior is not registered",
			b:    func() *behavior.Behavior { return behavior.Define("acme.lost", "x") },
			validateFunc: func(problems []string) {
				s.Equal([]string{"acme.lost is not registered: define it with " +
					"behavior.Register in a package variable"}, problems)
			},
		},
		{
			name: "when a method breaks a rule and the example does not hold",
			b: func() *behavior.Behavior {
				return behavior.Register(behavior.Define("acme.bad", "The greeting",
					behavior.Node,
					behavior.Area(types.AreaConfig),
					behavior.Platform(behavior.PlatformLinux, newReader),
					behavior.Read("get", read).
						Example("The greeting", readIn{}, readOut{Text: "bye"}),
				))
			},
			validateFunc: func(problems []string) {
				s.Require().Len(problems, 2)
				s.True(strings.HasPrefix(problems[0], "acme.bad get: doc: "))
				s.Contains(problems[1], "acme.bad get on linux")
			},
		},
		{
			name: "when the behavior requires a behavior that no package registers",
			b: func() *behavior.Behavior {
				return behavior.Register(behavior.Define("acme.top", "x",
					behavior.Node, behavior.Requires(behavior.Lookup("acme.none"))))
			},
			validateFunc: func(problems []string) {
				s.Require().Len(problems, 1)
				s.Contains(problems[0], `behavior "acme.top" requires "acme.none"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensiontest.Problems(tc.b()))
		})
	}
}

func TestExtensiontestPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensiontestPublicTestSuite))
}
