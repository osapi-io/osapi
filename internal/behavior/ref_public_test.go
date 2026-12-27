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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/wiring"
)

type RefPublicTestSuite struct {
	suite.Suite
}

func (s *RefPublicTestSuite) SetupTest() {
	behavior.Reset()
	//nolint:errcheck // it clears the mistakes of an earlier test
	_ = wiring.Take()
}

func (s *RefPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *RefPublicTestSuite) TestRef() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the behavior is registered, it is the behavior",
			validateFunc: func() {
				b := behavior.Register(behavior.Define("base", "x", behavior.Node))
				s.Same(b, behavior.Ref("base"))
				s.Same(b, b.Resolved())
			},
		},
		{
			name: "when the behavior registers after the reference, the start resolves it",
			validateFunc: func() {
				ref := behavior.Ref("base")
				s.Same(ref, ref.Resolved())
				top := behavior.Register(behavior.Define("top", "x",
					behavior.Node, behavior.Requires(ref), behavior.Of(ref)))
				b := behavior.Register(behavior.Define("base", "x", behavior.Node))
				s.Same(b, ref.Resolved())
				s.NoError(wiring.Take())
				s.Same(b, top.Requires[0])
				s.Same(b, top.Parent)
				s.NoError(behavior.Resolve())
			},
		},
		{
			name: "when no package registers the behavior, an error for each use",
			validateFunc: func() {
				ref := behavior.Ref("none")
				behavior.Register(behavior.Define("top", "x",
					behavior.Node, behavior.Requires(ref), behavior.Under(ref)))
				err := behavior.Resolve()
				s.ErrorContains(err, `behavior "top" requires "none", which no package of `+
					`this binary registers: build the binary with the extension of "none"`)
				s.ErrorContains(err, `behavior "top" is under "none"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer behavior.Reset()
			tc.validateFunc()
		})
	}
}

func TestRefPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RefPublicTestSuite))
}
