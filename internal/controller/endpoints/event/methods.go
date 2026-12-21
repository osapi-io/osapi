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

package event

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// tracerName names the spans of the event group in a trace.
const tracerName = "osapi-event"

// defaultLimit is the size of a page when the request names none.
const defaultLimit = 100

// record is a kind of event: the permission that reads its record, and the
// read, which gives the page each event older than before, newest first,
// that keep accepts.
type record struct {
	kind types.EventKind
	perm types.Permission
	read func(ctx context.Context, d Deps, before int64, p *page, keep func(Item) bool) error
}

// records are the four records that a list reads.
var records = []record{
	{kind: types.EventAgent, perm: types.PermAgentRead, read: fromAgents},
	{kind: types.EventJob, perm: types.PermJobRead, read: fromJobs},
	{kind: types.EventReconciler, perm: types.PermReconcilerRead, read: fromReconcilers},
	{kind: types.EventSystem, perm: types.PermAuditRead, read: fromSystem},
}

// List is a page of the events of the fleet, newest first, in an event.list
// span. It reads each record that the token can read when it is asked: the
// list has no store of its own.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListResponse, error) {
	ctx, span := opspan.Start(ctx, tracerName, "event.list",
		attribute.String("osapi.event.kind", string(in.Kind)))
	out, err := list(ctx, d, in)
	if err == nil {
		span.SetAttributes(attribute.Int("osapi.event.count", len(out.Items)))
	}

	return out, opspan.End(span, err)
}

// list is List with no span.
func list(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListResponse, error) {
	limit := cmp.Or(in.Limit, defaultLimit)
	//nolint:errcheck // After is digits; past the int64 maximum it gives the maximum, the first page
	before, _ := strconv.ParseInt(in.After, 10, 64)
	keep := func(it Item) bool {
		return (in.Host == "" || it.Host == in.Host) && authtoken.Sees(ctx, it.Host)
	}

	var all []Item
	for _, r := range records {
		if in.Kind != "" && in.Kind != r.kind {
			continue
		}
		if !authtoken.Granted(ctx, r.perm) {
			if in.Kind != "" {
				return ListResponse{}, endpoint.Errorf(ErrKindNotPermitted,
					"Insufficient permissions. The events of kind %s need %s", r.kind, r.perm)
			}

			continue
		}
		p := &page{limit: limit}
		if err := r.read(ctx, d, before, p, keep); err != nil {
			return ListResponse{}, endpoint.Internal(
				"failed to read the "+string(r.kind)+" events",
				err,
			)
		}
		all = append(all, p.items...)
	}
	newestFirst(all)

	// A page does not end between two events with the same time.
	cut := min(limit, len(all))
	for cut < len(all) && all[cut].Time.Equal(all[cut-1].Time) {
		cut++
	}
	out := ListResponse{Items: append([]Item{}, all[:cut]...)}
	if cut < len(all) {
		out.Next = strconv.FormatInt(all[cut-1].Time.UnixNano(), 10)
	}

	return out, nil
}

// page is the events of one record for a page: the first limit events
// that the record gives, newest first, each event after them with the time
// of the last of them, and one event more, which tells that the record has
// more.
type page struct {
	limit int
	items []Item
}

// add keeps it, and reports whether the page takes another event.
func (p *page) add(
	it Item,
) bool {
	p.items = append(p.items, it)

	return len(p.items) <= p.limit || it.Time.Equal(p.items[p.limit-1].Time)
}

// fill adds each of items that is older than before and that keep accepts,
// newest first, until the page is full.
func (p *page) fill(
	items []Item,
	before int64,
	keep func(Item) bool,
) {
	newestFirst(items)
	for _, it := range items {
		if older(it, before) && keep(it) && !p.add(it) {
			return
		}
	}
}

// older reports whether it is older than before, in unix nanoseconds, or
// before is 0.
func older(
	it Item,
	before int64,
) bool {
	return before == 0 || it.Time.UnixNano() < before
}

