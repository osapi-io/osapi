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
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the reconciler framework.
const tracerName = "osapi-reconciler"

// The waits of a runner. Tests shorten them.
var (
	// rewatchDelay is the wait before a watch that closed starts again.
	rewatchDelay = time.Second
	// pendingWait is the wait before a key whose fix is pending runs
	// again.
	pendingWait = 10 * time.Second
	// stopWait is the longest that Stop waits for the reconciles that run.
	stopWait = 5 * time.Second
)

// The keys of the reconcile bucket.
const (
	keyLease    = "lease."
	keyStatus   = "status."
	keyResult   = "result."
	keyControl  = "control."
	keyTimeline = "timeline."
)

// timelineKeep is how many results the timeline of a reconciler keeps, in each
// controller in ModeEach. The timeline is a ring of slots, so it never grows and
// leaves no delete marker.
var timelineKeep = 200

// The last tokens of the control keys of a reconciler: control.<name>.pause
// and control.<name>.run.
const (
	controlPause = ".pause"
	controlRun   = ".run"
)

// Config is what the manager uses.
type Config struct {
	// Process is the process that runs the manager. The manager runs the
	// reconcilers of that process only. The zero value is ProcessController.
	Process Process
	// KV is the connection to NATS. A manager of an agent or of NATS uses it
	// only to watch the buckets of its sources.
	KV KV
	// Bucket is the reconcile bucket, which only the controller role can
	// write. A manager of an agent or of NATS has none: it keeps its status
	// in memory, for Loops.
	Bucket string
	// Buckets are the names of the buckets that a source can watch.
	Buckets map[Bucket]string
	// Jobs sends the jobs of reconciler.Fix.
	Jobs dispatch.JobClient
	// Audit is the audit log, or nil.
	Audit audit.Writer
	// Log is the logger.
	Log *slog.Logger
	// Host is the hostname of the controller, which the status shows as
	// the leader.
	Host string
	// Loops reads the loops of the agents and of the NATS servers, for List
	// and Get. With nil, no process but the controller reports one.
	Loops func(ctx context.Context) ([]job.ProcessLoops, error)
	// Definitions are the reconcilers. Nil is each registered one. List and
	// Get also know the ones of the other processes.
	Definitions []*Definition
	// Event writes an event of the timeline of the process, such as a lease
	// that the controller takes or loses, or is nil.
	Event func(ctx context.Context, event string, message string)
	// Refusal says why the reconciler of an extension does not run, such
	// as an extension that a person disabled in the fleet, or nothing. Nil
	// refuses none.
	Refusal func(ctx context.Context, name string) (string, error)
	// Resync is the resync of each reconciler whose definition sets none:
	// the reconcilers.resync key of the process. Zero is no resync.
	Resync time.Duration
	// Workers is the workers of each reconciler whose definition sets none:
	// the reconcilers.workers key of the process.
	Workers int
}

// Manager runs the reconcilers of one process. In the controller it also
// reads and changes their state for the API.
type Manager struct {
	cfg     Config
	holder  string
	env     *fixEnv
	runners []*runner
	// The waits and the clock, which New copies, so that a test that
	// changes them does not race a runner of another test.
	renew, expire, rewatch, pending, stop time.Duration
	first, most                           time.Duration
	now                                   func() time.Time
	// keep is the size of the timeline of a reconciler.
	keep int
	// cancel ends the context of each reconciler, or is nil before Start.
	// running counts what Stop waits for.
	cancel  context.CancelFunc
	running sync.WaitGroup
}

