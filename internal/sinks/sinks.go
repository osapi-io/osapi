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

// Package sinks pushes the audit log to the sinks of controller.audit.sinks,
// and has the built-in sink types: webhook, syslog and otlp. Each sink reads
// the audit stream through a durable consumer of its own, so a sink that is
// down or slow keeps its own position, and never holds back the writer of
// the log. The type of a sink, built-in or of an extension, comes from the
// registry of internal/audit/sink.
package sinks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const tracerName = "github.com/osapi-io/osapi/internal/sinks"

// group is the priority group of the consumer of each sink. Its policy is
// pinned_client: NATS gives the entries of a sink to one controller at a
// time, so the sink gets each batch after the batch before it.
const group = "sink"

// consumerPrefix starts the name of the consumer of each sink.
const consumerPrefix = "sink-"

// holdWait is how long the pull of hold waits. That pull keeps the pin, so
// it takes only the entries that NATS has at once.
const holdWait = 10 * time.Millisecond

// The actions of the audit entries of the consumer of a sink, and of a
// batch that the sink refused for good.
const (
	actionCreate     = "audit_sink.create"
	actionDelete     = "audit_sink.delete"
	actionDeadLetter = "audit_sink.dead_letter"
)

// The attributes of a span of a delivery, and the label of a metric.
const (
	attrSink   = "osapi.audit.sink"
	attrType   = "osapi.audit.sink.type"
	attrResult = "osapi.audit.sink.result"
)

// StateKey is the key of the status of the sink name in the state bucket:
// the time of its last delivery, and its last error.
func StateKey(
	name string,
) string {
	return "audit_sink." + name
}

// NATS is the access to NATS that the sinks use: the consumer of each sink,
// and the status of each sink in the state bucket. A *natsclient.Client is
// one.
type NATS interface {
	ConsumerCreateOrUpdate(ctx context.Context, stream string, cfg jetstream.ConsumerConfig) error
	ConsumerInfo(ctx context.Context, stream string, name string) (*jetstream.ConsumerInfo, error)
	ConsumerDelete(ctx context.Context, stream string, name string) error
	ConsumerNames(ctx context.Context, stream string) ([]string, error)
	ConsumerFetch(
		ctx context.Context,
		stream string,
		name string,
		count int,
		wait time.Duration,
		group string,
	) ([]jetstream.Msg, error)
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
}

// Options are what the sinks of a controller use.
type Options struct {
	Logger *slog.Logger
	NATS   NATS
	// Stream and Subject are the audit stream and its subject, with the
	// namespace.
	Stream  string
	Subject string
	// StateBucket keeps the status of each sink. Empty keeps none.
	StateBucket string
	// Audit gets the entry of each consumer that the controller makes or
	// deletes.
	Audit audit.Writer
	// Resolve reads a secret of a sink from its vault, at each delivery.
	Resolve config.Resolver
	// Hostname is the host of the controller, which a sink type gets, such
	// as for the HOSTNAME of each syslog message.
	Hostname string
	// Config is controller.audit.
	Config config.ControllerAudit
	// Meter records what each sink sends. Nil records nothing.
	Meter metric.Meter
}

// Status is the state of one sink.
type Status struct {
	// Name and Type are the name and the type of the sink.
	Name string
	Type string
	// Destination is where the sink sends, from its type, such as the URL
	// of a webhook with no query.
	Destination string
	// Reconciler is the reconciler of the sink, audit-sink-<name>.
	Reconciler string
	// Position is the stream sequence of the last entry that the sink took.
	Position uint64
	// Backlog is the number of entries that the sink did not take yet.
	Backlog uint64
	// DeliveredAt is the time of the last delivery that the sink took, or
	// zero.
	DeliveredAt time.Time
	// Error is the last error of a delivery, and ErrorAt its time, or empty.
	Error   string
	ErrorAt time.Time
}

// record is the status of a sink that the controller that delivers writes
// to the state bucket, so that each controller answers the same status.
type record struct {
	DeliveredAt time.Time `json:"delivered_at,omitzero"`
	Error       string    `json:"error,omitempty"`
	ErrorAt     time.Time `json:"error_at,omitzero"`
}

