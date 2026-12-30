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
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	// The behaviors, so that an enabled list can name one.
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	// The owner of each section of the config, whose defaults the check of
	// the config of a host applies.
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/initsys"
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
				Config: clusterspec.Config{Agent: map[string]any{
					"agent.max_jobs": 16.0, "behaviors.sysctl.dir": "/srv/sysctl.d",
				}},
			},
		},
		Config: clusterspec.Config{
			NATS: map[string]any{"nats.server.metrics.port": 9092, "debug": true},
			Controller: map[string]any{
				"controller.api.job_timeout":                 "5m",
				"controller.client.security.bearer_token":    "secret://default/token",
				"telemetry.tracing.enabled":                  true,
				"controller.api.security.cors.allow_origins": []any{"https://ops.example.com"},
				"crypto.suite":                               "hybrid",
			},
			Agent: map[string]any{
				"agent.max_jobs":                        8.0,
				"agent.conditions.high_load_multiplier": 2.5,
				"agent.facts.disabled":                  []any{"docker"},
				"agent.labels":                          map[string]any{"group": "web"},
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
			name: "when a host has config of a component that it does not run, it is a problem",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1].Config.NATS = map[string]any{"nats.server.metrics.port": 9093}
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(
					err,
					"hosts: 192.0.2.11: config.nats: the host does not run nats, so these keys have no effect",
				)
			},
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
			name: "when the host of nats leaves",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0].Roles = []clusterspec.HostRole{
					clusterspec.RoleNATS,
					clusterspec.RoleAgent,
				}
				sp.Hosts[0].Remove = true
				sp.Hosts[1].Roles = []clusterspec.HostRole{
					clusterspec.RoleController, clusterspec.RoleAgent,
				}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "192.0.2.10 has remove and a role that is not agent")
			},
		},
		{
			name:         "when a host with only an agent leaves, it is valid",
			change:       func(sp *clusterspec.Spec) { sp.Hosts[1].Remove = true },
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:   "when the host of the controller leaves",
			change: func(sp *clusterspec.Spec) { sp.Hosts[0].Remove = true },
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "192.0.2.10 has remove and a role that is not agent")
			},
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
			name: "when no host has the controller",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[0].Roles = []clusterspec.HostRole{clusterspec.RoleAgent}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "0 hosts have the role controller, not one")
			},
		},
		{
			name: "when the plan has the host with only an agent, it is valid",
			change: func(sp *clusterspec.Spec) {
				sp.Rollout = &clusterspec.Rollout{Batches: []clusterspec.Batch{{
					Gates: []clusterspec.Gate{{Kind: clusterspec.GateApproval}},
					Hosts: []string{sp.Hosts[1].MachineID},
				}}}
			},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name: "when the plan has a server, a host that leaves, a host two times and a gate two times",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts = append(sp.Hosts, clusterspec.Host{
					Address: "192.0.2.12", MachineID: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
					Roles: []clusterspec.HostRole{clusterspec.RoleAgent}, Remove: true,
				})
				approval := clusterspec.Gate{Kind: clusterspec.GateApproval}
				sp.Rollout = &clusterspec.Rollout{Batches: []clusterspec.Batch{
					{
						Gates: []clusterspec.Gate{approval, approval},
						Hosts: []string{sp.Hosts[0].MachineID},
					},
					{Hosts: []string{sp.Hosts[1].MachineID, sp.Hosts[2].MachineID}},
					{Hosts: []string{sp.Hosts[1].MachineID}},
				}}
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "rollout: batch 1 has the gate approval two times")
				s.ErrorContains(
					err,
					"rollout: batch 1 has eccbc87e4b5ce2fe28308fd9f2a7baf3, which is not "+
						"a host of the spec with only the role agent and no remove",
				)
				s.ErrorContains(err, "rollout: batch 2 has 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46")
				s.ErrorContains(
					err,
					"rollout: the machine ID d530664edc1c431eb5ef1e9dfd6617a5 is in two batches",
				)
			},
		},
		{
			name: "when the plan has a machine ID that the spec does not have",
			change: func(sp *clusterspec.Spec) {
				sp.Rollout = &clusterspec.Rollout{Batches: []clusterspec.Batch{{
					Hosts: []string{"0cc175b9c0f1b6a831c399e269772661"},
				}}}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "rollout: batch 1 has 0cc175b9c0f1b6a831c399e269772661")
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
					Controller: map[string]any{
						"controller.nope": "x",
						"agent.max_jobs":  8,
						"controller.api.security.cors.allow_origins": "https://ops.example.com",
						"controller.nats.client_name":                "evil",
						"controller.client.security.bearer_token":    "a-token",
						"controller.api.job_timeout":                 "soon",
						"controller.api.tls.enabled":                 "maybe",
						"behaviors.sysctl.dir":                       "/srv/sysctl.d",
					},
					Agent: map[string]any{
						"agent.join":                                "secret://default/join",
						"agent.max_jobs":                            0,
						"agent.conditions.high_load_multiplier":     "a lot",
						"agent.process_conditions.high_cpu_percent": -1,
						"agent.facts.disabled":                      []any{1},
						"agent.labels": map[string]any{
							"group": []any{"web"},
						},
					},
				}
				sp.Hosts[1].Config = clusterspec.Config{
					Agent: map[string]any{"agent.max_jobs": "16"},
				}
			},
			validateFunc: func(err error) {
				for _, want := range []string{
					"config.controller: controller.nope is no key of osapi",
					"config.controller: agent.max_jobs is not a key of the controller",
					"allow_origins is not of the type list",
					"controller.nats.client_name is a key of the NATS connection",
					"bearer_token is a secret: give a reference",
					"controller.api.job_timeout breaks the rule positive_duration",
					"controller.api.tls.enabled is not of the type bool",
					"config.controller: behaviors.sysctl.dir is not a key of the controller",
					"config.agent: agent.join is a secret, which a component resolves only in " +
						"controller.client.security.bearer_token",
					"config.agent: agent.max_jobs breaks the rule min=1",
					"high_cpu_percent breaks the rule min=0",
					"high_load_multiplier is not of the type float",
					"config.agent: agent.facts.disabled is not of the type list",
					"config.agent: agent.labels is not of the type map",
					"hosts: 192.0.2.11: config.agent: agent.max_jobs is not of the type int",
				} {
					s.ErrorContains(err, want)
				}
			},
		},
		{
			name: "when the config of a host breaks a rule of two keys, config.Validate refuses it for that host",
			change: func(sp *clusterspec.Spec) {
				sp.Config.Controller["controller.api.tls.cert_file"] = "/etc/tls/api.crt"
			},
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"hosts: 192.0.2.10: config.controller: controller.api.tls.key_file "+
						`breaks its rule "required_with=CertFile"`,
				)
			},
		},
		{
			name: "when the key of a host replaces a key of the spec that breaks a rule, the host is valid",
			change: func(sp *clusterspec.Spec) {
				sp.Config.Agent["agent.max_jobs"] = 0
				sp.Hosts[0].Config = clusterspec.Config{Agent: map[string]any{"agent.max_jobs": 4}}
				sp.Hosts[1].Config = clusterspec.Config{Agent: map[string]any{"agent.max_jobs": 4}}
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a host that leaves has a config that breaks a rule, it is not checked",
			change: func(sp *clusterspec.Spec) {
				sp.Hosts[1].Remove = true
				sp.Hosts[1].Config = clusterspec.Config{
					Agent: map[string]any{"agent.max_jobs": "many"},
				}
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the config has a key that cuts a host from the cluster",
			change: func(sp *clusterspec.Spec) {
				sp.Config = clusterspec.Config{
					NATS: map[string]any{
						"nats.server.host": "127.0.0.1", "nats.server.port": 4223,
						"nats.server.url":                "tls://nats.example.com:4222",
						"nats.server.store_dir":          "/srv/nats",
						"nats.server.key_dir":            "/srv/pki",
						"nats.server.namespace":          "prod",
						"nats.server.tls.cert_file":      "/etc/osapi/tls/nats.crt",
						"nats.server.tls.key_file":       "/etc/osapi/tls/nats.key",
						"nats.server.auth.type":          "none",
						"nats.registry.bucket":           "other",
						"nats.stream.name":               "OTHER",
						"nats.kv.storage":                "memory",
						"nats.replicas":                  3,
						"nats.server.jetstream.key_file": "/srv/key",
					},
					Controller: map[string]any{
						"controller.api.port": 9443, "controller.pki.key_dir": "/srv/pki",
						"controller.join.signing_key_file": "/srv/signing.nk",
					},
					Agent: map[string]any{
						"agent.hostname": "web", "agent.pki.key_dir": "/srv/pki",
						"nats.registry.bucket": "other",
					},
				}
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				for _, want := range []string{
					"nats.server.host is where each host reaches NATS",
					"nats.server.port is where each host reaches NATS",
					"nats.server.url is where each host reaches NATS",
					"nats.server.store_dir is where NATS has its store",
					"nats.server.key_dir is where NATS has its keys",
					"nats.server.jetstream.key_file is the key of the store",
					"nats.server.namespace is a name in the store of NATS",
					"nats.server.tls.cert_file is the TLS of NATS",
					"nats.server.tls.key_file is the TLS of NATS",
					"nats.server.auth.type is a key of the NATS connection",
					"config.nats: nats.registry.bucket is a name in the store of NATS",
					"nats.stream.name is a name in the store of NATS",
					"nats.kv.storage does not change after NATS made the store",
					"nats.replicas is for a cluster of NATS servers",
					"controller.api.port is where a person reaches the controller",
					"controller.pki.key_dir is where the component has its key",
					"controller.join.signing_key_file is a key of the NATS connection",
					"agent.hostname is the name of one host",
					"agent.pki.key_dir is where the component has its key",
					"config.agent: nats.registry.bucket is a name in the store of NATS",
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

			tc.validateFunc(clusterspec.Check(context.Background(), sp))
		})
	}
}

func (s *CheckPublicTestSuite) TestHostKeys() {
	tests := []struct {
		name string
		role clusterspec.HostRole
		want string
		not  string
	}{
		{
			name: "when the role is nats, it has the keys of the server and the store",
			role: clusterspec.RoleNATS, want: "nats.server.tls.cert_file", not: "agent.hostname",
		},
		{
			name: "when the role is controller, it has its own keys and those of the store",
			role: clusterspec.RoleController, want: "nats.registry.bucket", not: "agent.hostname",
		},
		{
			name: "when the role is agent, it has no key that the spec takes",
			role: clusterspec.RoleAgent, want: "agent.hostname", not: "agent.max_jobs",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := clusterspec.HostKeys(tc.role)

			s.Contains(got, tc.want)
			s.NotContains(got, tc.not)
		})
	}
}

