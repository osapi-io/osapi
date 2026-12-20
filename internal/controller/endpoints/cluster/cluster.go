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

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// Group is the cluster group's definition.
var Group = endpoint.Register(endpoint.Define(
	"cluster", "The Cluster spec: the hosts of osapi and what each runs",
	endpoint.Area(area.Fleet),
	endpoint.Title("Cluster API"),
	endpoint.Tag("cluster", "Cluster",
		"Read and write the Cluster spec, which the Cluster reconciler makes true on each host."),
	endpoint.Uses[Deps](),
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
			endpoint.Invalid(clusterspec.ErrInvalid, "The spec breaks a rule."),
			endpoint.Conflict(clusterspec.ErrConflict, "The spec changed after it was read."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
			endpoint.Unavailable(ErrNoNATS, "The registry has no NATS server yet."),
			endpoint.Unavailable(ErrNoMachineID, "The controller cannot read its machine ID."),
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
		Check("client cluster get", "", "revision", "0").
		Errors(
			endpoint.Conflict(clusterspec.ErrConflict,
				"The spec changed after it was read, or there is none."),
			endpoint.Unavailable(ErrOff, "The config names no bucket for the spec."),
		),
))
