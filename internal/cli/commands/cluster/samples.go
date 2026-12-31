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
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
)

// The addresses of the hosts of the samples.
const (
	sampleController = "192.0.2.10"
	sampleAgent      = "192.0.2.11"
)

// sampleValid is the output of osapi cluster validate of a valid file.
var sampleValid = ValidateOutput{
	File: "osapi-cluster.yaml", Valid: true, Problems: []clusterspec.Problem{},
}

// sampleInvalid is the output of osapi cluster validate of a file whose
// config of a host breaks two rules.
var sampleInvalid = ValidateOutput{
	File: "osapi-cluster.yaml",
	Problems: []clusterspec.Problem{
		{
			Host: sampleController, Component: clusterspec.RoleController,
			Rule: config.RuleValue, Key: "controller.api.tls.key_file",
			Message: `breaks its rule "required_with=CertFile"`,
			Fix:     config.Checks.Fix(config.RuleValue),
		},
		{
			Host: sampleAgent, Component: clusterspec.RoleAgent,
			Rule: clusterspec.RuleSpec, Key: "agent.max_jobs", Message: "is not of the type int",
			Fix: clusterspec.Checks.Fix(clusterspec.RuleSpec),
		},
	},
	Fixes: map[string]any{
		clusterspec.RuleSpec: clusterspec.Checks.Fix(clusterspec.RuleSpec),
		config.RuleValue:     config.Checks.Fix(config.RuleValue),
	},
}

