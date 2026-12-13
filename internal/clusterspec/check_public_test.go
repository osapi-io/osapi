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

package clusterspec_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	// The behaviors, so that an enabled list can name one.
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/clusterspec"
)

type CheckPublicTestSuite struct {
	suite.Suite
}

// valid is a spec that obeys each rule: a host of the controller and a host
// of an agent.
func valid() clusterspec.Spec {
	return clusterspec.Spec{
		URL:     "https://ops.example.com",
		Version: "0.3.0",
		Binaries: []clusterspec.Binary{{
			Platform: clusterspec.PlatformLinuxARM64, Object: "osapi-0.3.0-linux-arm64",
			SHA256: "9f2c4e7a1b8d3f6e0c5a9b2d7e4f1a8c3b6d9e2f5a8c1b4d7e0f3a6b9c2d5e8f",
		}},
		Hosts: []clusterspec.Host{
			{
				Address: "192.0.2.10", MachineID: "eccbc87e4b5ce2fe28308fd9f2a7baf3",
				Roles: []clusterspec.HostRole{
					clusterspec.RoleNATS, clusterspec.RoleController, clusterspec.RoleAgent,
				},
			},
			{
				Address: "192.0.2.11", MachineID: "d530664edc1c431eb5ef1e9dfd6617a5",
				Roles:   []clusterspec.HostRole{clusterspec.RoleAgent},
				Enabled: []string{"package"},
			},
		},
		Config: clusterspec.Config{
			NATS: map[string]string{"nats.server.port": "4222"},
			Controller: map[string]string{
				"controller.api.job_timeout":              "5m",
				"controller.client.security.bearer_token": "secret://default/token",
				"telemetry.tracing.enabled":               "true",
			},
			Agent: map[string]string{
				"agent.max_jobs":                        "8",
				"agent.conditions.high_load_multiplier": "2.5",
			},
		},
	}
}