// New makes the manager of cfg. Each reconciler of its process must have its
// deps, and each bucket that a source watches must have a name.
func New(
	cfg Config,
) (*Manager, error) {
	if cfg.Definitions == nil {
		cfg.Definitions = All()
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	cfg.Process = cmp.Or(cfg.Process, ProcessController)
	cfg.Log = cfg.Log.With(slog.String("subsystem", string(cfg.Process)+".reconciler"))
	m := &Manager{
		cfg:     cfg,
		holder:  uuid.NewString(),
		env:     &fixEnv{jobs: cfg.Jobs, audit: cfg.Audit, log: cfg.Log},
		renew:   leaseRenew,
		expire:  leaseExpire,
		rewatch: rewatchDelay,
		pending: pendingWait,
		stop:    stopWait,
		first:   backoffFirst,
		most:    backoffMost,
		now:     nowFn,
		keep:    timelineKeep,
	}
	for _, d := range cfg.Definitions {
		if d == nil {
			return nil, fmt.Errorf("%w: a nil definition", ErrNoReconciler)
		}
		if d.Process != cfg.Process {
			continue
		}
		if d.handle == nil {
			return nil, fmt.Errorf("%w: %s has no handler", ErrDeps, d.Name)
		}
		deps := d.deps
		if deps == nil {
			// A Deps with no field needs no Provide, as a new reconciler
			// from the scaffold.
			if d.depsType.Kind() != reflect.Struct || d.depsType.NumField() > 0 {
				return nil, fmt.Errorf(
					"%w: %s has no deps: call reconciler.Provide",
					ErrDeps,
					d.Name,
				)
			}
			deps = d.zero
		}
		for _, src := range d.Sources {
			if src.Bucket != "" && cfg.Buckets[src.Bucket] == "" {
				return nil, fmt.Errorf(
					"%s watches the bucket %s, which the process %s does not have",
					d.Name,
					src.Bucket,
					cfg.Process,
				)
			}
		}
		m.runners = append(m.runners, &runner{m: m, def: d, deps: deps(), gate: closed()})
	}

	return m, nil
}

// NewSteps is New for an agent or the NATS server, whose reconcilers each run
// one function of the process: it gives each reconciler of steps its Step, and
// runs them beside the Definitions of cfg. A loop that the config of the
// process turns off is not in steps.
func NewSteps(
	cfg Config,
	steps map[*Definition]Step,
) (*Manager, error) {
	defs := append(make([]*Definition, 0, len(cfg.Definitions)+len(steps)), cfg.Definitions...)
	var err error
	for d, step := range steps {
		defs = append(defs, d)
		err = errors.Join(err, Provide(d, func() Step { return step }))
	}
	if err != nil {
		return nil, err
	}
	if slices.Contains(defs, nil) {
		return nil, fmt.Errorf("%w: a nil definition", ErrNoReconciler)
	}
	slices.SortFunc(defs, func(a, b *Definition) int { return strings.Compare(a.Name, b.Name) })
	cfg.Definitions = defs

	return New(cfg)
}

// Start runs each reconciler until ctx ends, or until Stop. It does not
// block.
func (m *Manager) Start(
	ctx context.Context,
) {
	ctx, m.cancel = context.WithCancel(ctx)
	for _, r := range m.runners {
		m.running.Go(func() { r.run(ctx) })
	}
}

// Stop ends the context of each reconcile, and waits for the reconciles that
// run, at most stopWait or until ctx ends. After it, no reconciler starts a
// write: a process that stops calls it before it deletes its registration.
func (m *Manager) Stop(
	ctx context.Context,
) {
	if m.cancel == nil {
		return
	}
	m.cancel()
	ctx, cancel := context.WithTimeout(ctx, m.stop)
	defer cancel()
	done := make(chan struct{})
	go func() {
		m.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		m.cfg.Log.Warn("a reconcile did not stop before the deadline")
	}
}

// Wake puts the key Tick of the reconciler name of this process in its queue,
// for a new value that does not wait for the interval. It returns when a run
// that started after the call ends, or with the error of ctx when ctx ends
// first. The run goes on then.
func (m *Manager) Wake(
	ctx context.Context,
	name string,
) error {
	for _, r := range m.runners {
		if r.def.Name == name {
			return r.wake(ctx)
		}
	}

	return fmt.Errorf("%w: %q", ErrNoReconciler, name)
}

// Loops are the state of each reconciler that this manager runs, by name, for
// the registration of its process. An error can have the output of a command,
// in any encoding. JSON replaces each byte that is not UTF-8, and the signature
// of an agent is over the bytes from before that, so Loops replaces them first.
func (m *Manager) Loops() []job.Loop {
	out := make([]job.Loop, 0, len(m.runners))
	for _, r := range m.runners {
		r.mu.Lock()
		out = append(out, job.Loop{
			Name: r.def.Name, LastRun: r.lastRun,
			LastErr: strings.ToValidUTF8(r.lastError(), "\uFFFD"), Retries: r.failing().Retries,
		})
		r.mu.Unlock()
	}

	return out
}

// event writes an event of the timeline of the process, when the config has a
// writer.
func (m *Manager) event(
	ctx context.Context,
	event string,
	message string,
) {
	if m.cfg.Event != nil {
		m.cfg.Event(ctx, event, message)
	}
}

// local tells whether the manager runs in an agent or in NATS: it holds no
// lease, and never reads or writes the reconcile bucket.
func (m *Manager) local() bool {
	return m.cfg.Process != ProcessController
}

// closed is a closed channel: the gate of a reconciler that runs.
func closed() chan struct{} {
	c := make(chan struct{})
	close(c)

	return c
}

// invalidKeyChars are the characters that a key of a bucket cannot hold.
var invalidKeyChars = pattern.New(`[^-/_=.a-zA-Z0-9]`)

// token is key as a part of a key of the reconcile bucket: each character
// that a key cannot hold is _, and each empty token is _.
func token(
	key string,
) string {
	parts := strings.Split(invalidKeyChars.ReplaceAllString(key, "_"), ".")
	for i, p := range parts {
		if p == "" {
			parts[i] = "_"
		}
	}

	return strings.Join(parts, ".")
}

// key is the name of d as one token of a key of the reconcile bucket. A
// key cuts at a dot, so the dot of an extension's <vendor>.<name> is _,
// which no name holds: acme.tick is acme_tick.
func (d *Definition) key() string {
	return strings.ReplaceAll(d.Name, ".", "_")
}

// own is the part of a status key or a result key that names the
// controller in ModeEach, where each controller writes its own: the host
// as one token. It is empty in ModeLeader, where only the leader writes.
func (r *runner) own() string {
	if r.def.Mode != ModeEach {
		return ""
	}

	return "." + token(strings.ReplaceAll(r.m.cfg.Host, ".", "_"))
}

// runner runs one reconciler in one controller.
type runner struct {
	m    *Manager
	def  *Definition
	deps any

	mu sync.Mutex
	q  *queue
	// known is each key that a source put. It is false for a key that only the
	// map of a source gave, which is not a key of a bucket.
	known map[string]bool
	// fresh is each key of known that a watch put since its last
	// reconcile: it is in its bucket, so the reconcile does not read it.
	fresh map[string]bool
	// failed is the last result of each key whose last outcome is error or
	// ended.
	failed map[string]KeyResult
	// done is each key whose last outcome is done.
	done    map[string]bool
	paused  bool
	gate    chan struct{}
	lastRun time.Time
	// started is the start of the run of each key that runs now.
	started map[string]time.Time
	// waiting closes each channel after the next run of Tick, for Wake.
	waiting []chan struct{}
	// status holds each write of the status from its read to its put, so
	// an older status never lands after a newer one.
	status sync.Mutex
	// slot is the slot of the timeline that the next result goes in.
	slot int
}

// wake puts Tick in the queue, and waits for a run that starts after the call,
// or for the end of ctx. A reconciler that does not run yet puts Tick in its
// queue at its start.
func (r *runner) wake(
	ctx context.Context,
) error {
	done := make(chan struct{})
	r.mu.Lock()
	r.waiting = append(r.waiting, done)
	q := r.q
	r.mu.Unlock()
	if q != nil {
		q.add(Tick)
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// begin records that a run of key starts, and gives what ends it: end tells
// each Wake that waited for the run.
func (r *runner) begin(
	key string,
) (end func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started == nil {
		r.started = map[string]time.Time{}
	}
	r.started[key] = r.m.now()
	var waiting []chan struct{}
	if key == Tick {
		waiting, r.waiting = r.waiting, nil
	}

	return func() {
		r.mu.Lock()
		delete(r.started, key)
		r.mu.Unlock()
		for _, done := range waiting {
			close(done)
		}
	}
}

// failing is the result of the first key, by name, whose last outcome is error or
// ended, or the zero result. A key that is done does not hide it. The caller holds
// r.mu.
func (r *runner) failing() KeyResult {
	if len(r.failed) == 0 {
		return KeyResult{}
	}

	return r.failed[slices.Min(slices.Collect(maps.Keys(r.failed)))]
}

// lastError is the error of the status: of the run that is past its deadline
// now, or else of the first key that fails. A handler that ignores its context does not
// return at the deadline, and the status shows it. The caller holds r.mu.
func (r *runner) lastError() string {
	if r.def.Deadline > 0 {
		for _, key := range slices.Sorted(maps.Keys(r.started)) {
			if at := r.started[key]; r.m.now().Sub(at) > r.def.Deadline {
				return fmt.Sprintf("%s of %s: the run of %s that started at %s did not return",
					ErrDeadline, r.def.Deadline, key, at.UTC().Format(time.RFC3339))
			}
		}
	}

	return r.failing().Error
}

// run runs the reconciler until ctx ends: always in ModeEach, and while
// this controller holds the lease in ModeLeader. In an agent or in NATS it has
// no lease and no pause.
func (r *runner) run(
	ctx context.Context,
) {
	if r.m.local() {
		r.term(ctx, string(r.m.cfg.Process))

		return
	}
	// The pause holds before the first reconcile; the watch follows it
	// after.
	r.readPause(ctx)
	go r.watchControl(ctx)
	if r.def.Mode == ModeEach {
		r.term(ctx, string(ModeEach))

		return
	}
	l := &lease{
		kv: r.m.cfg.KV, bucket: r.m.cfg.Bucket, key: keyLease + r.def.key(),
		holder: r.m.holder, host: r.m.cfg.Host, expire: r.m.expire, now: r.m.now,
	}
	var stop context.CancelFunc
	tick := time.NewTicker(r.m.renew)
	defer tick.Stop()
	for {
		held := l.step(ctx)
		switch {
		case held && stop == nil:
			r.m.cfg.Log.Info("took the lease of a reconciler", slog.String("name", r.def.Name))
			r.m.event(ctx, "lease_taken", r.def.Name)
			var termCtx context.Context
			termCtx, stop = context.WithCancel(ctx)
			r.m.running.Go(func() { r.term(termCtx, r.m.cfg.Host) })
		case !held && stop != nil:
			// Another controller can take the lease soon: stop now, before the
			// event, whose write can wait on the NATS that lost the lease.
			r.m.cfg.Log.Warn("lost the lease of a reconciler", slog.String("name", r.def.Name))
			stop()
			stop = nil
			r.m.event(ctx, "lease_lost", r.def.Name)
		}
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
			}

			return
		case <-tick.C:
		}
	}
}

// term runs the sources and the workers of the reconciler until ctx ends.
// leader is what the status shows as the leader.
func (r *runner) term(
	ctx context.Context,
	leader string,
) {
	q := newQueueWith(r.m.first, r.m.most)
	r.mu.Lock()
	r.q, r.known, r.fresh, r.failed = q, map[string]bool{}, map[string]bool{}, map[string]KeyResult{}
	r.done = map[string]bool{}
	r.mu.Unlock()
	defer func() {
		q.stop()
		r.mu.Lock()
		r.q = nil
		r.mu.Unlock()
	}()

	r.stored(ctx, q)
	r.nextSlot(ctx)
	for _, src := range r.def.Sources {
		if src.Bucket != "" {
			go r.watch(ctx, q, r.m.cfg.Buckets[src.Bucket], src.Pattern, src.Keys)

			continue
		}
		q.add(Tick)
		if src.Every > 0 {
			// The tick adds the key also while it waits for its backoff, so
			// that a failure does not make a heartbeat late.
			go r.every(ctx, src.Every, func() { q.add(Tick) })
		}
	}
	resync := r.m.cfg.Resync
	if r.def.OwnResync {
		resync = r.def.Resync
	}
	if resync > 0 {
		go r.every(ctx, resync, func() { r.requeue(q) })
	}
	var wg sync.WaitGroup
	for range max(cmp.Or(r.def.Workers, r.m.cfg.Workers), 1) {
		wg.Go(func() { r.work(ctx, q, leader) })
	}
	r.writeStatus(ctx, leader)
	go r.every(ctx, r.m.renew, func() { r.writeStatus(ctx, leader) })
	wg.Wait()
}

// stored puts the key of each stored result in q: a key that went while no
// controller ran the reconciler is in no watch, and its reconcile removes its
// result. The status has the error of each one until its key runs again, also
// while the reconciler is paused. A read that fails keeps the results until the
// next start.
func (r *runner) stored(
	ctx context.Context,
	q *queue,
) {
	if r.m.local() {
		return
	}
	results, err := r.m.results(ctx, keyResult+r.def.key()+r.own()+".>")
	if err != nil {
		r.m.cfg.Log.Warn("read the stored results of a reconciler",
			slog.String("name", r.def.Name), slog.String("error", err.Error()))
	}
	for _, res := range results {
		r.record(res)
		q.add(res.Key)
	}
}

// record keeps res for the error of the status, until its key has a result that
// is not a failure, and keeps its key as ready while its outcome is done.
func (r *runner) record(
	res KeyResult,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if res.Outcome == OutcomeDone {
		r.done[res.Key] = true
	} else {
		delete(r.done, res.Key)
	}
	if res.Outcome == OutcomeError || res.Outcome == OutcomeEnded {
		r.failed[res.Key] = res

		return
	}
	delete(r.failed, res.Key)
}

// ready is the keys of known whose last outcome is done, so it is never more
// than the keys. A tick is not a key. The caller holds r.mu.
func (r *runner) ready() int {
	n := 0
	for key := range r.done {
		if _, ok := r.known[key]; ok {
			n++
		}
	}

	return n
}

// every runs fn at each interval until ctx ends.
func (r *runner) every(
	ctx context.Context,
	interval time.Duration,
	fn func(),
) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
		}
	}
}

