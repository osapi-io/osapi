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
	"net/http"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the spans of the rollout.
const tracerName = "osapi-cluster"

// turnWait is when a host that waits for its turn runs again, as the resync
// does: a change of the record of the rollout puts it in the queue when its
// turn comes.
const turnWait = time.Hour

// The notes of a host of a rollout.
const (
	// NoteNotPlanned is a host that the plan does not have.
	NoteNotPlanned = "not in the plan: the next osapi cluster apply gives it a batch"
	// NoteStopped is a host that waits in a rollout that stopped.
	NoteStopped = "the rollout stopped"
	// NoteAgent is a host whose batch started and whose agent is not in the
	// registry yet.
	NoteAgent = "waits for its agent"
)

// errHeld is the error of a host whose agent was offline in its batch.
var errHeld = errors.New("its agent was not in the registry one minute after its batch " +
	"started: start the agent, then run osapi client cluster rollout resume")

// now is the clock of the rollout. Tests replace it.
var now = time.Now

// gates are the kinds of gate, each with its check.
var gates = map[clusterspec.GateKind]Gate{clusterspec.GateApproval: approval{}}

// approval is the gate that an admin approves: pending when the rollout gets
// to its batch, and open when an admin approved it.
type approval struct{}

// Open marks g pending when the rollout gets to it, and is whether an admin
// approved it.
func (approval) Open(
	_ context.Context,
	_ Deps,
	_ clusterspec.Progress,
	_ int,
	g *clusterspec.GateProgress,
) (bool, error) {
	if g.State == "" {
		g.State, g.At = clusterspec.GatePending, now().UTC()
	}

	return g.State == clusterspec.GateApproved, nil
}

// staged is the reconcile of the host i of spec, a host of the plan of its
// rollout at revision: its turn in its batch, in a cluster.rollout.step span.
// A host whose update ended does not run again in the rollout, unless it is
// done: the resync of a done host runs install update, as for each host.
func staged(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
	spec clusterspec.Spec,
	revision uint64,
	i int,
) (res reconciler.Result, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.rollout.step",
		trace.WithAttributes(
			attribute.Int64("osapi.cluster.revision", int64(revision)),
			attribute.String("osapi.agent.machine_id", r.Key),
		),
	)
	defer span.End()
	state := clusterspec.HostWaiting
	batch := -1
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.batch", batch+1),
			attribute.String("osapi.cluster.rollout.state", string(state)))
		if reason := reasonOf(err); reason != "" {
			span.SetAttributes(attribute.String("osapi.cluster.reason", reason))
		}
		err = opspan.Status(span, err)
	}()
	p, err := progress(ctx, d, spec, revision)
	if err != nil {
		return reconciler.Result{}, err
	}
	if batch = p.BatchOf(r.Key); batch < 0 {
		return reconciler.Result{RequeueAfter: turnWait, Note: NoteNotPlanned}, nil
	}
	if end, ok := p.Hosts[r.Key]; ok {
		state = end.State
		if end.State == clusterspec.HostDone {
			return fix(ctx, d, r, spec, i)
		}

		return reconciler.Result{Note: string(end.State)}, reconciler.Ended(errors.New(end.Error))
	}
	if p.Stopped() {
		return reconciler.Result{RequeueAfter: turnWait, Note: NoteStopped}, nil
	}
	if p.Batches[batch].Started.IsZero() {
		if p, err = start(ctx, d, revision, batch); err != nil {
			return reconciler.Result{}, err
		}
		if p.Batches[batch].Started.IsZero() {
			return reconciler.Result{RequeueAfter: turnWait, Note: waitNote(p, batch)}, nil
		}
	}
	res, state, err = run(ctx, d, r, spec, revision, i, p.Batches[batch].Started)

	return res, err
}

// waitNote is what a host of batch of p waits for: nothing when the rollout
// stopped, the first batch before it whose hosts do not each have an end, or
// else a gate of its batch.
func waitNote(
	p clusterspec.Progress,
	batch int,
) string {
	if p.Stopped() {
		return NoteStopped
	}
	for j := range batch {
		if !p.Ended(j) {
			return "waits for batch " + strconv.Itoa(j+1)
		}
	}

	return "waits for the approval of gate " + clusterspec.GateID(p.Revision, batch)
}

