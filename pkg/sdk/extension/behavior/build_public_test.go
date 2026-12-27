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

type BuildPublicTestSuite struct {
	suite.Suite
}

func (s *BuildPublicTestSuite) SetupTest() {
	internalbehavior.Reset()
}

func (s *BuildPublicTestSuite) TearDownTest() {
	internalbehavior.Reset()
}

// top is a behavior that requires base.
func top(
	b *behavior.Behavior,
) *behavior.Behavior {
	return behavior.Register(behavior.Define("acme.top", "x",
		behavior.Node,
		behavior.Requires(b),
		behavior.Config(settings{Greeting: "hello"}),
		behavior.Platform(behavior.PlatformLinux, newGreeter),
	))
}

func (s *BuildPublicTestSuite) TestBuild() {
	tests := []struct {
		name         string
		h            behavior.Host
		validateFunc func(p any, err error)
	}{
		{
			name: "when the agent builds a provider, it builds each one that it requires",
			h:    behavior.Host{Platform: behavior.PlatformLinux},
			validateFunc: func(p any, err error) {
				s.Require().NoError(err)
				g := p.(*greeter)
				s.Equal("hello", behavior.Settings[settings](g.host).Greeting)
				s.IsType(&greeter{}, g.host.Required["acme.base"])
			},
		},
		{
			name: "when the platform has no provider, nil",
			h:    behavior.Host{Platform: "darwin"},
			validateFunc: func(p any, err error) {
				s.NoError(err)
				s.Nil(p)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Reset()
			tc.validateFunc(behavior.Build(top(base()), tc.h))
		})
	}
}

func (s *BuildPublicTestSuite) TestProvider() {
	tests := []struct {
		name         string
		h            behavior.Host
		validateFunc func(p any, err error)
	}{
		{
			name: "when a test builds a provider, it gets the host as the test gives it",
			h: behavior.Host{
				Platform: behavior.PlatformLinux,
				Settings: settings{Greeting: "hi"},
				Required: map[string]any{"acme.base": "mock"},
			},
			validateFunc: func(p any, err error) {
				s.Require().NoError(err)
				g := p.(*greeter)
				s.Equal("hi", behavior.Settings[settings](g.host).Greeting)
				s.Equal("mock", g.host.Required["acme.base"])
			},
		},
		{
			name: "when the platform has no provider, nil",
			h:    behavior.Host{Platform: "darwin"},
			validateFunc: func(p any, err error) {
				s.NoError(err)
				s.Nil(p)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Reset()
			tc.validateFunc(behavior.Provider(top(base()), tc.h))
		})
	}
}

func TestBuildPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BuildPublicTestSuite))
}
