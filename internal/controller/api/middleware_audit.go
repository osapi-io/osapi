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

package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// maxAuditBodyBytes bounds what the middleware will read of a JSON request
// body. A larger body is one that no audit entry should hold, and reading it
// into memory to describe it is worse than saying it was too large.
const maxAuditBodyBytes = 64 * 1024

// excludedAuditPaths lists path prefixes that should not generate audit entries.
// A call of a tool on /mcp is an API request, which writes the entry of the
// call. An entry of the /mcp request would record each call two times.
var excludedAuditPaths = []string{
	"/api/health",
	"/metrics",
	"/mcp",
}

const (
	// auditQueueSize is how many entries of requests that change nothing
	// wait for the writer. A slow store fills it, and then a request waits
	// for room.
	auditQueueSize = 1024
	// auditEnqueueWait is how long a request that changes nothing waits for
	// room in a full queue. Past it, the entry is dropped and the drop is
	// logged and counted, so a store that does not answer cannot hold the
	// reads of the API.
	auditEnqueueWait = time.Second
)

// auditUnavailable is the message of the 503 of a write while the entry of
// an earlier write waits for the store.
const auditUnavailable = "the audit log is not available: the controller makes no change " +
	"until it stores the entries that wait"

// auditWriter writes audit entries. The entry of a write, a request that
// can change something, is written by its request, which waits for the
// store: an entry that the store does not take is kept and tried again
// until it does, and while one waits each write is refused. The entry of a
// read goes through a bounded queue to one goroutine, so a slow store
// neither adds latency to a read nor makes the count of goroutines grow.
// close drains the queue and the kept entries at shutdown.
type auditWriter struct {
	// ctx is the base of each write. It is not the ctx of a request: a
	// client that goes away must not cancel the entry of its request, and
	// the writer drains its queue at shutdown.
	ctx     context.Context
	store   audit.Store
	logger  *slog.Logger
	timeout time.Duration
	queue   chan audit.Entry
	done    chan struct{}
	metrics auditMetrics

	// mu guards closed against a send on the closed queue: enqueue and
	// save hold it to read, close holds it to write.
	mu     sync.RWMutex
	closed bool

	// keptMu guards kept, the entries of writes that the store did not
	// take, oldest first, failed, the error of the last write to the store,
	// and since, when the condition last changed.
	keptMu sync.Mutex
	kept   []audit.Entry
	failed error
	since  time.Time
	behind bool

	// wake starts a retry of kept, stop ends the retries, and retried is
	// closed when they end.
	wake    chan struct{}
	stop    chan struct{}
	retried chan struct{}
}

// auditMetrics are the instruments of the writer: each write to the store
// by its result and its time, each entry that a full queue dropped, and
// each write that the writer refused.
type auditMetrics struct {
	writes  metric.Int64Counter
	seconds metric.Float64Histogram
	dropped metric.Int64Counter
	refused metric.Int64Counter
}

// newAuditWriter starts the writer of store, with the values of ctx and not
// its end, so it drains its queue at shutdown. Its writes wait at most
// timeout, with the instruments of meter. An instrument that meter does not
// make is the error.
func newAuditWriter(
	ctx context.Context,
	store audit.Store,
	logger *slog.Logger,
	timeout time.Duration,
	meter metric.Meter,
) (*auditWriter, error) {
	w := &auditWriter{
		ctx:     context.WithoutCancel(ctx),
		store:   store,
		logger:  logger,
		timeout: timeout,
		queue:   make(chan audit.Entry, auditQueueSize),
		done:    make(chan struct{}),
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		retried: make(chan struct{}),
		since:   time.Now(),
	}
	if err := w.instruments(meter); err != nil {
		return nil, err
	}
	go w.run()
	go w.retry()

	return w, nil
}

// instruments makes the instruments of w from meter, and the gauge of the
// entries that wait.
func (w *auditWriter) instruments(
	meter metric.Meter,
) error {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter("osapi")
	}
	for _, c := range []struct {
		to *metric.Int64Counter
		i  instruments.Instrument
	}{
		{&w.metrics.writes, instruments.AuditWrites},
		{&w.metrics.dropped, instruments.AuditDropped},
		{&w.metrics.refused, instruments.AuditRefused},
	} {
		var err error
		if *c.to, err = meter.Int64Counter(c.i.Name, metric.WithDescription(c.i.Doc)); err != nil {
			return fmt.Errorf("the instrument %s: %w", c.i.Name, err)
		}
	}
	var err error
	w.metrics.seconds, err = meter.Float64Histogram(
		instruments.AuditWrite.Name,
		metric.WithDescription(instruments.AuditWrite.Doc),
		metric.WithUnit(instruments.AuditWrite.Unit),
	)
	if err != nil {
		return fmt.Errorf("the instrument %s: %w", instruments.AuditWrite.Name, err)
	}
	_, err = meter.Int64ObservableGauge(
		instruments.AuditWaiting.Name,
		metric.WithDescription(instruments.AuditWaiting.Doc),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			w.keptMu.Lock()
			defer w.keptMu.Unlock()
			o.Observe(int64(len(w.kept)))

			return nil
		}),
	)
	if err != nil {
		return fmt.Errorf("the instrument %s: %w", instruments.AuditWaiting.Name, err)
	}

	return nil
}

