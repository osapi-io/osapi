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
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
)

type FilePublicTestSuite struct {
	suite.Suite
}

func TestFilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(FilePublicTestSuite))
}

func (s *FilePublicTestSuite) TestLoad() {
	const head = "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n"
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
				s.Equal("alice", f.SSH.User)
				s.Len(f.Hosts, 2)
				s.Equal(map[string]string{"group": "web"}, f.Hosts[1].Labels)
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
			name: "when a role is not one, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent, web]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "/c.yaml: ")
			},
		},
		{
			name: "when the controller has no NATS, it is refused",
			file: head + "  - {address: a, roles: [controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host a: give nats and controller to the same host")
			},
		},
		{
			name: "when NATS is on a host with no controller, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [nats, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host b: give nats and controller to the same host")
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
			name: "when the host of the controller runs osapi itself, it needs no agent",
			file: head + "  - {address: hub, roles: [nats, controller], " +
				"external: {binary: /opt/osapi/bin/osapi, config: /opt/osapi/hub.yaml}}\n" +
				"  - {address: b, roles: [agent]}\n",
			validateFunc: func(f cluster.File, err error) {
				s.Require().NoError(err)
				s.Equal(&cluster.External{
					Binary: "/opt/osapi/bin/osapi", Config: "/opt/osapi/hub.yaml",
				}, f.Hosts[0].External)
			},
		},
		{
			name: "when a host of an agent has external, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [agent], external: {binary: /osapi, config: /c.yaml}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "the host b has external: only the host of the controller")
			},
		},
		{
			name: "when external has a relative path, it is refused",
			file: head + "  - {address: a, roles: [nats, controller], " +
				"external: {binary: osapi, config: /c.yaml}}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "startswith")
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
			name: "when no host has the controller, it is refused",
			file: head + "  - {address: a, roles: [agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "0 hosts have the controller")
			},
		},
		{
			name: "when two hosts have the controller, it is refused",
			file: head + "  - {address: a, roles: [nats, controller, agent]}\n" +
				"  - {address: b, roles: [nats, controller, agent]}\n",
			validateFunc: func(_ cluster.File, err error) {
				s.ErrorContains(err, "2 hosts have the controller")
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
