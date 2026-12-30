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
	"time"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// Status reads the Cluster spec of the controller of the config of the CLI,
// the state of each host that stays at its revision, and its rollout. With
// watch, it shows them in the live view at each read, as the wait of apply
// does, until no host is late: each host is done, or the rollout is done or
// stopped. A gate that waits for an admin does not end it, and it has no
// stall. A rollout that stopped, and a reconciler that cannot get a late host
// done, end it with command.Fail. The first read that fails is the error; a
// later one does not end the watch, because the controller restarts when its
// own config changes. The reads are in.Interval apart.
func Status(
	ctx context.Context,
	d Deps,
	in StatusInput,
) (out StatusOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return StatusOutput{}, err
	}
	//nolint:errcheck // the status is read: a flush that fails loses only its spans
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "cluster.status")
	defer func() { err = opspan.End(span, err) }()

	c, err := d.Controller(ctx)
	if err != nil {
		return StatusOutput{}, err
	}
	//nolint:errcheck // the rule go_duration of the input refused another value
	every, _ := time.ParseDuration(in.Interval)
	w := hostWait{c: c, every: every, watching: true}
	if err := w.read(ctx); err != nil {
		return StatusOutput{}, err
	}
	if !in.Watch {
		return w.status(), nil
	}
	w.live = d.live("Cluster status")
	defer func() { w.live.End(err) }()
	w.live.Start(phaseWait, len(w.states))
	w.show()
	late, err := w.wait(ctx, nil)
	out = w.status()
	switch {
	case err != nil:
		return out, err
	case late || w.rollout != nil && w.rollout.State == client.RolloutStateStopped:
		return out, command.Fail()
	}

	return out, nil
}

// status is the state of each host of the last read, and the rollout.
func (w *hostWait) status() StatusOutput {
	out := StatusOutput{Revision: w.revision, Hosts: []HostResult{}, Rollout: w.result()}
	for _, h := range w.hosts {
		st, ok := w.states[h.Address]
		if !ok {
			continue
		}
		roles := make([]Role, 0, len(h.Roles))
		for _, r := range h.Roles {
			roles = append(roles, Role(r))
		}
		out.Hosts = append(out.Hosts, HostResult{
			Address: h.Address, Roles: roles, State: st.state, Error: st.reason,
		})
	}
	out.StateCounts, out.Attention = tally(out.Hosts)

	return out
}
