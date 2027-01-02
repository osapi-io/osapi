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
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// goneIn is the release in which the deprecated forms of osapi cluster
// migration go: a released form keeps working, with a warning, for one
// minor release.
const goneIn = "v0.6.0"

// deprecated warns that osapi cluster migration verb goes in goneIn, and
// names the command that replaces it.
func deprecated(
	ctx context.Context,
	verb string,
	next string,
) {
	slog.WarnContext(ctx, fmt.Sprintf("osapi cluster migration %s is deprecated, and goes in %s: "+
		"run osapi client cluster migration %s", verb, goneIn, next))
}

// hostsOf is hosts, the hosts of an answer of the API, in the shape of the
// deprecated commands. An agent that the spec does not name has its
// hostname as its address.
func hostsOf(
	hosts []client.ClusterMigrationHost,
) []MigrationHost {
	out := make([]MigrationHost, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, MigrationHost{
			Address: cmp.Or(h.Address, h.Host), Migrations: h.Migrations, Host: h.Host,
			Note: h.Note,
		})
	}

	return out
}

// MigrationStatus is the deprecated form of osapi client cluster migration
// list, which goes in goneIn. It warns, reads GET /api/cluster/migration
// through the controller of the config of the CLI, and gives the answer in
// the shape that the command had.
func MigrationStatus(
	ctx context.Context,
	d Deps,
	_ MigrationStatusInput,
) (out MigrationStatusOutput, err error) {
	deprecated(ctx, "status", "list")
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return MigrationStatusOutput{}, err
	}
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
// get, which goes in goneIn. It warns, reads GET
// /api/cluster/migration/{name} through the controller of the config of the
// CLI, and gives the answer in the shape that the command had.
func MigrationGet(
	ctx context.Context,
	d Deps,
	in MigrationGetInput,
) (out MigrationGetOutput, err error) {
	deprecated(ctx, "get", "get")
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return MigrationGetOutput{}, err
	}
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
