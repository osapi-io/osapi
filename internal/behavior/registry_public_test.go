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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/wiring"
)

type RegistryPublicTestSuite struct {
	suite.Suite
}

func (s *RegistryPublicTestSuite) SetupTest() {
	behavior.Reset()
}

func (s *RegistryPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *RegistryPublicTestSuite) TestRegister() {
	const pkg = "github.com/osapi-io/osapi/internal/behavior_test"
	first := behavior.Define("sysctl", "x", behavior.Node)
	tests := []struct {
		name     string
		register func()
		wantErr  string
	}{
		{
			name: "when registered once it is in the registry",
			register: func() {
				behavior.Register(first)
			},
		},
		{
			name: "when the same value is registered twice it is not a clash",
			register: func() {
				behavior.Register(behavior.Register(first))
			},
		},
		{
			name: "when another behavior takes the name the first stays and the start stops",
			register: func() {
				behavior.Register(first)
				behavior.Register(behavior.Define("sysctl", "y", behavior.Node))
			},
			wantErr: `behavior "sysctl" is registered by ` + pkg + " and again by " + pkg +
				": rename one of them",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Reset()
			s.Require().NoError(wiring.Take())

			tc.register()

			assert.Same(s.T(), first, behavior.Lookup("sysctl"))
			err := wiring.Take()
			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.EqualError(err, tc.wantErr)
		})
	}
}

// TestAll lists the behaviors in the order of the words of their commands:
// a group's behaviors with each other, and a behavior that Of nests after
// its parent.
func (s *RegistryPublicTestSuite) TestAll() {
	user := behavior.Define(
		"user",
		"x",
		behavior.Node,
		behavior.Read("get", readSecret).Key("name"),
	)
	behavior.Register(behavior.Define("sysctl", "x", behavior.Node))
	behavior.Register(behavior.Define("sshkey", "x", behavior.Node, behavior.Of(user)))
	log := behavior.Define("log", "x", behavior.Node)
	behavior.Register(behavior.Define("source", "x", behavior.Node, behavior.Under(log)))
	behavior.Register(user)
	behavior.Register(behavior.Define("apt", "x", behavior.Node))
	behavior.Register(log)

	all := behavior.All()
	names := make([]string, 0, len(all))
	for _, b := range all {
		names = append(names, b.Name)
	}

	assert.Equal(
		s.T(),
		[]string{"apt", "log", "source", "sysctl", "user", "sshkey"},
		names,
	)
}

func (s *RegistryPublicTestSuite) TestSecretFields() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want map[string]bool
	}{
		{
			name: "only fields tagged secret, and an input that is not a struct has none",
			b: behavior.Define("vault", "x", behavior.Node,
				behavior.Read("get", readSecret),
				behavior.Read("status", readBare),
			),
			want: map[string]bool{"passphrase": true},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Register(tc.b)
			s.Equal(tc.want, behavior.SecretFields())
		})
	}
}

func (s *RegistryPublicTestSuite) TestDigestFields() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want map[string][]string
	}{
		{
			name: "a field tagged audit:digest, by operation and by route, and an input that is not a struct has none",
			b: behavior.Define("vault", "x", behavior.Node, onLinux,
				behavior.Action("run", readDigest),
				behavior.Read("status", readBare),
			),
			want: map[string][]string{
				"vault.run":                           {"args"},
				"POST /api/node/{hostname}/vault/run": {"args"},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Register(tc.b)
			s.Equal(tc.want, behavior.DigestFields())
		})
	}
}

func (s *RegistryPublicTestSuite) TestDigest() {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{
			name: "a string is its length and its SHA-256",
			v:    "hi",
			want: "(2 bytes, sha256 8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4)",
		},
		{
			name: "a list is one digest of its JSON, not a digest of each item",
			v:    []any{"hi", "there"},
			want: "(14 bytes, sha256 26f11752635611b723aa38ccecd776526391eecaa05ff6199d2a3c2bc80e5373)",
		},
		{
			name: "a list with > and & is the digest of its JSON, with no escape of them",
			v:    []any{"sh", "-c", "echo a > /tmp/x && true"},
			want: "(37 bytes, sha256 573d24360102ced561e94dbdac6dffcbf85c628a75e3d4df9dc815fcc44f50d4)",
		},
		{
			name: "another value is the digest of its JSON",
			v:    float64(7),
			want: "(1 bytes, sha256 7902699be42c8a8e46fbbb4501726517e86b22c56a189f7625a6da49081b2451)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Digest(tc.v))
		})
	}
}

func (s *RegistryPublicTestSuite) TestLookup() {
	b := behavior.Register(behavior.Define("sysctl", "x", behavior.Node))

	tests := []struct {
		name string
		want *behavior.Behavior
	}{
		{name: "sysctl", want: b},
		{name: "nope", want: nil},
	}

	for _, tc := range tests {
		s.Run("when looking up "+tc.name, func() {
			assert.Equal(s.T(), tc.want, behavior.Lookup(tc.name))
		})
	}
}

func (s *RegistryPublicTestSuite) TestRegisteredBy() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a package registers the behavior, it is that package",
			validateFunc: func() {
				behavior.Register(behavior.Define("sysctl", "x", behavior.Node))
				s.Equal("github.com/osapi-io/osapi/internal/behavior_test",
					behavior.RegisteredBy("sysctl"))
			},
		},
		{
			name: "when no package registers the name, it is empty",
			validateFunc: func() {
				s.Empty(behavior.RegisteredBy("nope"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RegistryPublicTestSuite) TestReset() {
	tests := []struct {
		name string
		b    *behavior.Behavior
	}{
		{name: "a registered behavior is gone", b: behavior.Define("sysctl", "x", behavior.Node)},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.Register(tc.b)
			behavior.Reset()
			s.Empty(behavior.All())
		})
	}
}

func (s *RegistryPublicTestSuite) TestUnregister() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a behavior is removed, the others stay and its name is free",
			validateFunc: func() {
				kept := behavior.Register(behavior.Define("sysctl", "x", behavior.Node))
				behavior.Register(behavior.Define("acme.hello", "x", behavior.Node))
				behavior.Unregister("acme.hello")
				s.Nil(behavior.Lookup("acme.hello"))
				s.Same(kept, behavior.Lookup("sysctl"))
				behavior.Register(behavior.Define("acme.hello", "x", behavior.Node))
				s.NoError(wiring.Take())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestRegistryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RegistryPublicTestSuite))
}