// watch puts each key of bucket that matches pattern in q, or the keys that
// keys maps it to when keys is not nil: each one at the start, then each
// one that changes. A watch that closes starts again.
func (r *runner) watch(
	ctx context.Context,
	q *queue,
	bucket string,
	pattern string,
	keys func(string, []byte) []string,
) {
	for ctx.Err() == nil {
		updates, err := r.m.cfg.KV.KVWatch(ctx, bucket, pattern)
		if err == nil {
			r.drain(ctx, q, updates, keys)
		} else {
			r.m.cfg.Log.Warn("watch a bucket for a reconciler",
				slog.String("name", r.def.Name), slog.String("bucket", bucket),
				slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.m.rewatch):
		}
	}
}

// drain puts the key of each entry of updates in q, or the keys that keys
// maps it to, until updates closes.
func (r *runner) drain(
	ctx context.Context,
	q *queue,
	updates <-chan jetstream.KeyValueEntry,
	keys func(string, []byte) []string,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case entry, ok := <-updates:
			if !ok {
				return
			}
			put := entry.Operation() == jetstream.KeyValuePut
			queued := []string{entry.Key()}
			if keys != nil {
				var value []byte
				if put {
					value = entry.Value()
				}
				queued = keys(entry.Key(), value)
			}
			r.mu.Lock()
			for _, k := range queued {
				switch {
				case put && keys != nil:
					if _, ok := r.known[k]; !ok {
						r.known[k] = false
					}
				case put:
					r.known[k] = true
					r.fresh[k] = true
				case keys == nil:
					delete(r.known, k)
					delete(r.fresh, k)
				}
			}
			r.mu.Unlock()
			// A delete goes in the queue too: its reconcile sees that the
			// key is gone.
			for _, k := range queued {
				q.add(k)
			}
		}
	}
}

