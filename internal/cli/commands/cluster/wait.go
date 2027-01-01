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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// clusterReconciler is the reconciler that gives each host its config.
const clusterReconciler = "cluster"

// hostsStall is how long apply waits while no other host gets to the revision.
// A large cluster gets the time that it needs, with a few hosts at a time.
const hostsStall = 5 * time.Minute

// hostsNow is the clock of the stall and of the wait for the agents. Tests
// replace it.
var hostsNow = time.Now

// waitHosts reads the Cluster reconciler until each host of the spec that stays
// is done at the revision of out, or at a later one. A host of the plan of a
// rollout waits only while the rollout runs, and out gets the rollout: a
// rollout that stopped ends the wait with command.Fail. The wait ends with
// command.Fail when no other host got there in hostsStall, when the revision
// refuses each late host, and when the reconciler is paused. Each late host of
// out then has its reason in Error. A read that fails does not end the wait: the
// controller restarts when its own config changes. An ended ctx is the error of
// the wait, unless the last read showed each host done. live gets the state of
// each host and of the rollout at each read, which is every apart.
func waitHosts(
	ctx context.Context,
	c *client.Client,
	out *ApplyOutput,
	every time.Duration,
	live *cli.Live,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.wait",
		trace.WithAttributes(
			attribute.Int("osapi.cluster.revision", out.Revision),
		),
	)
	defer span.End()
	w := hostWait{c: c, revision: out.Revision, every: every, live: live}
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.late", len(w.late)))
		err = opspan.Status(span, err)
	}()
	late, err := w.wait(ctx, out.Hosts)
	switch {
	case err != nil:
		return err
	case late:
		return w.fail(out)
	}

	return w.end(out)
}

// wait reads the hosts until none is late, and is whether it ended with late
// hosts: the revision refuses each one, the reconciler is paused, or, unless w
// watches, no other host got there in hostsStall. Then a host of hosts that
// no read gave a result of is late with the error of the read. An ended ctx
// is its error.
func (w *hostWait) wait(
	ctx context.Context,
	hosts []HostResult,
) (bool, error) {
	least, since := -1, hostsNow()
	for {
		readErr := w.read(ctx)
		if readErr == nil {
			w.show()
		}
		switch {
		case readErr == nil && len(w.late) == 0:
			return false, nil
		case ctx.Err() != nil:
			return false, errors.Join(readErr, ctx.Err())
		case readErr == nil && w.over:
			return true, nil
		case readErr == nil && (least < 0 || len(w.late) < least):
			least, since = len(w.late), hostsNow()
		case !w.watching && hostsNow().Sub(since) >= hostsStall:
			if w.late == nil {
				w.late = map[string]string{}
				for _, h := range hosts {
					if h.State != HostLeaving {
						w.late[h.Address] = "the controller gave no result of it: " + readErr.Error()
					}
				}
			}

			return true, nil
		}
		// The next look at ctx ends the wait, whichever case select takes.
		select {
		case <-ctx.Done():
		case <-time.After(w.every):
		}
	}
}

// hostWait is what waitHosts knows of the hosts.
type hostWait struct {
	c        *client.Client
	revision int
	// every is the time between two reads.
	every time.Duration
	// hosts are the hosts of the spec, which the first read gives.
	hosts []client.ClusterHost
	// late is why each host that is not at the revision is late, by its
	// address, as the last read that did not fail gave it.
	late map[string]string
	// over is whether the wait cannot change late: the revision refuses each
	// late host, or the reconciler is paused.
	over bool
	// planned is whether the spec has a plan, and rollout is the rollout of
	// the spec at the last read that had it.
	planned bool
	rollout *client.ClusterRolloutStatus
	// states is the state of each host that stays at the last read, by its
	// address, and live shows them. built is the state of each migration of
	// the build of the controller on each host of a spec with no plan, by
	// machine ID, from the list of the agents.
	states map[string]hostState
	built  map[string][]cli.MigrationView
	live   *cli.Live
	// watching is whether a gate that waits for an admin keeps the wait, and
	// the wait has no stall: osapi cluster status --watch.
	watching bool
}