// delivery is one sink of the config: its name, its type, where it starts,
// the prefixes of the actions that it gets, and the sender that its type
// opened. It also holds the error of its last try in this controller, which
// its reconciler reports.
type delivery struct {
	name        string
	typ         string
	destination string
	start       string
	actions     []string
	send        func(ctx context.Context, batch []sink.Entry) error

	// once starts the delivery one time, from Start or the reconciler.
	once sync.Once
	// mu holds failed, the error of the last try, or nil after a try that
	// the sink took.
	mu     sync.Mutex
	failed error
}

// fail records the result err of the n-th try of the entries first to last.
func (s *delivery) fail(
	first uint64,
	last uint64,
	n int,
	err error,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = nil
	if err != nil {
		s.failed = fmt.Errorf(
			"the delivery of entries %d to %d failed %d times: %w",
			first,
			last,
			n,
			err,
		)
	}
}

// failure is the error of the last try, or nil.
func (s *delivery) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.failed
}

// wants is whether the sink gets an entry with action: each entry when it
// has no prefix, else an action that starts with one of them.
func (s *delivery) wants(
	action string,
) bool {
	return len(s.actions) == 0 || slices.ContainsFunc(s.actions, func(p string) bool {
		return strings.HasPrefix(action, p)
	})
}

// The starts of a sink: the entries that come after its consumer is made,
// or each entry that the audit stream keeps.
const (
	StartNew = "new"
	StartAll = "all"
)

// reconcilerPrefix starts the name of the reconciler of each sink.
const reconcilerPrefix = "audit-sink-"

// ReconcilerName is the name of the reconciler of the sink name.
func ReconcilerName(
	name string,
) string {
	return reconcilerPrefix + name
}

// Runner delivers the audit log to each sink, from the consumer of the sink.
type Runner struct {
	opts     Options
	log      *slog.Logger
	sinks    []*delivery
	batch    int
	wait     time.Duration
	timeout  time.Duration
	retryMin time.Duration
	retryMax time.Duration
	behind   uint64
	// The instruments of what each sink sends.
	failures, entries, bytes, batches, retries metric.Int64Counter
	delivery                                   metric.Float64Histogram

	// mu holds prev, the condition of the last call of Conditions.
	mu   sync.Mutex
	prev []job.Condition

	// run is the context of the deliveries, which Start makes and Stop
	// ends.
	run  context.Context
	stop context.CancelFunc
	done sync.WaitGroup
}

// New is the runner of the sinks of opts.Config. It reads the TLS files of
// each sink, and starts nothing: Start does.
func New(
	opts Options,
) (*Runner, error) {
	c := opts.Config
	r := &Runner{
		opts:   opts,
		log:    opts.Logger.With(slog.String("subsystem", "controller.audit.sink")),
		batch:  c.Batch,
		behind: uint64(max(c.Behind, 0)),
	}
	for _, d := range []struct {
		to    *time.Duration
		key   string
		value string
	}{
		{&r.wait, "wait", c.Wait},
		{&r.timeout, "timeout", c.Timeout},
		{&r.retryMin, "retry_min", c.RetryMin},
		{&r.retryMax, "retry_max", c.RetryMax},
	} {
		v, err := time.ParseDuration(d.value)
		if err != nil {
			return nil, fmt.Errorf("controller.audit.%s: %w", d.key, err)
		}
		*d.to = v
	}
	for _, spec := range c.Sinks {
		s, err := r.sinkOf(spec)
		if err != nil {
			return nil, fmt.Errorf("the audit sink %s: %w", spec.Name, err)
		}
		r.sinks = append(r.sinks, s)
	}
	if err := r.instruments(); err != nil {
		return nil, fmt.Errorf("the metrics of the audit sinks: %w", err)
	}

	return r, nil
}

// sinkOf is the sink of spec, with the sender that its type opens from its
// config block. The config check refuses each problem of the block first,
// so an error here is a config that the check did not see.
func (r *Runner) sinkOf(
	spec config.AuditSink,
) (*delivery, error) {
	t, err := sink.TypeOf(spec.Type)
	if err != nil {
		return nil, err
	}
	cfg, err := t.Decode(spec.Config)
	if err != nil {
		return nil, err
	}
	if errs := t.Check(cfg); len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	out, err := t.Open(
		cfg,
		sink.Env{Name: spec.Name, Hostname: r.opts.Hostname, Secret: r.secretOf(spec)},
	)
	if err != nil {
		return nil, err
	}

	return &delivery{
		name: spec.Name, typ: spec.Type, destination: out.Destination,
		start: spec.Start, actions: spec.Actions, send: out.Send,
	}, nil
}

