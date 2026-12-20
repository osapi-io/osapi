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
// controller restarts when its own config changes.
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
		select {
		case <-ctx.Done():
			return errors.Join(readErr, ctx.Err())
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

// fail gives each late host of out its reason, and is the error of the run.
func (w *hostWait) fail(
	out *ApplyOutput,
) error {
	for i := range out.Hosts {
		out.Hosts[i].Error = w.late[out.Hosts[i].Address]
	}

	return command.Fail()
}