// noAgent is why a host that the reconciler ran at the revision is not done
// with, when its result has no error.
const noAgent = "the registry has no admitted agent for it"

// hostState is the state of a host in the wait, and its reason. A host of
// the plan of a rollout also has its upgrade, and the migrations of it.
type hostState struct {
	state      HostState
	reason     string
	up         cli.HostView
	migrations []cli.MigrationView
}

// read reads the hosts of the spec, one time, and the result of each host.
func (w *hostWait) read(
	ctx context.Context,
) error {
	if w.hosts == nil {
		spec, err := w.c.Cluster.Get(ctx)
		if err != nil {
			return err
		}
		w.hosts = spec.Data.Spec.Hosts
		w.planned = len(spec.Data.Spec.Rollout.Batches) > 0
		// The revision of the spec of status, which writes none.
		w.revision = cmp.Or(w.revision, spec.Data.Revision)
	}
	got, err := w.c.Reconciler.Get(ctx, clusterReconciler)
	if err != nil {
		return err
	}
	results := map[string]client.ReconcilerKeyResult{}
	for _, r := range got.Data.Results {
		results[r.Key] = r
	}
	staged, err := w.readRollout(ctx)
	if err != nil {
		return err
	}
	w.readBuilt(ctx)
	w.late, w.over, w.states = map[string]string{}, true, map[string]hostState{}
	for _, h := range w.hosts {
		if st, ok := staged[h.MachineID]; ok {
			w.states[h.Address] = hostState{
				state: HostState(st.State), reason: st.Error, up: upgradeOf(st),
				migrations: migrationsOf(st),
			}
			// A host of the plan waits only while the rollout runs: a rollout
			// that waits at a gate, stopped or is done ends the wait for it,
			// unless w watches it through a gate.
			runs := w.rollout.State == client.RolloutStateRunning ||
				w.watching && w.rollout.State == client.RolloutStateWaiting
			if runs &&
				(st.State == client.HostStateWaiting || st.State == client.HostStateRunning) {
				w.late[h.Address], w.over = "the rollout runs, and the host is "+string(
					st.State,
				), false
			}

			continue
		}
		r := results[h.MachineID]
		at := r.Revision >= w.revision
		if h.Remove {
			continue
		}
		if at && r.Outcome == string(reconciler.OutcomeDone) {
			w.states[h.Address] = hostState{state: HostDone}
			continue
		}
		ended := at && r.Outcome == string(reconciler.OutcomeEnded)
		w.over = w.over && ended
		switch {
		case got.Data.Paused:
			w.late[h.Address] = "the cluster reconciler is paused: run " +
				"osapi client reconciler resume --name cluster"
		case !at:
			w.late[h.Address] = fmt.Sprintf(
				"the cluster reconciler did not run it at revision %d yet", w.revision)
		case r.Error != "":
			w.late[h.Address] = r.Error
		default:
			w.late[h.Address] = noAgent
		}
		switch {
		case ended:
			w.states[h.Address] = hostState{state: HostFailed, reason: w.late[h.Address]}
		case !at && !got.Data.Paused:
			w.states[h.Address] = hostState{state: HostWaiting}
		default:
			w.states[h.Address] = hostState{state: HostLate, reason: w.late[h.Address]}
		}
	}
	w.over = w.over || got.Data.Paused

	return nil
}

// show gives live the state of each host of the last read, in the order of
// the spec, with its upgrade and its migrations, and the rollout, with the
// times of its batch.
func (w *hostWait) show() {
	for _, h := range w.hosts {
		if st, ok := w.states[h.Address]; ok {
			v := st.up
			v.State, v.Reason = string(st.state), st.reason
			w.live.HostAt(h.Address, v)
			for _, m := range append(slices.Clone(st.migrations), w.built[h.MachineID]...) {
				w.live.Migration(h.Address, m)
			}
		}
	}
	if r := w.rollout; r != nil {
		n := batchOf(r)
		v := cli.RolloutView{
			State:   string(r.State),
			Batch:   n,
			Batches: len(r.Batches),
			Gate:    r.Gate,
		}
		for _, b := range r.Batches {
			if b.Number == n {
				v.Started, v.Ended = b.Started, b.Ended
			}
		}
		w.live.RolloutAt(v)
	}
}

