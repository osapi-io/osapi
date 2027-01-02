// Copyright (c) 2027 John Dewey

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
	"cmp"
	"context"

	"go.opentelemetry.io/otel"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// noAgentNote is the note of a host of the spec with no agent, which the
// API marks with agent false, for the shape of the deprecated commands,
// which has no such field.
const noAgentNote = "no agent of the host is in the registry"

// hostsOf is hosts, the hosts of an answer of the API, in the shape of the
// deprecated commands. An agent that the spec does not name has its
// hostname as its address.
func hostsOf(
	hosts []client.ClusterMigrationHost,
) []MigrationHost {
	out := make([]MigrationHost, 0, len(hosts))
	for _, h := range hosts {
		row := MigrationHost{
			Address: cmp.Or(h.Address, h.Host), Migrations: []install.Migration{},
			Host: h.Host, Note: h.Note,
		}
		if !h.Agent {
			row.Note = cmp.Or(row.Note, noAgentNote)
		}
		for _, m := range h.Migrations {
			row.Migrations = append(row.Migrations, install.Migration{
				Number: m.Number, Name: m.Name, Module: m.Module, Doc: m.Doc, Stops: m.Stops,
				State: m.State, Time: m.Time, Build: m.Build, Why: m.Why, Changes: m.Changes,
			})
		}
		out = append(out, row)
	}

	return out
}

// MigrationStatus is the deprecated form of osapi client cluster migration
// list, which goes in v0.6.0: cobra prints the warning of its Deprecated
// message. It reads GET /api/cluster/migration through the controller of
// the config of the CLI, and gives the answer in the shape that the command
// had.
func MigrationStatus(
	ctx context.Context,
	d Deps,
	_ MigrationStatusInput,
) (out MigrationStatusOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return MigrationStatusOutput{}, err
	}
	// The tracer sends the spans of the run also after ctx ends.
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cluster.migration.status")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	c, err := d.Controller(ctx)
	if err != nil {
		return MigrationStatusOutput{}, err
	}
	res, err := c.Cluster.Migrations(ctx)
	if err != nil {
		return MigrationStatusOutput{}, err
	}
	out.Hosts = hostsOf(res.Data.Items)

	return out, nil
}

// MigrationGet is the deprecated form of osapi client cluster migration
// get, which goes in v0.6.0: cobra prints the warning of its Deprecated
// message. It reads GET /api/cluster/migration/{name} through the
// controller of the config of the CLI, and gives the answer in the shape
// that the command had.
func MigrationGet(
	ctx context.Context,
	d Deps,
	in MigrationGetInput,
) (out MigrationGetOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return MigrationGetOutput{}, err
	}
	// The tracer sends the spans of the run also after ctx ends.
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cluster.migration.get")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	c, err := d.Controller(ctx)
	if err != nil {
		return MigrationGetOutput{}, err
	}
	res, err := c.Cluster.Migration(ctx, in.Name)
	if err != nil {
		return MigrationGetOutput{}, err
	}
	out.Name, out.Hosts = res.Data.Name, hostsOf(res.Data.Hosts)

	return out, nil
}
