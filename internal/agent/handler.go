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

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Errors returned by unwrapJobEnvelope. Each names a distinct rejection
// reason so an operator reading agent logs or job termination reasons can
// tell an unenrolled agent apart from a forged or malformed job.
var (
	// ErrJobEnvelopeMissing means the job data is not a
	// signed envelope at all, or is missing a required envelope field.
	ErrJobEnvelopeMissing = errors.New("job data is not a signed envelope")
	// ErrControllerKeyUnknown means this agent has not
	// completed enrollment, so it holds no controller public key to verify
	// against.
	ErrControllerKeyUnknown = errors.New("no cached controller public key: agent not enrolled")
	// ErrJobSignatureInvalid means the envelope signature did not verify
	// against the cached controller key (or the previous key, during a
	// rotation grace period).
	ErrJobSignatureInvalid = errors.New("invalid controller signature on job data")
	// ErrJobNotBound means the signed job data is of a different job, or for
	// a different subject, than the notification that named it.
	ErrJobNotBound = errors.New("signed job data is not the job of the notification")
)

// The keys of the data of a status event that more than one event has.
const (
	eventError      = "error"
	eventDurationMS = "duration_ms"
)

// extractChanged parses the processor result JSON and extracts the "changed"
// boolean field. Returns nil if the field is absent.
func extractChanged(
	data json.RawMessage,
) *bool {
	if len(data) == 0 {
		return nil
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	v, ok := m["changed"]
	if !ok {
		return nil
	}
	b, ok := v.(bool)
	if !ok {
		return nil
	}
	return &b
}

// unwrapJobEnvelope unwraps a SignedEnvelope from job data and verifies its
// signature. Verification is fail-closed: a missing or malformed envelope,
// an agent with no keys or no cached controller key, and a bad signature
// are each rejected with an error rather than executed.
// Returns the inner payload or one of the Err* sentinels above.
func (a *Agent) unwrapJobEnvelope(
	data []byte,
) ([]byte, error) {
	if a.pkiManager == nil {
		return nil, ErrControllerKeyUnknown
	}

	var envelope job.SignedEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil ||
		len(envelope.Payload) == 0 || len(envelope.Signature) == 0 || envelope.Fingerprint == "" {
		return nil, ErrJobEnvelopeMissing
	}

	// An agent that has not finished enrollment holds no controller key
	// and so cannot verify anything. That is distinct from a bad
	// signature: the former means "not yet trusted", the latter means
	// "this job was tampered with or forged".
	if len(a.pkiManager.ControllerPublicKey()) == 0 {
		return nil, ErrControllerKeyUnknown
	}

	// VerifyWithGrace checks both the current and previous controller
	// key, so a key rotation does not reject jobs signed just before it.
	if !a.pkiManager.VerifyWithGrace(envelope.Payload, envelope.Signature) {
		return nil, ErrJobSignatureInvalid
	}

	a.logger.Debug(
		"verified job signature",
		slog.String("fingerprint", envelope.Fingerprint),
	)

	return envelope.Payload, nil
}

// writeStatusEvent writes an append-only status event for a job.
// This eliminates race conditions by never updating existing keys.
func (a *Agent) writeStatusEvent(
	ctx context.Context,
	jobID string,
	event types.AgentJobStatus,
	data map[string]interface{},
) error {
	// Use cached hostname resolved at startup.
	return a.jobClient.WriteStatusEvent(ctx, jobID, event, a.currentHostname(), data)
}

// inProgressInterval overrides the computed InProgress keepalive interval.
// Zero means derive it from the consumer's AckWait, halved. Exposed for
// tests via export_test.go.
var inProgressInterval time.Duration

// keepAliveInterval is half the time the server waits for an ack of a job
// before it delivers the job again. With a back_off, the server waits
// back_off[0] for the first ack, not ack_wait, and each entry after it for
// each later delivery. Thus the wait is the shortest of ack_wait and the
// entries of back_off. A keepalive at ack_wait / 2 alone lets a job that runs
// longer than back_off[0] be delivered a second time while it runs, and then
// run twice at once.
func keepAliveInterval(
	c config.AgentConsumer,
) (time.Duration, error) {
	wait, err := configDuration("agent.consumer.ack_wait", c.AckWait)
	if err != nil {
		return 0, err
	}
	for _, b := range c.BackOff {
		if d, err := time.ParseDuration(b); err == nil && d > 0 && d < wait {
			wait = d
		}
	}

	return wait / 2, nil
}

// startInProgressKeepAlive periodically calls msg.InProgress() to reset the
// server's redelivery timer while a long-running operation executes. It
// returns a stop function that must be called exactly once when the
// operation finishes; stop blocks until the keepalive goroutine has exited,
// so no goroutine outlives the call.
func (a *Agent) startInProgressKeepAlive(
	ctx context.Context,
	msg jetstream.Msg,
) func() {
	interval := inProgressInterval
	if interval <= 0 {
		var err error
		if interval, err = keepAliveInterval(a.appConfig.Agent.Consumer); err != nil {
			a.logger.WarnContext(ctx, "the job has no keepalive", slog.String("error", err.Error()))

			return func() {}
		}
	}
	// The rule of ack_wait makes the interval above zero. A consumer with
	// none, as a test can make, has no keepalive.
	if interval <= 0 {
		return func() {}
	}

	done := make(chan struct{})
	stop := make(chan struct{})

	go func() {
		defer close(done)
		a.keepAlive(ctx, msg, interval, stop)
	}()

	return func() {
		close(stop)
		<-done
	}
}

// keepAlive extends the ack deadline of msg each interval, until stop
// closes or ctx ends.
func (a *Agent) keepAlive(
	ctx context.Context,
	msg jetstream.Msg,
	interval time.Duration,
	stop <-chan struct{},
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := msg.InProgress(); err != nil {
				a.logger.WarnContext(
					ctx,
					"failed to extend job ack deadline",
					slog.String("error", err.Error()),
				)
			}
		}
	}
}