// progress is the record of the rollout of spec at revision. With no record
// of the revision, it writes a new one, with the entry cluster.rollout.start.
// A record of a later revision is an error: the spec changed after the read,
// and the next reconcile reads it.
func progress(
	ctx context.Context,
	d Deps,
	spec clusterspec.Spec,
	revision uint64,
) (clusterspec.Progress, error) {
	p, _, err := d.Rollout.Progress(ctx)
	if err != nil || p.Revision == revision {
		return p, err
	}
	made := false
	p, err = d.Rollout.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		switch {
		case p.Revision == revision:
			return false, nil
		case p.Revision > revision:
			return false, fmt.Errorf("the record of the rollout is of revision %d, "+
				"after the spec %d that the reconcile read", p.Revision, revision)
		}
		*p, made = clusterspec.NewProgress(revision, *spec.Rollout), true

		return true, nil
	})
	if err != nil || !made {
		return p, err
	}
	hosts := 0
	for _, b := range p.Batches {
		hosts += len(b.Hosts)
	}

	return p, write(ctx, d, "cluster.rollout.start", strconv.FormatUint(revision, 10),
		fmt.Sprintf("revision %d: %d batches, %d hosts", revision, len(p.Batches), hosts))
}

// start starts batch of the rollout at revision when it is its turn, the
// rollout did not stop, and each of its gates is open. Each gate that the
// check changes is in the record, with the entry cluster.rollout.gate. The
// start is the entry cluster.rollout.batch, in a cluster.rollout.batch span.
// It gives the record after the check: the batch has no start when it waits.
// A record of a later revision is an error, as in progress: the plan of the
// batch can be another one.
func start(
	ctx context.Context,
	d Deps,
	revision uint64,
	batch int,
) (out clusterspec.Progress, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.rollout.batch",
		trace.WithAttributes(
			attribute.Int("osapi.cluster.batch", batch+1),
		),
	)
	defer span.End()
	var pending []string
	started, hosts := false, 0
	defer func() {
		span.SetAttributes(attribute.Bool("osapi.cluster.started", started),
			attribute.Int("osapi.cluster.hosts", hosts))
		err = opspan.Status(span, err)
	}()
	out, err = d.Rollout.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		pending, started = nil, false
		if p.Revision != revision {
			return false, fmt.Errorf("the record of the rollout is of revision %d, "+
				"after the spec %d that the reconcile read", p.Revision, revision)
		}
		b := &p.Batches[batch]
		hosts = len(b.Hosts)
		if !b.Started.IsZero() || p.Stopped() || !p.Turn(batch) {
			return false, nil
		}
		open := true
		for j := range b.Gates {
			g := &b.Gates[j]
			was := g.State
			ok, err := check(ctx, d, *p, batch, g)
			if err != nil {
				return false, err
			}
			if g.State != was && g.State == clusterspec.GatePending {
				pending = append(pending, string(g.Kind))
			}
			open = open && ok
		}
		if open {
			b.Started, started = now().UTC(), true
		}

		return open || len(pending) > 0, nil
	})
	if err != nil {
		return out, err
	}
	id := clusterspec.GateID(revision, batch)
	for _, kind := range pending {
		if err := write(ctx, d, "cluster.rollout.gate", id,
			fmt.Sprintf("batch %d waits for its gate %s", batch+1, kind)); err != nil {
			return out, err
		}
	}
	if !started {
		return out, nil
	}

	return out, write(ctx, d, "cluster.rollout.batch", id,
		fmt.Sprintf("batch %d starts: %d hosts", batch+1, hosts))
}

// check is whether the gate g of the batch batch of p is open, in a
// cluster.rollout.gate span. A kind with no check is an error.
func check(
	ctx context.Context,
	d Deps,
	p clusterspec.Progress,
	batch int,
	g *clusterspec.GateProgress,
) (open bool, err error) {
	id := clusterspec.GateID(p.Revision, batch)
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.rollout.gate",
		trace.WithAttributes(
			attribute.String("osapi.cluster.gate", id),
			attribute.String("osapi.cluster.gate.kind", string(g.Kind)),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.String("osapi.cluster.gate.state", string(g.State)))
		err = opspan.Status(span, err)
	}()
	gate, ok := gates[g.Kind]
	if !ok {
		return false, fmt.Errorf("the gate %s has the kind %s, which this build does not have",
			id, g.Kind)
	}

	return gate.Open(ctx, d, p, batch, g)
}