// upgradeOf is the upgrade of h, a host of the plan: its versions, its step,
// the jobs that its drain waits for, and its times.
func upgradeOf(
	h client.ClusterHostStatus,
) cli.HostView {
	v := cli.HostView{
		From: h.From, To: h.To, Step: string(h.Step), Started: h.Started, Ended: h.At,
	}
	if h.Jobs > 0 {
		v.Jobs = &h.Jobs
	}

	return v
}

// readBuilt reads the list of the agents for a live view of a spec with no
// plan, whose hosts have no rollout, and keeps the state of each migration
// of the build of the controller on each host. A spec with a plan, and a
// read with no live view, read none. A list that does not read keeps the
// last state: the view only shows it, so it does not fail the read.
func (w *hostWait) readBuilt(
	ctx context.Context,
) {
	if w.planned || w.live == nil {
		return
	}
	got, err := w.c.Agent.List(ctx, client.AgentListParams{})
	if err != nil {
		return
	}
	w.built = map[string][]cli.MigrationView{}
	for _, a := range got.Data.Items {
		w.built[a.MachineID] = viewsOf(a.BuildMigrations)
	}
}

// migrationsOf is each migration of the upgrade of h, a host of the plan,
// with its state and why it did not run.
func migrationsOf(
	h client.ClusterHostStatus,
) []cli.MigrationView {
	return viewsOf(h.Migrations)
}

// viewsOf is each migration of ms, as the live view shows it.
func viewsOf(
	ms []client.ClusterHostMigration,
) []cli.MigrationView {
	out := make([]cli.MigrationView, 0, len(ms))
	for _, m := range ms {
		out = append(out, cli.MigrationView{
			Number: m.Number, Name: m.Name, State: m.State, Reason: m.Why,
		})
	}

	return out
}

// batchOf is the number of the batch of r that runs or waits: the first that
// is not done, or the last when each is done.
func batchOf(
	r *client.ClusterRolloutStatus,
) int {
	n := 0
	for _, b := range r.Batches {
		n = b.Number
		if b.State != client.BatchStateDone {
			return n
		}
	}

	return n
}

