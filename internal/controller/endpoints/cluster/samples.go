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
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
)

// The samples of the examples, which the docs page of each command shows.
var (
	sampleSpec = clusterspec.Spec{
		URL:     "https://ops.example.com",
		Version: "v0.3.0",
		Hosts: []clusterspec.Host{
			{
				Address:   "192.0.2.10",
				MachineID: "eccbc87e4b5ce2fe28308fd9f2a7baf3",
				Roles: []clusterspec.HostRole{
					clusterspec.RoleNATS, clusterspec.RoleController, clusterspec.RoleAgent,
				},
			},
			{
				Address:   "192.0.2.11",
				MachineID: "d530664edc1c431eb5ef1e9dfd6617a5",
				Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
				Labels:    map[string]string{"group": "web"},
			},
			{
				Address:   "192.0.2.12",
				MachineID: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
				Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
				Remove:    true,
			},
		},
	}
	sampleDetail = Detail{Revision: 3, Spec: sampleSpec}
	sampleUpdate = UpdateResult{Revision: 4}
	// sampleRollout waits for the approval of its second batch, after its
	// canary.
	sampleRollout = clusterspec.Status{
		Revision:    7,
		State:       clusterspec.RolloutWaiting,
		MaxFailures: 1,
		Gate:        sampleGate,
		StateCounts: map[clusterspec.HostState]int{
			clusterspec.HostDone:    1,
			clusterspec.HostWaiting: 2,
		},
		Batches: []clusterspec.BatchStatus{
			{
				Number: 1, State: clusterspec.BatchDone, Started: sampleAt,
				Gates: []clusterspec.GateStatus{{
					ID: "7-1", Kind: clusterspec.GateApproval, State: clusterspec.GateApproved,
					By: "alice", At: sampleAt,
				}},
				Hosts: []clusterspec.HostStatus{{
					MachineID: "d530664edc1c431eb5ef1e9dfd6617a5", Address: "192.0.2.11",
					Hostname: "web-01", State: clusterspec.HostDone, At: sampleAt.Add(time.Minute),
				}},
			},
			{
				Number: 2, State: clusterspec.BatchPending,
				Gates: []clusterspec.GateStatus{{
					ID: sampleGate, Kind: clusterspec.GateApproval, State: clusterspec.GatePending,
					At: sampleAt.Add(time.Minute),
				}},
				Hosts: []clusterspec.HostStatus{
					{
						MachineID: "0cc175b9c0f1b6a831c399e269772661", Address: "192.0.2.12",
						Hostname: "web-02", State: clusterspec.HostWaiting,
					},
					{
						MachineID: "92eb5ffee6ae2fec3ad71c777531578f", Address: "192.0.2.13",
						Hostname: "web-03", State: clusterspec.HostWaiting,
					},
				},
			},
		},
	}
)

// sampleAt is when the samples of the rollout started.
var sampleAt = time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)

// sampleGate is the ID of the gate of the examples and the samples.
const sampleGate = "7-2"

// The samples of the migrations: the state of one migration on two hosts,
// and its plan on the host where it is pending.
var (
	samplePending    = sampleMove("pending", "the install did not run it yet", "", "")
	sampleWeb        = sampleHost("web-01", sampleSpec.Hosts[1], samplePending)
	sampleMigrations = MigrationList{TotalItems: 2, Items: []MigrationHost{
		sampleHost("ops-01", sampleSpec.Hosts[0],
			sampleMove("ran", "", "v0.7.0", "2026-12-30T10:00:00Z")),
		sampleWeb,
	}}
	sampleMigrationPlan = MigrationPlan{Name: samplePending.Name, Hosts: []MigrationHost{
		sampleHost(sampleWeb.Host, sampleSpec.Hosts[1], sampleMove("pending", samplePending.Why,
			"", "", "/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log")),
	}}
)

// sampleMove is the migration of the samples in state, with why it did not
// run, the build and the time of its run, and what it changes.
func sampleMove(
	state string,
	why string,
	build string,
	at string,
	changes ...string,
) install.Migration {
	return install.Migration{
		Number: 5, Name: "move-audit-log", Module: "github.com/osapi-io/osapi",
		Doc:   "Move the audit log of the controller to its own directory",
		Stops: []string{"osapi-controller"}, State: state, Why: why, Build: build, Time: at,
		Changes: changes,
	}
}

// sampleHost is the host h of the spec of the samples, whose agent is
// hostname, with ms.
func sampleHost(
	hostname string,
	h clusterspec.Host,
	ms ...install.Migration,
) MigrationHost {
	return MigrationHost{
		Host: hostname, Address: h.Address, MachineID: h.MachineID, Agent: true, Migrations: ms,
	}
}
