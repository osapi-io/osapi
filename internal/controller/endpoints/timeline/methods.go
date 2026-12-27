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

package timeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// tracerName names the spans of the timeline group in a trace.
const tracerName = "osapi-timeline"

// defaultLimit is the size of a page when the request names none.
const defaultLimit = 100

// The things whose timeline a list can be: the names of their filters.
const (
	thingAgent       = "agent"
	thingMachine     = "machine"
	thingJob         = "job"
	thingReconciler  = "reconciler"
	thingCertificate = "certificate"
	thingComponent   = "component"
	thingSecret      = "secret"
)

// record is a kind of event: the permission that reads its record, the
// things whose timeline it has events of, and the read, which gives the
// page each event older than before, newest first, that keep accepts.
type record struct {
	kind   types.EventKind
	perm   types.Permission
	things []string
	read   func(ctx context.Context, d Deps, in ListInput, before int64, p *page, keep func(Item) bool) error
}

// records are the four records that a list reads.
var records = []record{
	{
		kind: types.EventAgent, perm: types.PermAgentRead,
		things: []string{thingAgent, thingMachine}, read: fromAgents,
	},
	{kind: types.EventJob, perm: types.PermJobRead, things: []string{thingJob}, read: fromJobs},
	{
		kind: types.EventReconciler, perm: types.PermReconcilerRead,
		things: []string{thingReconciler}, read: fromReconcilers,
	},
	{
		kind: types.EventAudit, perm: types.PermAuditRead,
		things: []string{
			thingAgent, thingMachine, thingJob, thingReconciler, thingCertificate,
			thingComponent, thingSecret,
		},
		read: fromAudit,
	},
}

// things is the thing filters of in, by name.
func (in ListInput) things() map[string]string {
	return map[string]string{
		thingAgent: in.Agent, thingMachine: in.Machine, thingJob: in.Job,
		thingReconciler: in.Reconciler, thingCertificate: in.Certificate,
		thingComponent: string(in.Component), thingSecret: in.Secret,
	}
}

// only reports whether each thing that in names is one of names: a record
// has events only of its own things.
func (in ListInput) only(
	names []string,
) bool {
	for name, v := range in.things() {
		if v != "" && !slices.Contains(names, name) {
			return false
		}
	}

	return true
}