// run writes each queued entry until close closes the queue.
func (w *auditWriter) run() {
	defer close(w.done)

	for entry := range w.queue {
		_ = w.write(w.ctx, entry)
	}
}

// write puts entry in the store, waits for it at most the timeout, counts
// it, and logs a failure.
func (w *auditWriter) write(
	ctx context.Context,
	entry audit.Entry,
) error {
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()

	start := time.Now()
	err := w.store.Write(ctx, entry)
	result := "stored"
	if err != nil {
		result = "failed"
	}
	w.metrics.seconds.Record(ctx, time.Since(start).Seconds())
	w.metrics.writes.Add(ctx, 1, metric.WithAttributes(
		attribute.String(instruments.AuditWrites.Labels[0], result),
	))

	w.keptMu.Lock()
	w.failed = err
	w.keptMu.Unlock()
	if err != nil {
		w.logger.Warn(
			"failed to write audit entry",
			slog.String("error", err.Error()),
			slog.String("entry_id", entry.ID),
		)
	}

	return err
}

// save writes the entry of a write and waits for the store. An entry that
// the store does not take is kept, and tried again until the store takes it.
// An entry that the store refuses for good, and one after close, is logged.
func (w *auditWriter) save(
	entry audit.Entry,
) {
	err := w.write(w.ctx, entry)
	if err == nil {
		return
	}
	if errors.Is(err, audit.ErrPermanent) {
		w.refusedForGood(entry)

		return
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		w.lost(entry)

		return
	}
	w.keptMu.Lock()
	w.kept = append(w.kept, entry)
	w.keptMu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// lost logs the entry of a write that the store did not take, so a person
// finds the change in the log of the controller.
func (w *auditWriter) lost(
	entry audit.Entry,
) {
	w.logger.Error(
		"audit entry of a write not stored",
		slog.String("entry_id", entry.ID),
		slog.String("user", entry.User),
		slog.String("method", entry.Method),
		slog.String("path", entry.Path),
		slog.Int("code", entry.ResponseCode),
	)
}

// refusedForGood logs and counts the entry of a write that the store
// refuses for good. It is not kept: a retry gets the same answer, and a
// kept entry would refuse each write.
func (w *auditWriter) refusedForGood(
	entry audit.Entry,
) {
	w.metrics.dropped.Add(w.ctx, 1)
	w.lost(entry)
}

// available is true when no entry of a write waits for the store.
func (w *auditWriter) available() bool {
	w.keptMu.Lock()
	defer w.keptMu.Unlock()

	return len(w.kept) == 0
}

// retry writes the kept entries after each wake, and again after each
// timeout while the store does not take them, until stop.
func (w *auditWriter) retry() {
	defer close(w.retried)
	for {
		select {
		case <-w.stop:
			return
		case <-w.wake:
		}
		for !w.flush() {
			t := time.NewTimer(w.timeout)
			select {
			case <-w.stop:
				t.Stop()

				return
			case <-t.C:
			}
		}
	}
}

// flush writes the kept entries, oldest first, and is true when none is
// left. It stops at the first entry that the store does not take, and drops
// an entry that the store refuses for good. Only
// retry and close call it, one after the other, so the entry that it
// removes is the one that it wrote.
func (w *auditWriter) flush() bool {
	for {
		w.keptMu.Lock()
		if len(w.kept) == 0 {
			w.keptMu.Unlock()

			return true
		}
		entry := w.kept[0]
		w.keptMu.Unlock()
		if err := w.write(w.ctx, entry); errors.Is(err, audit.ErrPermanent) {
			w.refusedForGood(entry)
		} else if err != nil {
			return false
		}
		w.keptMu.Lock()
		w.kept = w.kept[1:]
		w.keptMu.Unlock()
	}
}

// conditions is AuditBehind: true while an entry of a write waits for the
// store, or the last write to the store failed, with the count and the
// error in its reason.
func (w *auditWriter) conditions(
	context.Context,
) []job.Condition {
	w.keptMu.Lock()
	defer w.keptMu.Unlock()
	var reasons []string
	if n := len(w.kept); n > 0 {
		reasons = append(reasons, fmt.Sprintf(
			"entries of writes that wait for the audit log: %d, and the controller refuses each write",
			n,
		))
	}
	if w.failed != nil {
		reasons = append(reasons, "the last write to the audit log failed: "+w.failed.Error())
	}
	behind := len(reasons) > 0
	if behind != w.behind {
		w.behind, w.since = behind, time.Now()
	}

	return []job.Condition{{
		Type:               types.ConditionAuditBehind,
		Status:             behind,
		Reason:             strings.Join(reasons, "; "),
		LastTransitionTime: w.since,
	}}
}

// enqueue gives the entry of a request that changes nothing to the writer.
// After close, a request that the server is still draining writes its
// entry itself. A queue that stays full drops the entry, and counts it.
func (w *auditWriter) enqueue(
	entry audit.Entry,
) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.closed {
		_ = w.write(w.ctx, entry)

		return
	}

	timer := time.NewTimer(auditEnqueueWait)
	defer timer.Stop()

	select {
	case w.queue <- entry:
	case <-timer.C:
		w.metrics.dropped.Add(w.ctx, 1)
		w.logger.Error(
			"audit queue full, entry dropped",
			slog.String("entry_id", entry.ID),
			slog.String("path", entry.Path),
		)
	}
}

