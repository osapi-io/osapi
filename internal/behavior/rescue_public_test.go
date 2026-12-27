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
)

type RescuePublicTestSuite struct {
	suite.Suite
}

func (s *RescuePublicTestSuite) TestRescues() {
	tests := []struct {
		name         string
		opts         []behavior.Option
		validateFunc func(b *behavior.Behavior)
	}{
		{
			name: "when a behavior declares a rescue on two platforms, each is kept",
			opts: []behavior.Option{
				behavior.Rescues(
					behavior.PlatformDebian,
					behavior.Rescue{ConfigDir: "/etc/netplan"},
				),
				behavior.Rescues(behavior.PlatformLinux, behavior.Rescue{ConfigDir: "/etc/nm"}),
			},
			validateFunc: func(b *behavior.Behavior) {
				s.Equal(map[behavior.PlatformName]behavior.Rescue{
					behavior.PlatformDebian: {ConfigDir: "/etc/netplan"},
					behavior.PlatformLinux:  {ConfigDir: "/etc/nm"},
				}, b.Rescuers)
			},
		},
		{
			name: "when a behavior declares no rescue, it has none",
			validateFunc: func(b *behavior.Behavior) {
				s.Nil(b.Rescuers)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(behavior.Define("netconfig", "Network config",
				append([]behavior.Option{behavior.Node}, tc.opts...)...))
		})
	}
}

func TestRescuePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RescuePublicTestSuite))
}