// List is a page of the timeline of the fleet, or of one thing, newest
// first, in a timeline.list span. It reads each record that the token can
// read when it is asked: the timeline has no store of its own.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListResponse, error) {
	ctx, span := opspan.Start(ctx, tracerName, "timeline.list",
		attribute.String("osapi.timeline.kind", string(in.Kind)))
	out, err := list(ctx, d, in)
	if err == nil {
		span.SetAttributes(attribute.Int("osapi.timeline.count", len(out.Items)))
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
	at, seq, _ := strings.Cut(in.After, ".")
	//nolint:errcheck // After is digits; past the int64 maximum it gives the maximum, the first page
	before, _ := strconv.ParseInt(at, 10, 64)
	//nolint:errcheck // After is digits; no sequence reads the log from its newest entry
	from, _ := strconv.ParseUint(seq, 10, 64)
	var names map[string]string
	if d.Hostnames != nil {
		names = d.Hostnames(ctx)
	}
	// The scope sees the host as the record has it; --host is also its name.
	keep := func(it Item) bool {
		return (in.Host == "" || it.Host == in.Host || names[it.Host] == in.Host) &&
			authtoken.Sees(ctx, it.Host)
	}

	var all []Item
	var logPage *page
	for _, r := range records {
		if in.Kind != "" && in.Kind != r.kind || !in.only(r.things) {
			continue
		}
		if !authtoken.Granted(ctx, r.perm) {
			if in.Kind != "" {
				return ListResponse{}, endpoint.Errorf(ErrKindNotPermitted,
					"Insufficient permissions. The events of kind %s need %s", r.kind, r.perm)
			}

			continue
		}
		p := &page{limit: limit, names: names, from: from}
		if err := r.read(ctx, d, in, before, p, keep); err != nil {
			return ListResponse{}, endpoint.Internal(
				"failed to read the "+string(r.kind)+" events",
				err,
			)
		}
		if r.kind == types.EventAudit {
			logPage = p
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
	for i, it := range out.Items {
		if name, ok := names[it.Host]; ok {
			out.Items[i].Host = name
		}
	}
	if cut < len(all) {
		last := all[cut-1].Time
		out.Next = strconv.FormatInt(last.UnixNano(), 10)
		if seq := logPage.next(last); seq > 0 {
			out.Next += "." + strconv.FormatUint(seq, 10)
		}
	}

	return out, nil
}

// page is the events of one record for a page: the first limit events
// that the record gives, newest first, each event after them with the time
// of the last of them, and one event more, which tells that the record has
// more. names is the hostname of each machine ID, for the words of an
// event. The audit log has its read in sequences, not in time: from is the
// sequence below which the read starts, 0 for the newest entry, seqs is the
// sequence of each item, and low is the oldest sequence that the read got.
type page struct {
	limit int
	items []Item
	names map[string]string
	from  uint64
	seqs  []uint64
	low   uint64
}

// next is the sequence below which the next page reads the audit log, when
// the last event of this page is at last: one more than the newest item
// that this page leaves out, or low when the page has each item. Thus the
// next page does not read the newer entries again. 0 is no audit log.
func (p *page) next(
	last time.Time,
) uint64 {
	if p == nil {
		return 0
	}
	for i, it := range p.items {
		if it.Time.Before(last) {
			return p.seqs[i] + 1
		}
	}

	return p.low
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

// withError is msg and the error err, each when it is set.
func withError(
	msg string,
	err string,
) string {
	if msg == "" || err == "" {
		return msg + err
	}

	return msg + ": " + err
}

// fromAgents is the events of the timelines of the agents, or of the one
// agent or machine that in names. The key of an event has its time, so the
// job client reads only the events that the page can take.
//
// shortcut: an agent or a machine reads the events of each agent until the
// page is full, as --host does; read the keys of one machine if it is slow.
func fromAgents(
	ctx context.Context,
	d Deps,
	in ListInput,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	return d.Jobs.TimelineEvents(ctx, before, func(te job.TimelineEvent) bool {
		if in.Agent != "" && te.Hostname != in.Agent ||
			in.Machine != "" && te.MachineID != in.Machine {
			return true
		}
		it := Item{
			Time: te.Timestamp, Kind: types.EventAgent, Host: te.Hostname, Reason: te.Event,
			Message: withError(te.Message, te.Error), Object: te.MachineID,
			Actor: Actor{Kind: te.Actor.Kind, Name: te.Actor.Name},
		}

		return !keep(it) || p.add(it)
	})
}

// fromJobs is the failed and the partly failed jobs, at the time of their
// last change, or each status event of the one job that in names. The host
// is the target of the job.
//
// shortcut: it reads each failed job, as job list --status does, and the
// jobs are in the order that they were made, not of their last change; the
// job store keeps a job for nats.kv.ttl, one hour by default.
func fromJobs(
	ctx context.Context,
	d Deps,
	in ListInput,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	if in.Job != "" {
		return fromJob(ctx, d, in.Job, before, p, keep)
	}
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

// fromJob is each status event of the job id. A job that the store does
// not have any more, after its TTL, or whose target the token does not see,
// has none: its audit entries stay.
func fromJob(
	ctx context.Context,
	d Deps,
	id string,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	qj, err := d.Jobs.GetJobStatus(ctx, id)
	if errors.Is(err, job.ErrNotFound) || err == nil && !authtoken.Sees(ctx, qj.Target) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the job %s: %w", id, err)
	}
	items := make([]Item, 0, len(qj.Timeline))
	for _, te := range qj.Timeline {
		it := Item{
			Time: te.Timestamp, Kind: types.EventJob, Host: te.Hostname, Reason: te.Event,
			Message: withError(te.Message, te.Error), Object: qj.ID,
			Actor: Actor{Kind: job.ActorAgent, Name: te.Hostname},
		}
		// The controller writes the events of a host that starts with _,
		// such as submitted and retried, for the target of the job.
		if strings.HasPrefix(te.Hostname, "_") {
			it.Host, it.Actor = qj.Target, Actor{Kind: job.ActorSystem, Name: "controller"}
		}
		items = append(items, it)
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
	it := Item{
		Time: at, Kind: types.EventJob, Host: cmp.Or(qj.Target, qj.Hostname),
		Reason: string(qj.Status), Message: withError(op, qj.Error), Object: qj.ID,
	}
	if qj.Hostname != "" {
		it.Actor = Actor{Kind: job.ActorAgent, Name: qj.Hostname}
	}

	return it
}

// fromReconcilers is each key of a reconciler whose last outcome is error or
// ended, on the host that ran it, or each result of the one reconciler that
// in names. A reconciler that the controller does not have has none.
func fromReconcilers(
	ctx context.Context,
	d Deps,
	in ListInput,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	if d.Reconcilers == nil {
		return nil
	}
	var results []reconciler.NamedResult
	if in.Reconciler != "" {
		timeline, err := d.Reconcilers.Timeline(ctx, in.Reconciler)
		if errors.Is(err, reconciler.ErrNoReconciler) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the timeline of %s: %w", in.Reconciler, err)
		}
		for _, res := range timeline {
			results = append(results, reconciler.NamedResult{Name: in.Reconciler, KeyResult: res})
		}
	} else {
		all, err := d.Reconcilers.Results(ctx)
		if err != nil {
			return fmt.Errorf("read the reconciler results: %w", err)
		}
		for _, res := range all {
			if res.Outcome == reconciler.OutcomeError || res.Outcome == reconciler.OutcomeEnded {
				results = append(results, res)
			}
		}
	}
	items := make([]Item, 0, len(results))
	for _, res := range results {
		key, agent := keyName(res.Key, p.names)
		items = append(items, Item{
			Time:    res.Time,
			Kind:    types.EventReconciler,
			Host:    res.Host,
			Reason:  string(res.Outcome),
			Message: withError(key, res.Error),
			Object:  res.Name,
			Agent:   agent,
			Actor:   Actor{Kind: job.ActorReconciler, Name: "reconciler:" + res.Name},
		})
	}
	p.fill(items, before, keep)

	return nil
}

// keyName is key with the hostname in place of the machine ID after its
// last dot, slash or colon, such as agents.web-01 for agents.<machine ID>,
// as key_name of a result of a reconciler, and that hostname: empty when
// osapi does not know the machine ID.
func keyName(
	key string,
	names map[string]string,
) (string, string) {
	head := key[:strings.LastIndexAny(key, "./:")+1]
	if name, ok := names[key[len(head):]]; ok {
		return head + name, name
	}

	return key, ""
}

// fromAudit is each entry of the audit log that no request made, an entry
// with an actor, or each change of the thing that in names. The scan reads
// the log newest first, below the sequence p.from, until the page is full.
func fromAudit(
	ctx context.Context,
	d Deps,
	in ListInput,
	before int64,
	p *page,
	keep func(Item) bool,
) error {
	if d.Store == nil {
		return nil
	}
	thing := !in.only(nil)
	// A read that gets no entry keeps the sequence of after: with 0, the
	// next page would read the log from its newest entry again.
	p.low = p.from

	return d.Store.Scan(ctx, p.from, func(e audit.Entry) bool {
		p.low = e.Seq
		if thing && !about(in, e) || !thing && e.Actor == "" {
			return true
		}
		it := Item{
			Time: e.Timestamp, Kind: types.EventAudit, Reason: e.Action,
			Message: strings.TrimSpace(e.Words() + " " + e.Target), Object: e.ID,
			Actor: Actor{Kind: cmp.Or(string(e.Actor), job.ActorUser), Name: e.User},
		}
		if e.Actor == "" {
			it.Reason, it.Message = e.Result(), e.Words()
		}
		if !older(it, before) || !keep(it) {
			return true
		}
		p.seqs = append(p.seqs, e.Seq)

		return p.add(it)
	})
}

// about reports whether e is a change of each thing that in names: a write
// whose path is in the thing, or a change that no request made whose
// target, job or actor is the thing.
func about(
	in ListInput,
	e audit.Entry,
) bool {
	path, _, _ := strings.Cut(e.Path, "?")
	under := func(prefix string) bool {
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	}

	return e.Method != http.MethodGet &&
		(in.Agent == "" || under("/api/agent/"+in.Agent) || path == "/api/agent/config/"+in.Agent) &&
		(in.Machine == "" || e.Target == in.Machine || under("/api/admission/"+in.Machine)) &&
		(in.Job == "" || e.JobID == in.Job || under("/api/job/"+in.Job)) &&
		(in.Reconciler == "" || under("/api/reconciler/"+in.Reconciler) ||
			e.Actor == audit.ActorReconciler && e.User == "reconciler:"+in.Reconciler) &&
		// A rotation of the certificate of NATS is a request to /api/pki/nats.
		(in.Certificate == "" || e.Target == in.Certificate ||
			in.Certificate == "nats" && path == "/api/pki/nats") &&
		(in.Component == "" || changeOf(e, path, in.Component)) &&
		(in.Secret == "" || under("/api/secret/"+in.Secret) || created(e, path, in.Secret))
}

// rotations is the path of the requests that rotate the key or the
// certificate of each process of osapi.
var rotations = map[types.ComponentType]string{
	types.ComponentController: "/api/pki/key",
	types.ComponentNATS:       "/api/pki/nats",
}

// owners is the process of each key or certificate whose name does not
// start with the name of its process.
var owners = map[string]types.ComponentType{
	"api":       types.ComponentController,
	"jetstream": types.ComponentNATS,
}

// changeOf reports whether e is a change of a key or a certificate of the
// process c: a request that rotates them, or an action on one, such as
// cert.create of api or of controller-metrics for the controller. The name
// of each starts with its process, but the names in owners.
func changeOf(
	e audit.Entry,
	path string,
	c types.ComponentType,
) bool {
	if rotation, ok := rotations[c]; ok &&
		(path == rotation || strings.HasPrefix(path, rotation+"/")) {
		return true
	}
	action, _, _ := strings.Cut(e.Action, ".")
	owner, _, _ := strings.Cut(e.Target, "-")
	if o, ok := owners[e.Target]; ok {
		owner = string(o)
	}

	return (action == "cert" || action == "key") && owner == string(c)
}

// created reports whether e is the request that made the key secret, as
// <vault>/<key>: a POST to its vault whose body names the key.
func created(
	e audit.Entry,
	path string,
	secret string,
) bool {
	vault, key, _ := strings.Cut(secret, "/")
	var body struct {
		Key string `json:"key"`
	}

	return path == "/api/secret/"+vault &&
		json.Unmarshal([]byte(e.RequestSummary), &body) == nil && body.Key == key
}
