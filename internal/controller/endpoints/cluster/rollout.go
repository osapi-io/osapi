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
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// tracerName is the tracer of the spans of the rollout.
const tracerName = "osapi-cluster"

// The errors of a decision and of a resume.
var (
	// ErrNoGate is an ID that names no pending gate of an approval.
	ErrNoGate = errors.New("the rollout has no pending gate with the ID")
	// ErrStale is a resume of a revision that is not the one of the rollout.
	ErrStale = errors.New("the rollout is of another revision than the one that the caller read")
	// ErrNothing is a resume of a rollout with no failed host, no held host
	// and no denied gate.
	ErrNothing = errors.New("the rollout has no failed host, no held host and no denied gate")
)

// now is the clock of a decision. Tests replace it.
var now = time.Now

// Rollout is the rollout of the spec as a person reads it: the state of the
// rollout, of each batch, of each gate and of each host, from the plan of the
// spec and the record of its rollout, with the hostname of each agent of the
// registry, the count of the jobs that it runs, and the state of each
// migration of the build of the controller on each host that upgrades.
func Rollout(
	ctx context.Context,
	d Deps,
	_ RolloutInput,
) (clusterspec.Status, error) {
	if d.Store == nil {
		return clusterspec.Status{}, ErrOff
	}
	spec, revision, err := d.Store.Get(ctx)
	if err != nil {
		return clusterspec.Status{}, err
	}
	p, _, err := d.Store.Progress(ctx)
	if err != nil {
		return clusterspec.Status{}, err
	}
	agents := map[string]clusterspec.Agent{}
	if spec.Rollout != nil {
		list, err := d.Agents.ListAgents(ctx)
		if err != nil {
			return clusterspec.Status{}, err
		}
		for _, a := range list {
			agents[a.MachineID] = clusterspec.Agent{
				Hostname:    a.Hostname,
				RunningJobs: a.RunningJobs,
				Migrations:  a.Migrations,
			}
		}
	}
	var ms []*migration.Migration
	if d.Migrations != nil {
		ms = d.Migrations()
	}

	return clusterspec.StatusOf(spec, revision, p, agents, ms), nil
}

// Approve approves the pending approval gate of the ID of in, with the subject
// of the token and the time: its batch starts at the next reconcile of its
// hosts. An ID with no pending gate is ErrNoGate. The API audits the request.
func Approve(
	ctx context.Context,
	d Deps,
	in GateInput,
) (struct{}, error) {
	return decide(ctx, d, in.ID, clusterspec.GateApproved, "")
}

// Deny denies the pending approval gate of the ID of in, with the subject of
// the token, the time and the reason: the rollout stops. An ID with no pending
// gate is ErrNoGate. The API audits the request.
func Deny(
	ctx context.Context,
	d Deps,
	in DenyGateInput,
) (struct{}, error) {
	return decide(ctx, d, in.ID, clusterspec.GateDenied, in.Body.Reason)
}

// decide puts state on the pending approval gate id, in a
// cluster.rollout.decide span, which has no reason.
func decide(
	ctx context.Context,
	d Deps,
	id string,
	state clusterspec.GateState,
	reason string,
) (_ struct{}, err error) {
	if d.Store == nil {
		return struct{}{}, ErrOff
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.rollout.decide",
		trace.WithAttributes(
			attribute.String("osapi.cluster.gate", id),
			attribute.String("osapi.cluster.gate.state", string(state)),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	revision, batch, ok := clusterspec.ParseGateID(id)
	_, err = d.Store.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		if !ok || p.Revision != revision || batch >= len(p.Batches) {
			return false, ErrNoGate
		}
		for j, g := range p.Batches[batch].Gates {
			if g.Kind == clusterspec.GateApproval && g.State == clusterspec.GatePending {
				p.Batches[batch].Gates[j] = clusterspec.GateProgress{
					Gate: g.Gate, State: state, By: authtoken.SubjectFrom(ctx),
					At: now().UTC(), Reason: reason,
				}

				return true, nil
			}
		}

		return false, ErrNoGate
	})
	if errors.Is(err, ErrNoGate) {
		return struct{}{}, endpoint.Errorf(ErrNoGate, "%s %s: osapi client cluster rollout get "+
			"shows the pending gate", err.Error(), id)
	}

	return struct{}{}, err
}

// Resume puts each failed and each held host of the rollout of the revision
// of in back in its batch, and each denied gate back to pending, in a
// cluster.rollout.resume span with the count of the hosts. A batch that
// started stays started. Another revision is ErrStale, and a rollout with
// nothing to resume ErrNothing. The API audits the request.
func Resume(
	ctx context.Context,
	d Deps,
	in ResumeInput,
) (_ struct{}, err error) {
	if d.Store == nil {
		return struct{}{}, ErrOff
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.rollout.resume",
		trace.WithAttributes(
			attribute.Int("osapi.cluster.revision", in.Revision),
		),
	)
	defer span.End()
	hosts := 0
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.hosts", hosts))
		err = opspan.Status(span, err)
	}()
	_, err = d.Store.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		hosts = 0
		if p.Revision != uint64(in.Revision) {
			return false, ErrStale
		}
		changed := false
		for id, end := range p.Hosts {
			if end.State == clusterspec.HostFailed || end.State == clusterspec.HostHeld {
				delete(p.Hosts, id)
				hosts, changed = hosts+1, true
			}
		}
		for i := range p.Batches {
			for j, g := range p.Batches[i].Gates {
				if g.State == clusterspec.GateDenied {
					p.Batches[i].Gates[j] = clusterspec.GateProgress{
						Gate: g.Gate, State: clusterspec.GatePending, At: now().UTC(),
					}
					changed = true
				}
			}
		}
		if !changed {
			return false, ErrNothing
		}

		return true, nil
	})

	return struct{}{}, err
}
