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

package reconciler

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// control is the value of control.<name>.pause: a person paused the
// reconciler.
// It is a key of the bucket, so a pause holds in each controller and after
// a restart.
type control struct {
	Paused bool `json:"paused"`
}

// runRequest is the value of control.<name>.run: put Key in the queue now,
// or each key when it is empty.
type runRequest struct {
	Key string    `json:"key,omitempty"`
	At  time.Time `json:"at"`
}

// watchControl follows control.<name>.pause and control.<name>.run until
// ctx ends: a
// pause, a resume, and a run that a person asked for through the API.
func (r *runner) watchControl(
	ctx context.Context,
) {
	for ctx.Err() == nil {
		since := r.runRevision(ctx)
		updates, err := r.m.cfg.KV.KVWatch(ctx, r.m.cfg.Bucket, keyControl+r.def.key()+".*")
		if err == nil {
			r.follow(ctx, updates, since)
		} else {
			r.m.cfg.Log.Warn("watch the control of a reconciler",
				slog.String("name", r.def.Name), slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.m.rewatch):
		}
	}
}

// readPause applies the pause of the reconciler from the bucket. A read
// that fails leaves it running: the watch of the control applies the
// pause when it can read it. A pause that does not decode is not paused.
func (r *runner) readPause(
	ctx context.Context,
) {
	entry, err := r.m.read(ctx, keyControl+r.def.key()+controlPause)
	if err != nil || entry == nil {
		return
	}
	var c control
	decode(r.m.cfg.Log, keyControl+r.def.key()+controlPause, entry.Value(), &c)
	r.setPaused(c.Paused)
}

// runRevision is the revision of the run key before a watch starts, or 0
// when it has none. The watch gives the current run first, which is old.
// A read that fails is 0: a run that comes again reconciles keys again,
// which a reconcile allows.
func (r *runner) runRevision(
	ctx context.Context,
) uint64 {
	entry, err := r.m.cfg.KV.KVGet(ctx, r.m.cfg.Bucket, keyControl+r.def.key()+controlRun)
	if err != nil {
		return 0
	}

	return entry.Revision()
}

// follow applies each control entry of updates until it closes. A run at
// or before the revision since is old, and does nothing.
func (r *runner) follow(
	ctx context.Context,
	updates <-chan jetstream.KeyValueEntry,
	since uint64,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case entry, ok := <-updates:
			if !ok {
				return
			}
			switch entry.Key() {
			case keyControl + r.def.key() + controlPause:
				// A delete or a purge has no value: it resumes.
				var c control
				if entry.Operation() == jetstream.KeyValuePut {
					decode(r.m.cfg.Log, entry.Key(), entry.Value(), &c)
				}
				r.setPaused(c.Paused)
			case keyControl + r.def.key() + controlRun:
				if entry.Revision() > since && entry.Operation() == jetstream.KeyValuePut {
					// A run that does not decode runs each key.
					var req runRequest
					decode(r.m.cfg.Log, entry.Key(), entry.Value(), &req)
					r.runNow(req.Key)
				}
			}
		}
	}
}

// setPaused pauses or resumes the workers. A paused reconciler keeps its
// queue, and its sources still add to it. A reconciler with NoPause runs,
// also when the bucket has a pause of it.
func (r *runner) setPaused(
	paused bool,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.def.NoPause || paused == r.paused {
		return
	}
	r.paused = paused
	if paused {
		r.gate = make(chan struct{})

		return
	}
	close(r.gate)
}

// runNow puts key in the queue, or each key that the reconciler saw when
// key is empty. A controller that does not run the reconciler now does
// nothing.
func (r *runner) runNow(
	key string,
) {
	r.mu.Lock()
	q := r.q
	r.mu.Unlock()
	if q == nil {
		return
	}
	if key != "" {
		q.add(key)

		return
	}
	r.requeue(q)
}

// Details are a reconciler's status and the result of the last reconcile
// of each key.
type Details struct {
	Status  Status
	Results []KeyResult
}