// newestFirst sorts items by time, the newest first.
func newestFirst(
	items []Item,
) {
	slices.SortStableFunc(items, func(a, b Item) int { return b.Time.Compare(a.Time) })
}

// fromAgents is the events of the timelines of the agents. The key of an
// event has its time, so the job client reads only the events that the page
// can take.
func fromAgents(
	ctx context.Context,
	d Deps,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	return d.Jobs.TimelineEvents(ctx, before, func(te job.TimelineEvent) bool {
		msg := te.Message
		if te.Error != "" {
			msg = strings.TrimPrefix(msg+": "+te.Error, ": ")
		}
		it := Item{
			Time: te.Timestamp, Kind: types.EventAgent, Host: te.Hostname, Reason: te.Event,
			Message: msg, Object: te.MachineID,
		}

		return !keep(it) || p.add(it)
	})
}

// fromJobs is the failed and the partly failed jobs, at the time of their
// last change. The host is the target of the job.
//
// shortcut: it reads each failed job, as job list --status does, and the
// jobs are in the order that they were made, not of their last change; the
// job store keeps a job for nats.kv.ttl, one hour by default.
func fromJobs(
	ctx context.Context,
	d Deps,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	var items []Item
	for _, status := range []types.JobStatus{types.JobStatusFailed, types.JobStatusPartialFailure} {
		for offset := 0; ; offset += client.MaxPageSize {
			res, err := d.Jobs.ListJobs(ctx, status, false, client.MaxPageSize, offset, nil)
			if err != nil {
				return fmt.Errorf("list the %s jobs: %w", status, err)
			}
			for _, qj := range res.Jobs {
				items = append(items, failed(qj))
			}
			if len(res.Jobs) < client.MaxPageSize {
				break
			}
		}
	}
	p.fill(items, before, keep)

	return nil
}

// failed is the event of a failed job: its status, its operation and its
// error. A job stored before targets were kept has the host that answered.
func failed(
	qj *job.QueuedJob,
) Item {
	//nolint:errcheck // a time that does not parse is the zero time
	at, _ := time.Parse(time.RFC3339Nano, cmp.Or(qj.UpdatedAt, qj.Created))
	op, _ := qj.Operation["type"].(string)
	msg := op
	if qj.Error != "" {
		msg = strings.TrimPrefix(msg+": "+qj.Error, ": ")
	}

	return Item{
		Time: at, Kind: types.EventJob, Host: cmp.Or(qj.Target, qj.Hostname),
		Reason: string(qj.Status), Message: msg, Object: qj.ID,
	}
}

// fromReconcilers is each key of a reconciler whose last outcome is error or
// ended, on the host that ran it.
func fromReconcilers(
	ctx context.Context,
	d Deps,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	if d.Reconcilers == nil {
		return nil
	}
	results, err := d.Reconcilers.Results(ctx)
	if err != nil {
		return fmt.Errorf("read the reconciler results: %w", err)
	}
	var items []Item
	for _, res := range results {
		if res.Outcome != reconciler.OutcomeError && res.Outcome != reconciler.OutcomeEnded {
			continue
		}
		items = append(items, Item{
			Time:    res.Time,
			Kind:    types.EventReconciler,
			Host:    res.Host,
			Reason:  string(res.Outcome),
			Message: res.Key + ": " + res.Error,
			Object:  res.Name,
		})
	}
	p.fill(items, before, keep)

	return nil
}

// fromSystem is each entry of the audit log that no request made: an entry
// with an actor. The scan reads the log newest first until the page is full.
func fromSystem(
	ctx context.Context,
	d Deps,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	if d.Store == nil {
		return nil
	}

	return d.Store.Scan(ctx, 0, func(e audit.Entry) bool {
		if e.Actor == "" {
			return true
		}
		it := Item{
			Time: e.Timestamp, Kind: types.EventSystem, Reason: e.Action,
			Message: strings.TrimSpace(e.User + " " + e.Target), Object: e.ID,
		}

		return !older(it, before) || !keep(it) || p.add(it)
	})
}
