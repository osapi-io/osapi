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
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type HashPublicTestSuite struct {
	suite.Suite
}

func TestHashPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HashPublicTestSuite))
}

func (s *HashPublicTestSuite) TearDownSubTest() {
	behavior.Reset()
}

func (s *HashPublicTestSuite) TestDeclarationsHash() {
	timed := func(d time.Duration) *behavior.Behavior {
		return behavior.Define("timed", "Timed", behavior.Node, onDebian,
			signalStep().MaxRuntime(d))
	}
	tests := []struct {
		name string
		// before and after are the behaviors of the two hashes.
		before []*behavior.Behavior
		after  []*behavior.Behavior
		same   bool
	}{
		{
			name:   "when the declarations are the same",
			before: []*behavior.Behavior{timed(time.Minute)},
			after:  []*behavior.Behavior{timed(time.Minute)},
			same:   true,
		},
		{
			name:   "when a behavior declares one more call",
			before: []*behavior.Behavior{timed(time.Minute)},
			after: []*behavior.Behavior{timed(time.Minute), behavior.Define("more", "More",
				behavior.Node, onDebian, behavior.Root("netplan", "apply"))},
		},
		{
			name:   "when the runtime of a step changes",
			before: []*behavior.Behavior{timed(time.Minute)},
			after:  []*behavior.Behavior{timed(2 * time.Minute)},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			hashOf := func(bs []*behavior.Behavior) string {
				behavior.Reset()
				for _, b := range bs {
					behavior.Register(b)
				}

				return behavior.DeclarationsHash()
			}
			before := hashOf(tc.before)
			after := hashOf(tc.after)
			s.Len(before, 64)
			s.Equal(tc.same, before == after)
		})
	}
}
