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

package cluster_test

import (
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	// The owner of each section of the config, whose defaults the check of
	// the config of a host applies.
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/clusterspec"
)

type FilePublicTestSuite struct {
	suite.Suite
}

func TestFilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(FilePublicTestSuite))
}

func (s *FilePublicTestSuite) TestLoad() {
	const noURL = "ssh: {user: alice, key: /k}\nhosts:\n"
	const head = "url: https://ops.example.com\n" + noURL
	tests := []struct {
		name         string
		file         string
		validateFunc func(f cluster.File, err error)
	}{
		{
			name: "when the file is valid, it is the cluster",
			file: clusterFile,
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://ops.example.com", f.URL)
				s.Equal("alice", f.SSH.User)
				s.Len(f.Hosts, 2)
				s.Equal(map[string]string{"group": "web"}, f.Hosts[1].Labels)
			},
		},
		{
			name: "when the file has a rollout, it has each item, its size and its gates",
			file: clusterFile + "rollout:\n  max_failures: 1\n  batches:\n" +
				"    - {size: 1, gates: [{kind: approval}]}\n    - {size: 25%}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(f.Rollout)
				s.Equal(1, *f.Rollout.MaxFailures)
				s.Equal([]cluster.Batch{
					{Size: "1", Gates: []clusterspec.Gate{{Kind: clusterspec.GateApproval}}},
					{Size: "25%"},
				}, f.Rollout.Batches)
			},
		},
		{
			name: "when a rollout has no max_failures, it is refused",
			file: clusterFile + "rollout:\n  batches: [{size: 1}]\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "MaxFailures")
			},
		},
		{
			name: "when a rollout has no batch, it is refused",
			file: clusterFile + "rollout: {max_failures: 0}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "Batches")
			},
		},
		{
			name: "when a size is not a count or a percent, it is refused",
			file: clusterFile + "rollout: {max_failures: 0, batches: [{size: 1}, {size: 101%}]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, `rollout: batch 2 has the size "101%": give a count of hosts`)
			},
		},
		{
			name: "when a size is 0, it is refused",
			file: clusterFile + "rollout: {max_failures: 0, batches: [{size: 0}]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, `rollout: batch 1 has the size "0"`)
			},
		},
		{
			name: "when an item has a gate two times, it is refused",
			file: clusterFile + "rollout: {max_failures: 0, batches: " +
				"[{size: 1, gates: [{kind: approval}, {kind: approval}]}]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "rollout: batch 1 has the gate approval two times")
			},
		},
		{
			name: "when a gate has a kind that is not one, it is refused",
			file: clusterFile + "rollout: {max_failures: 0, batches: [{size: 1, gates: [{kind: soon}]}]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, `kind: "soon" is not one of approval`)
			},
		},
		{
			name: "when there is no file, it is the error",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "read the cluster file")
			},
		},
		{
			name: "when the file has a key that it does not know, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\nport: 2222\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "field port not found")
			},
		},
		{
			name: "when the file has a config, it has the keys of each component as the type of each key",
			file: clusterFile + "config:\n" +
				"  nats: {nats.server.metrics.enabled: false}\n" +
				"  controller: {controller.pki.delete_after: 24h, telemetry.tracing.enabled: false}\n" +
				"  agent: {agent.max_jobs: 8, agent.facts.disabled: [docker], crypto.suite: hybrid}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal(clusterspec.Config{
					NATS: map[string]any{"nats.server.metrics.enabled": false},
					Controller: map[string]any{
						"controller.pki.delete_after": "24h", "telemetry.tracing.enabled": false,
					},
					Agent: map[string]any{
						"agent.max_jobs": 8, "agent.facts.disabled": []any{"docker"},
						"crypto.suite": "hybrid",
					},
				}, f.Config)
			},
		},
		{
			name: "when a host has a config, it has the keys of the host",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {agent: {agent.max_jobs: 16, behaviors.sysctl.dir: /srv/sysctl.d}}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal(clusterspec.Config{Agent: map[string]any{
					"agent.max_jobs": 16, "behaviors.sysctl.dir": "/srv/sysctl.d",
				}}, f.Hosts[1].Config)
			},
		},
		{
			name: "when the config of a host breaks a rule, the error names the host",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {agent: {agent.max_jobs: many}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"hosts: 192.0.2.11: config.agent: agent.max_jobs is not of the type int",
				)
			},
		},
		{
			name: "when the config of a host has a key of the tracing of the file, it is refused",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\n" +
				"tracing: {otlp_endpoint: hub.example.com:4317}\nhosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {agent: {telemetry.tracing.enabled: true}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"the config of 192.0.2.11 has telemetry.tracing.enabled, and the file has tracing",
				)
			},
		},
		{
			name: "when the config of the file breaks a rule of two keys, the config of osapi refuses it",
			file: clusterFile + "config:\n" +
				"  controller: {controller.api.tls.cert_file: /etc/tls/api.crt}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"hosts: 192.0.2.10: config.controller: controller.api.tls.key_file "+
						`breaks its rule "required_with=CertFile"`,
				)
			},
		},
		{
			name: "when the config of a host breaks a rule of a setting of a behavior, it is refused",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {agent: {behaviors.sysctl.dir: sysctl.d}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"hosts: 192.0.2.11: config.agent: behaviors.sysctl.dir breaks the rule",
				)
			},
		},
		{
			name: "when the config breaks rules of the Cluster spec, the error has each one",
			file: clusterFile + "config:\n" +
				"  nats: {controller.pki.delete_after: 24h, " +
				"nats.server.tls.cert_file: /etc/osapi/tls/nats.crt}\n" +
				"  controller: {controller.pki.delete_after: soon}\n" +
				"  agent: {agent.nats.namespace: prod}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"config.nats: controller.pki.delete_after is not a key of the nats",
				)
				s.ErrorContains(err, "config.nats: nats.server.tls.cert_file is the TLS of NATS")
				s.ErrorContains(
					err,
					"config.controller: controller.pki.delete_after breaks the rule",
				)
				s.ErrorContains(
					err,
					"config.agent: agent.nats.namespace is a key of the NATS connection",
				)
			},
		},
		{
			name: "when the config has a key of the tracing and the file has tracing, it is refused",
			file: clusterFile + "tracing: {otlp_endpoint: \"hub.example.com:4317\"}\n" +
				"config: {agent: {agent.max_jobs: 8, telemetry.tracing.enabled: false}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					"config has telemetry.tracing.enabled, and the file has tracing",
				)
			},
		},
		{
			name: "when the file has TLS files of the API and of NATS, it has each path",
			file: clusterFile + "tls:\n" +
				"  api: {cert_file: /etc/tls/api.crt, key_file: /etc/tls/api.key}\n" +
				"  nats: {cert_file: /etc/tls/nats.crt, key_file: /etc/tls/nats.key}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.TLS{
					API: cluster.TLSFiles{
						CertFile: "/etc/tls/api.crt",
						KeyFile:  "/etc/tls/api.key",
					},
					NATS: cluster.TLSFiles{
						CertFile: "/etc/tls/nats.crt",
						KeyFile:  "/etc/tls/nats.key",
					},
				}, f.TLS)
			},
		},
		{
			name: "when a certificate has no key, it is refused",
			file: clusterFile + "tls: {nats: {cert_file: /etc/tls/nats.crt}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "KeyFile")
				s.ErrorContains(err, "required_with")
			},
		},
		{
			name: "when a TLS file is not an absolute path, it is refused",
			file: clusterFile + "tls: {api: {cert_file: tls/api.crt, key_file: /etc/tls/api.key}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "CertFile")
				s.ErrorContains(err, "startswith")
			},
		},
		{
			name: "when a TLS file has a space, which a drop-in of systemd splits, it is refused",
			file: clusterFile + "tls: {api: {cert_file: /etc/tls/api.crt, key_file: /etc/my tls/api.key}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "KeyFile")
				s.ErrorContains(err, "excludesall")
			},
		},
		{
			name: "when the file has tls.api and an http url, it is refused",
			file: strings.Replace(clusterFile, "https://", "http://", 1) +
				"tls: {api: {cert_file: /etc/tls/api.crt, key_file: /etc/tls/api.key}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "tls.api needs an https url")
			},
		},
		{
			name: "when the config has a key of the TLS of the API and the file has tls.api, it is refused",
			file: clusterFile +
				"tls: {api: {cert_file: /etc/tls/api.crt, key_file: /etc/tls/api.key}}\n" +
				"config: {controller: {controller.api.tls.cert_file: /etc/x.crt}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err,
					"config has controller.api.tls.cert_file, and the file has tls.api")
			},
		},
		{
			name: "when the URL of the traces is not a URL, it is refused",
			file: clusterFile + "tracing: {otlp_endpoint: \"hub.example.com:4317\", " +
				"url: \"hub.example.com:16686\"}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "URL")
				s.ErrorContains(err, "http_url")
			},
		},
		{
			name: "when the config has a component that is not one, it is refused",
			file: clusterFile + "config: {ui: {controller.ui.enabled: false}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "field ui not found")
			},
		},
		{
			name: "when a role is not one, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent, web]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "/c.yaml: ")
			},
		},
		{
			name: "when no host has NATS, it is refused",
			file: head + "  - {address: a, roles: [controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.EqualError(
					err,
					"/c.yaml: Hosts: 0 hosts have the role nats: give it to one (rule no_problem)",
				)
			},
		},
		{
			name: "when two hosts have NATS, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [nats, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "2 hosts have the role nats: give it to one")
			},
		},
		{
			name: "when NATS and the controller are on two hosts, the default url is that of the controller",
			file: noURL + "  - {address: a, roles: [nats, agent]}\n" +
				"  - {address: b, roles: [controller, agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://b:8080", f.URL)
			},
		},
		{
			name: "when the host of NATS leaves, it is refused",
			file: head + "  - {address: a, roles: [nats, agent], remove: true}\n" +
				"  - {address: b, roles: [controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a has remove and the role nats or controller")
			},
		},
		{
			name: "when a host has no agent, it is refused",
			file: head + "  - {address: a, roles: [nats, controller]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a has no agent")
			},
		},
		{
			name: "when a host has external, it is refused as a key that the file does not know",
			file: head + "  - {address: a, roles: [nats, controller], " +
				"external: {binary: /opt/osapi/bin/osapi, config: /opt/osapi/hub.yaml}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "field external not found")
			},
		},
		{
			name: "when a host has six labels, more than an agent takes, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent], " +
				"labels: {a: '1', b: '2', c: '3', d: '4', e: '5', f: '6'}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "max")
			},
		},
		{
			name: "when the file has no url, it is https at the name of the host of the controller",
			file: noURL + "  - {address: b.example.com, roles: [agent]}\n" +
				"  - {address: a.example.com, roles: [nats, controller, agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://a.example.com:8080", f.URL)
			},
		},
		{
			name: "when the host of the controller has a port of SSH, the default url does not have it",
			file: noURL + "  - {address: \"a.example.com:2222\", roles: [nats, controller, agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://a.example.com:8080", f.URL)
			},
		},
		{
			name: "when the host of the controller has an IPv6 address, the default url has it in brackets",
			file: noURL + "  - {address: \"2001:db8::10\", roles: [nats, controller, agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://[2001:db8::10]:8080", f.URL)
			},
		},
		{
			name: "when the host of the controller has an IPv6 address and a port of SSH, the default url has only the address",
			file: noURL + "  - {address: \"[2001:db8::10]:2222\", roles: [nats, controller, agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal("https://[2001:db8::10]:8080", f.URL)
			},
		},
		{
			name: "when the url is not one, it is refused",
			file: "url: ops.example.com\n" + noURL + "  - {address: a, roles: [nats, controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "http_url")
			},
		},
		{
			name: "when the file has no url and no controller, the error is about the controller",
			file: noURL + "  - {address: a, roles: [agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "0 hosts have the role controller: give it to one")
			},
		},
		{
			name: "when no host has the controller, it is refused",
			file: head + "  - {address: a, roles: [agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "0 hosts have the role controller")
			},
		},
		{
			name: "when two hosts have the controller, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [nats, controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "2 hosts have the role controller")
			},
		},
		{
			name: "when a label has a , it is refused, as it would add a label",
			file: head + "  - {address: a, roles: [nats, controller, agent], labels: {group: \"a,role=x\"}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(
					err,
					`the host a has the label "group"="a,role=x": a label has no , and no =`,
				)
			},
		},
		{
			name: "when binaries has a platform that a release has no binary of, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"binaries: {darwin/arm64: /osapi}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "binaries has darwin/arm64: give linux/amd64 or linux/arm64")
			},
		},
		{
			name: "when a host leaves, its line has remove, and can have its machine ID",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [agent], remove: true}\n" +
				"  - {address: c, machine_id: " + leavingID + ", roles: [agent], remove: true}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.True(f.Hosts[1].Remove)
				s.Equal(leavingID, f.Hosts[2].MachineID)
			},
		},
		{
			name: "when the host of the controller leaves, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent], remove: true}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a has remove and the role nats or controller")
			},
		},
		{
			name: "when a host that stays has a machine ID, it is refused",
			file: head + "  - {address: a, machine_id: " + leavingID +
				", roles: [nats, controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a has machine_id and no remove")
			},
		},
		{
			name: "when the machine ID of a host that leaves is not 32 hex digits, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, machine_id: web-02, roles: [agent], remove: true}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "MachineID")
			},
		},
		{
			name: "when a host is in the file two times, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: a, roles: [agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a is in the file two times")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			if tc.file != "" {
				s.Require().NoError(fs.WriteFile("/c.yaml", []byte(tc.file), 0o600))
			}
			tc.validateFunc(cluster.Load(s.T().Context(), fs, "/c.yaml"))
		})
	}
}