func (s *CheckPublicTestSuite) TestKeyProblem() {
	tests := []struct {
		name string
		role clusterspec.HostRole
		key  string
		want string
	}{
		{
			name: "when the key is of the role, it is taken",
			role: clusterspec.RoleAgent, key: "agent.max_jobs", want: "",
		},
		{
			name: "when the key is a resolved secret, it is taken",
			role: clusterspec.RoleController, key: "controller.client.security.bearer_token",
			want: "",
		},
		{
			name: "when the key is of another role, it is refused",
			role: clusterspec.RoleAgent, key: "controller.api.port",
			want: "is not a key of the agent",
		},
		{
			name: "when each host keeps the key, it is refused",
			role: clusterspec.RoleAgent, key: "agent.hostname",
			want: "is the name of one host: each agent would get the same one",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, clusterspec.KeyProblem(tc.role, tc.key))
		})
	}
}

func (s *CheckPublicTestSuite) TestKeyProblems() {
	tests := []struct {
		name   string
		role   clusterspec.HostRole
		values map[string]any
		want   []string
	}{
		{
			name:   "when each key is of the role, of its type and of its rule, there is none",
			role:   clusterspec.RoleAgent,
			values: map[string]any{"agent.max_jobs": 8, "debug": true},
		},
		{
			name:   "when keys break rules, each is a line with the role and the key, in the order of the keys",
			role:   clusterspec.RoleAgent,
			values: map[string]any{"agent.max_jobs": "8", "agent.hostname": "web"},
			want: []string{
				"config.agent: agent.hostname is the name of one host: each agent would get the same one",
				"config.agent: agent.max_jobs is not of the type int",
			},
		},
		{
			name: "when a map of resources has resource directives of their types, as YAML and JSON give them, there is none",
			role: clusterspec.RoleNATS,
			values: map[string]any{
				"nats.resources.systemd": map[string]any{
					"MemoryHigh": "1G",
					"CPUWeight":  float64(100),
				},
			},
		},
		{
			name: "when a map of resources has a directive that is not a resource directive, a wrong type and a line break, each is in the line of the key",
			role: clusterspec.RoleController,
			values: map[string]any{
				"controller.resources.systemd": map[string]any{
					"User": "root", "TasksMax": true, "MemoryHigh": "1G\nExecStart=/bin/sh",
				},
			},
			want: []string{
				"config.controller: controller.resources.systemd breaks a rule: " +
					"the value of MemoryHigh has a line break, which adds a line to the unit; " +
					"the value of TasksMax is not a text or a whole number of zero or more; " +
					"User is not a resource directive that osapi takes; give one of " +
					strings.Join(initsys.ResourceNames(), ", "),
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, clusterspec.KeyProblems(tc.role, tc.values))
		})
	}
}

func TestCheckPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CheckPublicTestSuite))
}
