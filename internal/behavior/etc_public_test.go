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

type EtcPublicTestSuite struct {
	suite.Suite
}

func TestEtcPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EtcPublicTestSuite))
}

// linuxBehavior is a behavior named name with no provider, so each of its
// calls runs on each Linux platform.
func linuxBehavior(
	name string,
	opts ...behavior.Option,
) *behavior.Behavior {
	return behavior.Define(name, "Probe", append([]behavior.Option{
		behavior.Node,
		behavior.Write("update", set).Describe("Set").AdminOnly(),
	}, opts...)...)
}

func (s *EtcPublicTestSuite) TestEtcBinds() {
	tests := []struct {
		name     string
		call     *behavior.RootCall
		wantOpen bool
		wantRO   []string
		wantRW   []string
		notRO    []string
	}{
		{
			name:   "a call with no paths binds the base files and none of its own",
			call:   behavior.Root("sysctl", "-n", "x"),
			wantRO: []string{"/etc/hosts", "/etc/ld.so.cache", "/etc/passwd", "/etc/pki/tls/certs"},
			notRO:  []string{"/etc/iproute2", "/etc/shadow"},
		},
		{
			name:   "a program binds its own config files",
			call:   behavior.Root("/usr/sbin/ip", "link", "show"),
			wantRO: []string{"/etc/iproute2"},
		},
		{
			name:   "a read with a glob binds the directory before the glob",
			call:   behavior.Root("sshd", "-t").Reads("/etc/ssh/sshd_config.d/*.conf"),
			wantRO: []string{"/etc/ssh/sshd_config.d"},
			notRO:  []string{"/etc/ssh/sshd_config.d/*.conf"},
		},
		{
			name:   "a read outside /etc binds nothing",
			call:   behavior.Root("useradd", "x").Reads("/root/.profile"),
			notRO:  []string{"/root/.profile"},
			wantRO: []string{"/etc/passwd"},
		},
		{
			name:   "a write in a directory of /etc binds the directory rw",
			call:   behavior.Root("netplan", "generate").Writes("/etc/netplan/*.yaml"),
			wantRO: []string{"/etc/netplan", "/etc/udev"},
			wantRW: []string{"/etc/netplan"},
		},
		{
			name:     "a call that reads /etc opens it",
			call:     behavior.Root("cat", "x").Reads("/etc"),
			wantOpen: true,
		},
		{
			name:     "a call that reads each path opens /etc",
			call:     behavior.Root("cat", "x").Reads("*"),
			wantOpen: true,
		},
		{
			name:     "a call that writes a file of /etc itself opens it",
			call:     behavior.Root("useradd", "x").Writes(behavior.AccountFiles...),
			wantOpen: true,
		},
		{
			name:     "a call that writes each path opens /etc",
			call:     behavior.Root("tar", "x").Writes("*"),
			wantOpen: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ro, rw, open := behavior.EtcBinds(tc.call)
			s.Equal(tc.wantOpen, open)
			if tc.wantOpen {
				s.Empty(ro)
				s.Empty(rw)
				return
			}
			s.IsNonDecreasing(ro)
			for _, p := range tc.wantRO {
				s.Contains(ro, p)
			}
			for _, p := range tc.notRO {
				s.NotContains(ro, p)
			}
			s.Equal(tc.wantRW, rw)
		})
	}
}

func (s *EtcPublicTestSuite) TestEtcPaths() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		platforms []behavior.PlatformName
		want      []string
		wantEmpty bool
	}{
		{
			name: "the paths of each call, once each, rw paths too",
			behaviors: []*behavior.Behavior{
				linuxBehavior("a", behavior.Root("ip", "link", "show")),
				linuxBehavior(
					"b",
					behavior.Root("netplan", "generate").Writes("/etc/netplan/*.yaml"),
				),
			},
			platforms: []behavior.PlatformName{behavior.PlatformLinux, behavior.PlatformSUSE},
			want:      []string{"/etc/hosts", "/etc/iproute2", "/etc/netplan"},
		},
		{
			name: "a root-equivalent call and a call that opens /etc bind nothing",
			behaviors: []*behavior.Behavior{
				linuxBehavior("a", behavior.Root("docker", "ps").RootEquivalent()),
				linuxBehavior("b", behavior.Root("cat", "x").Reads("/etc")),
			},
			platforms: []behavior.PlatformName{behavior.PlatformLinux},
			wantEmpty: true,
		},
		{
			name: "a call of a platform that is not asked for binds nothing",
			behaviors: []*behavior.Behavior{
				rootBehavior(behavior.Root("ip", "link", "show")),
			},
			platforms: []behavior.PlatformName{behavior.PlatformSUSE},
			wantEmpty: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := behavior.EtcPaths(tc.behaviors, tc.platforms...)
			if tc.wantEmpty {
				s.Empty(got)
				return
			}
			s.IsNonDecreasing(got)
			for _, p := range tc.want {
				s.Equal(1, countOf(got, p))
			}
		})
	}
}

// countOf is how many times v is in vs.
func countOf(
	vs []string,
	v string,
) int {
	n := 0
	for _, x := range vs {
		if x == v {
			n++
		}
	}

	return n
}
