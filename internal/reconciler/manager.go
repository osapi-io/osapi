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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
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
)

// The keys of the reconcile bucket.
const (
	keyLease   = "lease."
	keyStatus  = "status."
	keyResult  = "result."
	keyControl = "control."
)

// The last tokens of the control keys of a reconciler: control.<name>.pause
// and control.<name>.run.
const (
	controlPause = ".pause"
	controlRun   = ".run"
)

// Config is what the manager uses.
type Config struct {
	// KV is the connection to NATS.
	KV KV
	// Bucket is the reconcile bucket, which only the controller role can
	// write.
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
	// Definitions are the reconcilers to run. Nil is each registered one.
	Definitions []*Definition
}

// Manager runs the reconcilers of one controller, and reads and changes
// their state for the API.
type Manager struct {
	cfg     Config
	holder  string
	env     *fixEnv
	runners []*runner
	// The waits and the clock, which New copies, so that a test that
	// changes them does not race a runner of another test.
	renew, expire, rewatch, pending time.Duration
	first, most                     time.Duration
	now                             func() time.Time
}

// New makes the manager of cfg. Each reconciler must have its deps, and
// each bucket that a source watches must have a name.
func New(
	cfg Config,
) (*Manager, error) {
	if cfg.Definitions == nil {
		cfg.Definitions = All()
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	cfg.Log = cfg.Log.With(slog.String("subsystem", "controller.reconciler"))
	m := &Manager{
		cfg:     cfg,
		holder:  uuid.NewString(),
		env:     &fixEnv{jobs: cfg.Jobs, audit: cfg.Audit, log: cfg.Log},
		renew:   leaseRenew,
		expire:  leaseExpire,
		rewatch: rewatchDelay,
		pending: pendingWait,
		first:   backoffFirst,
		most:    backoffMost,
		now:     nowFn,
	}
	for _, d := range cfg.Definitions {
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
					"%s watches the bucket %s, which the controller does not have",
					d.Name,
					src.Bucket,
				)
			}
		}
		m.runners = append(m.runners, &runner{m: m, def: d, deps: deps(), gate: closed()})
	}

	return m, nil
}

// Start runs each reconciler until ctx ends. It does not block.
func (m *Manager) Start(
	ctx context.Context,
) {
	for _, r := range m.runners {
		go r.run(ctx)
	}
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

	mu    sync.Mutex
	q     *queue
	known map[string]bool
	// fresh is each key of known that a watch put since its last
	// reconcile: it is in its bucket, so the reconcile does not read it.
	fresh map[string]bool
	// forgotten is each key that a reconcile forgot, and whose handler put
	// it in the queue again: its next reconcile reads it again too.
	forgotten map[string]bool
	paused    bool
	gate      chan struct{}
	lastRun   time.Time
	lastErr   string
}

