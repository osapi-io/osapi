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

package clusterspec

import (
	"fmt"
	"net"
	"slices"
	"strings"
)

// Servers are where NATS and the controller run, which a spec cannot change.
// NATS holds the state of osapi, the spec included, and a NATS or a controller
// on another machine has none of it.
type Servers struct {
	// NATS are the machine IDs of the NATS servers of the registry.
	NATS []string
	// Controller is the machine ID of the controller that answers.
	Controller string
	// Stored is the spec that the controller has, or an empty one.
	Stored Spec
}

// Refuse says why hosts, the Hosts of a spec, cannot have the roles nats and
// controller that they have, or nothing when they can. Check refuses hosts
// that do not have each role one time, so Refuse passes them.
func (s Servers) Refuse(
	hosts any,
) string {
	list, _ := hosts.([]Host)
	nats, controller := holders(list, RoleNATS), holders(list, RoleController)
	if len(nats) != 1 || len(controller) != 1 {
		return ""
	}
	var problems []string
	if !slices.Contains(s.NATS, nats[0].MachineID) {
		problems = append(problems, moved(nats[0], RoleNATS, strings.Join(s.NATS, ", ")))
	}
	if controller[0].MachineID != s.Controller {
		problems = append(problems, moved(controller[0], RoleController, s.Controller))
	}
	// On two hosts, the configs of the two roles, the certificate of NATS and
	// the join of each agent name the address of the host of NATS.
	if stored := holders(s.Stored.Hosts, RoleNATS); len(stored) == 1 &&
		nats[0].MachineID != controller[0].MachineID &&
		HostOf(nats[0].Address) != HostOf(stored[0].Address) {
		problems = append(problems, fmt.Sprintf("%s has the role nats, and the address of NATS is "+
			"%s: a new address needs a new cluster", nats[0].Address, HostOf(stored[0].Address)))
	}

	return strings.Join(problems, "; ")
}

// moved says that h has role, and that role runs on the machine id.
func moved(
	h Host,
	role HostRole,
	id string,
) string {
	return fmt.Sprintf("%s has the role %s and the machine ID %s, and %s runs on the machine %s: "+
		"a different machine needs a new cluster", h.Address, role, h.MachineID, role, id)
}

// holders are the hosts of hosts that have role.
func holders(
	hosts []Host,
	role HostRole,
) []Host {
	var out []Host
	for _, h := range hosts {
		if slices.Contains(h.Roles, role) {
			out = append(out, h)
		}
	}

	return out
}

// HostOf is address, a host or host:port, with no port of SSH and no brackets
// of an IPv6 address.
func HostOf(
	address string,
) string {
	if h, _, err := net.SplitHostPort(address); err == nil {
		return h
	}

	return strings.TrimSuffix(strings.TrimPrefix(address, "["), "]")
}
