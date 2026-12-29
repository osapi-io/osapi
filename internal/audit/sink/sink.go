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

// Package sink pushes the audit log to the sinks of controller.audit.sinks:
// a webhook or a syslog server. Each sink reads the audit stream through a
// durable consumer of its own, so a sink that is down or slow keeps its own
// position, and never holds back the writer of the log.
package sink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const tracerName = "github.com/osapi-io/osapi/internal/audit/sink"

// group is the priority group of the consumer of each sink. Its policy is
// pinned_client: NATS gives the entries of a sink to one controller at a
// time, so the sink gets each batch after the batch before it.
const group = "sink"

// consumerPrefix starts the name of the consumer of each sink.
const consumerPrefix = "sink-"

// holdWait is how long the pull of hold waits. That pull keeps the pin, so
// it takes only the entries that NATS has at once.
const holdWait = 10 * time.Millisecond

// The actions of the audit entries of the consumer of a sink.
const (
	actionCreate = "audit_sink.create"
	actionDelete = "audit_sink.delete"
)

// The attributes of a span of a delivery, and the label of a metric.
const (
	attrSink = "osapi.audit.sink"
	attrType = "osapi.audit.sink.type"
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
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	JetStream() (jetstream.JetStream, error)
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
	// Resolve reads the secret of a webhook from its vault, at each
	// delivery.
	Resolve config.Resolver
	// Hostname is the HOSTNAME of each syslog message.
	Hostname string
	// Config is controller.audit.
	Config config.ControllerAudit
	// Meter records the backlog and the failures. Nil records nothing.
	Meter metric.Meter
}