// requeue puts each key that the sources of the reconciler saw in q, and
// Tick for a reconciler with an Every or a Once source.
func (r *runner) requeue(
	q *queue,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.known {
		q.add(k)
	}
	for _, src := range r.def.Sources {
		if src.Every > 0 || src.Once {
			q.add(Tick)

			break
		}
	}
}

// work reconciles each key of q, while the reconciler is not paused, until
// ctx ends.
func (r *runner) work(
	ctx context.Context,
	q *queue,
	leader string,
) {
	for {
		key, ok := q.get(ctx)
		if !ok {
			return
		}
		// A pause holds the key that a worker has, until the resume.
		r.mu.Lock()
		gate := r.gate
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-gate:
		}
		r.reconcile(ctx, q, key)
		q.done(key)
		r.writeStatus(ctx, leader)
	}
}

// reconcile runs the handler on key, puts the key in the queue again as
// its result asks, and writes the result. It is a reconciler.reconcile
// span of its own: a watch, a timer or a resync starts it, not a request.
// The span has the outcome, the revision of the desired state that the
// handler read and the retries, and the error of a failed run. The
// handler gets a ctx that ends at the deadline of the reconciler.
func (r *runner) reconcile(
	ctx context.Context,
	q *queue,
	key string,
) {
	ctx, span := opspan.Root(ctx, tracerName, "reconciler.reconcile",
		attribute.String("osapi.reconciler.name", r.def.Name),
		attribute.String("osapi.reconciler.process", string(r.def.Process)),
		attribute.String("osapi.reconciler.key", key))
	defer r.begin(key)()
	r.mu.Lock()
	fresh := r.fresh[key]
	delete(r.fresh, key)
	_, known := r.known[key]
	r.mu.Unlock()
	var err error
	//nolint:errcheck // End returns err, which the status has
	defer func() { _ = opspan.End(span, err) }()
	var res Result
	res, err = r.handle(ctx, key)
	if ctx.Err() != nil {
		// The lease ended or the controller stops: the next holder runs
		// the key again.
		return
	}
	invalid := !known && key != Tick && errors.Is(err, jetstream.ErrInvalidKey)
	if invalid {
		// A person ran a key that no bucket can hold. Each run of it fails, so
		// it ends here: no run comes after it, and it has no result.
		r.m.cfg.Log.Warn("a reconcile ran a key that no bucket can hold",
			slog.String("name", r.def.Name), slog.String("key", key),
			slog.String("error", err.Error()))
		res, err = Result{Forget: true}, nil
	}
	out := KeyResult{
		Key: key, Host: r.m.cfg.Host, Note: res.Note, Revision: res.Revision, Time: r.m.now().UTC(),
	}
	switch {
	case errors.Is(err, ErrEnded):
		q.forget(key)
		out.Outcome, out.Error = OutcomeEnded, err.Error()
	case errors.Is(err, ErrPending), errors.Is(err, ErrDisabled):
		q.addAfter(key, r.m.pending)
		out.Outcome, out.Error = OutcomeRequeue, err.Error()
	case err != nil:
		after := q.backoff(key)
		if res.RequeueAfter > 0 {
			after = min(after, res.RequeueAfter)
		}
		q.addAfter(key, after)
		out.Outcome, out.Error, out.Retries = OutcomeError, err.Error(), q.retries(key)
	case res.RequeueAfter > 0:
		q.forget(key)
		q.addAfter(key, res.RequeueAfter)
		out.Outcome = OutcomeRequeue
	default:
		q.forget(key)
		out.Outcome = OutcomeDone
	}
	span.SetAttributes(
		attribute.String("osapi.reconciler.outcome", string(out.Outcome)),
		attribute.Int64("osapi.reconciler.revision", int64(out.Revision)),
		attribute.Int("osapi.reconciler.retries", out.Retries),
	)
	if err != nil {
		r.m.cfg.Log.Warn("a reconcile failed", slog.String("name", r.def.Name),
			slog.String("key", key), slog.String("outcome", string(out.Outcome)),
			slog.String("error", err.Error()))
	}
	r.record(out)
	r.mu.Lock()
	r.lastRun = out.Time
	r.mu.Unlock()
	if !invalid {
		r.remember(ctx, out)
	}
	// The result of a key ends with the key: with a delete marker, with a TTL
	// that ended, which leaves no marker, and with a Forget of the handler. A
	// run that the handler asked for after that writes no result either.
	if err == nil && (res.Forget || !fresh && r.gone(ctx, key)) {
		r.forget(ctx, key)

		return
	}
	if r.m.local() {
		return
	}
	//nolint:errcheck // a result of strings, a count and a time always marshals
	data, _ := json.Marshal(out)
	if _, werr := r.m.cfg.KV.KVPut(ctx, r.m.cfg.Bucket,
		keyResult+r.def.key()+r.own()+"."+token(key), data); werr != nil {
		r.m.cfg.Log.Warn("write the result of a reconcile", slog.String("name", r.def.Name),
			slog.String("error", werr.Error()))
	}
}

