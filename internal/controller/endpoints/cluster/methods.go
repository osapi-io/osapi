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

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/internal/validation"
)

// tracerName is the tracer of the spans of the group.
const tracerName = "osapi-cluster"

// The errors of a controller that cannot take a spec.
var (
	// ErrOff is a controller with no bucket for the spec.
	ErrOff = errors.New("the controller keeps no Cluster spec: set nats.cluster.bucket")
	// ErrNoNATS is a registry with no NATS server that reports its machine ID,
	// as just after NATS starts.
	ErrNoNATS = errors.New("no NATS server of osapi is in the registry with its machine ID: " +
		"try again when osapi client health status shows it")
	// ErrNoMachineID is a controller that cannot read the machine ID of its host.
	ErrNoMachineID = errors.New("the controller cannot read the machine ID of its host, " +
		"so it cannot compare the spec with it")
)

// Get is the spec and its revision.
func Get(
	ctx context.Context,
	d Deps,
	_ GetInput,
) (Detail, error) {
	if d.Store == nil {
		return Detail{}, ErrOff
	}
	spec, revision, err := d.Store.Get(ctx)
	if err != nil {
		return Detail{}, err
	}

	return Detail{Revision: int(revision), Spec: spec}, nil
}

// Update checks the spec of the file, and that NATS and the controller stay on
// their machines, and writes it in place of the revision that the writer read.
func Update(
	ctx context.Context,
	d Deps,
	in UpdateInput,
) (UpdateResult, error) {
	if d.Store == nil {
		return UpdateResult{}, ErrOff
	}
	now, err := servers(ctx, d)
	if err != nil {
		return UpdateResult{}, err
	}
	spec, err := clusterspec.Parse(validation.WithServers(ctx, now.Refuse), in.File)
	if err != nil {
		return UpdateResult{}, endpoint.Errorf(clusterspec.ErrInvalid, "%s", err.Error())
	}
	revision, err := d.Store.Put(ctx, spec, uint64(in.Revision))
	if err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{Revision: int(revision)}, nil
}

// Delete deletes the spec at the revision that the caller read. No host changes:
// the Cluster reconciler has no host to reconcile, and forgets each one.
func Delete(
	ctx context.Context,
	d Deps,
	in DeleteInput,
) (struct{}, error) {
	if d.Store == nil {
		return struct{}{}, ErrOff
	}

	return struct{}{}, d.Store.Delete(ctx, uint64(in.Revision))
}

// servers are the machines of NATS and of the controller, and the stored spec,
// which the rule cluster_servers compares with the hosts of a spec.
func servers(
	ctx context.Context,
	d Deps,
) (out clusterspec.Servers, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "validate.cluster_servers")
	defer func() { err = opspan.End(span, err) }()
	components, err := d.Components.ListComponents(ctx)
	if err != nil {
		return out, fmt.Errorf("find the host of NATS: %w", err)
	}
	for _, r := range components {
		if r.Type == string(clusterspec.RoleNATS) && r.MachineID != "" {
			out.NATS = append(out.NATS, r.MachineID)
		}
	}
	if len(out.NATS) == 0 {
		return out, ErrNoNATS
	}
	if d.MachineID == "" {
		return out, ErrNoMachineID
	}
	out.Controller = d.MachineID
	out.Stored, _, err = d.Store.Get(ctx)

	return out, err
}