// run is the turn of the host i of spec in its batch, which started at
// started: install update on its agent, with its end in the record. A host
// whose agent is not in the registry one minute after started is held, with
// the entry cluster.rollout.hold. A host whose update fails is failed, and
// the failure that passes the budget writes the entry cluster.rollout.stop.
// The last end writes the entry cluster.rollout.done.
func run(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
	spec clusterspec.Spec,
	revision uint64,
	i int,
	started time.Time,
) (reconciler.Result, clusterspec.HostState, error) {
	agent, err := d.Agents.GetAgent(ctx, r.Key)
	if offline(agent, err) {
		if wait := started.Add(notAdmitted).Sub(now()); wait > 0 {
			return reconciler.Result{
				RequeueAfter: wait,
				Note:         NoteAgent,
			}, clusterspec.HostRunning, nil
		}
		if err := end(ctx, d, revision, r.Key, clusterspec.HostHeld, errHeld.Error()); err != nil {
			return reconciler.Result{}, clusterspec.HostRunning, err
		}
		d.Metrics.held(ctx, spec.Version)

		return reconciler.Result{Note: string(clusterspec.HostHeld)}, clusterspec.HostHeld,
			reconciler.Ended(at(reasonAgent, errHeld))
	}
	if err != nil {
		return reconciler.Result{}, clusterspec.HostRunning, err
	}
	track := func(ctx context.Context, step clusterspec.HostStep) error {
		return mark(ctx, d, revision, r.Key, clusterspec.HostRun{
			Step: step, From: agent.AgentVersion, To: spec.Version, Started: now().UTC(),
			Ledger: len(agent.Migrations),
		})
	}
	res, err := update(ctx, d, r, spec, i, *agent, track)
	if err != nil {
		if endErr := end(
			ctx,
			d,
			revision,
			r.Key,
			clusterspec.HostFailed,
			err.Error(),
		); endErr != nil {
			return res, clusterspec.HostRunning, errors.Join(err, endErr)
		}

		return res, clusterspec.HostFailed, reconciler.Ended(err)
	}

	return res, clusterspec.HostDone, end(ctx, d, revision, r.Key, clusterspec.HostDone, "")
}

// end writes state as the end of the host machineID in the record of the
// rollout at revision, with its error, and the entries that the end makes:
// the hold of the host, the stop of the rollout when the host passes its
// budget, and the end of the rollout. A host that another holder ended first
// writes no entry.
func end(
	ctx context.Context,
	d Deps,
	revision uint64,
	machineID string,
	state clusterspec.HostState,
	message string,
) error {
	var ended, stopped, done, batchEnded bool
	p, err := d.Rollout.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		// A write that lost to another one runs again: only the last run counts.
		ended, stopped, done, batchEnded = false, false, false, false
		if _, ok := p.Hosts[machineID]; ok || p.Revision != revision || p.BatchOf(machineID) < 0 {
			return false, nil
		}
		was := p.Stopped()
		if p.Hosts == nil {
			p.Hosts = map[string]clusterspec.HostEnd{}
		}
		run := p.Runs[machineID]
		delete(p.Runs, machineID)
		p.Hosts[machineID] = clusterspec.HostEnd{
			State: state, Error: message, At: now().UTC(),
			From: run.From, To: run.To, Started: run.Started, Ledger: run.Ledger,
		}
		ended, stopped, done = true, !was && p.Stopped(), p.Done()
		// The end of the last host of a batch ends the batch.
		batchEnded = p.Ended(p.BatchOf(machineID))

		return true, nil
	})
	if err != nil {
		return err
	}
	if batchEnded {
		d.Metrics.batchEnded(ctx, now().Sub(p.Batches[p.BatchOf(machineID)].Started))
	}
	target := strconv.FormatUint(revision, 10)
	var errs []error
	if ended && state == clusterspec.HostHeld {
		errs = append(errs, write(ctx, d, "cluster.rollout.hold", machineID,
			fmt.Sprintf("batch %d: %s", p.BatchOf(machineID)+1, message)))
	}
	if stopped {
		errs = append(errs, write(ctx, d, "cluster.rollout.stop", target,
			fmt.Sprintf("%d failed hosts pass max_failures %d", p.Failures(), p.MaxFailures)))
	}
	if done {
		errs = append(errs, write(ctx, d, "cluster.rollout.done", target,
			fmt.Sprintf("revision %d: %d failed hosts", p.Revision, p.Failures())))
	}

	return errors.Join(errs...)
}

// mark writes run as the run of the host machineID in the record of the
// rollout at revision, with the start of its first step and the ledger then.
// A host with an end, or of another revision, gets no run.
func mark(
	ctx context.Context,
	d Deps,
	revision uint64,
	machineID string,
	run clusterspec.HostRun,
) error {
	_, err := d.Rollout.ChangeProgress(ctx, func(p *clusterspec.Progress) (bool, error) {
		if _, ok := p.Hosts[machineID]; ok || p.Revision != revision {
			return false, nil
		}
		if was, ok := p.Runs[machineID]; ok {
			run.Started, run.Ledger = was.Started, was.Ledger
		}
		if p.Runs == nil {
			p.Runs = map[string]clusterspec.HostRun{}
		}
		p.Runs[machineID] = run

		return true, nil
	})

	return err
}

// write writes the audit entry of action on target with summary, as the
// Cluster reconciler. With no writer it writes none.
func write(
	ctx context.Context,
	d Deps,
	action string,
	target string,
	summary string,
) error {
	if d.Audit == nil {
		return nil
	}

	return d.Audit.Write(ctx, audit.Change(ctx, audit.ActorReconciler, principal, action, target,
		http.StatusOK, summary))
}