// waitReady reads the list of the agents, as osapi client agent list does,
// until the agent of each host of the spec that stays is Ready. The wait ends
// with command.Fail after timeout, and each host whose agent is not Ready then
// has the reason in Error. A read that fails does not end the wait, and an
// ended ctx is the error of the wait, unless the last read showed each agent
// Ready. Ready is that of the new process of an agent that the run restarted:
// the install over SSH restarts it before the run goes on, and the Cluster
// reconciler is done with a host whose agent its update restarts only when the
// registry has the new process. live gets the state of each agent at each
// read, which is every apart.
func waitReady(
	ctx context.Context,
	c *client.Client,
	out *ApplyOutput,
	timeout time.Duration,
	every time.Duration,
	live *cli.Live,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.wait.ready",
		trace.WithAttributes(
			attribute.String("osapi.timeout", timeout.String()),
		),
	)
	defer span.End()
	w := readyWait{c: c, live: live}
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.late", len(w.late)))
		err = opspan.Status(span, err)
	}()
	end := hostsNow().Add(timeout)
	for {
		readErr := w.read(ctx)
		switch {
		case readErr == nil && len(w.late) == 0:
			return nil
		case ctx.Err() != nil:
			return errors.Join(readErr, ctx.Err())
		case !hostsNow().Before(end):
			if w.late == nil {
				w.late = map[string]string{}
				for _, h := range out.Hosts {
					if h.State != HostLeaving {
						w.late[h.Address] = "the controller gave no list of the agents: " +
							readErr.Error()
					}
				}
			}
			for i := range out.Hosts {
				out.Hosts[i].Error = w.late[out.Hosts[i].Address]
			}

			return command.Fail()
		}
		// The next look at ctx ends the wait, whichever case select takes.
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// readyWait is what waitReady knows of the agents.
type readyWait struct {
	c    *client.Client
	live *cli.Live
	// hosts are the hosts of the spec, which the first read gives.
	hosts []client.ClusterHost
	// late is why the agent of each host is not Ready, by the address of the
	// host, as the last read that did not fail gave it.
	late map[string]string
}

// read reads the hosts of the spec, one time, and the list of the agents.
func (w *readyWait) read(
	ctx context.Context,
) error {
	if w.hosts == nil {
		spec, err := w.c.Cluster.Get(ctx)
		if err != nil {
			return err
		}
		w.hosts = spec.Data.Spec.Hosts
	}
	got, err := w.c.Agent.List(ctx, client.AgentListParams{})
	if err != nil {
		return err
	}
	states := map[string]types.AgentState{}
	for _, a := range got.Data.Items {
		states[a.MachineID] = a.State
	}
	w.late = map[string]string{}
	for _, h := range w.hosts {
		state, ok := states[h.MachineID]
		switch {
		case h.Remove:
			continue
		case state == types.AgentReady:
			w.live.Host(h.Address, string(HostReady), "")

			continue
		case !ok:
			w.late[h.Address] = "the list of the agents has no agent with its machine ID"
		default:
			w.late[h.Address] = "its agent is " + string(state) + ", not Ready"
		}
		w.live.Host(h.Address, string(HostWaiting), w.late[h.Address])
	}

	return nil
}

// readRollout reads the rollout of a spec with a plan, and is each host of
// its plan by machine ID. A spec with no plan reads none.
func (w *hostWait) readRollout(
	ctx context.Context,
) (map[string]client.ClusterHostStatus, error) {
	staged := map[string]client.ClusterHostStatus{}
	if !w.planned {
		return staged, nil
	}
	r, err := w.c.Cluster.Rollout(ctx)
	if err != nil {
		return nil, err
	}
	w.rollout = &r.Data
	for _, b := range r.Data.Batches {
		for _, h := range b.Hosts {
			staged[h.MachineID] = h
		}
	}

	return staged, nil
}

// end gives out the rollout, and is the error of a wait in which each host is
// done: command.Fail when the rollout stopped.
func (w *hostWait) end(
	out *ApplyOutput,
) error {
	w.summarize(out)
	if w.rollout != nil && w.rollout.State == client.RolloutStateStopped {
		return command.Fail()
	}

	return nil
}

// fail gives each late host of out its reason, and is the error of the run.
func (w *hostWait) fail(
	out *ApplyOutput,
) error {
	for i := range out.Hosts {
		out.Hosts[i].Error = w.late[out.Hosts[i].Address]
	}
	w.summarize(out)

	return command.Fail()
}

// summarize gives out the rollout of the last read, with what it waits for,
// and each failed and each held host of out its state and its error.
func (w *hostWait) summarize(
	out *ApplyOutput,
) {
	out.Rollout = w.result()
	if w.rollout == nil {
		return
	}
	addresses := map[string]string{}
	for _, h := range w.hosts {
		addresses[h.MachineID] = h.Address
	}
	ended := map[string]string{}
	for _, b := range w.rollout.Batches {
		for _, h := range b.Hosts {
			if h.State == client.HostStateFailed || h.State == client.HostStateHeld {
				ended[addresses[h.MachineID]] = string(h.State) + ": " + h.Error
			}
		}
	}
	for i, h := range out.Hosts {
		if why, ok := ended[h.Address]; ok {
			out.Hosts[i].Error = why
		}
	}
}

// result is the rollout of the last read, with the command that it waits
// for, or nil for a spec with no plan.
func (w *hostWait) result() *RolloutResult {
	r := w.rollout
	if r == nil {
		return nil
	}
	out := &RolloutResult{
		Revision: r.Revision, State: string(r.State), Gate: r.Gate,
		Failures: r.Failures, MaxFailures: r.MaxFailures,
	}
	switch {
	case r.Gate != "":
		out.Next = "osapi client cluster rollout approve --id " + r.Gate
	case r.Resumable:
		out.Next = fmt.Sprintf("osapi client cluster rollout resume --revision %d", r.Revision)
	}

	return out
}
