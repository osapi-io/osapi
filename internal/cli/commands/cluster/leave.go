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

package cluster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// members are the hosts of the Cluster spec that a run read before it
// changed the spec, the objects of its binaries, and the machine ID of each
// host of the file with remove, by its address.
type members struct {
	old      []client.ClusterHost
	binaries []string
	leaving  map[string]string
}

// readMembers reads the spec of the controller, and finds the machine ID of
// each host of f with remove, with no connection to the host. When the spec
// removes a host that f does not remove, it first writes the spec with no
// remove for it: else the reconciler removes osapi from a host that the run
// installs again. That spec has no binary: it is newer than the install of the
// controller, so its binaries would put the earlier build back on each host.
func readMembers(
	ctx context.Context,
	c *client.Client,
	f File,
) (members, error) {
	spec, _, err := readSpec(ctx, c)
	if err != nil {
		return members{}, err
	}
	m := members{old: spec.Hosts, leaving: map[string]string{}}
	for _, b := range spec.Binaries {
		m.binaries = append(m.binaries, b.Object)
	}
	ids := map[string]bool{}
	for _, h := range f.Hosts {
		if !h.Remove {
			continue
		}
		id, err := leavingID(ctx, c, h, spec.Hosts)
		if err != nil {
			return members{}, err
		}
		m.leaving[h.Address], ids[id] = id, true
	}
	stays := func(h client.ClusterHost) bool { return h.Remove && !ids[h.MachineID] }
	if !slices.ContainsFunc(spec.Hosts, stays) {
		return m, nil
	}
	_, err = putSpec(ctx, c, func(old client.ClusterSpec) any {
		old.Hosts = slices.Clone(old.Hosts)
		for i, h := range old.Hosts {
			old.Hosts[i].Remove = h.Remove && !stays(h)
		}
		old.Binaries = nil

		return old
	})

	return m, err
}

// leavingID is the machine ID of h, a host of the file with remove: that of
// its line, that of its address in old, the hosts of the spec, or that of
// the one agent whose name or address it is.
func leavingID(
	ctx context.Context,
	c *client.Client,
	h Host,
	old []client.ClusterHost,
) (string, error) {
	if h.MachineID != "" {
		return h.MachineID, nil
	}
	for _, o := range old {
		if o.Address == h.Address {
			return o.MachineID, nil
		}
	}
	var agents []client.AgentInfo
	if err := wait(ctx, func() error {
		r, err := c.Agent.List(ctx, client.AgentListParams{})
		if err == nil {
			agents = r.Data.Items
		}

		return answered(err)
	}); err != nil {
		return "", fmt.Errorf("read the agents, to find the machine ID of %s: %w", h.Address, err)
	}
	// The name of a host that is gone can be gone from the DNS too, and then
	// only the name of an agent can match.
	name := hostOf(h.Address)
	ips, err := addressesOf(ctx, name)
	if err != nil {
		ips = nil
	}
	var ids []string
	for _, a := range agents {
		if a.MachineID != "" && (hasName(a, name) || hasAddress(a, ips)) {
			ids = append(ids, a.MachineID)
		}
	}
	if len(ids) != 1 {
		return "", fmt.Errorf(
			"the host %s has remove, and the controller has no Cluster spec with "+
				"its address and not exactly one agent with its name or address: give its line "+
				"machine_id, or delete the line and run osapi client admission delete --machine-id "+
				"<machine ID>. osapi client admission list has the machine IDs",
			h.Address,
		)
	}

	return ids[0], nil
}

// dropped are the hosts of old that the new spec does not have, by their
// address or their machine ID, and that the controller still admits: they
// keep osapi.
func dropped(
	ctx context.Context,
	c *client.Client,
	old []client.ClusterHost,
	spec clusterspec.Spec,
) ([]DroppedHost, error) {
	var out []DroppedHost
	for _, o := range old {
		if slices.ContainsFunc(spec.Hosts, func(h clusterspec.Host) bool {
			return h.Address == o.Address || h.MachineID == o.MachineID
		}) {
			continue
		}
		admitted := false
		err := wait(ctx, func() error {
			r, err := c.Admission.Get(ctx, o.MachineID)
			if missing := new(client.NotFoundError); errors.As(err, &missing) {
				return nil
			}
			// An admitted host that asked again is pending, and still admitted.
			admitted = err == nil && (r.Data.State == types.AdmissionAdmitted ||
				r.Data.Previous == types.AdmissionAdmitted)

			return answered(err)
		})
		if err != nil {
			return nil, fmt.Errorf("read the admission of %s: %w", o.Address, err)
		}
		if admitted {
			out = append(out, DroppedHost{
				Address: o.Address, MachineID: o.MachineID, Line: removeLine(o),
			})
		}
	}

	return out, nil
}

// removeLine is the line of the cluster file that takes h out of the
// cluster. It has the machine ID, because the new spec does not have h.
func removeLine(
	h client.ClusterHost,
) string {
	var n yaml.Node
	line := struct {
		Address   string `yaml:"address"`
		MachineID string `yaml:"machine_id"`
		Roles     []Role `yaml:"roles,flow"`
		Remove    bool   `yaml:"remove"`
	}{h.Address, h.MachineID, []Role{RoleAgent}, true}
	//nolint:errcheck // strings and a bool always encode
	_ = n.Encode(line)
	n.Style = yaml.FlowStyle
	//nolint:errcheck // a node that Encode made always marshals
	data, _ := yaml.Marshal([]*yaml.Node{&n})

	return strings.TrimSpace(string(data))
}