// nextSlot sets the slot of the timeline after the newest stored result, so a
// new holder of the lease writes over the oldest one. A read that fails starts
// at the first slot.
func (r *runner) nextSlot(
	ctx context.Context,
) {
	if r.m.local() {
		return
	}
	prefix := keyTimeline + r.def.key() + r.own() + "."
	keys, err := r.m.cfg.KV.KVKeys(ctx, r.m.cfg.Bucket, prefix+"*")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		r.m.cfg.Log.Warn("read the timeline of a reconciler",
			slog.String("name", r.def.Name), slog.String("error", err.Error()))
	}
	slot, newest := 0, time.Time{}
	for _, k := range keys {
		// A slot that does not read or parse is skipped.
		var res KeyResult
		entry, err := r.m.read(ctx, k)
		n, nerr := strconv.Atoi(strings.TrimPrefix(k, prefix))
		if err == nil && entry != nil && nerr == nil &&
			json.Unmarshal(entry.Value(), &res) == nil &&
			res.Time.After(newest) {
			slot, newest = (n+1)%r.m.keep, res.Time
		}
	}
	r.mu.Lock()
	r.slot = slot
	r.mu.Unlock()
}

// remember writes res in the next slot of the timeline, over the oldest result
// when the timeline is full. In an agent or in NATS it writes nothing.
func (r *runner) remember(
	ctx context.Context,
	res KeyResult,
) {
	if r.m.local() {
		return
	}
	r.mu.Lock()
	slot := r.slot
	r.slot = (slot + 1) % r.m.keep
	r.mu.Unlock()
	//nolint:errcheck // a result of strings, a count and a time always marshals
	data, _ := json.Marshal(res)
	if _, err := r.m.cfg.KV.KVPut(ctx, r.m.cfg.Bucket,
		fmt.Sprintf("%s%s%s.%03d", keyTimeline, r.def.key(), r.own(), slot), data); err != nil {
		r.m.cfg.Log.Warn("write the timeline of a reconciler", slog.String("name", r.def.Name),
			slog.String("error", err.Error()))
	}
}