// secretOf is the Secret of the Env of the sink spec: the value of a
// reference that the config block of spec names. A sink reads no other
// secret, so an extension sink cannot read the other secrets of the
// controller.
func (r *Runner) secretOf(
	spec config.AuditSink,
) func(ctx context.Context, ref string) ([]byte, error) {
	refs := references(spec.Config)

	return func(ctx context.Context, ref string) ([]byte, error) {
		if vault.IsReference(ref) && !refs[ref] {
			return nil, fmt.Errorf(
				"the audit sink %s reads only the secrets that its config names", spec.Name,
			)
		}

		return r.secret(ctx, ref)
	}
}

// references is each secret reference, secret://<vault>/<key>, of the
// config block v of a sink, at each depth.
func references(
	v any,
) map[string]bool {
	out := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case string:
			if vault.IsReference(t) {
				out[t] = true
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)

	return out
}

// secret is the value of the reference ref, from its vault. A value that
// is not a reference is an error with no value, which can be the secret
// itself.
func (r *Runner) secret(
	ctx context.Context,
	ref string,
) ([]byte, error) {
	if !vault.IsReference(ref) {
		return nil, errors.New("the secret is not a reference, secret://<vault>/<key>")
	}
	parsed, err := vault.ParseReference(ref)
	if err != nil {
		return nil, err
	}

	return r.opts.Resolve(ctx, parsed)
}

// instruments makes the instruments of what each sink sends: the counters
// of the entries, the bytes, the batches, the failures and the retries, the
// histogram of the time of a try, and the gauges of the backlog, from the
// consumer of each sink, and of the last delivery, from its status, which
// read NATS at each collection. Each has the name and the type of the sink,
// and nothing of an entry. An instrument that the meter does not make is
// the error.
func (r *Runner) instruments() error {
	meter := r.opts.Meter
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(tracerName)
	}
	var errs []error
	for _, c := range []struct {
		to *metric.Int64Counter
		i  instruments.Instrument
	}{
		{&r.failures, instruments.AuditSinkFailures},
		{&r.entries, instruments.AuditSinkEntries},
		{&r.bytes, instruments.AuditSinkBytes},
		{&r.batches, instruments.AuditSinkBatches},
		{&r.retries, instruments.AuditSinkRetries},
	} {
		var err error
		*c.to, err = meter.Int64Counter(
			c.i.Name,
			metric.WithDescription(c.i.Doc),
			metric.WithUnit(c.i.Unit),
		)
		errs = append(errs, err)
	}
	var herr, berr, lerr error
	r.delivery, herr = meter.Float64Histogram(
		instruments.AuditSinkDelivery.Name,
		metric.WithDescription(instruments.AuditSinkDelivery.Doc),
		metric.WithUnit(instruments.AuditSinkDelivery.Unit),
	)
	_, berr = meter.Int64ObservableGauge(
		instruments.AuditSinkBacklog.Name,
		metric.WithDescription(instruments.AuditSinkBacklog.Doc),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			for _, s := range r.sinks {
				info, err := r.opts.NATS.ConsumerInfo(ctx, r.opts.Stream, consumerName(s.name))
				if err != nil {
					continue
				}
				o.Observe(
					int64(backlog(info)),
					r.labels(s),
				)
			}

			return nil
		}),
	)
	_, lerr = meter.Float64ObservableGauge(
		instruments.AuditSinkLastDelivery.Name,
		metric.WithDescription(instruments.AuditSinkLastDelivery.Doc),
		metric.WithUnit(instruments.AuditSinkLastDelivery.Unit),
		metric.WithFloat64Callback(func(ctx context.Context, o metric.Float64Observer) error {
			for _, s := range r.sinks {
				rec, err := r.read(ctx, s.name)
				if err != nil || rec.DeliveredAt.IsZero() {
					continue
				}
				o.Observe(float64(rec.DeliveredAt.UnixNano())/float64(time.Second), r.labels(s))
			}

			return nil
		}),
	)

	return errors.Join(append(errs, herr, berr, lerr)...)
}

// labels are the labels of a value of s: its name and its type.
func (r *Runner) labels(
	s *delivery,
) metric.MeasurementOption {
	return metric.WithAttributes(
		attribute.String(instruments.AuditSinkEntries.Labels[0], s.name),
		attribute.String(instruments.AuditSinkEntries.Labels[1], s.typ),
	)
}