// run runs the reconciler until ctx ends: always in ModeEach, and while
// this controller holds the lease in ModeLeader.
func (r *runner) run(
	ctx context.Context,
) {
	// The pause holds before the first reconcile; the watch follows it
	// after.
	r.readPause(ctx)
	go r.watchControl(ctx)
	if r.def.Mode == ModeEach {
		r.term(ctx, "each")

		return
	}
	l := &lease{
		kv: r.m.cfg.KV, bucket: r.m.cfg.Bucket, key: keyLease + r.def.Name,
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
			var termCtx context.Context
			termCtx, stop = context.WithCancel(ctx)
			go r.term(termCtx, r.m.cfg.Host)
		case !held && stop != nil:
			// Another controller can take the lease soon: stop now.
			r.m.cfg.Log.Warn("lost the lease of a reconciler", slog.String("name", r.def.Name))
			stop()
			stop = nil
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
	r.q, r.known, r.fresh, r.forgotten = q, map[string]bool{}, map[string]bool{}, map[string]bool{}
	r.mu.Unlock()
	defer func() {
		q.stop()
		r.mu.Lock()
		r.q = nil
		r.mu.Unlock()
	}()

	for _, src := range r.def.Sources {
		if src.Bucket != "" {
			go r.watch(ctx, q, r.m.cfg.Buckets[src.Bucket], src.Pattern, src.Keys)

			continue
		}
		q.add(Tick)
		go r.every(ctx, src.Every, func() { q.add(Tick) })
	}
	if r.def.Resync > 0 {
		go r.every(ctx, r.def.Resync, func() { r.requeue(q) })
	}
	var wg sync.WaitGroup
	for range max(r.def.Workers, 1) {
		wg.Go(func() { r.work(ctx, q, leader) })
	}
	r.writeStatus(ctx, leader)
	go r.every(ctx, r.m.renew, func() { r.writeStatus(ctx, leader) })
	wg.Wait()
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
					r.known[k] = true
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
// Tick for a reconciler with an Every source. It holds the lock of the keys
// while it puts them, so a reconcile that forgets a key sees whether this
// put it in the queue.
func (r *runner) requeue(
	q *queue,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.known {
		q.add(k)
	}
	for _, src := range r.def.Sources {
		if src.Every > 0 {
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
func (r *runner) reconcile(
	ctx context.Context,
	q *queue,
	key string,
) {
	ctx, span := opspan.Root(ctx, tracerName, "reconciler.reconcile",
		attribute.String("osapi.reconciler.name", r.def.Name),
		attribute.String("osapi.reconciler.key", key))
	r.mu.Lock()
	known, fresh, forgotten := r.known[key], r.fresh[key], r.forgotten[key]
	delete(r.fresh, key)
	r.mu.Unlock()
	var err error
	//nolint:errcheck // End returns err, which reconcile does not return
	defer func() { _ = opspan.End(span, err) }()
	var res Result
	res, err = r.def.handle(ctx, r.deps, Request{Key: key, def: r.def, env: r.m.env})
	if ctx.Err() != nil {
		// The lease ended or the controller stops: the next holder runs
		// the key again.
		return
	}
	out := KeyResult{Key: key, Controller: r.m.cfg.Host, Time: r.m.now().UTC()}
	switch {
	case errors.Is(err, ErrEnded):
		q.forget(key)
		out.Outcome, out.Error = OutcomeEnded, err.Error()
	case errors.Is(err, ErrPending):
		q.addAfter(key, r.m.pending)
		out.Outcome, out.Error = OutcomeRequeue, err.Error()
	case err != nil:
		q.addAfter(key, q.backoff(key))
		out.Outcome, out.Error, out.Retries = OutcomeError, err.Error(), q.retries(key)
	case res.RequeueAfter > 0:
		q.forget(key)
		q.addAfter(key, res.RequeueAfter)
		out.Outcome = OutcomeRequeue
	default:
		q.forget(key)
		out.Outcome = OutcomeDone
	}
	if err != nil {
		r.m.cfg.Log.Warn("a reconcile failed", slog.String("name", r.def.Name),
			slog.String("key", key), slog.String("outcome", string(out.Outcome)),
			slog.String("error", err.Error()))
	}
	r.mu.Lock()
	r.lastRun, r.lastErr = out.Time, out.Error
	r.mu.Unlock()
	// A key whose TTL ended leaves no delete marker, so the watch does not
	// forget it: the reconcile that finds it gone forgets it, and removes
	// its result, so the resync does not run it and its result does not
	// stay. A run that the handler put in the queue again reads it again.
	// A key that the handler forgot goes in the same way.
	if err == nil && (res.Forget || (known || forgotten) && !fresh && r.gone(ctx, key)) {
		r.forget(ctx, q, key)

		return
	}
	if err == nil && forgotten {
		// The key is in its bucket again.
		r.mu.Lock()
		delete(r.forgotten, key)
		r.mu.Unlock()
	}
	//nolint:errcheck // a result always marshals
	data, _ := json.Marshal(out)
	if _, werr := r.m.cfg.KV.KVPut(ctx, r.m.cfg.Bucket,
		keyResult+r.def.Name+r.own()+"."+token(key), data); werr != nil {
		r.m.cfg.Log.Warn("write the result of a reconcile", slog.String("name", r.def.Name),
			slog.String("error", werr.Error()))
	}
}

// gone is whether key, which a watch put, is in none of the buckets that
// the reconciler watches with no map of keys. A read that fails is not
// gone. A key that a map gave is not a key of a bucket, so it is never
// gone: its reconcile decides.
func (r *runner) gone(
	ctx context.Context,
	key string,
) bool {
	read := false
	for _, src := range r.def.Sources {
		if src.Bucket == "" || src.Keys != nil {
			continue
		}
		read = true
		_, err := r.m.cfg.KV.KVGet(ctx, r.m.cfg.Buckets[src.Bucket], key)
		if !errors.Is(err, jetstream.ErrKeyNotFound) {
			return false
		}
	}

	return read
}

// forget drops key from the keys that the reconciler saw, unless a watch put
// it again, and removes its result. A key that runs again, as its handler
// asked or as a resync put it in q while it ran, stays forgotten until a
// reconcile finds it in its bucket, or ends with no run after it.
func (r *runner) forget(
	ctx context.Context,
	q *queue,
	key string,
) {
	r.mu.Lock()
	if !r.fresh[key] {
		delete(r.known, key)
	}
	if q.scheduled(key) {
		r.forgotten[key] = true
	} else {
		delete(r.forgotten, key)
	}
	r.mu.Unlock()
	if err := r.m.cfg.KV.KVDelete(ctx, r.m.cfg.Bucket,
		keyResult+r.def.Name+r.own()+"."+token(key)); err != nil {
		r.m.cfg.Log.Warn("remove the result of a key that is gone",
			slog.String("name", r.def.Name), slog.String("key", key),
			slog.String("error", err.Error()))
	}
}

// writeStatus writes the status of the reconciler.
func (r *runner) writeStatus(
	ctx context.Context,
	leader string,
) {
	r.mu.Lock()
	st := Status{
		Name: r.def.Name, Kind: r.def.Kind, Mode: r.def.Mode, Leader: leader,
		Paused: r.paused, Keys: len(r.known), LastRun: r.lastRun, LastErr: r.lastErr,
		Updated: r.m.now().UTC(), Controller: r.m.cfg.Host,
	}
	if r.q != nil {
		st.Queue = r.q.length()
	}
	r.mu.Unlock()
	//nolint:errcheck // a status always marshals
	data, _ := json.Marshal(st)
	if _, err := r.m.cfg.KV.KVPut(
		ctx,
		r.m.cfg.Bucket,
		keyStatus+r.def.Name+r.own(),
		data,
	); err != nil &&
		ctx.Err() == nil {
		r.m.cfg.Log.Warn("write the status of a reconciler", slog.String("name", r.def.Name),
			slog.String("error", err.Error()))
	}
}