// handle runs the handler on key, with a ctx that ends at the deadline. A
// handler that returns after the deadline failed, whatever it answers.
func (r *runner) handle(
	ctx context.Context,
	key string,
) (Result, error) {
	req := Request{Key: key, def: r.def, env: r.m.env}
	if refusal := r.m.cfg.Refusal; refusal != nil && strings.Contains(r.def.Name, ".") {
		why, err := refusal(ctx, r.def.Name)
		switch {
		case err != nil:
			return Result{}, fmt.Errorf("%w: the deny list of the extensions: %w", ErrDisabled, err)
		case why != "":
			return Result{}, fmt.Errorf("%w: %s", ErrDisabled, why)
		}
	}
	if r.def.Deadline <= 0 {
		return r.def.handle(ctx, r.deps, req)
	}
	limited, cancel := context.WithTimeout(ctx, r.def.Deadline)
	defer cancel()
	res, err := r.def.handle(limited, r.deps, req)
	if !errors.Is(limited.Err(), context.DeadlineExceeded) {
		return res, err
	}
	if err == nil {
		return res, fmt.Errorf("%w of %s", ErrDeadline, r.def.Deadline)
	}

	return res, fmt.Errorf("%w of %s: %w", ErrDeadline, r.def.Deadline, err)
}

