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

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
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
				assert.NotNil(s.T(), behavior.Lookup("sysctl"))
				assert.Empty(
					s.T(),
					internalbehavior.ValidateBehavior(internalbehavior.Lookup("sysctl")),
				)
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
				extensiontest.Check(s.T(), sysctl.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestNetwork: a create or an update of a key under net. that can cut the
// host off from osapi is a pending change, and of a tuning key is not. A
// spelling of a key with two dots together, which the patterns do not
// match, is not a key: the API refuses it.
func (s *BehaviorPublicTestSuite) TestNetwork() {
	tests := []struct {
		name string
		// method is the method whose request check refuses the key; a row with
		// no method checks only whether a write of the key is pending.
		method  string
		key     string
		pending bool
		wantErr string
	}{
		{
			name:    "when the key is a key of the routes of an IPv4 interface",
			key:     "net.ipv4.conf.eth0.rp_filter",
			pending: true,
		},
		{
			name:    "when the key is an arp key of each IPv4 interface",
			key:     "net.ipv4.conf.all.arp_ignore",
			pending: true,
		},
		{
			name:    "when the key is the forwarding of an IPv4 interface",
			key:     "net.ipv4.conf.default.forwarding",
			pending: true,
		},
		{
			name: "when the key is a key of an IPv4 interface that cannot cut the host off",
			key:  "net.ipv4.conf.eth0.log_martians",
		},
		{
			name: "when the key ends in forwarding but is not it",
			key:  "net.ipv4.conf.all.bc_forwarding",
		},
		{
			name:    "when the key is disable_ipv6 of each IPv6 interface",
			key:     "net.ipv6.conf.all.disable_ipv6",
			pending: true,
		},
		{
			name:    "when the key is disable_ipv6 of a new IPv6 interface",
			key:     "net.ipv6.conf.default.disable_ipv6",
			pending: true,
		},
		{
			name:    "when the key is an accept_ra key of an IPv6 interface",
			key:     "net.ipv6.conf.eth0.accept_ra_defrtr",
			pending: true,
		},
		{
			name:    "when the key is the hop limit of an IPv6 interface",
			key:     "net.ipv6.conf.all.hop_limit",
			pending: true,
		},
		{
			name:    "when the key is the TTL of IPv4 packets",
			key:     "net.ipv4.ip_default_ttl",
			pending: true,
		},
		{
			name: "when the key is a key of an IPv6 interface that cannot cut the host off",
			key:  "net.ipv6.conf.all.keep_addr_on_down",
		},
		{
			name: "when the key is a tuning key of the core",
			key:  "net.core.somaxconn",
		},
		{
			name: "when the key is a tuning key of TCP",
			key:  "net.ipv4.tcp_keepalive_time",
		},
		{
			name: "when the key is a global key that cannot cut the host off",
			key:  "net.ipv4.ip_nonlocal_bind",
		},
		{
			name: "when the key is IP forwarding for containers",
			key:  "net.ipv4.ip_forward",
		},
		{
			name: "when the key is the bridge firewall key of containers",
			key:  "net.bridge.bridge-nf-call-ip6tables",
		},
		{
			name:    "when create sets a key with two dots together",
			method:  "create",
			key:     "net..ipv4.ip_default_ttl",
			wantErr: "not a valid sysctl key",
		},
		{
			name:    "when update sets a key with two dots together",
			method:  "update",
			key:     "net.ipv4..conf.all.rp_filter",
			wantErr: "not a valid sysctl key",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.method != "" {
				m := internalbehavior.Lookup(sysctl.Behavior.Name()).Method(tt.method)
				s.Require().NotNil(m)
				err := m.Check(s.T().Context(),
					fmt.Appendf(nil, `{"key":%q,"value":"1"}`, tt.key))
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Equal(!tt.pending, sysctl.NetworkSafe(tt.key))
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
			step := internalbehavior.Lookup(sysctl.Behavior.Name()).PrivilegedStep(tt.step)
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
			step := internalbehavior.Lookup(sysctl.Behavior.Name()).PrivilegedStep(tt.step)
			s.Require().NotNil(step)
			unit := internalbehavior.Lookup(sysctl.Behavior.Name()).
				Unit(step.WritePaths, step.Caps, step.Relaxed...)
			s.Contains(unit, tt.want)
			s.Contains(unit, "ProtectKernelTunables=no")
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
