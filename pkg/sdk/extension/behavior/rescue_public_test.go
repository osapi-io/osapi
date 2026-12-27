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

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type RescuePublicTestSuite struct {
	suite.Suite
}

func (s *RescuePublicTestSuite) TestRescues() {
	tests := []struct {
		name         string
		validateFunc func(def *internalbehavior.Behavior)
	}{
		{
			name: "when a behavior declares the rescue of a platform, the agent has it",
			validateFunc: func(def *internalbehavior.Behavior) {
				r := def.Rescuers[internalbehavior.PlatformDebian]
				s.Equal("/etc/acme", r.ConfigDir)
				s.Equal("osapi-*.conf", r.Files)
				s.Equal([]string{"acme", "apply", "/s"}, r.Command("/s"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			internalbehavior.Reset()
			defer internalbehavior.Reset()
			tc.validateFunc(defOf(behavior.Rescues(behavior.PlatformDebian, behavior.Rescue{
				ConfigDir: "/etc/acme",
				Files:     "osapi-*.conf",
				Command:   func(stateDir string) []string { return []string{"acme", "apply", stateDir} },
			})))
		})
	}
}

func TestRescuePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RescuePublicTestSuite))
}
