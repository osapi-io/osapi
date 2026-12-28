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
	"time"

	"go.opentelemetry.io/otel/attribute"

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

// hostsEvery is how often apply reads the results of the hosts, and hostsNow the
// clock of the stall. Tests replace them.
var (
	hostsEvery = 2 * time.Second
	hostsNow   = time.Now
)

// waitHosts reads the Cluster reconciler until each host of the spec that stays
// is done at the revision of out, or at a later one. The wait ends with
// command.Fail when no other host got there in hostsStall, when the revision
// refuses each late host, and when the reconciler is paused. Each late host of
// out then has its reason in Error. A read that fails does not end the wait: the
// controller restarts when its own config changes. An ended ctx is the error of
// the wait, unless the last read showed each host done.
func waitHosts(
	ctx context.Context,
	c *client.Client,
	out *ApplyOutput,
) (err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.wait",
		attribute.Int("osapi.cluster.revision", out.Revision))
	w := hostWait{c: c, revision: out.Revision}
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.late", len(w.late)))
		err = opspan.End(span, err)
	}()
	least, since := -1, hostsNow()
	for {
		readErr := w.read(ctx)
		switch {
		case readErr == nil && len(w.late) == 0:
			return nil
		case ctx.Err() != nil:
			return errors.Join(readErr, ctx.Err())
		case readErr == nil && w.over:
			return w.fail(out)
		case readErr == nil && (least < 0 || len(w.late) < least):
			least, since = len(w.late), hostsNow()
		case hostsNow().Sub(since) >= hostsStall:
			if w.late == nil {
				w.late = map[string]string{}
				for _, h := range out.Hosts {
					if h.State != HostLeaving {
						w.late[h.Address] = "the controller gave no result of it: " + readErr.Error()
					}
				}
			}

			return w.fail(out)
		}
		// The next look at ctx ends the wait, whichever case select takes.
		select {
		case <-ctx.Done():
		case <-time.After(hostsEvery):
		}
	}
}

// hostWait is what waitHosts knows of the hosts.
type hostWait struct {
	c        *client.Client
	revision int
	// hosts are the hosts of the spec, which the first read gives.
	hosts []client.ClusterHost
	// late is why each host that is not at the revision is late, by its
	// address, as the last read that did not fail gave it.
	late map[string]string
	// over is whether the wait cannot change late: the revision refuses each
	// late host, or the reconciler is paused.
	over bool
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
	}
	got, err := w.c.Reconciler.Get(ctx, clusterReconciler)
	if err != nil {
		return err
	}
	results := map[string]client.ReconcilerKeyResult{}
	for _, r := range got.Data.Results {
		results[r.Key] = r
	}
	w.late, w.over = map[string]string{}, true
	for _, h := range w.hosts {
		r := results[h.MachineID]
		at := r.Revision >= w.revision
		if h.Remove || at && r.Outcome == string(reconciler.OutcomeDone) {
			continue
		}
		w.over = w.over && at && r.Outcome == string(reconciler.OutcomeEnded)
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
			w.late[h.Address] = "the registry has no admitted agent for it"
		}
	}
	w.over = w.over || got.Data.Paused

	return nil
}

// waitReady reads the list of the agents, as osapi client agent list does,
// until the agent of each host of the spec that stays is Ready. The wait ends
// with command.Fail after timeout, and each host whose agent is not Ready then
// has the reason in Error. A read that fails does not end the wait, and an
// ended ctx is the error of the wait, unless the last read showed each agent
// Ready. Ready is that of the new process of an agent that the run restarted:
// the install over SSH restarts it before the run goes on, and the Cluster
// reconciler is done with a host whose agent its update restarts only when the
// registry has the new process.
func waitReady(
	ctx context.Context,
	c *client.Client,
	out *ApplyOutput,
	timeout time.Duration,
) (err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.wait.ready",
		attribute.String("osapi.timeout", timeout.String()))
	w := readyWait{c: c}
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.late", len(w.late)))
		err = opspan.End(span, err)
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
		case <-time.After(hostsEvery):
		}
	}
}

// readyWait is what waitReady knows of the agents.
type readyWait struct {
	c *client.Client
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
		case h.Remove || state == types.AgentReady:
		case !ok:
			w.late[h.Address] = "the list of the agents has no agent with its machine ID"
		default:
			w.late[h.Address] = "its agent is " + string(state) + ", not Ready"
		}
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

	return command.Fail()
}