// consumerName is the name of the consumer of the sink name.
func consumerName(
	name string,
) string {
	return consumerPrefix + name
}

// consumerConfig is the consumer of s: a durable consumer of each entry
// that the stream keeps, with one batch on its way at a time, and one
// controller that pulls at a time. NATS gives a batch again when the
// controller does not tell for two times the timeout of a delivery that it
// still has it. The pin of a controller ends when no pull comes for three
// times the timeout: thus the batch of a controller that stopped is free
// before NATS pins a different controller, which gets that batch before the
// entries after it.
func (r *Runner) consumerConfig(
	s *delivery,
) jetstream.ConsumerConfig {
	return jetstream.ConsumerConfig{
		Durable:        consumerName(s.name),
		Description:    "The position of the audit sink " + s.name,
		DeliverPolicy:  deliverPolicy(s.start),
		AckPolicy:      jetstream.AckAllPolicy,
		AckWait:        2 * r.timeout,
		MaxDeliver:     -1,
		MaxAckPending:  r.batch,
		FilterSubject:  r.opts.Subject + ".>",
		PriorityPolicy: jetstream.PriorityPolicyPinned,
		PriorityGroups: []string{group},
		PinnedTTL:      3 * r.timeout,
	}
}

// deliverPolicy is the policy of a consumer of a sink that starts at start:
// the entries after the consumer is made, or each entry of the stream.
func deliverPolicy(
	start string,
) jetstream.DeliverPolicy {
	if start == StartNew {
		return jetstream.DeliverNewPolicy
	}

	return jetstream.DeliverAllPolicy
}

// Start makes or updates the consumer of each sink, deletes the consumer of
// each sink that the config no longer names, and starts the delivery to each
// sink. The deliveries run until Stop.
func (r *Runner) Start(
	ctx context.Context,
) error {
	if err := r.ensure(ctx); err != nil {
		return err
	}
	// The deliveries outlive the ctx of the start: only Stop ends them.
	r.run, r.stop = context.WithCancel(context.WithoutCancel(ctx))
	for _, s := range r.sinks {
		r.begin(s)
	}

	return nil
}

// begin starts the delivery to s one time, after Start.
func (r *Runner) begin(
	s *delivery,
) {
	if r.run == nil {
		return
	}
	s.once.Do(func() { r.done.Go(func() { r.follow(r.run, s) }) })
}

// Steps are the reconciler of each sink, audit-sink-<name>, with its step.
// It runs in each controller, each 10 seconds: it makes the consumer of the
// sink again when it is gone, starts the delivery in this controller, and
// reports the error of the last try. A pause would stop no delivery, so the
// reconciler has none.
func (r *Runner) Steps() map[*reconciler.Definition]reconciler.Step {
	out := make(map[*reconciler.Definition]reconciler.Step, len(r.sinks))
	for _, s := range r.sinks {
		d := reconciler.Define(
			ReconcilerName(s.name),
			"Keeps the consumer of the audit sink "+s.name+" and its delivery, and reports "+
				"the error of its last try.",
			reconciler.RunStep,
			reconciler.Kind("AuditSink"),
			reconciler.Audits(actionCreate, actionDelete, actionDeadLetter),
			reconciler.Every(10*time.Second),
			reconciler.Each(),
			reconciler.NoPause(),
			reconciler.Deadline(10*time.Second),
		)
		out[d] = func(ctx context.Context) error { return r.keep(ctx, s) }
	}

	return out
}

// keep is one run of the reconciler of s: the consumer of s, made again
// with its entry when it is gone, the delivery, and the error of its last
// try.
func (r *Runner) keep(
	ctx context.Context,
	s *delivery,
) error {
	_, err := r.opts.NATS.ConsumerInfo(ctx, r.opts.Stream, consumerName(s.name))
	if errors.Is(err, jetstream.ErrConsumerNotFound) {
		err = r.create(ctx, s)
	}
	if err != nil {
		return fmt.Errorf("the consumer of the audit sink %s: %w", s.name, err)
	}
	r.begin(s)

	return s.failure()
}

