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

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// The errors of a controller that cannot take a spec.
var (
	// ErrOff is a controller with no bucket for the spec.
	ErrOff = errors.New("the controller keeps no Cluster spec: set nats.cluster.bucket")
	// ErrNoNATS is a registry with no NATS server that reports its machine ID,
	// as just after NATS starts.
	ErrNoNATS = errors.New("no NATS server of osapi is in the registry with its machine ID: " +
		"try again when osapi client health status shows it")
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

// Update checks the spec of the file, and that its host with nats is the host
// on which NATS runs, and writes it in place of the revision that the writer
// read.
func Update(
	ctx context.Context,
	d Deps,
	in UpdateInput,
) (UpdateResult, error) {
	if d.Store == nil {
		return UpdateResult{}, ErrOff
	}
	spec, err := clusterspec.Parse(in.File)
	if err != nil {
		return UpdateResult{}, endpoint.Errorf(clusterspec.ErrInvalid, "%s", err.Error())
	}
	if err := onNATS(ctx, d.Components, spec); err != nil {
		return UpdateResult{}, err
	}
	revision, err := d.Store.Put(ctx, spec, uint64(in.Revision))
	if err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{Revision: int(revision)}, nil
}

// onNATS is nil when the host of s with the role nats has the machine ID of
// a NATS server of the registry. NATS holds the state of osapi, the spec
// included, so a spec that names another host for it cannot become true.
func onNATS(
	ctx context.Context,
	c Components,
	s clusterspec.Spec,
) error {
	components, err := c.ListComponents(ctx)
	if err != nil {
		return fmt.Errorf("find the host of NATS: %w", err)
	}
	var ids []string
	for _, r := range components {
		if r.Type == string(clusterspec.RoleNATS) && r.MachineID != "" {
			ids = append(ids, r.MachineID)
		}
	}
	if len(ids) == 0 {
		return ErrNoNATS
	}
	for _, h := range s.Hosts {
		if slices.Contains(h.Roles, clusterspec.RoleNATS) && !slices.Contains(ids, h.MachineID) {
			return endpoint.Errorf(
				clusterspec.ErrInvalid,
				"hosts: %s has the role nats and the machine ID %s, and NATS runs on the machine %s",
				h.Address,
				h.MachineID,
				strings.Join(ids, ", "),
			)
		}
	}

	return nil
}
