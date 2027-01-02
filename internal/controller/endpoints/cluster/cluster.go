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

// Package cluster is the endpoint group of the Cluster spec: the hosts of
// osapi, what each one runs, and the config of each component. The spec is
// in internal/clusterspec, and the Cluster reconciler reads it.
package cluster

import (
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the cluster group's definition.
var Group = endpoint.Register(endpoint.Define(
	"cluster", "The Cluster spec: the hosts of osapi and what each runs",
	endpoint.Area(types.AreaFleet),
	endpoint.Title("Cluster API"),
	endpoint.Tag("cluster", "Cluster",
		"Read and write the Cluster spec, which the Cluster reconciler makes true on each host."),
	endpoint.Uses[Deps](),
	endpoint.SubDoc("rollout", "Read the rollout of the Cluster spec, and decide on its gates"),
	endpoint.SubDoc("migration",
		"Read the state of each migration on each host, and what one pending migration changes"),
	endpoint.Get[GetInput, Detail]("get").
		Handle(Get).
		ID("GetCluster").
		Describe("Get the Cluster spec").
		Explain("Returns the Cluster spec and its revision: each host of osapi, its roles, "+
			"its labels and its enabled list, the version of osapi, and the config of each component. "+
			"A controller with no spec returns revision 0 and no spec.").
		Returns("The Cluster spec.").
		Command("Get the Cluster spec",
			"osapi cluster apply writes the spec. Its revision is what an update names.").
		Example("").
		Prints(sampleDetail).
		Example("--json").
		Errors(endpoint.Unavailable(ErrOff, "The config names no bucket for the spec.")),
	endpoint.Put[UpdateInput, UpdateResult]("update").
		AdminOnly().
		Fails("a negative revision", UpdateInput{Revision: -1, File: []byte("url: x")}).
		Fails("no file", UpdateInput{}).
		Fails("an empty file", UpdateInput{File: []byte{}}).
		Fails("a file over 1 MiB", UpdateInput{File: make([]byte, 1048577)}).
		Fails("a spec with no hosts", UpdateInput{File: []byte("url: https://ops.example.com\nversion: v0.3.0\nhosts: []\n")}).
		Handle(Update).
		ID("PutCluster").
		Describe("Write the Cluster spec").
		Explain("Writes the Cluster spec in place of the revision that the writer read, "+
			"0 when the controller has none. The spec is a file of YAML or JSON. The Cluster "+
			"reconciler makes it true on each host. A host with remove leaves the cluster: the "+
			"reconciler removes osapi from it, and deletes the admission record of its agent. "+
			"A host that the file no longer names keeps osapi. One host has nats and one host "+
			"has controller, the same host or two hosts. Each one has the machine ID of the "+
			"host on which that role runs now, because neither role moves, and neither host can "+
			"leave. With two hosts, the host with nats also keeps its address.").
		Returns("The new revision.").
		Command("Write the Cluster spec",
			"The file is the spec, as YAML or JSON. osapi cluster apply writes it after it\n"+
				"installs each host. A different revision is a conflict: read the spec again,\n"+
				"and write it on the new revision. To take a host out of the cluster, give its\n"+
				"line remove: true, and delete the line when osapi client reconciler get\n"+
				"--name cluster shows the note removed.").
		Example("--file cluster.yaml --revision 3").
		Prints(sampleUpdate).
		Check("client cluster get", "", "revision", "{out.revision}").
		Errors(
			endpoint.Conflict(clusterspec.ErrConflict, "The spec changed after it was read."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		).
		Status(http.StatusOK),
	endpoint.Delete[DeleteInput, struct{}]("delete").
		AdminOnly().
		Fails("no revision", DeleteInput{}).
		Fails("a negative revision", DeleteInput{Revision: -1}).
		Handle(Delete).
		ID("DeleteCluster").
		Describe("Delete the Cluster spec").
		Explain("Deletes the Cluster spec at the revision that the caller read. It removes nothing "+
			"from a host: each host keeps osapi and its config, and the Cluster reconciler no "+
			"longer changes it. The result of each host goes at the next resync of the reconciler, "+
			"in an hour or less. An update after it names revision 0. To take osapi off a host, give "+
			"its line remove in the spec instead.").
		Returns("The spec is deleted.").
		Status(http.StatusNoContent).
		Command("Delete the Cluster spec",
			"It removes nothing from a host: each host keeps osapi and its config, and the\n"+
				"Cluster reconciler no longer changes it. A different revision is a conflict:\n"+
				"read the spec again. The next osapi cluster apply writes a new spec. To take\n"+
				"osapi off a host, give its line remove: true in the spec instead.").
		Example("--revision 3").
		Check("client cluster get", "", "revision", 0).
		Errors(
			endpoint.Conflict(clusterspec.ErrConflict,
				"The spec changed after it was read, or there is none."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
	endpoint.Get[RolloutInput, clusterspec.Status]("rollout").
		Handle(Rollout).
		Sub("rollout").
		Use("get").
		ID("GetClusterRollout").
		Describe("Get the rollout of the Cluster spec").
		Explain("Returns the rollout of the plan of the Cluster spec, which osapi cluster apply "+
			"fixes from the rollout block of the cluster file: the state of the rollout, the "+
			"failed hosts and the failures that it allows, the gate that waits for an admin, the "+
			"count of the hosts in each state, and each batch with its gates and its hosts. A "+
			"host is waiting, running, done, failed or held. A held host had no agent in the "+
			"registry one minute after its batch started, and is not a failure. A gate is "+
			"waiting, pending, approved or denied. The rollout is none with no plan, running, "+
			"waiting while a gate is pending, stopped when the failed hosts pass the budget or "+
			"an admin denied a gate, or done.").
		Returns("The rollout.").
		Command("Get the rollout of the Cluster spec",
			"Each batch of the plan, in order, with its gates and the state of each host.\n"+
				"A batch starts when each host of the batch before it is done, failed or\n"+
				"held, and each of its gates is open. A pending gate waits for osapi client\n"+
				"cluster rollout approve or deny. osapi client cluster rollout resume\n"+
				"retries the failed and the held hosts.").
		Example("").
		Prints(sampleRollout).
		Example("--json").
		Errors(endpoint.Unavailable(ErrOff, "The config names no bucket for the spec.")),
	endpoint.Post[GateInput, struct{}]("approve").
		AdminOnly().
		Fails("no ID", GateInput{}).
		Fails("an ID over 24 characters", GateInput{ID: strings.Repeat("7", 25)}).
		Status(http.StatusNoContent).
		Handle(Approve).
		Sub("rollout").
		Key("id").
		Action("approve").
		Says("approved").
		ID("ApproveClusterGate").
		Describe("Approve a gate of the rollout").
		Explain("Approves the pending approval gate of the ID, with the subject of the token "+
			"and the time. The batch of the gate starts at the next reconcile of its hosts, "+
			"when its other gates are open. An ID with no pending gate is a 404.").
		Returns("The gate is approved.").
		Command("Approve a gate of the rollout",
			"Read the rollout with osapi client cluster rollout get first: the hosts of the\n"+
				"batches before the gate, their errors and the failures. The batch of the\n"+
				"gate starts at once.").
		Example("--id 7-2").
		NoCheck("the example decides on a gate that only a rollout of a plan has, and the "+
			"spec of the suite has no host with only an agent").
		Errors(
			endpoint.NotFound(ErrNoGate, "The rollout has no pending gate with the ID."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
	endpoint.Post[DenyGateInput, struct{}]("deny").
		AdminOnly().
		Fails("no ID", DenyGateInput{Body: DenyGateRequest{Reason: "the canary logs errors"}}).
		Fails("an ID over 24 characters", DenyGateInput{
			ID: strings.Repeat("7", 25), Body: DenyGateRequest{Reason: "the canary logs errors"},
		}).
		Fails("no reason", DenyGateInput{ID: sampleGate}).
		Fails("a reason over 1024 characters", DenyGateInput{
			ID: sampleGate, Body: DenyGateRequest{Reason: strings.Repeat("a", 1025)},
		}).
		Status(http.StatusNoContent).
		Handle(Deny).
		Sub("rollout").
		Key("id").
		Action("deny").
		Says("denied").
		ID("DenyClusterGate").
		Describe("Deny a gate of the rollout").
		Explain("Denies the pending approval gate of the ID, with the subject of the token, "+
			"the time and the reason. The rollout stops: no other host starts. A resume puts "+
			"the gate back to pending. An ID with no pending gate is a 404.").
		Returns("The gate is denied.").
		Command("Deny a gate of the rollout",
			"The rollout stops, and no other host starts. osapi client cluster rollout\n"+
				"resume puts the gate back to pending, and a new osapi cluster apply makes a\n"+
				"new plan.").
		Example("--id 7-2 --reason \"the canary logs errors\"").
		NoCheck("the example decides on a gate that only a rollout of a plan has, and the "+
			"spec of the suite has no host with only an agent").
		Errors(
			endpoint.NotFound(ErrNoGate, "The rollout has no pending gate with the ID."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
	endpoint.Post[ResumeInput, struct{}]("resume").
		AdminOnly().
		Fails("no revision", ResumeInput{}).
		Fails("a negative revision", ResumeInput{Revision: -1}).
		Status(http.StatusNoContent).
		Handle(Resume).
		Sub("rollout").
		Key("revision").
		Action("resume").
		Says("resumed").
		ID("ResumeClusterRollout").
		Describe("Resume the rollout of the Cluster spec").
		Explain("Puts each failed and each held host of the rollout of the revision back in "+
			"its batch, and each denied gate back to pending. The Cluster reconciler then "+
			"updates those hosts again, and the rollout goes on. A batch that started stays "+
			"started. A revision that is not the one of the rollout, and a rollout with no "+
			"failed host, no held host and no denied gate, are a 409.").
		Returns("The rollout is resumed.").
		Command("Resume the rollout of the Cluster spec",
			"Retries only the failed and the held hosts of the stored plan, and puts a\n"+
				"denied gate back to pending. Fix the cause that the error of each failed\n"+
				"host names, and start the agent of each held host, first.").
		Example("--revision 7").
		NoCheck("the example resumes a rollout with a failed host, a held host or a denied "+
			"gate, which only a spec with a host that has only an agent has").
		Errors(
			endpoint.Conflict(ErrStale, "The rollout is of another revision."),
			endpoint.Conflict(ErrNothing, "The rollout has no failed host, no held host and "+
				"no denied gate."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
	endpoint.Get[MigrationsInput, MigrationList]("migrations").
		Handle(Migrations).
		Sub("migration").
		Use("list").
		ID("ListClusterMigrations").
		Describe("List the state of each migration on each host").
		Explain("Returns the state of each migration of the build of the controller on each "+
			"host, by module and by number: ran, pending, or failed with the error. The state "+
			"comes from the ledger that the agent of the host sends with its registration. The "+
			"list has each host that stays in the Cluster spec, in its order, then each other "+
			"agent of the registry, by hostname. A host with no agent in the registry has agent "+
			"false and no state. An agent that sends no row of the ledger has a note. A token "+
			"with a scope sees only the agents of its scope. An agent that the spec does not "+
			"name shows only to a token with agent:read. It sends no job.").
		Returns("The state of each migration on each host.").
		Command("List the state of each migration on each host",
			"Each migration of the build of the controller, by module and by number, has its\n"+
				"state on each host: ran, pending, or failed with the error. A pending migration\n"+
				"after a failed one waits for it. The state comes from the ledger that the agent\n"+
				"of each host sends with its registration. Thus it needs no cluster file and no\n"+
				"SSH. osapi client cluster migration get shows what one pending migration changes.").
		Notes("A token with a scope sees only the agents of its scope, and no host of the "+
			"Cluster spec that has no agent. The agents that the spec does not name need "+
			"agent:read too, as osapi client agent list does.").
		Example("").
		Prints(sampleMigrations).
		Example("--json").
		Errors(endpoint.Unavailable(ErrOff, "The config names no bucket for the spec.")),
	endpoint.Get[MigrationInput, MigrationPlan]("migration").
		Fails("a name over 255 characters", MigrationInput{Name: strings.Repeat("a", 256)}).
		Handle(Migration).
		Sub("migration").
		Use("get").
		ID("GetClusterMigration").
		Permission(installRead).
		Describe("Get what one migration changes on each host where it is pending").
		Explain("Returns what the migration of the name changes on each host where it did not "+
			"run, from the ledger that the agent of the host sends. To the agent of each such host, "+
			"it sends install get, the read of the plan of the install, which reads the plan of "+
			"the migration with the build of the agent. A host whose build does not have the "+
			"migration has a note: osapi cluster apply --dry-run plans the new build over SSH. A "+
			"host of the Cluster spec with no agent in the registry has agent false. It needs "+
			"install:read, the permission of install get, and cluster:read, because it names the "+
			"hosts of the spec. It reads at most 16 hosts at a time, for at most 5 minutes: a "+
			"host that it did not read in time has a note. A token with a scope sees "+
			"only the agents of its scope. An agent that the spec does not name shows only to "+
			"a token with agent:read. An agent that is pending, or whose registration does "+
			"not verify, gets no job. A name that no migration of the build of the controller "+
			"has is a 404.").
		Returns("What the migration changes on each host where it is pending.").
		Command("Get what one migration changes on each host where it is pending",
			"The agent of each host where the migration did not run reads its plan, with the\n"+
				"build of the agent, as osapi install --dry-run does. It changes no host. To\n"+
				"preview a build that the fleet does not run yet, osapi cluster apply --dry-run\n"+
				"plans it over SSH.").
		Notes("It needs install:read, the permission of install get, and cluster:read, because "+
			"the plan names the hosts of the Cluster spec. A token with no cluster:read gets a "+
			"403. A token with a scope sees only the agents of its scope, and an agent that the "+
			"spec does not name shows only to a token with agent:read. It reads at most 16 "+
			"hosts at a time, for at most 5 minutes, less than the CLI waits: a host that it "+
			"did not read in time has a note. Only a migration of the build of the controller has a plan: a "+
			"different name is a 404. A host whose build does not have the migration has a note, "+
			"such as in a rollout before the upgrade of the host. An agent that is pending, or "+
			"whose registration does not verify, gets no job, and its note says why. A read that "+
			"fails gives its error as the note.").
		Example("--name move-audit-log").
		Prints(sampleMigrationPlan).
		Example("--name move-audit-log --json").
		Errors(
			endpoint.Forbidden(ErrNotPermitted, "The token does not have cluster:read."),
			endpoint.NotFound(ErrNoMigration,
				"No migration of the build of the controller has the name."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
))