// close stops the queue and the retries, and waits until the writer has
// written each queued entry, or until ctx ends. Then it tries each kept
// entry one more time, and logs each one that the store does not take. A
// second close does nothing.
func (w *auditWriter) close(
	ctx context.Context,
) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}
	w.closed = true
	close(w.queue)
	close(w.stop)
	w.mu.Unlock()
	<-w.retried

	select {
	case <-w.done:
	case <-ctx.Done():
		w.logger.Warn(
			"audit entries not written at shutdown",
			slog.Int("count", len(w.queue)),
		)
	}
	if ctx.Err() == nil {
		w.flush()
	}
	w.keptMu.Lock()
	defer w.keptMu.Unlock()
	for _, entry := range w.kept {
		w.lost(entry)
	}
}

// auditMiddleware returns Echo middleware that records audit entries for
// authenticated requests, through w. A handler that panics gets an entry
// too, with status 500. The middleware logs the panic and its stack, and
// answers 500 with no detail of the panic.
func auditMiddleware(
	w *auditWriter,
) echo.MiddlewareFunc {
	logger := w.logger

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) (err error) {
			path := c.Request().URL.Path

			for _, prefix := range excludedAuditPaths {
				if strings.HasPrefix(path, prefix) {
					return next(c)
				}
			}

			start := time.Now()

			// A write while the entry of an earlier write waits for the store
			// would be a change with no entry: its handler does not run.
			write := isWrite(c.Request().Method)
			if write && !w.available() {
				w.refused(c.Request())

				return echo.NewHTTPError(http.StatusServiceUnavailable, auditUnavailable)
			}

			// Read the body before the handler consumes it, and put it back. Only
			// for methods that change something: a GET carries nothing worth
			// recording, and buffering every read would cost memory for nothing.
			summary := ""
			if isMutatingMethod(c.Request().Method) {
				summary = summarizeRequest(c, logger)
			}

			// The sink collects the job ID the handler's dispatch creates, which
			// the job client fills in as it publishes, and the steps of each
			// host that answers the job.
			c.SetRequest(withJobIDSink(c.Request()))

			defer func() {
				r := recover()
				if r == nil {
					return
				}
				record(w, c, start, summary, http.StatusInternalServerError, write)
				logger.Error(
					"handler panicked",
					slog.String("path", path),
					slog.Any("panic", r),
					slog.String("stack", string(debug.Stack())),
				)
				// Echo's error handler writes the response. The panic text
				// stays in the log, never in the answer.
				err = echo.NewHTTPError(http.StatusInternalServerError, "internal error")
			}()

			err = next(c)
			record(w, c, start, summary, statusOf(c, err), write)

			return err
		}
	}
}

// statusOf is the status of the response to c. A handler that returns an
// error has not written its response yet, because the error handler runs
// after the chain, so the status is the one the error handler will write.
func statusOf(
	c *echo.Context,
	err error,
) int {
	// v5 returns the bare http.ResponseWriter from Response().
	// UnwrapResponse recovers Echo's wrapper, which is what records the
	// status actually written.
	resp, uerr := echo.UnwrapResponse(c.Response())
	if uerr == nil && resp.Committed {
		return resp.Status
	}
	if err != nil {
		if code := echo.StatusCode(err); code != 0 {
			return code
		}

		return http.StatusInternalServerError
	}
	if uerr == nil {
		return resp.Status
	}

	return 0
}