// jobTimeout, when it is not zero, is the longest that a job runs in place of
// jobDeadline. Tests swap it.
var jobTimeout time.Duration

// jobGrace is the time that a job runs past the longest bound of its work:
// the broker stops a run StopGrace after its runtime, and then answers.
const jobGrace = 2 * privileged.StopGrace

// jobDeadline is the longest that a job runs: the longest bound of the work
// inside it, and jobGrace. The bounds are the runtime that each root call and
// step declares, agent.broker.runtime for one that declares none, and
// agent.exec.timeout. Thus the deadline ends only a job that none of them
// ends, and never a root call that runs in its own runtime.
func (a *Agent) jobDeadline() (time.Duration, error) {
	if jobTimeout > 0 {
		return jobTimeout, nil
	}
	broker, err := durationOf("agent.broker.runtime", a.appConfig.Agent.Broker.Runtime)
	if err != nil {
		return 0, err
	}
	exec, err := durationOf("agent.exec.timeout", a.appConfig.Agent.Exec.Timeout)
	if err != nil {
		return 0, err
	}
	longest := max(broker, exec)
	for _, b := range behavior.All() {
		for _, c := range b.EachRootCall() {
			longest = max(longest, c.Runtime)
		}
		for _, s := range b.Steps {
			longest = max(longest, s.Runtime)
		}
	}

	return longest + jobGrace, nil
}

