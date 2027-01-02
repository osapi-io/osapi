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
)

// GetInput is get's input, which has none: a controller has one spec.
type GetInput struct{}

// Detail is the spec and its revision: revision 0 and no spec when the
// controller has none.
type Detail struct {
	_ struct{} `schema:"ClusterDetail" title:"Cluster spec"`

	Revision int              `json:"revision"      doc:"The revision of the spec, which an update names." example:"3"`
	Spec     clusterspec.Spec `json:"spec,omitzero"                                                                    table:"-"`
}

// UpdateInput is the spec to write, as a file of YAML or JSON, and the
// revision that the writer read.
type UpdateInput struct {
	Revision int    `json:"revision" in:"form" validate:"min=0"                                   doc:"The revision that the writer read, 0 when the controller has no spec. A different revision is 409." default:"0"`
	File     []byte `json:"file"     in:"form" validate:"required,min=1,max=1048576,cluster_spec" doc:"The spec, as YAML or JSON."`
}

// DeleteInput is the revision of the spec to delete, which the caller read.
type DeleteInput struct {
	Revision int `json:"revision" in:"query" validate:"required,min=1" doc:"The revision that the caller read. A different revision is 409." example:"3"`
}

// UpdateResult is the new revision of the spec.
type UpdateResult struct {
	_ struct{} `schema:"ClusterUpdateResult"`

	Revision int `json:"revision" doc:"The revision of the spec that the update wrote." example:"4"`
}

// RolloutInput is the input of rollout, which has none: a spec has one
// rollout.
type RolloutInput struct{}

// GateInput names the pending gate that an admin approves.
type GateInput struct {
	ID string `json:"id" in:"path" validate:"required,max=24" doc:"The ID of the gate: the revision of the spec and the number of its batch, as osapi client cluster rollout get gives it." example:"7-2"`
}

// DenyGateInput names a pending gate, and why an admin denies it.
type DenyGateInput struct {
	ID   string          `json:"id"   in:"path" validate:"required,max=24" doc:"The ID of the gate: the revision of the spec and the number of its batch, as osapi client cluster rollout get gives it." example:"7-2"`
	Body DenyGateRequest `json:"body" in:"body" validate:"required"`
}

// DenyGateRequest is why an admin denies a gate.
type DenyGateRequest struct {
	Reason string `json:"reason" validate:"required,min=1,max=1024" doc:"Why the gate is denied, which the rollout shows." example:"the canary logs errors"`
}

// ResumeInput is the revision of the rollout to resume, which the caller
// read.
type ResumeInput struct {
	Revision int `json:"revision" in:"path" validate:"required,min=1" doc:"The revision of the rollout that the caller read, as osapi client cluster rollout get gives it. A different revision is 409." example:"7"`
}

// MigrationsInput is the input of migrations, which has none: the
// controller has one build.
type MigrationsInput struct{}

// MigrationInput names the migration whose plan to read.
type MigrationInput struct {
	Name string `json:"name" in:"path" validate:"required,min=1,max=255" doc:"The name of the migration, as osapi dsl migration list gives it, such as move-audit-log." example:"move-audit-log"`
}

// MigrationList is the state of each migration of the build of the
// controller on each host.
type MigrationList struct {
	_ struct{} `schema:"ClusterMigrationList"`

	Items      []MigrationHost `json:"items"       doc:"Each host that stays in the Cluster spec, in its order, then each other agent of the registry." table:"sections" empty:"A host appears here when the Cluster spec names it or its agent connects."`
	TotalItems int             `json:"total_items" doc:"The number of hosts."`
}

// MigrationPlan is what one migration changes on each host where it is
// pending.
type MigrationPlan struct {
	_ struct{} `schema:"ClusterMigrationPlan" title:"Migration"`

	Name  string          `json:"name"  doc:"The name of the migration."                                                                                                          example:"move-audit-log"`
	Hosts []MigrationHost `json:"hosts" doc:"Each host where the migration did not run, from the ledger that its agent sends, with the plan that the install of its agent reads."                          table:"sections" empty:"The migration ran on each host."`
}

// MigrationHost is one host and its migrations: in the state of each, or in
// the plan of one.
type MigrationHost struct {
	_ struct{} `schema:"ClusterMigrationHost"`

	Host       string              `json:"host"              doc:"The hostname of the agent of the host, or the address of a host of the spec with no agent."                                                            example:"web-01"`
	Address    string              `json:"address,omitempty" doc:"The address of the host in the Cluster spec. Absent for an agent that the spec does not name."                                                         example:"192.0.2.11"`
	MachineID  string              `json:"machine_id"        doc:"The machine ID of the host."                                                                                                                           example:"d530664edc1c431eb5ef1e9dfd6617a5"`
	Agent      bool                `json:"agent"             doc:"Whether the registry has an agent of the host. A host with no agent has no state and no plan."`
	Note       string              `json:"note,omitempty"    doc:"Why the host has no state or no plan of a migration: its agent sends no row of the ledger, its build does not have the migration, or the read failed."`
	Migrations []install.Migration `json:"migrations"        doc:"Each migration of the build of the controller, by module and by number, with its state on the host; or the migration of a plan, with what it changes."`
}