// create makes the consumer of s, with the entry audit_sink.create.
func (r *Runner) create(
	ctx context.Context,
	s *delivery,
) error {
	err := r.opts.NATS.ConsumerCreateOrUpdate(ctx, r.opts.Stream, r.consumerConfig(s))
	r.record(ctx, actionCreate, s.name, map[string]string{
		"type": s.typ, "destination": s.destination,
	}, err)

	return err
}

// Stop ends each delivery, and returns when each has ended. NATS gives a
// batch that was on its way again, after its ack wait.
func (r *Runner) Stop() {
	if r.stop != nil {
		r.stop()
	}
	r.done.Wait()
}

// ensure makes or updates the consumer of each sink, and deletes each
// consumer of a sink that the config does not name. Each consumer that it
// makes or deletes is an audit entry.
func (r *Runner) ensure(
	ctx context.Context,
) error {
	names, err := r.opts.NATS.ConsumerNames(ctx, r.opts.Stream)
	if err != nil {
		return fmt.Errorf("list the consumers of the audit stream: %w", err)
	}
	existing := map[string]bool{}
	for _, name := range names {
		if strings.HasPrefix(name, consumerPrefix) {
			existing[name] = true
		}
	}
	for _, s := range r.sinks {
		name := consumerName(s.name)
		var err error
		if existing[name] {
			err = r.update(ctx, s)
		} else {
			err = r.create(ctx, s)
		}
		if err != nil {
			return fmt.Errorf("make the consumer of the audit sink %s: %w", s.name, err)
		}
		delete(existing, name)
	}
	for name := range existing {
		err := r.opts.NATS.ConsumerDelete(ctx, r.opts.Stream, name)
		r.record(ctx, actionDelete, strings.TrimPrefix(name, consumerPrefix), nil, err)
		if err != nil {
			return fmt.Errorf("delete the consumer %s of the audit stream: %w", name, err)
		}
	}

	return nil
}

// update updates the consumer of s with its config. NATS refuses a change
// of the start of a consumer, so the consumer keeps the start that it was
// made with: start changes only a new sink.
func (r *Runner) update(
	ctx context.Context,
	s *delivery,
) error {
	info, err := r.opts.NATS.ConsumerInfo(ctx, r.opts.Stream, consumerName(s.name))
	if err != nil {
		return err
	}
	cfg := r.consumerConfig(s)
	cfg.DeliverPolicy = info.Config.DeliverPolicy

	return r.opts.NATS.ConsumerCreateOrUpdate(ctx, r.opts.Stream, cfg)
}

// record writes the audit entry of action on the sink name, with summary
// and the result err. A write that fails is logged.
func (r *Runner) record(
	ctx context.Context,
	action string,
	name string,
	summary map[string]string,
	err error,
) {
	if r.opts.Audit == nil {
		return
	}
	code := http.StatusOK
	if err != nil {
		code = http.StatusInternalServerError
		if summary == nil {
			summary = map[string]string{}
		}
		summary["error"] = err.Error()
	}
	text := ""
	if summary != nil {
		data, _ := json.Marshal(summary)
		text = string(data)
	}
	entry := audit.Change(ctx, audit.ActorSystem, "controller", action, name, code, text)
	if werr := r.opts.Audit.Write(ctx, entry); werr != nil {
		r.log.Warn("the change of an audit sink is not in the audit log",
			slog.String("action", action), slog.String("sink", name),
			slog.String("error", werr.Error()))
	}
}

// follow pulls each batch of the consumer of s, up to batch entries within
// wait, and delivers it, until ctx ends. A pull that fails waits for the
// wait of a pull, then pulls again.
func (r *Runner) follow(
	ctx context.Context,
	s *delivery,
) {
	for ctx.Err() == nil {
		msgs, err := r.opts.NATS.ConsumerFetch(
			ctx, r.opts.Stream, consumerName(s.name), r.batch, r.wait, group)
		if len(msgs) > 0 {
			r.deliver(ctx, s, msgs)

			continue
		}
		if err == nil || ctx.Err() != nil {
			continue
		}
		// nats-client reads the consumer again when it is gone.
		if errors.Is(err, jetstream.ErrConsumerNotFound) {
			r.log.Warn("the consumer of an audit sink does not read",
				slog.String("sink", s.name), slog.String("error", err.Error()))
		} else {
			r.log.Debug("a pull of an audit sink failed",
				slog.String("sink", s.name), slog.String("error", err.Error()))
		}
		sleep(ctx, r.wait)
	}
}

