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

	"github.com/osapi-io/osapi/internal/clusterspec"
)

// The machine IDs of the hosts of the tests.
const (
	firstID  = "eccbc87e4b5ce2fe28308fd9f2a7baf3"
	secondID = "d530664edc1c431eb5ef1e9dfd6617a5"
	otherID  = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46"
)

type ServersPublicTestSuite struct {
	suite.Suite
}

// host is a host at address with the machine ID id and roles.
func host(
	address string,
	id string,
	roles ...clusterspec.HostRole,
) clusterspec.Host {
	return clusterspec.Host{Address: address, MachineID: id, Roles: roles}
}

func (s *ServersPublicTestSuite) TestRefuse() {
	const nats, controller, agent = clusterspec.RoleNATS, clusterspec.RoleController,
		clusterspec.RoleAgent
	split := []clusterspec.Host{
		host("192.0.2.10", firstID, nats, agent), host("192.0.2.11", secondID, controller, agent),
	}
	tests := []struct {
		name   string
		nats   []string
		stored []clusterspec.Host
		hosts  any
		want   string
	}{
		{
			name:  "when one host has the two roles and each runs there, it passes",
			nats:  []string{secondID},
			hosts: []clusterspec.Host{host("192.0.2.11", secondID, nats, controller, agent)},
		},
		{
			name:   "when one host has the two roles, it can get a new address",
			nats:   []string{secondID},
			stored: []clusterspec.Host{host("192.0.2.11", secondID, nats, controller, agent)},
			hosts:  []clusterspec.Host{host("192.0.2.20", secondID, nats, controller, agent)},
		},
		{
			name: "when two hosts have the roles and each runs there, it passes",
			nats: []string{otherID, firstID}, stored: split, hosts: split,
		},
		{
			name: "when there is no stored spec, two hosts pass",
			nats: []string{firstID}, hosts: split,
		},
		{
			name: "when the host with the controller has a new address, it passes",
			nats: []string{firstID}, stored: split,
			hosts: []clusterspec.Host{split[0], host("192.0.2.20", secondID, controller, agent)},
		},
		{
			name: "when only the port of SSH of the host with nats changed, it passes",
			nats: []string{firstID}, stored: split,
			hosts: []clusterspec.Host{host("192.0.2.10:2222", firstID, nats, agent), split[1]},
		},
		{
			name:  "when nats moves, it names the two machines",
			nats:  []string{otherID},
			hosts: split,
			want: "192.0.2.10 has the role nats and the machine ID " + firstID + ", and nats runs on " +
				"the machine " + otherID + ": a different machine needs a new cluster",
		},
		{
			name: "when the controller moves, it names the two machines",
			nats: []string{firstID},
			hosts: []clusterspec.Host{
				split[0], host("192.0.2.12", otherID, controller, agent),
			},
			want: "192.0.2.12 has the role controller and the machine ID " + otherID +
				", and controller runs on the machine " + secondID +
				": a different machine needs a new cluster",
		},
		{
			name: "when the host with nats of two hosts has a new address, it names the two",
			nats: []string{firstID}, stored: split,
			hosts: []clusterspec.Host{host("192.0.2.20", firstID, nats, agent), split[1]},
			want: "192.0.2.20 has the role nats, and the address of NATS is 192.0.2.10: " +
				"a new address needs a new cluster",
		},
		{
			name: "when two hosts have nats, it passes, and Check refuses them",
			nats: []string{otherID},
			hosts: []clusterspec.Host{
				host("192.0.2.10", firstID, nats), host("192.0.2.11", secondID, nats, controller),
			},
		},
		{
			name: "when the value has no hosts, it passes",
			nats: []string{otherID}, hosts: "none",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, clusterspec.Servers{
				NATS: tc.nats, Controller: secondID, Stored: clusterspec.Spec{Hosts: tc.stored},
			}.Refuse(tc.hosts))
		})
	}
}

func (s *ServersPublicTestSuite) TestHostOf() {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "when it has no port, it is the host", address: "192.0.2.10", want: "192.0.2.10"},
		{name: "when it has a port, the port goes", address: "web-01:2222", want: "web-01"},
		{name: "when it is IPv6, the brackets go", address: "[2001:db8::1]", want: "2001:db8::1"},
		{
			name:    "when it is IPv6 with a port, both go",
			address: "[2001:db8::1]:22", want: "2001:db8::1",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, clusterspec.HostOf(tc.address))
		})
	}
}

func TestServersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServersPublicTestSuite))
}