// runJob runs the operation of req, with the steps of the behaviors that it
// called. It gives up at jobDeadline: a behavior that ignores its context,
// such as a read of a hung mount, keeps its goroutine, but the job ends,
// gives back its place among max_jobs, and stops the keepalive of its ack.
func (a *Agent) runJob(
	ctx context.Context,
	req job.Request,
) (json.RawMessage, []types.Step, error) {
	deadline, err := a.jobDeadline()
	if err != nil {
		return nil, nil, fmt.Errorf("the job has no deadline: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()

	type outcome struct {
		result json.RawMessage
		steps  []types.Step
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		// Each behavior.Call under the method adds its step to root, so
		// the response says which behaviors the job called on the host.
		root := &behavior.Step{}
		// A panic in the operation fails the job. Without this recover,
		// it ends the agent, and JetStream delivers the job again after
		// the restart.
		defer func() {
			if r := recover(); r != nil {
				a.logger.ErrorContext(
					ctx,
					"job operation panicked",
					slog.String("job_id", req.JobID),
					slog.String("operation", req.Operation),
					slog.Any("panic", r),
					slog.String("stack", string(debug.Stack())),
				)
				done <- outcome{
					steps: root.Wire(),
					err:   fmt.Errorf("the operation panicked: %v", r),
				}
			}
		}()
		result, err := a.processJobOperation(behavior.Record(ctx, root), req)
		done <- outcome{result: result, steps: root.Wire(), err: err}
	}()

	select {
	case o := <-done:
		return o.result, o.steps, o.err
	case <-ctx.Done():
		a.logger.ErrorContext(
			ctx,
			"job ran past its time, and its operation is still running",
			slog.String("job_id", req.JobID),
			slog.String("operation", req.Operation),
		)

		return nil, nil, fmt.Errorf("the job ran past %s: %w", deadline, ctx.Err())
	}
}

// terminateMessage tells JetStream not to redeliver msg, then returns err
// unchanged. Used for pre-execution failures that redelivery can never fix:
// a malformed payload, an unparsable subject, a failed signature, or a job
// that is not the one of the notification.
func (a *Agent) terminateMessage(
	msg jetstream.Msg,
	reason string,
	err error,
) error {
	if termErr := msg.TermWithReason(reason); termErr != nil {
		a.logger.Warn(
			"failed to terminate undeliverable message",
			slog.String("reason", reason),
			slog.String("error", termErr.Error()),
		)
	}
	return err
}

// redeliverLater gives msg back to NATS for a delivery after the wait that
// agent.consumer.back_off gives this delivery, its last entry after the
// list, or agent.consumer.ack_wait with no back_off, and returns err. The
// consumer sends a Nak with no delay for an error, which NATS delivers again
// at once: a short fault of NATS then uses up agent.consumer.max_deliver in
// milliseconds. The consumer's own Nak after this one does not go out,
// because the client sends one answer for each message. A setting that does
// not parse sends no Nak, and goes back joined to err.
func (a *Agent) redeliverLater(
	ctx context.Context,
	msg jetstream.Msg,
	err error,
) error {
	// NATS dates a Nak at now, plus its delay, less the ack wait of the
	// consumer. It delivers the job again one back_off entry of the delivery,
	// or one ack wait, after that date. The ack wait is back_off[0] with a
	// back_off. Thus a Nak with the ack wait as its delay gets the wait of
	// the delivery, and no more.
	c := a.appConfig.Agent.Consumer
	name, ackWait, wait := "agent.consumer.ack_wait", c.AckWait, c.AckWait
	if n := len(c.BackOff); n > 0 {
		i := 0
		if meta, metaErr := msg.Metadata(); metaErr == nil && meta.NumDelivered > 1 {
			i = int(min(meta.NumDelivered, uint64(n))) - 1
		}
		name, ackWait, wait = "agent.consumer.back_off", c.BackOff[0], c.BackOff[i]
	}
	delay, parseErr := durationOf(name, ackWait)
	if parseErr != nil {
		return errors.Join(err, parseErr)
	}
	waited, parseErr := durationOf(name, wait)
	if parseErr != nil {
		return errors.Join(err, parseErr)
	}
	trace.SpanFromContext(ctx).AddEvent("job.redelivery_delayed",
		trace.WithAttributes(attribute.Int64("job.delay_ms", waited.Milliseconds())))
	if nakErr := msg.NakWithDelay(delay); nakErr != nil {
		a.logger.WarnContext(ctx, "failed to delay the next delivery of the job",
			slog.String("error", nakErr.Error()))
	}

	return err
}

// errGivenBack is the error of a job of _any that the agent gives back. The
// consumer negatively acknowledges it, so NATS gives it to another agent.
var errGivenBack = errors.New("gave the job back")

// errRunning is the error of a second delivery of a job that the agent
// still runs.
var errRunning = errors.New("the job runs already on this agent")

// errCordoned is the error of a job that the agent skips because the Cluster
// reconciler cordoned it for its upgrade.
var errCordoned = errors.New("the host is cordoned for its upgrade: " +
	"send the job again when its agent is Ready")

// cannotTake is why the agent cannot run req now, or nil: it is drained or
// cordoned, or its binary or its platform does not have the operation.
func (a *Agent) cannotTake(
	req job.Request,
) error {
	if s := a.State(); s == types.AgentDraining || s == types.AgentCordoned {
		return fmt.Errorf("the agent is %s", strings.ToLower(string(s)))
	}

	return a.registry.Takes(req)
}

// handleJobMessage processes incoming job messages from NATS.
func (a *Agent) handleJobMessage(
	ctx context.Context,
	msg jetstream.Msg,
) (err error) {
	// Extract the key (job ID) from the message data
	jobKey := string(msg.Data())

	a.logger.Info(
		"received job notification",
		slog.String("subject", msg.Subject()),
		slog.String("job_key", jobKey),
	)

	a.logger.Debug(
		"processing job message",
		slog.String("subject", msg.Subject()),
		slog.String("job_key", jobKey),
		slog.String("raw_data", string(msg.Data())),
	)

	// The span opens before the first read of the job, so that the reads of
	// the KV bucket below are in the trace of the request that sent the job.
	// ctx carries the trace of the request that sent the job: nats-client
	// reads it from the headers of the message.
	// The span of a job that the agent refuses has the job, the host and the
	// reason.
	ctx, span := otel.Tracer("osapi-agent").
		Start(ctx, "job.process", trace.WithAttributes(attribute.String("job.id", jobKey)))
	defer span.End()
	span.SetAttributes(a.identityAttrs()...)
	defer func() {
		// A job given back is not a failure: another agent runs it. A second
		// delivery of a job that runs is not a failure: the run answers it.
		if !errors.Is(err, errGivenBack) && !errors.Is(err, errRunning) {
			err = opspan.Status(span, err)
		}
	}()

	// A message that NATS gives again is a job that an agent took and did
	// not ack, such as one that a stop cut.
	if meta, err := msg.Metadata(); err == nil && meta.NumDelivered > 1 {
		span.AddEvent("job.redelivered", trace.WithAttributes(
			attribute.Int64("job.deliveries", int64(meta.NumDelivered))))
		if a.jobsRedelivered != nil {
			a.jobsRedelivered.Add(ctx, 1)
		}
	}

	// A second delivery of a job that the agent still runs, which NATS sends
	// when the keepalive of the run does not reach it in time, such as across
	// a restart of NATS, does not run the job again. Its Nak with a wait keeps
	// the message as InProgress does, and does not ack it: the keepalive of
	// the run holds it, and the run acks it at its end.
	if !a.claim(jobKey) {
		a.logger.InfoContext(ctx, "the job runs already, and does not run a second time",
			slog.String("job_id", jobKey))
		span.AddEvent("job.already_running")

		return a.redeliverLater(ctx, msg, errRunning)
	}
	defer a.untrack(jobKey)

	// A redelivered message for a job this agent already answered must not
	// run the operation again. The response and terminal status are
	// already recorded. Checked before touching the job data itself, since
	// a message that gets this far has already run to completion once.
	// The check is scoped to this agent's hostname, so broadcast jobs
	// (where every targeted agent answers independently) are unaffected.
	// A failed check fails open: proceed with execution rather than risk
	// silently dropping a job this agent has not actually answered.
	if answered, err := a.jobClient.HasJobResponse(ctx, jobKey, a.currentHostname()); err != nil {
		a.logger.Warn(
			"failed to check for existing job response; proceeding with execution",
			slog.String("job_id", jobKey),
			slog.String("error", err.Error()),
		)
	} else if answered {
		a.logger.Debug(
			"job already answered by this agent; skipping redelivered execution",
			slog.String("job_id", jobKey),
			slog.String("hostname", a.currentHostname()),
		)
		span.AddEvent("job.already_answered")
		return nil
	}

	// Parse subject to extract prefix and hostname
	prefix, target, err := job.ParseSubject(msg.Subject())
	if err != nil {
		return a.terminateMessage(msg, "unparsable subject",
			fmt.Errorf("failed to parse subject %s: %w", msg.Subject(), err))
	}

	// Get the immutable job data
	jobDataKey := "jobs." + jobKey
	jobDataBytes, err := a.jobClient.GetJobData(ctx, jobDataKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		// The store removed the job at nats.kv.ttl, or a person deleted it:
		// no delivery can run it, so it does not come again, and it does not
		// become a dead letter.
		return a.terminateMessage(msg, "job record is gone",
			fmt.Errorf("job not found: %s: %w", jobKey, err))
	}
	if err != nil {
		// Redelivery can help here: a NATS that does not answer now can
		// answer at the next delivery.
		return a.redeliverLater(ctx, msg, fmt.Errorf("job not found: %s: %w", jobKey, err))
	}

	// Unwrap and verify the signed envelope. Each
	// rejection reason is distinct so an operator can tell an unenrolled
	// agent apart from a forged or malformed job in logs and in the
	// terminated message's reason.
	jobDataBytes, err = a.unwrapJobEnvelope(jobDataBytes)
	if err != nil {
		reason := "job signature verification failed"
		switch {
		case errors.Is(err, ErrControllerKeyUnknown):
			reason = "agent not enrolled: no cached controller key"
		case errors.Is(err, ErrJobEnvelopeMissing):
			reason = "missing or malformed job signature"
		case errors.Is(err, ErrJobSignatureInvalid):
			reason = "invalid job signature"
		}
		return a.terminateMessage(msg, reason,
			fmt.Errorf("job signature verification failed: %w", err))
	}

	// Parse the job data
	var jobData map[string]interface{}
	if err := json.Unmarshal(jobDataBytes, &jobData); err != nil {
		return a.terminateMessage(msg, "malformed job data",
			fmt.Errorf("failed to parse job data: %w", err))
	}

	// Extract the job ID from top-level job data
	jobID, ok := jobData["id"].(string)
	if !ok {
		return a.terminateMessage(msg, "missing job id",
			errors.New("invalid job format: missing id"))
	}

	// The signature shows that the controller wrote the job. The ID and the
	// subject that it covers show that it is the job of this notification, for
	// this agent: the key of the job and the notification are not signed.
	if jobID != jobKey {
		return a.terminateMessage(msg, "job id does not match the notification",
			fmt.Errorf("%w: signed id %q, job key %q", ErrJobNotBound, jobID, jobKey))
	}
	if subject, _ := jobData["subject"].(string); subject != msg.Subject() {
		return a.terminateMessage(msg, "job subject does not match the notification",
			fmt.Errorf("%w: signed subject %q, notification subject %q",
				ErrJobNotBound, subject, msg.Subject()))
	}

	// Extract the operation data
	operationData, ok := jobData["operation"].(map[string]interface{})
	if !ok {
		return a.terminateMessage(msg, "missing operation",
			errors.New("invalid job format: missing operation"))
	}

	// Extract operation type from the operation data
	operationType, ok := operationData["type"].(string)
	if !ok {
		return a.terminateMessage(msg, "missing operation type",
			errors.New("invalid operation format: missing type field"))
	}

	// Parse operation type to extract category and operation
	parts := strings.Split(operationType, ".")
	if len(parts) < 2 {
		return a.terminateMessage(msg, "invalid operation type",
			fmt.Errorf("invalid operation type format: %s", operationType))
	}

	category := parts[0]
	operation := strings.Join(parts[1:], ".")

	span.SetAttributes(
		attribute.String("job.category", category),
		attribute.String("job.operation", operation),
		attribute.String("job.type", operationType),
	)

	// Convert operation data to job.Request
	// operationData came from json.Unmarshal, so Marshal always succeeds.
	operationJSON, _ := json.Marshal(operationData)

	var jobRequest job.Request
	if err := json.Unmarshal(operationJSON, &jobRequest); err != nil {
		return a.terminateMessage(msg, "invalid operation",
			fmt.Errorf("invalid operation format: %w", err))
	}
	// A job with no created time has the zero time, which orders no job.
	var created time.Time
	if text, _ := jobData["created"].(string); text != "" {
		if created, err = time.Parse(time.RFC3339, text); err != nil {
			return a.terminateMessage(msg, "invalid created time",
				fmt.Errorf("invalid job format: created: %w", err))
		}
	}

	// Set the job ID and extract category/operation from operation data
	jobRequest.JobID = jobID
	jobRequest.Category = category
	jobRequest.Operation = operation

	// Determine Type from subject prefix
	if strings.HasPrefix(prefix, job.JobsQueryPrefix) {
		jobRequest.Type = types.JobTypeQuery
	} else if strings.HasPrefix(prefix, job.JobsModifyPrefix) {
		jobRequest.Type = types.JobTypeModify
	}

	// A job of _any is for one agent, any that can run it. NATS gives it to
	// one agent of the shared consumer, so an agent that cannot run it gives
	// it back at once, and NATS gives it to the next agent, up to
	// agent.consumer.max_deliver times.
	if target == job.AnyHost {
		if why := a.cannotTake(jobRequest); why != nil {
			a.logger.InfoContext(ctx, "gave the job back for another agent",
				slog.String("job_id", jobKey), slog.String("reason", why.Error()))
			span.AddEvent("job.given_back",
				trace.WithAttributes(attribute.String("job.reason", why.Error())))

			return fmt.Errorf("%w: %w", errGivenBack, why)
		}
	}

	// Write acknowledged event
	if err := a.writeStatusEvent(
		ctx,
		jobKey,
		types.AgentJobStatusAcknowledged,
		map[string]interface{}{
			"subject":   msg.Subject(),
			"category":  jobRequest.Category,
			"operation": jobRequest.Operation,
		},
	); err != nil {
		a.logger.ErrorContext(
			ctx,
			"failed to write acknowledged event",
			slog.String("error", err.Error()),
		)
	}

	// An agent that is cordoned for its upgrade runs only the jobs of the
	// system, which no API token made: it skips each other one, with the
	// error that says why.
	skip := jobRequest.RequestedBy != "" && a.isCordoned()

	// Resolve @fact.X references in job request data.
	// Always attempt resolution so @fact. strings never pass through as literals.
	// ResolveFacts handles nil cachedFacts with a clear "facts not available" error.
	var resolveFactsErr error
	if skip {
		resolveFactsErr = errCordoned
	}
	if resolveFactsErr == nil && len(jobRequest.Data) > 0 {
		var dataMap map[string]any
		if err := json.Unmarshal(jobRequest.Data, &dataMap); err == nil {
			resolved, err := ResolveFacts(dataMap, a.cachedFacts.Load(), a.currentHostname())
			if err != nil {
				resolveFactsErr = fmt.Errorf("failed to resolve fact references: %w", err)
			} else if resolved != nil {
				if resolvedJSON, err := json.Marshal(resolved); err == nil {
					jobRequest.Data = resolvedJSON
				}
			}
		}
	}

	// A job with sealed secrets has the job key sealed to each target
	// agent. This agent opens its own, so the dispatch of the behavior can
	// open each value. A job with no key for this agent fails, and does
	// not run.
	if resolveFactsErr == nil && len(jobRequest.SealedKeys) > 0 {
		opener, err := a.openJob(jobRequest)
		if err != nil {
			resolveFactsErr = err
		} else {
			ctx = seal.WithOpener(ctx, opener)
		}
	}

	// Each request to the root broker names the job and who made it.
	ctx = behavior.WithJob(ctx, jobRequest.JobID, jobRequest.RequestedBy, created)

	// Process the job
	a.logger.InfoContext(
		ctx,
		"processing job",
		slog.String("job_id", jobKey),
		slog.String("type", string(jobRequest.Type)),
		slog.String("category", jobRequest.Category),
		slog.String("operation", jobRequest.Operation),
	)

	// Write started event
	startTime := time.Now()
	if err := a.writeStatusEvent(ctx, jobKey, types.AgentJobStatusStarted, map[string]interface{}{
		"pid": os.Getpid(),
	}); err != nil {
		a.logger.ErrorContext(
			ctx,
			"failed to write started event",
			slog.String("error", err.Error()),
		)
	}

	if a.jobsActive != nil {
		a.jobsActive.Add(ctx, 1)
	}
	// A stop that does not wait for the job cuts it, until its answer is out.
	// No API token made a job of the system. A cordon waits for each other
	// job, but not for one that it skips.
	a.track(jobKey, operationType, jobRequest.RequestedBy == "" || skip)

	// Create job response using cached hostname resolved at startup.
	hostname := a.currentHostname()
	response := job.Response{
		JobID:     jobRequest.JobID,
		Hostname:  hostname,
		Timestamp: time.Now(),
	}

	// Process based on category and operation.
	// Fact resolution errors flow through the same path as processing errors
	// so the error is written to KV and clients get it instead of timing out.
	var result json.RawMessage
	var pj *rescue.Job
	if resolveFactsErr != nil {
		err = resolveFactsErr
	} else {
		// Extend the ack deadline periodically while the operation runs, so
		// an operation that outlives AckWait is not redelivered mid-flight.
		var stopOnce sync.Once
		keepAlive := a.startInProgressKeepAlive(ctx, msg)
		stopKeepAlive := func() { stopOnce.Do(keepAlive) }
		// A change that can cut the host off acknowledges the message
		// before it changes the host: NATS must not send it again at
		// reconnect, and the confirm or the rescue writes its final result.
		pj = a.pendingJob(jobKey, func() {
			stopKeepAlive()
			if ackErr := msg.Ack(); ackErr != nil {
				a.logger.WarnContext(ctx, "failed to acknowledge a pending change",
					slog.String("job_id", jobKey), slog.String("error", ackErr.Error()))
			}
		})
		jobCtx := ctx
		if pj != nil {
			jobCtx = rescue.WithJob(ctx, pj)
		}
		result, response.Steps, err = a.runJob(jobCtx, jobRequest)
		stopKeepAlive()
		if err == nil {
			result, response.Truncated, err = cutList(span, jobRequest, result)
		}
	}
	if pj != nil && pj.Aborted() {
		if settleErr := a.settle(ctx, pj.Files(), jobKey, false); settleErr != nil {
			a.logger.ErrorContext(ctx, "the records of a rolled-back change were not settled",
				slog.String("job_id", jobKey), slog.String("error", settleErr.Error()))
		}
	}
	if errors.Is(err, errCordoned) {
		response.Status, response.Error = types.AgentJobStatusSkipped, err.Error()
	} else if err != nil && errors.Is(err, provider.ErrUnsupported) {
		a.logger.WarnContext(
			ctx,
			"job skipped: unsupported on this OS family",
			slog.String("job_id", jobKey),
			slog.String("category", jobRequest.Category),
			slog.String("operation", jobRequest.Operation),
			slog.String("error", err.Error()),
		)
		response.Status = types.AgentJobStatusSkipped
		response.Error = err.Error()
		response.ErrorCode = job.ErrorCodeUnsupported
	} else if errors.Is(err, provider.ErrNotFound) && readJob(jobRequest) {
		// A read that finds no item answers that the host does not have
		// it. A write or an action on it failed: the change did not happen.
		a.logger.InfoContext(
			ctx,
			"job answered: not found",
			slog.String("job_id", jobKey),
			slog.String("category", jobRequest.Category),
			slog.String("operation", jobRequest.Operation),
			slog.String("error", err.Error()),
		)
		response.Status = types.AgentJobStatusNotFound
		response.Error = err.Error()
		response.ErrorCode = job.ErrorCodeNotFound
	} else if err != nil {
		a.logger.ErrorContext(
			ctx,
			"job processing failed",
			slog.String("job_id", jobKey),
			slog.String("category", jobRequest.Category),
			slog.String("operation", jobRequest.Operation),
			slog.String("error", err.Error()),
		)
		response.Status = types.AgentJobStatusFailed
		response.Error = err.Error()
		response.ErrorCode = classifyProviderError(err)
	} else if pj != nil && pj.Follows() != "" {
		// A repeat of a change that is pending waits for that change.
		// The confirm and the report of a rollback hold the same lock, so
		// each sees this repeat only after its pending result is written,
		// and none writes a final result that the pending one then replaces.
		a.finishing.Lock()
		defer a.finishing.Unlock()
		if followErr := a.pending.Follow(pj.Follows(), jobKey, result); followErr != nil {
			response.Status = types.AgentJobStatusFailed
			response.Error = fmt.Sprintf(
				"the pending change of job %s ended before this repeat was recorded: send it again",
				pj.Follows(),
			)
			response.ErrorCode = classifyProviderError(followErr)
		} else {
			unchanged := false
			response.Status = types.AgentJobStatusPending
			response.Data = result
			response.Changed = &unchanged
			response.Error = pendingMessage(pj.RescueAt())
		}
	} else if pj != nil && pj.Began() {
		// The change waits for the controller's confirm. The result is
		// kept for the confirm, which writes it as the final result.
		response.Status = types.AgentJobStatusPending
		response.Data = result
		response.Error = pendingMessage(pj.RescueAt())
		if saveErr := a.pending.SaveResult(jobKey, result); saveErr != nil {
			a.logger.ErrorContext(ctx, "the result of a pending change was not kept",
				slog.String("job_id", jobKey), slog.String("error", saveErr.Error()))
		}
	} else {
		response.Status = types.AgentJobStatusCompleted
		response.Data = result
		a.noteRename(jobRequest)

		// Extract "changed" from result data for mutation operations
		if jobRequest.Type == types.JobTypeModify {
			response.Changed = extractChanged(result)
		}
	}

	recordOutcome(span, response, jobRequest.Type)

	if a.jobsActive != nil {
		a.jobsActive.Add(ctx, -1)
	}
	if a.jobDuration != nil {
		a.jobDuration.Record(ctx, time.Since(startTime).Seconds())
	}
	if a.jobsProcessed != nil {
		a.jobsProcessed.Add(ctx, 1,
			metric.WithAttributes(attribute.String("status", string(response.Status))))
	}

	response.Timestamp = time.Now()

	// Store response before writing the status event. Polling clients
	// use the status event to decide completion, so the response data
	// must already be in KV when they read it.
	var errorMsg string
	if response.Error != "" {
		errorMsg = response.Error
	}

	err = a.jobClient.WriteJobResponse(ctx, jobKey, hostname,
		response.Data, response.Status, errorMsg, response.ErrorCode, response.Changed,
		response.Steps, response.Truncated)
	if response.Status == types.AgentJobStatusPending && pj.Follows() == "" {
		// The reporter writes the pending result again only after this
		// write was tried, so it does not write a second one beside it.
		if markErr := a.pending.MarkHandled(jobKey); markErr != nil {
			a.logger.ErrorContext(
				ctx,
				"the pending change was not marked, so the reporter does not write its result again",
				slog.String("job_id", jobKey),
				slog.String("error", markErr.Error()),
			)
		}
	}
	if err != nil {
		// The operation already ran. Returning an error here would leave
		// the message unacked, and JetStream would redeliver it. But
		// HasJobResponse would find nothing, since this write is what
		// failed, and the operation would run a second time. That is the
		// exact double-execution this handler exists to prevent, so the
		// failure is recorded as best-effort and the message is still
		// acked; the caller sees a failed or timed-out job rather than a
		// second execution.
		if response.Status == types.AgentJobStatusPending {
			// The change can have cut NATS. The snapshot is not marked
			// announced, so the reporter writes the pending result again
			// when NATS answers, before the rescue or after it.
			a.logger.WarnContext(
				ctx,
				"the pending result was not written; the agent tries again",
				slog.String("job_id", jobKey),
				slog.String("error", err.Error()),
			)

			return nil
		}
		a.logger.ErrorContext(
			ctx,
			"failed to store job response",
			slog.String("job_id", jobKey),
			slog.String("error", err.Error()),
		)
		if statusErr := a.writeStatusEvent(
			ctx,
			jobKey,
			types.AgentJobStatusFailed,
			map[string]interface{}{
				eventError:      fmt.Sprintf("failed to store job response: %s", err.Error()),
				eventDurationMS: time.Since(startTime).Milliseconds(),
			},
		); statusErr != nil {
			a.logger.ErrorContext(
				ctx,
				"failed to write failed event after response storage failure",
				slog.String("error", statusErr.Error()),
			)
		}
		return nil
	}

	// Write terminal status event after the response is persisted.
	switch response.Status {
	case types.AgentJobStatusPending:
		if pj.Follows() == "" {
			_ = a.pending.MarkAnnounced(jobKey)
		}
		if err := a.writeStatusEvent(
			ctx,
			jobKey,
			types.AgentJobStatusPending,
			map[string]interface{}{
				"rescue_at":     pj.RescueAt().UTC().Format(time.RFC3339),
				eventDurationMS: time.Since(startTime).Milliseconds(),
			},
		); err != nil {
			a.logger.ErrorContext(
				ctx,
				"failed to write pending event",
				slog.String("error", err.Error()),
			)
		}
	case types.AgentJobStatusFailed:
		if err := a.writeStatusEvent(
			ctx,
			jobKey,
			types.AgentJobStatusFailed,
			map[string]interface{}{
				eventError:      response.Error,
				eventDurationMS: time.Since(startTime).Milliseconds(),
			},
		); err != nil {
			a.logger.ErrorContext(
				ctx,
				"failed to write failed event",
				slog.String("error", err.Error()),
			)
		}
	case types.AgentJobStatusSkipped, types.AgentJobStatusNotFound:
		if err := a.writeStatusEvent(
			ctx,
			jobKey,
			response.Status,
			map[string]interface{}{
				eventError:      response.Error,
				eventDurationMS: time.Since(startTime).Milliseconds(),
			},
		); err != nil {
			a.logger.ErrorContext(
				ctx,
				"failed to write "+string(response.Status)+" event",
				slog.String("error", err.Error()),
			)
		}
	default:
		if err := a.writeStatusEvent(
			ctx,
			jobKey,
			types.AgentJobStatusCompleted,
			map[string]interface{}{
				eventDurationMS: time.Since(startTime).Milliseconds(),
				"result_size":   len(result),
			},
		); err != nil {
			a.logger.ErrorContext(
				ctx,
				"failed to write completed event",
				slog.String("error", err.Error()),
			)
		}
	}

	// NOTE: We no longer update the original job - it remains immutable.
	// Status is now tracked through append-only events to avoid race conditions.

	a.logger.InfoContext(
		ctx,
		"job processing completed",
		slog.String("job_id", jobKey),
		slog.String("status", string(response.Status)),
	)

	// The operation has run, and its outcome, a success or a failure, is
	// durably recorded above. The job is terminal from this agent's
	// perspective: acknowledge the message so JetStream does not redeliver
	// and re-execute it. A client that wants another attempt uses
	// `job retry`, which creates a new job rather than relying on
	// redelivery of this one.
	return nil
}

// classifyProviderError names the cause of a provider failure, so the controller
// can answer differently without reading the message back. A cause the provider
// did not name leaves the code empty, which the API answers as a failure.
func classifyProviderError(
	err error,
) job.ErrorCode {
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return job.ErrorCodeNotFound
	case errors.Is(err, provider.ErrNotManaged):
		return job.ErrorCodeNotManaged
	case errors.Is(err, provider.ErrNotInstalled):
		return job.ErrorCodeNotInstalled
	case errors.Is(err, provider.ErrInvalid):
		return job.ErrorCodeInvalid
	case errors.Is(err, provider.ErrUnsupported):
		return job.ErrorCodeUnsupported
	}

	return ""
}

// readJob is whether req is a read: the method of its behavior, which the
// agent finds in the registry of its binary by the operation of the job, has
// the verb read. Only a read that finds no item ends in not_found.
func readJob(
	req job.Request,
) bool {
	m := methodOf(req)

	return m != nil && m.Verb == types.VerbRead
}

// cutList is result, the answer of req, as its request asks for it when req
// is a list: the items that its match matches, then the first of them up to
// its limit. The span records the match, the limit and whether the host had
// more items. The answer of another job is result.
func cutList(
	span trace.Span,
	req job.Request,
	result json.RawMessage,
) (json.RawMessage, bool, error) {
	m := methodOf(req)
	if m == nil || !m.List() {
		return result, false, nil
	}
	out, truncated, err := m.Cut(result, req.Match, req.Limit)
	span.SetAttributes(
		attribute.String("job.match", req.Match),
		attribute.Int("job.limit", req.Limit),
		attribute.Bool("job.truncated", truncated),
	)

	return out, truncated, err
}

// methodOf is the behavior method that req runs, which the agent finds in
// the registry of its binary by the operation of the job, or nil.
func methodOf(
	req job.Request,
) *behavior.Method {
	if req.Category != job.CategoryBehavior {
		return nil
	}
	name, method, _ := behavior.SplitOperation(req.Operation)
	b := behavior.Lookup(name)
	if b == nil {
		return nil
	}

	return b.Method(method)
}

// openJob is the Opener of the sealed secrets of req: the job key that the
// controller sealed to this agent, opened with its encryption key. A job
// with no key for this agent, or an agent with no encryption key, is
// seal.ErrNotSealedToAgent.
func (a *Agent) openJob(
	req job.Request,
) (*seal.Opener, error) {
	sealed, ok := req.SealedKeys[a.machineID]
	if !ok || a.pkiManager == nil || a.pkiManager.EncryptionKey() == nil {
		return nil, seal.ErrNotSealedToAgent
	}
	a.reloadKeys()
	o, err := seal.Open(req.JobID, sealed, a.pkiManager.EncryptionKey())
	// A job that the controller sealed just before a rotation is sealed to
	// the key that the rotation replaced.
	if prev := a.pkiManager.PreviousEncryptionKey(); err != nil && prev != nil {
		if o, prevErr := seal.Open(req.JobID, sealed, prev); prevErr == nil {
			return o, nil
		}
	}

	return o, err
}

// reloadKeys reads the agent's keys again, so the agent signs and opens with
// the keys that osapi pki key rotate put in place while it ran.
func (a *Agent) reloadKeys() {
	if a.pkiManager == nil {
		return
	}
	changed, err := a.pkiManager.Reload()
	if err != nil {
		a.logger.Debug("did not reload the agent's keys", slog.String("error", err.Error()))

		return
	}
	if changed {
		a.logger.Info(
			"reloaded the agent's keys after a rotation",
			slog.String("fingerprint", a.pkiManager.Fingerprint()),
		)
	}
}

// renameWait is how long a hostname update waits for the agent to register
// with its new hostname, before it answers.
var renameWait = 2 * time.Second

// noteRename tells the heartbeat that a hostname update completed, and waits
// until the agent registered with its new hostname, or renameWait. Thus the
// answer of the update arrives after the registration, and a request to the
// new name right after it finds the host. A rename that the heartbeat has not
// read yet covers this one.
func (a *Agent) noteRename(
	req job.Request,
) {
	if req.Category != job.CategoryBehavior || req.Operation != "hostname.update" {
		return
	}
	done := make(chan struct{})
	select {
	case a.renamed <- done:
	default:
		return
	}
	select {
	case <-done:
	case <-time.After(renameWait):
	}
}