// deliver sends msgs to s until the sink takes them, then acks the batch. A
// delivery that fails is tried again after a wait that doubles. A batch that
// the sink refuses for good is a dead letter, and its ack moves on. The
// controller keeps the batch while it waits, so no later batch goes to the
// sink first. It holds the batch and the pin at each try and at each part of
// the wait, so NATS gives the batch and the entries after it to no other
// controller. When ctx ends, NATS gives the batch again after its ack wait.
func (r *Runner) deliver(
	ctx context.Context,
	s *delivery,
	msgs []jetstream.Msg,
) {
	items, first, last := r.items(s, msgs)
	// hold adds the entries of its pull to the batch: they come after it.
	hold := func() {
		more := r.hold(ctx, s, msgs, last)
		if len(more) == 0 {
			return
		}
		add, _, end := r.items(s, more)
		msgs, items, last = append(msgs, more...), append(items, add...), end
	}
	for attempt := 1; ; attempt++ {
		hold()
		var err error
		// A batch that the filter left empty sends nothing: its ack moves
		// the position past it.
		if len(items) > 0 {
			err = r.attempt(ctx, s, items, first, last, attempt)
			if ctx.Err() != nil {
				return
			}
			s.fail(first, last, attempt, err)
			r.note(ctx, s.name, err)
		}
		if err != nil {
			r.failures.Add(ctx, 1, r.labels(s))
		}
		if errors.Is(err, sink.ErrRefused) {
			r.deadLetter(ctx, s, items, first, last, err)
			// The ack moves the sink past the dead letter.
			err = nil
		}
		if err == nil {
			// With the ack policy all, the ack of the last entry acks the
			// batch.
			if aerr := msgs[len(msgs)-1].DoubleAck(ctx); aerr != nil {
				r.log.Warn("the ack of a batch of an audit sink failed: the sink gets it again",
					slog.String("sink", s.name), slog.String("error", aerr.Error()))
			}

			return
		}
		delay := r.backoff(attempt)
		r.log.Warn("a delivery to an audit sink failed",
			slog.String("sink", s.name), slog.String("error", err.Error()),
			slog.Duration("retry_in", delay))
		// Each part of the wait is at most the timeout, so neither the ack
		// wait of two times the timeout nor the pin of three times it ends.
		for delay > 0 && ctx.Err() == nil {
			part := min(delay, r.timeout)
			hold()
			sleep(ctx, part)
			delay -= part
		}
	}
}

// deadLetter records the batch first to last, which s refused for good with
// err, as audit_sink.dead_letter, and logs it. The stream keeps the
// entries, so an export gives them again. A batch of only dead letters
// writes no entry: a sink that refuses each batch would else get a new
// entry for each entry that it refused.
func (r *Runner) deadLetter(
	ctx context.Context,
	s *delivery,
	items []sink.Entry,
	first uint64,
	last uint64,
	err error,
) {
	r.log.Error(
		"an audit sink refused a batch for good: it is a dead letter, and the sink gets the next batch",
		slog.String("sink", s.name),
		slog.Uint64("first_seq", first),
		slog.Uint64("last_seq", last),
		slog.String("error", err.Error()),
	)
	if !slices.ContainsFunc(
		items,
		func(e sink.Entry) bool { return e.Action != actionDeadLetter },
	) {
		return
	}
	r.record(ctx, actionDeadLetter, s.name, map[string]string{
		"first_seq": strconv.FormatUint(first, 10),
		"last_seq":  strconv.FormatUint(last, 10),
		"entries":   strconv.Itoa(len(items)),
	}, err)
}

// refusal is err, the error of an answer with the HTTP status code, and
// sink.ErrRefused when a retry gets the same answer: a 4xx other than 408
// and 429.
func refusal(
	err error,
	code int,
) error {
	if code >= http.StatusBadRequest && code < http.StatusInternalServerError &&
		code != http.StatusRequestTimeout && code != http.StatusTooManyRequests {
		return fmt.Errorf("%w: %w", err, sink.ErrRefused)
	}

	return err
}

