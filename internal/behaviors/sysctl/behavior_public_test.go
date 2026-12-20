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

package sysctl_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestBehavior() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the behavior is registered and valid",
			validateFunc: func() {
				assert.Same(s.T(), sysctl.Behavior, behavior.Lookup("sysctl"))
				assert.Empty(s.T(), behavior.ValidateBehavior(sysctl.Behavior))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExamples runs every example and refusal on a fake host with the Linux
// provider and checks its output and effects.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				behaviortest.Run(s.T(), sysctl.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestNetwork: create and update refuse a key under net. that can cut the
// host off from osapi without allow_disruptive, and let each tuning key
// through. delete refuses none.
func (s *BehaviorPublicTestSuite) TestNetwork() {
	tests := []struct {
		name    string
		method  string
		key     string
		allow   bool
		wantErr string
	}{
		{
			name:    "when create sets a refused key of an IPv4 interface",
			method:  "create",
			key:     "net.ipv4.conf.eth0.rp_filter",
			wantErr: "the addresses or the routes of the host",
		},
		{
			name:    "when create sets an arp key of each IPv4 interface",
			method:  "create",
			key:     "net.ipv4.conf.all.arp_ignore",
			wantErr: "by hand with a timer that puts the old value back",
		},
		{
			name:    "when create sets the forwarding of an IPv4 interface",
			method:  "create",
			key:     "net.ipv4.conf.default.forwarding",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:   "when create sets an allowed key of an IPv4 interface",
			method: "create",
			key:    "net.ipv4.conf.eth0.log_martians",
		},
		{
			name:   "when create sets a key that ends in forwarding but is not it",
			method: "create",
			key:    "net.ipv4.conf.all.bc_forwarding",
		},
		{
			name:    "when create sets disable_ipv6 of each IPv6 interface",
			method:  "create",
			key:     "net.ipv6.conf.all.disable_ipv6",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:    "when update sets disable_ipv6 of a new IPv6 interface",
			method:  "update",
			key:     "net.ipv6.conf.default.disable_ipv6",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:    "when update sets an accept_ra key of an IPv6 interface",
			method:  "update",
			key:     "net.ipv6.conf.eth0.accept_ra_defrtr",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:    "when update sets the hop limit of an IPv6 interface",
			method:  "update",
			key:     "net.ipv6.conf.all.hop_limit",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:    "when create sets the TTL of IPv4 packets",
			method:  "create",
			key:     "net.ipv4.ip_default_ttl",
			wantErr: "Set allow_disruptive (--allow-disruptive)",
		},
		{
			name:    "when create sets a refused key with two dots together",
			method:  "create",
			key:     "net..ipv4.ip_default_ttl",
			wantErr: "not a valid sysctl key",
		},
		{
			name:    "when update sets a refused key with two dots together",
			method:  "update",
			key:     "net.ipv4..conf.all.rp_filter",
			wantErr: "not a valid sysctl key",
		},
		{
			name:   "when update sets an allowed key of an IPv6 interface",
			method: "update",
			key:    "net.ipv6.conf.all.keep_addr_on_down",
		},
		{
			name:   "when create sets a tuning key of the core",
			method: "create",
			key:    "net.core.somaxconn",
		},
		{
			name:   "when update sets a tuning key of TCP",
			method: "update",
			key:    "net.ipv4.tcp_keepalive_time",
		},
		{
			name:   "when create sets a global key that cannot cut the host off",
			method: "create",
			key:    "net.ipv4.ip_nonlocal_bind",
		},
		{
			name:   "when create sets IP forwarding for containers",
			method: "create",
			key:    "net.ipv4.ip_forward",
		},
		{
			name:   "when create sets the bridge firewall key of containers",
			method: "create",
			key:    "net.bridge.bridge-nf-call-ip6tables",
		},
		{
			name:   "when delete puts back a refused key",
			method: "delete",
			key:    "net.ipv6.conf.all.forwarding",
		},
		{
			name:   "when create sets a refused key with allow_disruptive",
			method: "create",
			key:    "net.ipv6.conf.all.forwarding",
			allow:  true,
		},
		{
			name:   "when update sets a refused key with allow_disruptive",
			method: "update",
			key:    "net.ipv4.conf.all.rp_filter",
			allow:  true,
		},
		{
			name:    "when create sets a key that runs a program as root with allow_disruptive",
			method:  "create",
			key:     "kernel.core_pattern",
			allow:   true,
			wantErr: "osapi refuses to set",
		},
		{
			name:    "when create sets a key that is not a parameter name with allow_disruptive",
			method:  "create",
			key:     "net..ipv4.ip_default_ttl",
			allow:   true,
			wantErr: "not a valid sysctl key",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			m := sysctl.Behavior.Method(tt.method)
			s.Require().NotNil(m)
			err := m.Check(s.T().Context(), fmt.Appendf(nil,
				`{"key":%q,"value":"1","allow_disruptive":%t}`, tt.key, tt.allow))
			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.Require().Error(err)
			s.Contains(err.Error(), tt.key)
			s.Contains(err.Error(), tt.wantErr)
		})
	}
}

// TestStepCaps: apply refuses the parameters that need CAP_SYS_PTRACE and
// CAP_SYS_RAWIO, so only reload, which sets each parameter of the files,
// has them.
func (s *BehaviorPublicTestSuite) TestStepCaps() {
	tests := []struct {
		name    string
		step    string
		want    []string
		without []string
	}{
		{
			name:    "when the step is apply",
			step:    "apply",
			want:    []string{"CAP_SYS_ADMIN", "CAP_NET_ADMIN", "CAP_MAC_ADMIN"},
			without: []string{"CAP_SYS_PTRACE", "CAP_SYS_RAWIO"},
		},
		{
			name: "when the step is reload",
			step: "reload",
			want: []string{
				"CAP_SYS_ADMIN",
				"CAP_SYS_PTRACE",
				"CAP_SYS_RAWIO",
				"CAP_NET_ADMIN",
				"CAP_MAC_ADMIN",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			step := sysctl.Behavior.PrivilegedStep(tt.step)
			s.Require().NotNil(step)
			s.ElementsMatch(tt.want, step.Caps)
			for _, c := range tt.without {
				s.NotContains(step.Caps, c)
			}
		})
	}
}

// TestUnitDevices: sysctl --system sets vm.mmap_min_addr, which needs
// CAP_SYS_RAWIO, and PrivateDevices=yes takes that capability. Only the unit
// of reload turns it off; the other steps keep the private /dev.
func (s *BehaviorPublicTestSuite) TestUnitDevices() {
	tests := []struct {
		name string
		step string
		want string
	}{
		{name: "when the step is reload", step: "reload", want: "PrivateDevices=no"},
		{name: "when the step is apply", step: "apply", want: "PrivateDevices=yes"},
		{name: "when the step writes a conf file", step: "write", want: "PrivateDevices=yes"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			step := sysctl.Behavior.PrivilegedStep(tt.step)
			s.Require().NotNil(step)
			unit := sysctl.Behavior.Unit(step.WritePaths, step.Caps, step.Relaxed...)
			s.Contains(unit, tt.want)
			s.Contains(unit, "ProtectKernelTunables=no")
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