// gone is whether key is in none of the buckets that the reconciler watches
// with no map of keys. A read that fails is not gone. Tick, and a key that a map
// gave, are not keys of a bucket, so they are never gone: the handler decides.
func (r *runner) gone(
	ctx context.Context,
	key string,
) bool {
	r.mu.Lock()
	watched, known := r.known[key]
	r.mu.Unlock()
	clock := func(src Source) bool { return src.Bucket == "" }
	if known && !watched || key == Tick && slices.ContainsFunc(r.def.Sources, clock) {
		return false
	}
	read := false
	for _, src := range r.def.Sources {
		if src.Bucket == "" || src.Keys != nil {
			continue
		}
		read = true
		_, err := r.m.cfg.KV.KVGet(ctx, r.m.cfg.Buckets[src.Bucket], key)
		// A person can run a key that no bucket can hold.
		if !errors.Is(err, jetstream.ErrKeyNotFound) && !errors.Is(err, jetstream.ErrInvalidKey) {
			return false
		}
	}

	return read
}

// forget drops key from the keys that the reconciler saw, unless a watch put
// it again, and removes its result.
func (r *runner) forget(
	ctx context.Context,
	key string,
) {
	r.mu.Lock()
	if !r.fresh[key] {
		delete(r.known, key)
	}
	delete(r.done, key)
	r.mu.Unlock()
	if r.m.local() {
		return
	}
	if err := r.m.cfg.KV.KVDelete(ctx, r.m.cfg.Bucket,
		keyResult+r.def.key()+r.own()+"."+token(key)); err != nil {
		r.m.cfg.Log.Warn("remove the result of a key that is gone",
			slog.String("name", r.def.Name), slog.String("key", key),
			slog.String("error", err.Error()))
	}
}