// record writes the entry of the request c, when it is authenticated: a
// write waits for the store, and a read goes through the queue.
func record(
	w *auditWriter,
	c *echo.Context,
	start time.Time,
	summary string,
	responseCode int,
	write bool,
) {
	subject, _ := c.Get(ContextKeySubject).(string)
	if subject == "" {
		return
	}

	roles, _ := c.Get(ContextKeyRoles).([]types.Role)
	targets, _ := c.Get(ContextKeyTargets).([]string)
	operationID, _ := c.Get(ContextKeyOperationID).(string)

	entry := audit.Entry{
		ID:           uuid.New().String(),
		Timestamp:    start,
		User:         subject,
		Roles:        roles,
		Targets:      targets,
		Method:       c.Request().Method,
		Path:         c.Request().URL.Path,
		OperationID:  operationID,
		SourceIP:     c.RealIP(),
		ResponseCode: responseCode,
		DurationMs:   time.Since(start).Milliseconds(),
		JobID:        jobIDOf(c.Request()),

		RequestSummary: summary,
	}

	entry.Steps, entry.Hosts = stepsOf(c.Request())

	spanCtx := spanContextOf(c.Request())
	if spanCtx.HasTraceID() {
		entry.TraceID = spanCtx.TraceID().String()
	}

	if write {
		w.save(entry)

		return
	}
	w.enqueue(entry)
}

// isWrite reports whether a request can change something: each method but
// GET and HEAD. Its entry is stored before its answer.
func isWrite(
	method string,
) bool {
	return method != http.MethodGet && method != http.MethodHead
}

// isMutatingMethod reports whether a request can change something, which is what
// makes its body worth recording.
func isMutatingMethod(
	method string,
) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}

	return false
}

// routeParam is a parameter of a route of echo, such as :hostname.
var routeParam = pattern.New(`:([A-Za-z_][A-Za-z0-9_]*)`)

// summarizeRequest reads the request body, restores it for the handler, and
// returns what the audit log should keep of it.
//
// A body that cannot be read is reported as such rather than silently omitted: an
// audit entry that says nothing about what was asked is indistinguishable from one
// where nothing was asked.
func summarizeRequest(
	c *echo.Context,
	logger *slog.Logger,
) string {
	req := c.Request()
	if req.Body == nil {
		return ""
	}
	// A body that is not JSON is not read: the entry keeps none of its
	// content, and a stream, such as an upload, goes to its handler unread,
	// which can answer before the client sends it.
	if contentType := req.Header.Get("Content-Type"); !strings.Contains(contentType, "json") {
		if req.ContentLength == 0 {
			return ""
		}

		return audit.Describe(contentType, req.ContentLength)
	}

	body, err := io.ReadAll(io.LimitReader(req.Body, maxAuditBodyBytes+1))
	if err != nil {
		logger.Warn(
			"failed to read request body for audit",
			slog.String("error", err.Error()),
			slog.String("path", req.URL.Path),
		)

		return "[body unreadable]"
	}

	// Whatever was read has to go back, or the handler sees an empty body.
	rest := req.Body
	req.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(body), rest),
		Closer: rest,
	}

	if len(body) > maxAuditBodyBytes {
		return fmt.Sprintf("[body over %d bytes, not recorded]", maxAuditBodyBytes)
	}

	// The route of echo names a parameter :name; the route of a behavior
	// names it {name}.
	route := routeParam.ReplaceAllString(c.Path(), "{$1}")
	digests := behavior.DigestFields()[req.Method+" "+route]

	return audit.Summarize(body, req.Header.Get("Content-Type"), digests)
}

// The helpers below read the context of r itself, as net/http code does.

// refused counts a write that the writer refused, for the request r.
func (w *auditWriter) refused(
	r *http.Request,
) {
	w.metrics.refused.Add(r.Context(), 1)
}

// withJobIDSink is r with a sink of the job ID and the steps in its context.
func withJobIDSink(
	r *http.Request,
) *http.Request {
	return r.WithContext(audit.WithJobIDSink(r.Context()))
}

// jobIDOf is the job ID that the handler of r dispatched, or "".
func jobIDOf(
	r *http.Request,
) string {
	return audit.JobIDFrom(r.Context())
}

// stepsOf are the steps of the hosts that answered the job of r, and the
// count of the hosts by result.
func stepsOf(
	r *http.Request,
) ([]audit.HostSteps, map[string]int) {
	return audit.StepsFrom(r.Context())
}

// spanContextOf is the span context of the trace of r.
func spanContextOf(
	r *http.Request,
) trace.SpanContext {
	return trace.SpanContextFromContext(r.Context())
}
