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

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

// greeter is the provider of the behaviors of the tests.
type greeter struct {
	host behavior.Host
}

type (
	greetIn  struct{}
	greetOut struct {
		Text string `json:"text"`
	}
	settings struct {
		Greeting string `mapstructure:"greeting" doc:"The greeting."`
	}
)

func greet(
	_ context.Context,
	g *greeter,
	_ greetIn,
) (greetOut, error) {
	return greetOut{Text: behavior.Settings[settings](g.host).Greeting}, nil
}

func newGreeter(
	h behavior.Host,
) (*greeter, error) {
	return &greeter{host: h}, nil
}

func (s *BehaviorPublicTestSuite) SetupTest() {
	internalbehavior.Reset()
}

func (s *BehaviorPublicTestSuite) TearDownTest() {
	internalbehavior.Reset()
	s.NoError(wiring.Take())
}

func (s *BehaviorPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		validateFunc func(b *behavior.Behavior, def *internalbehavior.Behavior)
	}{
		{
			name: "when each option reaches the definition",
			validateFunc: func(b *behavior.Behavior, def *internalbehavior.Behavior) {
				s.Equal("acme.hello", b.Name())
				s.Equal(internalbehavior.NodePlacement, def.Placement)
				s.True(def.API)
				s.True(def.CLI)
				s.Equal(types.AreaConfig, def.Area)
				s.Equal(settings{Greeting: "hello"}, def.Defaults)
				s.Equal([]string{"/etc/acme/hello"}, def.Writes)
				s.Len(def.Platforms, 1)
				s.Equal(internalbehavior.PlatformLinux, def.Platforms[0].Name)
				s.Len(def.Methods, 1)
				s.Empty(internalbehavior.ValidateBehavior(def))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Register(behavior.Define("acme.hello", "The greeting of the host",
				behavior.Node,
				behavior.API,
				behavior.CLI,
				behavior.Area(types.AreaConfig),
				behavior.Config(settings{Greeting: "hello"}),
				behavior.Writes("/etc/acme/hello"),
				behavior.Platform(behavior.PlatformLinux, newGreeter),
				behavior.Read("get", greet).
					Describe("Get the greeting").
					Example("The greeting", greetIn{}, greetOut{Text: "hello"}),
			))
			tc.validateFunc(b, internalbehavior.Lookup("acme.hello"))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestRegister() {
	tests := []struct {
		name         string
		validateFunc func(err error)
	}{
		{
			name: "when a second behavior has the name, the error names the package of the test",
			validateFunc: func(err error) {
				s.ErrorContains(err,
					"registered by github.com/osapi-io/osapi/pkg/sdk/extension/behavior_test")
				s.NotContains(err.Error(), "pkg/sdk/extension/behavior ")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Register(behavior.Define("acme.twice", "x"))
			behavior.Register(behavior.Define("acme.twice", "x"))
			tc.validateFunc(wiring.Take())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestPlatform() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the agent builds the provider, the builder gets the host",
			validateFunc: func() {
				b := behavior.Register(behavior.Define("acme.built", "x",
					behavior.Node,
					behavior.Config(settings{Greeting: "hello"}),
					behavior.Platform(behavior.PlatformLinux, newGreeter),
				))
				p, err := host.Build(internalbehavior.Lookup(b.Name()), host.Host{
					Platform:  internalbehavior.PlatformLinux,
					Container: true,
					FS:        memfs.New(),
					Hostname:  func() string { return "web-01" },
				})
				s.Require().NoError(err)
				g := p.(*greeter)
				s.Equal(behavior.PlatformLinux, g.host.Platform)
				s.True(g.host.Container)
				s.NotNil(g.host.FS)
				s.Equal("web-01", g.host.Name())
				s.Equal("hello", behavior.Settings[settings](g.host).Greeting)
			},
		},
		{
			name: "when a test builds the provider with a Host, the builder gets it",
			validateFunc: func() {
				b := behavior.Register(behavior.Define("acme.kit", "x",
					behavior.Node,
					behavior.Platform(behavior.PlatformLinux, newGreeter),
				))
				p, err := internalbehavior.Lookup(b.Name()).Provider(internalbehavior.PlatformLinux,
					behavior.Host{Hostname: func() string { return "web-02" }})
				s.Require().NoError(err)
				s.Equal("web-02", p.(*greeter).host.Name())
			},
		},
		{
			name: "when the builder gets a host that is not a Host, an error",
			validateFunc: func() {
				b := behavior.Register(behavior.Define("acme.wrong", "x",
					behavior.Node,
					behavior.Platform(behavior.PlatformLinux, newGreeter),
				))
				_, err := internalbehavior.Lookup(b.Name()).Provider(internalbehavior.PlatformLinux,
					"web-02")
				s.ErrorContains(err, "takes a Host, not a string")
			},
		},
		{
			name: "when a platform is named, it is the family that gohai names",
			validateFunc: func() {
				s.Equal(string(internalbehavior.PlatformLinux), string(behavior.PlatformLinux))
				s.Equal(string(internalbehavior.PlatformDebian), string(behavior.PlatformDebian))
				s.Equal(string(internalbehavior.PlatformSUSE), string(behavior.PlatformSUSE))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