func (s *CheckPublicTestSuite) TestCheck() {
	tests := []struct {
		name         string
		change       func(*clusterspec.Spec)
		validateFunc func(err error)
	}{
		{
			name:         "when the spec obeys each rule, it is valid",
			change:       func(*clusterspec.Spec) {},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name: "when two hosts have one address, one machine ID and bad digits",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1].Address = "192.0.2.10"
				sp.Hosts[1].MachineID = sp.Hosts[0].MachineID
				sp.Hosts[0].MachineID = "ECCBC87E4B5CE2FE28308FD9F2A7BAF3"
				sp.Hosts[1].MachineID = sp.Hosts[0].MachineID
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "the address 192.0.2.10 two times")
				s.ErrorContains(err, "the machine ID ECCBC87E4B5CE2FE28308FD9F2A7BAF3 two times")
				s.ErrorContains(err, "the machine ID of 192.0.2.10 is not 32 hex digits")
			},
		},
		{
			name: "when a platform is two times and a SHA-256 is not hex",
			change: func(sp *clusterspec.Spec) {
				sp.Binaries = append(sp.Binaries, sp.Binaries[0])
				sp.Binaries[1].SHA256 = "z"
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "binaries: linux/arm64 two times")
				s.ErrorContains(err, "the SHA-256 of linux/arm64 is not 64 hex digits")
			},
		},
		{
			name: "when nats and the controller are on two hosts, it is valid",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0].Roles = []clusterspec.HostRole{
					clusterspec.RoleNATS,
					clusterspec.RoleAgent,
				}
				sp.Hosts[1].Roles = []clusterspec.HostRole{
					clusterspec.RoleController, clusterspec.RoleAgent,
				}
			},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name: "when a host has no agent, and two hosts have nats",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1].Roles = []clusterspec.HostRole{clusterspec.RoleNATS}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "192.0.2.11 has no role agent")
				s.ErrorContains(err, "2 hosts have the role nats, not one")
			},
		},
		{
			name: "when the host of the controller is external, with no agent, it is valid",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0] = clusterspec.Host{
					Address: "hub.example.com", External: true,
					Roles: []clusterspec.HostRole{clusterspec.RoleNATS, clusterspec.RoleController},
				}
				sp.Config.NATS, sp.Config.Controller = nil, nil
			},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name: "when an external host has an agent, a machine ID and an enabled list",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0].External = true
				sp.Hosts[0].Enabled = []string{"package"}
				sp.Config.NATS, sp.Config.Controller = nil, nil
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "192.0.2.10 is external, so it has the roles nats and "+
					"controller, and no agent")
				s.ErrorContains(err, "192.0.2.10 is external, so it has no machine ID and no "+
					"enabled list")
			},
		},
		{
			name: "when an external host has the controller and no nats, it needs nats",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0] = clusterspec.Host{
					Address: "hub.example.com", External: true,
					Roles: []clusterspec.HostRole{clusterspec.RoleController},
				}
				sp.Hosts[1].Roles = []clusterspec.HostRole{
					clusterspec.RoleNATS,
					clusterspec.RoleAgent,
				}
				sp.Config.NATS, sp.Config.Controller = nil, nil
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "hub.example.com is external, so it has the roles nats and "+
					"controller, and no agent")
			},
		},
		{
			name: "when an external host is not the host of the controller",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1] = clusterspec.Host{
					Address: "192.0.2.11", External: true,
					Roles: []clusterspec.HostRole{clusterspec.RoleNATS},
				}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "192.0.2.11 is external, so it has the roles nats and "+
					"controller, and no agent")
			},
		},
		{
			name: "when the host of the controller is external and the config has its keys",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0] = clusterspec.Host{
					Address: "hub.example.com", External: true,
					Roles: []clusterspec.HostRole{clusterspec.RoleNATS, clusterspec.RoleController},
				}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "config: the host of the controller is external, so it "+
					"takes no keys of config.controller or config.nats")
			},
		},
		{
			name: "when no host has the controller",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0].Roles = []clusterspec.HostRole{clusterspec.RoleAgent}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "0 hosts have the role controller, not one")
			},
		},
		{
			name: "when a host enables a behavior that does not exist",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1].Enabled = []string{"nope"}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "192.0.2.11 enables nope, which is no behavior")
			},
		},
		{
			name: "when the config has a key that breaks each rule of a key",
			change: func(sp *clusterspec.Spec) {
				sp.Config = clusterspec.Config{
					Controller: map[string]string{
						"controller.nope": "x",
						"agent.max_jobs":  "8",
						"controller.api.security.cors.allow_origins": "https://ops.example.com",
						"controller.nats.client_name":                "evil",
						"controller.client.security.bearer_token":    "a-token",
						"controller.api.job_timeout":                 "soon",
						"controller.api.tls.enabled":                 "maybe",
					},
					Agent: map[string]string{
						"agent.join":                                "secret://default/join",
						"agent.max_jobs":                            "0",
						"agent.conditions.high_load_multiplier":     "a lot",
						"agent.process_conditions.high_cpu_percent": "-1",
					},
				}
			},
			validateFunc: func(err error) {
				for _, want := range []string{
					"config.controller: controller.nope is no key of osapi",
					"config.controller: agent.max_jobs is not a key of the controller",
					"allow_origins holds a list",
					"controller.nats.client_name is a key of the NATS connection",
					"bearer_token is a secret: give a reference",
					"controller.api.job_timeout breaks the rule omitempty,go_duration",
					"controller.api.tls.enabled is not of the type bool",
					"config.agent: agent.join is a secret, which a component resolves only in " +
						"controller.client.security.bearer_token",
					"config.agent: agent.max_jobs breaks the rule min=1",
					"high_cpu_percent breaks the rule min=0",
					"high_load_multiplier is not of the type float",
				} {
					s.ErrorContains(err, want)
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sp := valid()
			tc.change(&sp)

			tc.validateFunc(clusterspec.Check(sp))
		})
	}
}

func TestCheckPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CheckPublicTestSuite))
}
