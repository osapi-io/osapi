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
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/clusterspec"
)

type PlanPublicTestSuite struct {
	suite.Suite
}

func TestPlanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PlanPublicTestSuite))
}

// planHosts are a host of NATS and the controller, n hosts with only an
// agent, each with the machine ID agent<i> in 32 characters, and a host that
// leaves.
func planHosts(
	n int,
) []clusterspec.Host {
	agent := []clusterspec.HostRole{clusterspec.RoleAgent}
	hosts := []clusterspec.Host{{
		MachineID: "server", Roles: []clusterspec.HostRole{
			clusterspec.RoleNATS, clusterspec.RoleController, clusterspec.RoleAgent,
		},
	}}
	for i := range n {
		hosts = append(hosts, clusterspec.Host{MachineID: planID(i), Roles: agent})
	}

	return append(hosts, clusterspec.Host{MachineID: "leaves", Roles: agent, Remove: true})
}

// planID is the machine ID of the host i of planHosts.
func planID(
	i int,
) string {
	return fmt.Sprintf("agent%027d", i)
}

// sizes are the batches of a plan, as the count of hosts of each.
func sizes(
	r *clusterspec.Rollout,
) []int {
	out := make([]int, 0, len(r.Batches))
	for _, b := range r.Batches {
		out = append(out, len(b.Hosts))
	}

	return out
}

func (s *PlanPublicTestSuite) TestPlan() {
	one := 1
	approval := []clusterspec.Gate{{Kind: clusterspec.GateApproval}}
	canary := &cluster.Rollout{MaxFailures: &one, Batches: []cluster.Batch{
		{Size: "1", Gates: approval}, {Size: "25%", Gates: approval}, {Size: "100%"},
	}}
	tests := []struct {
		name         string
		rollout      *cluster.Rollout
		hosts        []clusterspec.Host
		validateFunc func(*clusterspec.Rollout, error)
	}{
		{
			name:         "when the file has no rollout, there is no plan",
			hosts:        planHosts(3),
			validateFunc: func(r *clusterspec.Rollout, err error) { s.NoError(err); s.Nil(r) },
		},
		{
			name:         "when no host has only an agent, there is no plan",
			rollout:      canary,
			hosts:        planHosts(0),
			validateFunc: func(r *clusterspec.Rollout, err error) { s.NoError(err); s.Nil(r) },
		},
		{
			name:    "when the batches are a canary, a quarter and the rest, each has its gates",
			rollout: canary,
			hosts:   planHosts(9),
			validateFunc: func(r *clusterspec.Rollout, err error) {
				s.Require().NoError(err)
				s.Equal(1, r.MaxFailures)
				s.Equal([]int{1, 3, 5}, sizes(r))
				s.Equal(approval, r.Batches[0].Gates)
				s.Equal(approval, r.Batches[1].Gates)
				s.Empty(r.Batches[2].Gates)
				s.Equal([]string{planID(0)}, r.Batches[0].Hosts)
				s.Equal([]string{planID(1), planID(2), planID(3)}, r.Batches[1].Hosts)
			},
		},
		{
			name: "when the last item is a count, it repeats with its gates until each host has a batch",
			rollout: &cluster.Rollout{MaxFailures: &one, Batches: []cluster.Batch{
				{Size: "1"}, {Size: "2", Gates: approval},
			}},
			hosts: planHosts(6),
			validateFunc: func(r *clusterspec.Rollout, err error) {
				s.Require().NoError(err)
				s.Equal([]int{1, 2, 2, 1}, sizes(r))
				s.Empty(r.Batches[0].Gates)
				s.Equal(approval, r.Batches[3].Gates)
			},
		},
		{
			name:    "when a percent of few hosts is below one host, the batch has one",
			rollout: &cluster.Rollout{MaxFailures: &one, Batches: []cluster.Batch{{Size: "10%"}}},
			hosts:   planHosts(3),
			validateFunc: func(r *clusterspec.Rollout, err error) {
				s.Require().NoError(err)
				s.Equal([]int{1, 1, 1}, sizes(r))
			},
		},
		{
			name:    "when the items have more hosts than the plan, an item that gets none makes no batch",
			rollout: canary,
			hosts:   planHosts(1),
			validateFunc: func(r *clusterspec.Rollout, err error) {
				s.Require().NoError(err)
				s.Equal([]int{1}, sizes(r))
			},
		},
		{
			name:    "when the size of a batch is not a number, it is the error",
			rollout: &cluster.Rollout{MaxFailures: &one, Batches: []cluster.Batch{{Size: "x%"}}},
			hosts:   planHosts(3),
			validateFunc: func(r *clusterspec.Rollout, err error) {
				s.ErrorContains(err, `parse the size "x%" of a batch`)
				s.Nil(r)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(cluster.Plan(tc.rollout, tc.hosts))
		})
	}
}