// Status is the state of one sink.
type Status struct {
	// Name and Type are the name and the type of the sink.
	Name string
	Type string
	// Destination is where the sink sends: the URL of a webhook with no
	// query, or the address of a syslog server.
	Destination string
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

// item is one entry of a batch: its time, and the entry as the sink gets
// it.
type item struct {
	at   time.Time
	data json.RawMessage
}

// sender sends one batch to a sink.
type sender interface {
	send(ctx context.Context, batch []item) error
}

// sink is one sink of the config.
type sink struct {
	name        string
	typ         string
	destination string
	sender      sender
}

// Runner delivers the audit log to each sink, from the consumer of the sink.
type Runner struct {
	opts     Options
	log      *slog.Logger
	sinks    []*sink
	batch    int
	wait     time.Duration
	timeout  time.Duration
	retryMin time.Duration
	retryMax time.Duration
	behind   uint64
	failures metric.Int64Counter

	// mu holds prev, the condition of the last call of Conditions.
	mu   sync.Mutex
	prev []job.Condition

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
		behind: uint64(max(c.Behind, 0)), //nolint:gosec // the check keeps it at 1 or more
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
	r.instruments()

	return r, nil
}

// sinkOf is the sink of spec, with its sender.
func (r *Runner) sinkOf(
	spec config.AuditSink,
) (*sink, error) {
	s := &sink{name: spec.Name, typ: spec.Type}
	switch spec.Type {
	case config.AuditSinkWebhook:
		tlsConfig, err := spec.TLS.Config()
		if err != nil {
			return nil, err
		}
		// The error of a value that is not a reference would show the
		// value, which can be the secret itself.
		if !vault.IsReference(spec.Secret) {
			return nil, errors.New("the secret is not a reference, secret://<vault>/<key>")
		}
		ref, err := vault.ParseReference(spec.Secret)
		if err != nil {
			return nil, err
		}
		transport, _ := http.DefaultTransport.(*http.Transport)
		transport = transport.Clone()
		transport.TLSClientConfig = tlsConfig
		w := &webhook{
			url: spec.URL, ref: ref, resolve: r.opts.Resolve,
			client: &http.Client{
				Transport: transport,
				// A redirect would post the log and its signature to a
				// different URL.
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
		}
		w.destination = destination(spec.URL)
		s.destination, s.sender = w.destination, w
	case config.AuditSinkSyslog:
		tlsConfig, err := spec.TLS.Config()
		if err != nil {
			return nil, err
		}
		if !spec.TLS.Enabled {
			tlsConfig = nil
		}
		s.destination = spec.Address
		s.sender = &syslog{address: spec.Address, tls: tlsConfig, hostname: r.opts.Hostname}
	default:
		return nil, fmt.Errorf("the type %q is not webhook or syslog", spec.Type)
	}

	return s, nil
}

// instruments makes the counter of the failures, and the gauge of the
// backlog of each sink, which reads the consumer of each sink at each
// collection.
func (r *Runner) instruments() {
	meter := r.opts.Meter
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(tracerName)
	}
	//nolint:errcheck // an instrument with a valid name does not fail
	r.failures, _ = meter.Int64Counter(
		instruments.AuditSinkFailures.Name,
		metric.WithDescription(instruments.AuditSinkFailures.Doc),
	)
	//nolint:errcheck // a gauge with a valid name does not fail
	_, _ = meter.Int64ObservableGauge(
		instruments.AuditSinkBacklog.Name,
		metric.WithDescription(instruments.AuditSinkBacklog.Doc),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			for _, s := range r.sinks {
				info, err := r.opts.NATS.ConsumerInfo(ctx, r.opts.Stream, consumerName(s.name))
				if err != nil {
					continue
				}
				o.Observe(
					int64(backlog(info)), //nolint:gosec // a backlog fits an int64
					metric.WithAttributes(
						attribute.String(instruments.AuditSinkBacklog.Labels[0], s.name),
					),
				)
			}

			return nil
		}),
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
	s *sink,
) jetstream.ConsumerConfig {
	return jetstream.ConsumerConfig{
		Durable:        consumerName(s.name),
		Description:    "The position of the audit sink " + s.name,
		DeliverPolicy:  jetstream.DeliverAllPolicy,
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

// Start makes or updates the consumer of each sink, deletes the consumer of
// each sink that the config no longer names, and starts the delivery to each
// sink. The deliveries run until Stop.
func (r *Runner) Start(
	ctx context.Context,
) error {
	js, err := r.opts.NATS.JetStream()
	if err != nil {
		return fmt.Errorf("the audit sinks: %w", err)
	}
	if err := r.ensure(ctx, js); err != nil {
		return err
	}
	// The deliveries outlive the ctx of the start: only Stop ends them.
	run, stop := context.WithCancel(context.WithoutCancel(ctx))
	r.stop = stop
	for _, s := range r.sinks {
		r.done.Go(func() { r.follow(run, js, s) })
	}

	return nil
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
	js jetstream.JetStream,
) error {
	stream, err := js.Stream(ctx, r.opts.Stream)
	if err != nil {
		return fmt.Errorf("read the audit stream: %w", err)
	}
	existing := map[string]bool{}
	names := stream.ConsumerNames(ctx)
	for name := range names.Name() {
		if strings.HasPrefix(name, consumerPrefix) {
			existing[name] = true
		}
	}
	if err := names.Err(); err != nil {
		return fmt.Errorf("list the consumers of the audit stream: %w", err)
	}
	for _, s := range r.sinks {
		name := consumerName(s.name)
		err := r.opts.NATS.ConsumerCreateOrUpdate(ctx, r.opts.Stream, r.consumerConfig(s))
		if !existing[name] {
			r.record(ctx, actionCreate, s.name, map[string]string{
				"type": s.typ, "destination": s.destination,
			}, err)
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
		data, _ := json.Marshal(summary) //nolint:errcheck // a map of strings marshals
		text = string(data)
	}
	entry := audit.Change(ctx, audit.ActorSystem, "controller", action, name, code, text)
	if werr := r.opts.Audit.Write(ctx, entry); werr != nil {
		r.log.Warn("the change of an audit sink is not in the audit log",
			slog.String("action", action), slog.String("sink", name),
			slog.String("error", werr.Error()))
	}
}

// follow pulls each batch of the consumer of s and delivers it, until ctx
// ends. A pull that fails waits for the wait of a pull, then pulls again.
func (r *Runner) follow(
	ctx context.Context,
	js jetstream.JetStream,
	s *sink,
) {
	var cons jetstream.Consumer
	for ctx.Err() == nil {
		if cons == nil {
			c, err := js.Consumer(ctx, r.opts.Stream, consumerName(s.name))
			if err != nil {
				r.log.Warn("the consumer of an audit sink does not read",
					slog.String("sink", s.name), slog.String("error", err.Error()))
				sleep(ctx, r.wait)

				continue
			}
			cons = c
		}
		msgs, err := r.pull(cons)
		if err != nil {
			// The consumer is gone, or NATS does not answer: the next pull
			// reads the consumer again.
			cons = nil
			r.log.Debug("a pull of an audit sink failed",
				slog.String("sink", s.name), slog.String("error", err.Error()))
			sleep(ctx, r.wait)

			continue
		}
		if len(msgs) > 0 {
			r.deliver(ctx, cons, s, msgs)
		}
	}
}

// pull is the next batch of cons: up to batch entries, within wait.
func (r *Runner) pull(
	cons jetstream.Consumer,
) ([]jetstream.Msg, error) {
	batch, err := cons.Fetch(r.batch,
		jetstream.FetchMaxWait(r.wait), jetstream.FetchPriorityGroup(group))
	if err != nil {
		return nil, err
	}
	var msgs []jetstream.Msg
	for m := range batch.Messages() {
		msgs = append(msgs, m)
	}
	if len(msgs) == 0 {
		return nil, batch.Error()
	}

	return msgs, nil
}

// deliver sends msgs, which cons gave, to s until the sink takes them, then
// acks the batch. A delivery that fails is tried again after a wait that
// doubles. The controller keeps the batch while it waits, so no later batch
// goes to the sink first. It holds the batch and the pin at each try and at
// each part of the wait, so NATS gives the batch and the entries after it to
// no other controller. When ctx ends, NATS gives the batch again after its
// ack wait.
func (r *Runner) deliver(
	ctx context.Context,
	cons jetstream.Consumer,
	s *sink,
	msgs []jetstream.Msg,
) {
	items, first, last := r.items(s, msgs)
	// hold adds the entries of its pull to the batch: they come after it.
	hold := func() {
		more := r.hold(cons, msgs, last)
		if len(more) == 0 {
			return
		}
		add, _, end := r.items(s, more)
		msgs, items, last = append(msgs, more...), append(items, add...), end
	}
	for attempt := 1; ; attempt++ {
		hold()
		err := r.attempt(ctx, s, items, first, last, attempt)
		if ctx.Err() != nil {
			return
		}
		r.note(ctx, s.name, err)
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
		r.failures.Add(ctx, 1, metric.WithAttributes(
			attribute.String(instruments.AuditSinkFailures.Labels[0], s.name)))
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

// hold tells NATS that msgs are still on their way, so their ack wait starts
// again. It also pulls from cons once, because NATS moves the pin only when
// no pull comes: a controller that only waited would lose the pin, and the
// next controller would send the entries after msgs first. The pull gives
// the entries after last, at most batch with msgs (max_ack_pending).
func (r *Runner) hold(
	cons jetstream.Consumer,
	msgs []jetstream.Msg,
	last uint64,
) []jetstream.Msg {
	for _, m := range msgs {
		//nolint:errcheck // a mark that fails ends at the ack wait: NATS gives the batch again
		_ = m.InProgress()
	}
	batch, err := cons.Fetch(max(r.batch-len(msgs), 1),
		jetstream.FetchMaxWait(holdWait), jetstream.FetchPriorityGroup(group))
	if err != nil {
		return nil
	}
	var more []jetstream.Msg
	for m := range batch.Messages() {
		// An entry at or before last is one of msgs that NATS gave again.
		if meta, err := m.Metadata(); err == nil && meta.Sequence.Stream > last {
			more = append(more, m)
		}
	}

	return more
}

// attempt is one delivery of items to s, in its own span, within the
// timeout of a delivery.
func (r *Runner) attempt(
	ctx context.Context,
	s *sink,
	items []item,
	first uint64,
	last uint64,
	n int,
) error {
	ctx, span := opspan.Root(
		ctx,
		tracerName,
		"audit.sink.deliver",
		attribute.String(attrSink, s.name),
		attribute.String(attrType, s.typ),
		attribute.Int("osapi.audit.entries", len(items)),
		attribute.Int64(
			"osapi.audit.first_seq",
			int64(first),
		), //nolint:gosec // a sequence fits an int64
		attribute.Int64(
			"osapi.audit.last_seq",
			int64(last),
		), //nolint:gosec // a sequence fits an int64
		attribute.Int("osapi.audit.attempt", n),
	)
	var err error
	if len(items) > 0 {
		ctx, cancel := context.WithTimeout(ctx, r.timeout)
		err = s.sender.send(ctx, items)
		cancel()
	}

	return opspan.End(span, err)
}

// items are the entries of msgs as the sink gets them, with the stream
// sequence of the first and the last. An entry that does not parse is
// left out, with a warning: the ack of the batch covers it.
func (r *Runner) items(
	s *sink,
	msgs []jetstream.Msg,
) ([]item, uint64, uint64) {
	var out []item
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
		//nolint:errcheck // an entry that parsed marshals
		data, _ := json.Marshal(wire{Entry: e, Seq: seq})
		out = append(out, item{at: e.Timestamp, data: data})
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
	data, _ := json.Marshal(rec) //nolint:errcheck // a record of strings and times marshals
	if _, perr := r.opts.NATS.KVPut(ctx, r.opts.StateBucket, StateKey(name), data); perr != nil {
		r.log.Warn("the status of an audit sink is not written",
			slog.String("sink", name), slog.String("error", perr.Error()))
	}
}

// read is the status of the sink name in the state bucket. A sink with no
// status yet has an empty one. Each other error of the read is the error.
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
	//nolint:errcheck // a status that does not parse is no status
	_ = json.Unmarshal(entry.Value(), &rec)

	return rec, nil
}

// backlog is the number of entries of the stream that the consumer of a
// sink did not give, and the number that it gave and the sink did not take.
func backlog(
	info *jetstream.ConsumerInfo,
) uint64 {
	return info.NumPending + uint64(max(info.NumAckPending, 0)) //nolint:gosec // not below 0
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
			Position: info.AckFloor.Stream, Backlog: backlog(info),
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