// hold tells NATS that msgs are still on their way, so their ack wait starts
// again. It also pulls from the consumer of s once, because NATS moves the
// pin only when no pull comes: a controller that only waited would lose the
// pin, and the next controller would send the entries after msgs first. The
// pull gives the entries after last, at most batch with msgs
// (max_ack_pending).
func (r *Runner) hold(
	ctx context.Context,
	s *delivery,
	msgs []jetstream.Msg,
	last uint64,
) []jetstream.Msg {
	for _, m := range msgs {
		_ = m.InProgress()
	}
	pulled, err := r.opts.NATS.ConsumerFetch(ctx, r.opts.Stream, consumerName(s.name),
		max(r.batch-len(msgs), 1), holdWait, group)
	if err != nil {
		r.log.Debug("a pull of an audit sink that holds a batch failed",
			slog.String("sink", s.name), slog.String("error", err.Error()))
	}
	var more []jetstream.Msg
	for _, m := range pulled {
		// An entry at or before last is one of msgs that NATS gave again.
		if meta, err := m.Metadata(); err == nil && meta.Sequence.Stream > last {
			more = append(more, m)
		}
	}

	return more
}

// attempt is one delivery of items to s, in its own span, within the
// timeout of a delivery. It records the time of the try, a retry after the
// first try, and the entries, the bytes and the batch that the sink took.
func (r *Runner) attempt(
	ctx context.Context,
	s *delivery,
	items []sink.Entry,
	first uint64,
	last uint64,
	n int,
) error {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "audit.sink.deliver",
		trace.WithAttributes(
			attribute.String(attrSink, s.name),
			attribute.String(attrType, s.typ),
			attribute.Int("osapi.audit.entries", len(items)),
			attribute.Int64(
				"osapi.audit.first_seq",
				int64(first),
			),
			attribute.Int64(
				"osapi.audit.last_seq",
				int64(last),
			),
			attribute.Int("osapi.audit.attempt", n),
		),
	)
	defer span.End()
	start := time.Now()
	sendCtx, cancel := context.WithTimeout(ctx, r.timeout)
	err := s.send(sendCtx, items)
	cancel()
	labels := r.labels(s)
	r.delivery.Record(ctx, time.Since(start).Seconds(), labels)
	if n > 1 {
		r.retries.Add(ctx, 1, labels)
	}
	result := "failed"
	if errors.Is(err, sink.ErrRefused) {
		result = "refused"
	}
	if err == nil {
		result = "delivered"
		size := 0
		for _, e := range items {
			size += len(e.JSON)
		}
		r.entries.Add(ctx, int64(len(items)), labels)
		r.bytes.Add(ctx, int64(size), labels)
		r.batches.Add(ctx, 1, labels)
	}
	span.SetAttributes(attribute.String(attrResult, result))

	return opspan.Status(span, err)
}

// items are the entries of msgs that the filter of s lets through, as the
// sink gets them, with the stream sequence of the first and the last of
// msgs. An entry that the filter leaves out, or that does not parse, with a
// warning, is not an item: the ack of the batch covers it.
func (r *Runner) items(
	s *delivery,
	msgs []jetstream.Msg,
) ([]sink.Entry, uint64, uint64) {
	var out []sink.Entry
	var first, last uint64
	for i, m := range msgs {
		var seq uint64
		if meta, err := m.Metadata(); err == nil {
			seq = meta.Sequence.Stream
		}
		if i == 0 {
			first = seq
		}
		last = seq
		var e audit.Entry
		if err := json.Unmarshal(m.Data(), &e); err != nil {
			r.log.Warn("an audit entry does not parse, and no sink gets it",
				slog.String("sink", s.name), slog.Uint64("seq", seq),
				slog.String("error", err.Error()))

			continue
		}
		action := cmp.Or(e.Action, e.OperationID)
		if !s.wants(action) {
			continue
		}
		data, _ := json.Marshal(wire{Entry: e, Seq: seq})
		out = append(out, sink.Entry{Seq: seq, Time: e.Timestamp, Action: action, JSON: data})
	}

	return out, first, last
}

// wire is an entry as a sink gets it: the entry as the stream keeps it,
// and its sequence in the stream, which tells a gap.
type wire struct {
	audit.Entry
	Seq uint64 `json:"seq"`
}

// backoff is the wait after the n-th delivery of a batch failed: retry_min,
// two times longer for each delivery before it, up to retry_max.
func (r *Runner) backoff(
	n int,
) time.Duration {
	d := r.retryMin
	for i := 1; i < n && d < r.retryMax; i++ {
		d *= 2
	}

	return min(d, r.retryMax)
}