// writeStatus writes the status of the reconciler. In an agent or in NATS it
// writes nothing: the registration of the process has Loops.
func (r *runner) writeStatus(
	ctx context.Context,
	leader string,
) {
	if r.m.local() {
		return
	}
	r.status.Lock()
	defer r.status.Unlock()
	r.mu.Lock()
	st := Status{
		Name: r.def.Name, Kind: r.def.Kind, Process: r.def.Process, Mode: r.def.Mode,
		Leader: leader, Paused: r.paused, Keys: len(r.known), Ready: r.ready(), LastRun: r.lastRun,
		LastErr: r.lastError(),
		Updated: r.m.now().UTC(), Host: r.m.cfg.Host,
	}
	if r.q != nil {
		st.Queue = r.q.length()
	}
	r.mu.Unlock()
	//nolint:errcheck // a status of strings, counts and times always marshals
	data, _ := json.Marshal(st)
	if _, err := r.m.cfg.KV.KVPut(
		ctx,
		r.m.cfg.Bucket,
		keyStatus+r.def.key()+r.own(),
		data,
	); err != nil &&
		ctx.Err() == nil {
		r.m.cfg.Log.Warn("write the status of a reconciler", slog.String("name", r.def.Name),
			slog.String("error", err.Error()))
	}
}