// The sample outputs of the examples, which the docs pages show.
var sampleApply = tallied(ApplyOutput{
	URL:      "https://ops.example.com",
	Token:    "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
	Revision: 1,
	Config:   "osapi.yaml",
	Hosts: []HostResult{
		{
			Address: sampleController, State: HostInstalled,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
		{Address: sampleAgent, State: HostInstalled, Roles: []Role{RoleAgent}},
	},
	Binaries: []BinaryResult{
		{Platform: "linux/amd64", Source: "/usr/local/bin/osapi"},
		{Platform: "linux/arm64", Source: "release v1.0.0", Verified: true},
	},
})

// sampleSame is the output of a second run of the same file and build, which
// changed no host and no spec.
var sampleSame = tallied(ApplyOutput{
	URL:      sampleApply.URL,
	Token:    sampleApply.Token,
	Revision: 1,
	Config:   sampleApply.Config,
	Hosts: []HostResult{
		{Address: sampleController, State: HostUnchanged, Roles: sampleApply.Hosts[0].Roles},
		{Address: sampleAgent, State: HostUnchanged, Roles: []Role{RoleAgent}},
	},
	Binaries: sampleApply.Binaries[:1],
})

// sampleDrop is the output of a run whose file has a host with remove, and
// no longer has a host that the controller admits.
var sampleDrop = tallied(ApplyOutput{
	URL:      sampleApply.URL,
	Token:    sampleApply.Token,
	Revision: 2,
	Config:   sampleApply.Config,
	Hosts: []HostResult{
		{Address: sampleController, State: HostUpdated, Roles: sampleApply.Hosts[0].Roles},
		{Address: sampleAgent, State: HostLeaving, Roles: []Role{RoleAgent}},
	},
	Binaries: sampleApply.Binaries[:1],
	Dropped: []DroppedHost{{
		Address:   "192.0.2.12",
		MachineID: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
		Line: "- {address: 192.0.2.12, machine_id: 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46, " +
			"roles: [agent], remove: true}",
	}},
})

// sampleLate is the output of a run that ended its wait with a late host.
var sampleLate = tallied(ApplyOutput{
	URL:      sampleApply.URL,
	Token:    sampleApply.Token,
	Revision: 3,
	Config:   sampleApply.Config,
	Hosts: []HostResult{
		{Address: sampleController, State: HostUpdated, Roles: sampleApply.Hosts[0].Roles},
		{
			Address: sampleAgent, State: HostUpdated, Roles: []Role{RoleAgent},
			Error: noAgent,
		},
	},
	Binaries: sampleApply.Binaries[:1],
})

// sampleNotReady is the output of a run with --wait whose agent did not get
// Ready.
var sampleNotReady = tallied(ApplyOutput{
	URL:      sampleApply.URL,
	Token:    sampleApply.Token,
	Revision: 4,
	Config:   sampleApply.Config,
	Hosts: []HostResult{
		{Address: sampleController, State: HostUnchanged, Roles: sampleApply.Hosts[0].Roles},
		{
			Address: sampleAgent, State: HostUpdated, Roles: []Role{RoleAgent},
			Error: "its agent is Cordoned, not Ready",
		},
	},
	Binaries: sampleApply.Binaries[:1],
})

// sampleUpgrade is the output of a run of a new build, which removed the
// binary of a build that the Cluster spec on the controller did not name.
var sampleUpgrade = tallied(ApplyOutput{
	URL:      sampleApply.URL,
	Token:    sampleApply.Token,
	Revision: 5,
	Config:   sampleApply.Config,
	Hosts: []HostResult{
		{Address: sampleController, State: HostUpdated, Roles: sampleApply.Hosts[0].Roles},
		{Address: sampleAgent, State: HostUpdated, Roles: []Role{RoleAgent}},
	},
	Binaries: sampleApply.Binaries[:1],
	Removed:  []string{"osapi-v0.9.0-linux-amd64"},
})

// sampleStatus is the output of osapi cluster status of a spec with no plan,
// whose second host has no agent in the registry.
var sampleStatus = statusOf(StatusOutput{
	Revision: 3,
	Hosts: []HostResult{
		{
			Address: sampleController, State: HostDone,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
		{
			Address: sampleAgent, State: HostLate, Roles: []Role{RoleAgent},
			Error: noAgent,
		},
	},
})

// sampleStatusRollout is the output of osapi cluster status --watch of a
// rollout that waits at the gate of its second batch.
var sampleStatusRollout = statusOf(StatusOutput{
	Revision: 7,
	Hosts: []HostResult{
		{
			Address: sampleController, State: HostDone,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
		{Address: sampleAgent, State: HostDone, Roles: []Role{RoleAgent}},
		{Address: "192.0.2.12", State: HostWaiting, Roles: []Role{RoleAgent}},
	},
	Rollout: &RolloutResult{
		Revision: 7, State: "waiting", Gate: "7-2", MaxFailures: 1,
		Next: "osapi client cluster rollout approve --id 7-2",
	},
})

// statusOf is o with the count of its hosts in each state, and the hosts
// that need attention.
func statusOf(
	o StatusOutput,
) StatusOutput {
	o.StateCounts, o.Attention = tally(o.Hosts)

	return o
}

// tallied is o with the count of its hosts in each state, and the hosts that
// need attention, as apply gives them at its end.
func tallied(
	o ApplyOutput,
) ApplyOutput {
	o.tally()

	return o
}

// sampleReset is the output of the example of reset.
var sampleReset = ResetOutput{
	Hosts: []HostResult{
		{Address: sampleAgent, State: HostRemoved, Roles: []Role{RoleAgent}},
		{
			Address: sampleController, State: HostRemoved,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
	},
}

// The migration of the samples, and its module.
const (
	sampleMigration = "move-audit-log"
	sampleModule    = "github.com/osapi-io/osapi"
)

// sampleMoved is a migration that ran on a host.
var sampleMoved = install.Migration{
	Number: 5, Name: sampleMigration, Module: sampleModule,
	Doc: "Move the audit log of the controller to its own directory", State: "ran",
	Stops: []string{"osapi-controller"}, Time: "2026-12-30T10:00:00Z", Build: "v0.7.0",
}

// samplePending is the migration of sampleMoved on a host that did not run
// it yet.
var samplePending = install.Migration{
	Number: 5, Name: sampleMigration, Module: sampleModule,
	Doc: "Move the audit log of the controller to its own directory", State: "pending",
	Stops: []string{"osapi-controller"}, Why: "the install did not run it yet",
	Changes: []string{"/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"},
}

// sampleMigrationStatus is the state of the migration on two hosts.
var sampleMigrationStatus = MigrationStatusOutput{Hosts: []MigrationHost{
	{Address: sampleController, Migrations: []install.Migration{sampleMoved}},
	{Address: sampleAgent, Migrations: []install.Migration{
		{
			Number: 5, Name: sampleMigration, Module: sampleModule,
			Doc: samplePending.Doc, State: "pending", Stops: samplePending.Stops,
			Why: "the install did not run it yet",
		},
	}},
}}

// sampleMigrationGet is what the migration changes on the host where it is
// pending.
var sampleMigrationGet = MigrationGetOutput{Name: sampleMigration, Hosts: []MigrationHost{
	{Address: sampleController, Migrations: []install.Migration{}},
	{Address: sampleAgent, Migrations: []install.Migration{samplePending}},
}}