// note writes the result err of a delivery to the sink name to the state
// bucket: the time of the delivery, or the error and its time. When the
// status does not read, it writes nothing, so that the last delivery and
// the last error stay.
func (r *Runner) note(
	ctx context.Context,
	name string,
	err error,
) {
	if r.opts.StateBucket == "" {
		return
	}
	rec, rerr := r.read(ctx, name)
	if rerr != nil {
		r.log.Warn("the status of an audit sink is not read, and not written",
			slog.String("sink", name), slog.String("error", rerr.Error()))

		return
	}
	now := time.Now()
	if err == nil {
		rec.DeliveredAt = now
	} else {
		rec.Error, rec.ErrorAt = err.Error(), now
	}
	data, _ := json.Marshal(rec)
	if _, perr := r.opts.NATS.KVPut(ctx, r.opts.StateBucket, StateKey(name), data); perr != nil {
		r.log.Warn("the status of an audit sink is not written",
			slog.String("sink", name), slog.String("error", perr.Error()))
	}
}

// read is the status of the sink name in the state bucket. A sink with no
// status yet has an empty one. A status that does not decode is a warning,
// and empty: the next note writes it again. Each other error of the read
// is the error.
func (r *Runner) read(
	ctx context.Context,
	name string,
) (record, error) {
	var rec record
	if r.opts.StateBucket == "" {
		return rec, nil
	}
	entry, err := r.opts.NATS.KVGet(ctx, r.opts.StateBucket, StateKey(name))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return rec, nil
	}
	if err != nil {
		return rec, fmt.Errorf("read the status of the audit sink %s: %w", name, err)
	}
	if err := json.Unmarshal(entry.Value(), &rec); err != nil {
		r.log.Warn("the status of an audit sink does not decode",
			slog.String("sink", name), slog.String("error", err.Error()))

		return record{}, nil
	}

	return rec, nil
}

// backlog is the number of entries of the stream that the consumer of a
// sink did not give, and the number that it gave and the sink did not take.
func backlog(
	info *jetstream.ConsumerInfo,
) uint64 {
	return info.NumPending + uint64(max(info.NumAckPending, 0))
}

// Status is the state of each sink, in the order of the config: its
// position and its backlog from its consumer, and its last delivery and its
// last error from the state bucket.
func (r *Runner) Status(
	ctx context.Context,
) ([]Status, error) {
	out := make([]Status, 0, len(r.sinks))
	for _, s := range r.sinks {
		info, err := r.opts.NATS.ConsumerInfo(ctx, r.opts.Stream, consumerName(s.name))
		if err != nil {
			return nil, fmt.Errorf("read the consumer of the audit sink %s: %w", s.name, err)
		}
		rec, err := r.read(ctx, s.name)
		if err != nil {
			return nil, err
		}
		out = append(out, Status{
			Name: s.name, Type: s.typ, Destination: s.destination,
			Reconciler: ReconcilerName(s.name),
			Position:   info.AckFloor.Stream, Backlog: backlog(info),
			DeliveredAt: rec.DeliveredAt, Error: rec.Error, ErrorAt: rec.ErrorAt,
		})
	}

	return out, nil
}

// Conditions is AuditSinkBehind: true while a sink has controller.audit.behind
// entries or more that it did not take, with each such sink in its reason.
// A controller with no sink has no condition. When the status of a sink
// does not read, the condition stays as it was.
func (r *Runner) Conditions(
	ctx context.Context,
) []job.Condition {
	if len(r.sinks) == 0 {
		return nil
	}
	statuses, err := r.Status(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		return r.prev
	}
	var behind []string
	for _, s := range statuses {
		if s.Backlog >= r.behind {
			behind = append(behind, fmt.Sprintf("%s has %d entries to send", s.Name, s.Backlog))
		}
	}
	c := job.Condition{
		Type:   types.ConditionAuditSinkBehind,
		Status: len(behind) > 0,
		Reason: strings.Join(behind, "; "),
	}
	if c.Status {
		c.Reason += fmt.Sprintf(", over %d", r.behind)
	}
	c.LastTransitionTime = time.Now()
	if len(r.prev) == 1 && r.prev[0].Status == c.Status {
		c.LastTransitionTime = r.prev[0].LastTransitionTime
	}
	r.prev = []job.Condition{c}

	return r.prev
}

// sleep waits d, or until ctx ends.
func sleep(
	ctx context.Context,
	d time.Duration,
) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