// List is the status of each reconciler: of the controller, from the reconcile
// bucket, and of the agents and NATS, from what they report. A reconciler that
// no process ran yet has only its definition.
func (m *Manager) List(
	ctx context.Context,
) (_ []Status, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.list")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	reported, err := m.reported(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(m.cfg.Definitions))
	for _, d := range m.cfg.Definitions {
		if d.Process != ProcessController {
			st, _ := remote(d, reported)
			out = append(out, st)

			continue
		}
		st, err := m.status(ctx, d)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	span.SetAttributes(attribute.Int("osapi.reconciler.count", len(out)))

	return out, nil
}

// Get is the status of the reconciler name, and the result of each key.
// In ModeEach, it has the result of each key on each host that runs it now.
func (m *Manager) Get(
	ctx context.Context,
	name string,
) (_ Details, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.get",
		trace.WithAttributes(
			attribute.String("osapi.reconciler.name", name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	d, err := m.lookup(name)
	if err != nil {
		return Details{}, err
	}
	if d.Process != ProcessController {
		reported, err := m.reported(ctx)
		if err != nil {
			return Details{}, err
		}
		st, results := remote(d, reported)

		return Details{Status: st, Results: results}, nil
	}
	st, err := m.status(ctx, d)
	if err != nil {
		return Details{}, err
	}
	results, err := m.results(ctx, keyResult+d.key()+".>")
	if err != nil {
		return Details{}, err
	}
	live := map[string]bool{}
	for _, c := range st.Hosts {
		live[c.Host] = true
	}
	out := Details{Status: st, Results: []KeyResult{}}
	for _, res := range results {
		if d.Mode != ModeEach || live[res.Host] {
			out.Results = append(out.Results, res)
		}
	}
	slices.SortFunc(out.Results, func(a, b KeyResult) int {
		return cmp.Or(strings.Compare(a.Key, b.Key), strings.Compare(a.Host, b.Host))
	})

	return out, nil
}

// NamedResult is the last result of one key of the reconciler Name.
type NamedResult struct {
	Name string
	KeyResult
}

// Results is the last result of each key of each reconciler of the
// controller, as the reconcile bucket keeps them, in a reconciler.results
// span with their count. In ModeEach, it has the result of each key on each host.
func (m *Manager) Results(
	ctx context.Context,
) (_ []NamedResult, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.results")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	var out []NamedResult
	for _, d := range m.cfg.Definitions {
		if d.Process != ProcessController {
			continue
		}
		results, err := m.results(ctx, keyResult+d.key()+".>")
		if err != nil {
			return nil, err
		}
		for _, res := range results {
			out = append(out, NamedResult{Name: d.Name, KeyResult: res})
		}
	}
	span.SetAttributes(attribute.Int("osapi.reconciler.results", len(out)))

	return out, nil
}

// Timeline is the timeline of the reconciler name, newest first: the last
// results of each controller that ran it, as many as the timeline keeps. A reconciler of an agent
// or of NATS keeps no timeline in the bucket, so its timeline is the last result
// on each host that reports it.
func (m *Manager) Timeline(
	ctx context.Context,
	name string,
) (_ []KeyResult, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.timeline",
		trace.WithAttributes(
			attribute.String("osapi.reconciler.name", name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	d, err := m.lookup(name)
	if err != nil {
		return nil, err
	}
	var out []KeyResult
	if d.Process != ProcessController {
		reported, err := m.reported(ctx)
		if err != nil {
			return nil, err
		}
		_, out = remote(d, reported)
	} else if out, err = m.results(ctx, keyTimeline+d.key()+".>"); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b KeyResult) int {
		return cmp.Or(b.Time.Compare(a.Time), strings.Compare(a.Host, b.Host))
	})

	return append([]KeyResult{}, out...), nil
}

// results are the stored results whose keys match filter. A result that does
// not parse is left out.
func (m *Manager) results(
	ctx context.Context,
	filter string,
) ([]KeyResult, error) {
	keys, err := m.cfg.KV.KVKeys(ctx, m.cfg.Bucket, filter)
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, fmt.Errorf("list the results %s: %w", filter, err)
	}
	var out []KeyResult
	for _, k := range keys {
		entry, err := m.read(ctx, k)
		if err != nil {
			return nil, err
		}
		var res KeyResult
		if entry == nil || json.Unmarshal(entry.Value(), &res) != nil {
			continue
		}
		out = append(out, res)
	}

	return out, nil
}

// reported are the loops that the agents and the NATS servers report.
func (m *Manager) reported(
	ctx context.Context,
) ([]job.ProcessLoops, error) {
	if m.cfg.Loops == nil {
		return nil, nil
	}
	loops, err := m.cfg.Loops(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the loops of the agents and of NATS: %w", err)
	}

	return loops, nil
}

// remote is the status of d, a reconciler of an agent or of NATS, from what
// each process reports, and the last result on each host.
func remote(
	d *Definition,
	reported []job.ProcessLoops,
) (Status, []KeyResult) {
	st := Status{
		Name: d.Name, Does: d.Does, Kind: d.Kind, Process: d.Process, Mode: d.Mode, NoPause: true,
	}
	each, results := []Status{}, []KeyResult{}
	for _, p := range reported {
		for _, l := range p.Loops {
			if p.Process != string(d.Process) || l.Name != d.Name {
				continue
			}
			host := st
			host.Host, host.LastRun, host.LastErr = p.Hostname, l.LastRun, l.LastErr
			each = append(each, host)
			if l.LastRun.IsZero() {
				continue
			}
			res := KeyResult{
				Key: Tick, Host: p.Hostname, Outcome: OutcomeDone, Error: l.LastErr,
				Retries: l.Retries, Time: l.LastRun,
			}
			if l.LastErr != "" {
				res.Outcome = OutcomeError
			}
			results = append(results, res)
		}
	}
	slices.SortFunc(each, func(a, b Status) int { return strings.Compare(a.Host, b.Host) })
	slices.SortFunc(results, func(a, b KeyResult) int { return strings.Compare(a.Host, b.Host) })

	return merged(st, each), results
}

// Pause pauses the reconciler name in each controller, or resumes it. A
// pause of a reconciler with NoPause is ErrNoPause, and a reconciler of an
// agent or of NATS is ErrOtherProcess.
func (m *Manager) Pause(
	ctx context.Context,
	name string,
	paused bool,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.pause",
		trace.WithAttributes(
			attribute.String("osapi.reconciler.name", name),
			attribute.Bool("osapi.reconciler.paused", paused),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	d, err := m.controlled(name)
	if err != nil {
		return err
	}
	if paused && d.NoPause {
		return fmt.Errorf("%w: %s", ErrNoPause, name)
	}
	data, _ := json.Marshal(control{Paused: paused})
	if _, err := m.cfg.KV.KVPut(
		ctx,
		m.cfg.Bucket,
		keyControl+d.key()+controlPause,
		data,
	); err != nil {
		return fmt.Errorf("write the control of %s: %w", name, err)
	}

	return nil
}

// Run puts key in the queue of the reconciler name now, or each key that
// it saw when key is empty. The controller that runs it does it. A
// reconciler of an agent or of NATS is ErrOtherProcess.
func (m *Manager) Run(
	ctx context.Context,
	name string,
	key string,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "reconciler.run",
		trace.WithAttributes(
			attribute.String("osapi.reconciler.name", name),
			attribute.String("osapi.reconciler.key", key),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	d, err := m.controlled(name)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(runRequest{Key: key, At: m.now().UTC()})
	if _, err := m.cfg.KV.KVPut(
		ctx,
		m.cfg.Bucket,
		keyControl+d.key()+controlRun,
		data,
	); err != nil {
		return fmt.Errorf("ask %s to run: %w", name, err)
	}

	return nil
}

// lookup is the reconciler name of the manager.
func (m *Manager) lookup(
	name string,
) (*Definition, error) {
	for _, d := range m.cfg.Definitions {
		if d.Name == name {
			return d, nil
		}
	}

	return nil, fmt.Errorf("%w: %q", ErrNoReconciler, name)
}

// controlled is the reconciler name, when the controller runs it.
func (m *Manager) controlled(
	name string,
) (*Definition, error) {
	d, err := m.lookup(name)
	if err == nil && d.Process != ProcessController {
		return nil, fmt.Errorf("%w: %s runs in the process %s", ErrOtherProcess, name, d.Process)
	}

	return d, err
}

// status is the status of d: what its runner wrote, or what each
// controller wrote in ModeEach, the pause, and the holder of its lease.
func (m *Manager) status(
	ctx context.Context,
	d *Definition,
) (Status, error) {
	st := Status{Name: d.Name, Does: d.Does, Kind: d.Kind, Process: d.Process, Mode: d.Mode}
	if d.Mode == ModeEach {
		each, err := m.controllers(ctx, d)
		if err != nil {
			return Status{}, err
		}
		st = merged(st, each)
	} else {
		entry, err := m.read(ctx, keyStatus+d.key())
		if err != nil {
			return Status{}, err
		}
		// A status that does not decode is no status.
		got := st
		if entry != nil && decode(m.cfg.Log, keyStatus+d.key(), entry.Value(), &got) {
			st = got
		}
	}
	entry, err := m.read(ctx, keyControl+d.key()+controlPause)
	if err != nil {
		return Status{}, err
	}
	st.Paused, st.NoPause = false, d.NoPause
	if entry != nil && !d.NoPause {
		var c control
		decode(m.cfg.Log, keyControl+d.key()+controlPause, entry.Value(), &c)
		st.Paused = c.Paused
	}
	if d.Mode == ModeLeader {
		entry, err = m.read(ctx, keyLease+d.key())
		if err != nil {
			return Status{}, err
		}
		st.Leader = holderOf(entry)
	}

	return st, nil
}

// controllers is the status that each controller that runs d in ModeEach
// wrote, by host. A controller writes its status each renew of a lease: a
// status that the NATS server stored more than the expiry of a lease
// before the newest one is of a controller that stopped, and is left out.
// The times are the server's, as the lease does not compare the clocks of
// two hosts.
func (m *Manager) controllers(
	ctx context.Context,
	d *Definition,
) ([]Status, error) {
	keys, err := m.cfg.KV.KVKeys(ctx, m.cfg.Bucket, keyStatus+d.key()+".>")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, fmt.Errorf("list the status of %s: %w", d.Name, err)
	}
	var (
		read   []Status
		stored []time.Time
		newest time.Time
	)
	for _, k := range keys {
		entry, err := m.read(ctx, k)
		if err != nil {
			return nil, err
		}
		var st Status
		if entry == nil || json.Unmarshal(entry.Value(), &st) != nil {
			continue
		}
		read, stored = append(read, st), append(stored, entry.Created())
		if entry.Created().After(newest) {
			newest = entry.Created()
		}
	}
	out := []Status{}
	for i, st := range read {
		if newest.Sub(stored[i]) <= m.expire {
			out = append(out, st)
		}
	}
	slices.SortFunc(
		out,
		func(a, b Status) int { return strings.Compare(a.Host, b.Host) },
	)

	return out, nil
}

// merged is st with the status on each host of a ModeEach reconciler: the
// keys that wait in each queue, the most keys that one saw, the smallest
// ready, the last run, and the error of the first host that has one.
func merged(
	st Status,
	each []Status,
) Status {
	st.Leader, st.Hosts = string(ModeEach), each
	for i, c := range each {
		st.Queue += c.Queue
		st.Keys = max(st.Keys, c.Keys)
		if i == 0 || c.Ready < st.Ready {
			st.Ready = c.Ready
		}
		if c.LastRun.After(st.LastRun) {
			st.LastRun = c.LastRun
		}
		if st.LastErr == "" && c.LastErr != "" {
			st.LastErr = c.Host + ": " + c.LastErr
		}
	}

	return st
}

// read is the entry of key in the reconcile bucket, or nil when the bucket
// does not have it.
func (m *Manager) read(
	ctx context.Context,
	key string,
) (jetstream.KeyValueEntry, error) {
	entry, err := m.cfg.KV.KVGet(ctx, m.cfg.Bucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", key, err)
	}

	return entry, nil
}

// decode is data, the value of key in the reconcile bucket, in v, and
// true. A value that does not decode is a warning on log, and false: v is
// then its zero value, the value of no entry.
func decode(
	log *slog.Logger,
	key string,
	data []byte,
	v any,
) bool {
	if err := json.Unmarshal(data, v); err != nil {
		log.Warn("a value of the reconcile bucket does not decode",
			slog.String("key", key), slog.String("error", err.Error()))
		reflect.ValueOf(v).Elem().SetZero()

		return false
	}

	return true
}
