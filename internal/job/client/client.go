// Copyright (c) 2025 John Dewey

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

// Package client provides job client operations for NATS JetStream.
package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/record"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Client provides methods for publishing job requests and retrieving responses.
type Client struct {
	logger     *slog.Logger
	natsClient NATSClient
	// jobsBucket, registryBucket, factsBucket and stateBucket are the KV
	// buckets of the jobs and their responses, the registry, the facts and
	// the agent state. A bucket that the config does not name is "".
	jobsBucket     string
	registryBucket string
	factsBucket    string
	stateBucket    string
	// configBucket is the KV bucket of the signed config of each agent.
	configBucket string
	timeout      time.Duration
	streamName   string
	// JSONMarshalFn is the function used to marshal JSON. Defaults to json.Marshal.
	// Exported for testing.
	JSONMarshalFn func(v any) ([]byte, error)
	jobsCreated   metric.Int64Counter
	jobsCut       metric.Int64Counter
	// pkiSigner signs job payloads. Nil until SetPKISigner.
	pkiSigner PKISigner
	// targetResolver resolves a target (hostname or machine ID) to the
	// value used for NATS subject routing. When nil, the target is used as-is.
	targetResolver func(ctx context.Context, target string) string
	// consumers looks up and removes a consumer whose deliver policy
	// changed. Nil when the client does not make consumers.
	consumers ConsumerStore
	// purger removes the messages of finished jobs when the jobs bucket is
	// full. Nil when nothing frees room, so a full bucket is ErrStoreFull.
	purger StorePurger
	// index is the index of the jobs of the jobs bucket, which the job
	// list, the counts, the timeline and the eviction read.
	index jobIndex
	// deadLetters is what RecordDeadLetters keeps between its runs.
	deadLetters deadLetters
	// agentKeyStore verifies agent responses against the key recorded when
	// the agent was accepted. Nil when the controller is not enforcing, in
	// which case responses are handled exactly as they were before
	// verification existed.
	agentKeyStore AgentKeyStore
	// auditLog is where a change that no request made is recorded, or nil.
	auditLog audit.Writer
	// machineID identifies this client's host on payloads it signs, so the
	// verifier knows which stored key to check them against. Empty on the
	// controller.
	machineID string
	// registrationKind and factsKind are the kinds of the records of the
	// registry and of the facts, with the age of their buckets.
	registrationKind recordKind
	factsKind        recordKind
	// sequenceMu guards sequence, the sequence of the last record that
	// this client signed, and sequenceSet, which is true after the first
	// write read the floor of the sequence.
	sequenceMu  sync.Mutex
	sequence    uint64
	sequenceSet bool
	// guard keeps the highest sequence of each record of a machine that
	// this client took at a key that the machine writes again.
	guard record.Guard
	// ignored is each record of a machine that this client did not take.
	ignored ignoredRecords
	// recordsIgnored counts each record that this client did not take, by
	// kind and reason. Nil until SetMeterProvider.
	recordsIgnored metric.Int64Counter
}

// Options configures the jobs client.
type Options struct {
	// Timeout is how long the client waits for job responses:
	// controller.api.job_timeout. A client that only reads state, such as
	// the record of the controller key, gives none.
	Timeout time.Duration
	// JobsBucket is the KV bucket of the jobs and their responses (required).
	JobsBucket string
	// RegistryBucket is the KV bucket of the registry.
	RegistryBucket string
	// FactsBucket is the KV bucket of the agent facts.
	FactsBucket string
	// StateBucket is the KV bucket of the agent state.
	StateBucket string
	// RegistryTTL and FactsTTL are the TTLs of the registry and of the
	// facts. A reader ignores a registration or facts older than its TTL
	// and pki.Skew. Zero is no limit.
	RegistryTTL time.Duration
	FactsTTL    time.Duration
	// ConfigBucket is the KV bucket of the signed config of each agent,
	// which only the controller writes when NATS has users or an operator.
	ConfigBucket string
	// StreamName is the JetStream stream name (used to derive DLQ name).
	StreamName string
	// PKISigner signs job payloads. Nil until SetPKISigner.
	PKISigner PKISigner
	// TargetResolver resolves hostname targets to machine IDs for NATS
	// subject routing. When nil, targets are used as-is.
	TargetResolver func(ctx context.Context, target string) string
	// Consumers looks up and removes a consumer, so CreateOrUpdateConsumer
	// can make again a consumer whose deliver policy changed. When nil, a
	// refused update is returned as is.
	Consumers ConsumerStore
	// Purger removes the messages of the oldest finished jobs when the
	// jobs bucket is full, so a new job has room. When nil, a full bucket
	// is ErrStoreFull.
	Purger StorePurger
}

// New creates a new jobs client using an existing NATS client.
func New(
	logger *slog.Logger,
	natsClient NATSClient,
	opts *Options,
) (*Client, error) {
	if opts == nil {
		return nil, fmt.Errorf("options cannot be nil")
	}
	if opts.JobsBucket == "" {
		return nil, fmt.Errorf("jobs bucket cannot be empty")
	}

	return &Client{
		logger:         logger.With(slog.String("subsystem", "job.client")),
		natsClient:     natsClient,
		jobsBucket:     opts.JobsBucket,
		registryBucket: opts.RegistryBucket,
		factsBucket:    opts.FactsBucket,
		stateBucket:    opts.StateBucket,
		configBucket:   opts.ConfigBucket,
		streamName:     opts.StreamName,
		timeout:        opts.Timeout,
		JSONMarshalFn:  json.Marshal,
		pkiSigner:      opts.PKISigner,
		targetResolver: opts.TargetResolver,
		consumers:      opts.Consumers,
		purger:         opts.Purger,
		registrationKind: recordKind{
			name: kindRegistration, maxAge: maxAgeOf(opts.RegistryTTL), rewritten: true,
		},
		factsKind: recordKind{name: kindFacts, maxAge: maxAgeOf(opts.FactsTTL), rewritten: true},
	}, nil
}

// SetPKISigner wires the signer used to sign outgoing job and response
// payloads and to verify incoming ones. See the JobClient interface for why
// this is separate from construction. With nil, the job client writes no
// job and no response, and reads no job record.
func (c *Client) SetPKISigner(
	signer PKISigner,
) {
	c.pkiSigner = signer
}

// SetAgentKeyStore wires the store used to verify agent responses. See the
// JobClient interface for why this is separate from construction. With nil,
// the job client refuses each response of an agent and trusts no
// registration.
func (c *Client) SetAgentKeyStore(
	store AgentKeyStore,
) {
	c.agentKeyStore = store
}

// SetAudit wires the audit log. See the JobClient interface.
func (c *Client) SetAudit(
	w audit.Writer,
) {
	c.auditLog = w
}

// SetMachineID records the identity stamped on payloads this client signs.
func (c *Client) SetMachineID(
	machineID string,
) {
	c.machineID = machineID
}

// resolveTarget resolves a target (hostname or machine ID) to the routing
// value for NATS subjects. When no resolver is configured, returns the
// target unchanged.
func (c *Client) resolveTarget(
	ctx context.Context,
	target string,
) string {
	if c.targetResolver != nil {
		return c.targetResolver(ctx, target)
	}
	return target
}

// Query publishes a query job to a single target and waits for the response.
func (c *Client) Query(
	ctx context.Context,
	target string,
	category string,
	operation job.OperationType,
	data any,
) (string, *job.Response, error) {
	resolved := c.resolveTarget(ctx, target)
	req, err := c.request(ctx, types.JobTypeQuery, target, resolved, category, operation, data)
	if err != nil {
		return "", nil, err
	}
	subject := job.BuildSubjectFromTarget(job.JobsQueryPrefix, resolved)
	// The span records the target that the caller gave, such as debian-1;
	// the subject has the machine ID that it resolves to.
	jobID, resp, err := c.publishAndWait(ctx, subject, target, req)
	if err != nil {
		return "", nil, fmt.Errorf("failed to publish and wait: %w", err)
	}

	// A read that found no item is job.ErrNotFound for one host, as a
	// failure with that cause is: the route answers 404.
	if resp.Status == types.AgentJobStatusFailed || resp.Status == types.AgentJobStatusNotFound {
		return jobID, nil, job.NewResponseError(resp)
	}

	resp.JobID = jobID
	return jobID, resp, nil
}

// QueryBroadcast publishes a query job to a broadcast target and collects all responses.
func (c *Client) QueryBroadcast(
	ctx context.Context,
	target string,
	category string,
	operation job.OperationType,
	data any,
) (string, map[string]*job.Response, error) {
	resolved := c.resolveTarget(ctx, target)
	req, err := c.request(ctx, types.JobTypeQuery, target, resolved, category, operation, data)
	if err != nil {
		return "", nil, err
	}
	subject := job.BuildSubjectFromTarget(job.JobsQueryPrefix, resolved)
	jobID, responses, err := c.publishAndCollect(ctx, subject, target, req)
	if err != nil {
		return "", nil, fmt.Errorf("failed to collect broadcast responses: %w", err)
	}

	return jobID, responses, nil
}

// Modify publishes a modify job to a single target and waits for the response.
func (c *Client) Modify(
	ctx context.Context,
	target string,
	category string,
	operation job.OperationType,
	data any,
) (string, *job.Response, error) {
	resolved := c.resolveTarget(ctx, target)
	req, err := c.request(ctx, types.JobTypeModify, target, resolved, category, operation, data)
	if err != nil {
		return "", nil, err
	}
	subject := job.BuildSubjectFromTarget(job.JobsModifyPrefix, resolved)
	// The span records the target that the caller gave, such as debian-1;
	// the subject has the machine ID that it resolves to.
	jobID, resp, err := c.publishAndWait(ctx, subject, target, req)
	if err != nil {
		return "", nil, fmt.Errorf("failed to publish and wait: %w", err)
	}

	if resp.Status == types.AgentJobStatusFailed {
		return jobID, nil, job.NewResponseError(resp)
	}

	resp.JobID = jobID
	return jobID, resp, nil
}

// ModifyBroadcast publishes a modify job to a broadcast target and collects all responses.
func (c *Client) ModifyBroadcast(
	ctx context.Context,
	target string,
	category string,
	operation job.OperationType,
	data any,
) (string, map[string]*job.Response, error) {
	resolved := c.resolveTarget(ctx, target)
	req, err := c.request(ctx, types.JobTypeModify, target, resolved, category, operation, data)
	if err != nil {
		return "", nil, err
	}
	subject := job.BuildSubjectFromTarget(job.JobsModifyPrefix, resolved)
	jobID, responses, err := c.publishAndCollect(ctx, subject, target, req)
	if err != nil {
		return "", nil, fmt.Errorf("failed to collect broadcast responses: %w", err)
	}

	return jobID, responses, nil
}

// Publish sends a job of jobType to the host, or the hosts, that target
// names, and returns its ID at once: it does not wait for an answer. The
// job's status and results are read with GetJobStatus.
func (c *Client) Publish(
	ctx context.Context,
	jobType types.JobType,
	target string,
	category string,
	operation job.OperationType,
	data any,
) (string, error) {
	resolved := c.resolveTarget(ctx, target)
	req, err := c.request(ctx, jobType, target, resolved, category, operation, data)
	if err != nil {
		return "", err
	}
	prefix := job.JobsQueryPrefix
	if jobType == types.JobTypeModify {
		prefix = job.JobsModifyPrefix
	}

	return c.publish(ctx, job.BuildSubjectFromTarget(prefix, resolved), target, req)
}

// publishAndWait stores a job in KV, publishes a notification, and waits for
// the agent response. At the timeout, the response is the answer that the
// store has, or a timeout of target with the job ID: the job is sent, and the
// agent can still run it.
// Returns the job ID, response, and any error.
func (c *Client) publishAndWait(
	ctx context.Context,
	subject string,
	target string,
	req *job.Request,
) (string, *job.Response, error) {
	jobID, err := c.publish(ctx, subject, target, req)
	if err != nil {
		return "", nil, err
	}

	// Watch for agent response in KV
	colCtx, colSpan := otel.Tracer(tracerName).Start(ctx, "job.collect",
		trace.WithAttributes(attribute.String("job.id", jobID)))
	defer colSpan.End()
	responsePattern := "responses." + jobID + ".>"
	// The watch ends when this function returns.
	watchCtx, stopWatch := context.WithCancel(colCtx)
	defer stopWatch()
	updates, err := c.natsClient.KVWatch(watchCtx, c.jobsBucket, responsePattern)
	if err != nil {
		return "", nil, opspan.Status(
			colSpan,
			fmt.Errorf("failed to create response watcher: %w", err),
		)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	for {
		var response *job.Response
		var verifyErr error
		select {
		case <-timeoutCtx.Done():
			// The caller's ctx ended first: the caller stopped waiting,
			// which is not an agent that did not answer.
			if err := ctx.Err(); err != nil {
				return "", nil, opspan.Status(colSpan, fmt.Errorf("wait for job response: %w", err))
			}
			// The watch can miss or hold back an answer that the store has,
			// as when NATS makes the consumer of the watch again under load.
			// Thus a timeout is a job whose answer the store does not have.
			var storeErr error
			response, verifyErr, storeErr = c.storedAnswer(colCtx, jobID, subject)
			if storeErr != nil {
				return "", nil, opspan.Status(colSpan, storeErr)
			}
			if response == nil && verifyErr == nil {
				resp := timedOut(jobID, target)
				recordCollect(colSpan, 1, map[string]*job.Response{target: resp})

				return jobID, resp, nil
			}
		case entry, ok := <-updates:
			if !ok {
				// The watch ended before the timeout. A nil channel
				// blocks, so the loop waits for the timeout and does
				// not spin on the closed channel.
				updates = nil
				continue
			}

			response, verifyErr = c.verifyResponse(ctx, jobID, subject, entry.Value())
		}
		// A response of a different job or machine is not the answer of
		// this job, so it does not end the wait for that answer.
		if errors.Is(verifyErr, ErrResponseNotForJob) {
			c.logger.WarnContext(ctx, "skipped a response that is not of this job",
				slog.String(keyJobID, jobID),
				slog.String("error", verifyErr.Error()))

			continue
		}
		// A response that does not verify cannot be trusted, so it is a job
		// failure, not data.
		if verifyErr != nil {
			c.refused(ctx, jobID, verifyErr)

			return "", nil, opspan.Status(colSpan, fmt.Errorf(
				"response verification failed for job %s: %w",
				jobID, verifyErr,
			))
		}

		c.logger.InfoContext(
			ctx, "received job response",
			slog.String(keyJobID, jobID),
			slog.String(keyStatus, string(response.Status)),
		)
		c.followRename(ctx, req, response)
		c.recordMigrations(ctx, req, response)

		recordCollect(colSpan, 1, map[string]*job.Response{response.Hostname: response})

		// The audit entry of the request records the chain of the job, also
		// when the job failed on the host.
		audit.RecordSteps(ctx, jobID, response.Hostname, response.Steps)

		return jobID, response, nil
	}
}

// storedAnswer is the answer to the job jobID on subject that the store has,
// verified, and the error of its verification. Both are nil when the store
// has no answer of the machine of the job: an answer of a different job or
// machine is not one. The last error is an error of the read of the store.
func (c *Client) storedAnswer(
	ctx context.Context,
	jobID string,
	subject string,
) (*job.Response, error, error) {
	keys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, "responses."+jobID+".>")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, nil, fmt.Errorf("list the stored answers of job %s: %w", jobID, err)
	}
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
		// An answer that went away after the list is not one.
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read the stored answer %s: %w", key, err)
		}
		response, verifyErr := c.verifyResponse(ctx, jobID, subject, entry.Value())
		if !errors.Is(verifyErr, ErrResponseNotForJob) {
			return response, verifyErr, nil
		}
	}

	return nil, nil, nil
}

// publish stores a job in KV and publishes its notification, in the
// job.publish span, and returns the job ID.
func (c *Client) publish(
	ctx context.Context,
	subject string,
	target string,
	req *job.Request,
) (string, error) {
	req.Timestamp = time.Now()

	jobID := req.JobID
	pubCtx, pubSpan := otel.Tracer(tracerName).Start(ctx, "job.publish",
		publishOptions(jobID, subject, target, req)...)
	defer pubSpan.End()

	// Tell the audit trail which job answered this request, so an entry can be
	// joined to the job's own status timeline. Outside a request, such as in
	// an agent, a background task or a test, there is no sink and this does
	// nothing.
	audit.RecordJobID(ctx, jobID)
	createdTime := req.Timestamp.Format(time.RFC3339)

	operationData := operation(req)

	// Store immutable job data in KV (same structure as CreateJob)
	jobData := map[string]interface{}{
		"id":         jobID,
		keyStatus:    types.JobStatusSubmitted,
		keyCreated:   createdTime,
		keySubject:   subject,
		keyTarget:    target,
		keyOperation: operationData,
	}
	if job.IsBroadcastTarget(target) {
		c.expect(pubCtx, jobData, target)
	}

	jobJSON, _ := json.Marshal(jobData)

	// Sign the job data with the key of the controller.
	kvPayload, err := c.sign(ctx, jobJSON)
	if err != nil {
		return "", opspan.Status(pubSpan, fmt.Errorf("failed to sign job data: %w", err))
	}

	kvKey := "jobs." + jobID

	c.logger.DebugContext(
		ctx, "kv.put",
		slog.String("key", kvKey),
		slog.String(keyJobID, jobID),
	)

	if _, err := c.putJob(pubCtx, kvKey, kvPayload); err != nil {
		return "", opspan.Status(pubSpan, fmt.Errorf("failed to store job in KV: %w", err))
	}

	c.logger.InfoContext(
		ctx, "publishing job request",
		slog.String(keyJobID, jobID),
		slog.String(keySubject, subject),
		slog.String("type", string(req.Type)),
	)

	// Publish just the job ID to the stream as a notification.
	// Trace context is propagated via NATS message headers automatically by nats-client.
	if err := c.natsClient.Publish(pubCtx, subject, []byte(jobID)); err != nil {
		return "", opspan.Status(pubSpan, fmt.Errorf("failed to publish notification: %w", err))
	}

	if c.jobsCreated != nil {
		c.jobsCreated.Add(ctx, 1)
	}

	return jobID, nil
}

// publishAndCollect stores a job in KV, publishes a notification, and collects
// agent responses. It uses the agent registry to determine how many agents are
// expected to respond and returns immediately once all have replied. The overall
// timeout acts as a safety net if an agent doesn't respond: each expected agent
// that did not answer gets a timeout response, and a job that nobody answered,
// with no expected agent, gets one for target.
// Returns the job ID, collected responses keyed by hostname, and any error.
func (c *Client) publishAndCollect(
	ctx context.Context,
	subject string,
	target string,
	req *job.Request,
) (string, map[string]*job.Response, error) {
	jobID, expectedHostnames, err := c.publishBroadcast(ctx, subject, target, req)
	if err != nil {
		return "", nil, err
	}

	// Watch for agent responses in KV
	colCtx, colSpan := otel.Tracer(tracerName).Start(ctx, "job.collect",
		trace.WithAttributes(attribute.String("job.id", jobID)))
	defer colSpan.End()
	responsePattern := "responses." + jobID + ".>"
	// The watch ends when this function returns.
	watchCtx, stopWatch := context.WithCancel(colCtx)
	defer stopWatch()
	updates, err := c.natsClient.KVWatch(watchCtx, c.jobsBucket, responsePattern)
	if err != nil {
		return "", nil, opspan.Status(
			colSpan,
			fmt.Errorf("failed to create response watcher: %w", err),
		)
	}

	responses := make(map[string]*job.Response)

	// Overall timeout as safety net
	timeoutCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	for {
		select {
		case <-timeoutCtx.Done():
			// The caller's ctx ended first: no host timed out, so the
			// answer has no timeout rows.
			if err := ctx.Err(); err != nil {
				return "", nil, opspan.Status(
					colSpan,
					fmt.Errorf("wait for broadcast responses: %w", err),
				)
			}

			// Inject timeout entries for agents that didn't respond.
			for _, hostname := range expectedHostnames {
				if _, ok := responses[hostname]; !ok {
					responses[hostname] = timedOut(jobID, hostname)
				}
			}
			if len(responses) == 0 {
				responses[target] = timedOut(jobID, target)
			}
			recordCollect(colSpan, len(expectedHostnames), responses)

			return jobID, responses, nil
		case entry, ok := <-updates:
			if !ok {
				// The watch ended before the timeout. A nil channel
				// blocks, so the loop waits for the timeout and does
				// not spin on the closed channel.
				updates = nil
				continue
			}

			// A response that does not verify cannot be trusted, so it is
			// dropped. The agent that sent it then shows as missing rather
			// than answered, and surfaces as a timeout for that hostname if
			// it never sends a good response.
			response, verifyErr := c.verifyResponse(ctx, jobID, subject, entry.Value())
			if verifyErr != nil {
				c.logger.WarnContext(
					ctx, "broadcast response verification failed",
					slog.String(keyJobID, jobID),
					slog.String("error", verifyErr.Error()),
				)
				// A refusal is the host's answer: it is a row, not a
				// timeout later.
				if row, ok := c.refused(ctx, jobID, verifyErr); ok {
					responses[row.Hostname] = row
				}

				continue
			}

			hostname := response.Hostname
			if hostname == "" {
				hostname = "unknown"
			}

			c.logger.InfoContext(
				ctx, "received broadcast response",
				slog.String(keyJobID, jobID),
				slog.String(keyHostname, hostname),
				slog.String(keyStatus, string(response.Status)),
			)
			c.followRename(ctx, req, response)
			c.recordMigrations(ctx, req, response)

			responses[hostname] = response
			audit.RecordSteps(ctx, jobID, hostname, response.Steps)

			// Return early when each expected agent has responded. A
			// count is not enough: an agent that joined after the
			// snapshot, or an "unknown" or refused row, is a response
			// too, and counting it would return before an expected agent
			// answered and drop that agent's timeout row.
			if len(expectedHostnames) > 0 && allAnswered(expectedHostnames, responses) {
				recordCollect(colSpan, len(expectedHostnames), responses)

				return jobID, responses, nil
			}
		}
	}
}

// publishBroadcast stores a job in KV and publishes its notification, in the
// job.publish span, and returns the job ID and the agents that the
// controller expects to answer.
func (c *Client) publishBroadcast(
	ctx context.Context,
	subject string,
	target string,
	req *job.Request,
) (string, []string, error) {
	req.Timestamp = time.Now()

	jobID := req.JobID
	pubCtx, pubSpan := otel.Tracer(tracerName).Start(ctx, "job.publish",
		publishOptions(jobID, subject, target, req)...)
	defer pubSpan.End()

	// Tell the audit trail which job answered this request, so an entry can be
	// joined to the job's own status timeline. Outside a request, such as in
	// an agent, a background task or a test, there is no sink and this does
	// nothing.
	audit.RecordJobID(ctx, jobID)
	createdTime := req.Timestamp.Format(time.RFC3339)

	operationData := operation(req)

	// Store immutable job data in KV
	jobData := map[string]interface{}{
		"id":         jobID,
		keyStatus:    types.JobStatusSubmitted,
		keyCreated:   createdTime,
		keySubject:   subject,
		keyTarget:    target,
		keyOperation: operationData,
	}
	// The expected agents, for early completion and timeout reporting, are
	// a snapshot taken before the job is stored, so the definition has them.
	// An agent that joins in the window between here and the first response
	// is not expected, so it is not waited for and gets no timeout row: its
	// own response still arrives and is collected if it answers in time.
	// Re-listing mid-collect would trade that for a broadcast whose expected
	// set changes while it is being satisfied. When the agents do not list,
	// the collect waits for the full timeout.
	expectedHostnames := c.expect(pubCtx, jobData, target)
	c.logger.DebugContext(
		ctx, "broadcast expected agent count",
		slog.String(keyTarget, target),
		slog.Int("expected_count", len(expectedHostnames)),
	)

	jobJSON, _ := json.Marshal(jobData)

	// Sign the job data with the key of the controller.
	kvPayload, err := c.sign(ctx, jobJSON)
	if err != nil {
		return "", nil, opspan.Status(pubSpan, fmt.Errorf("failed to sign job data: %w", err))
	}

	kvKey := "jobs." + jobID

	c.logger.DebugContext(
		ctx, "kv.put",
		slog.String("key", kvKey),
		slog.String(keyJobID, jobID),
	)

	if _, err := c.putJob(pubCtx, kvKey, kvPayload); err != nil {
		return "", nil, opspan.Status(pubSpan, fmt.Errorf("failed to store job in KV: %w", err))
	}

	c.logger.InfoContext(
		ctx, "publishing broadcast job request",
		slog.String(keyJobID, jobID),
		slog.String(keySubject, subject),
		slog.String("type", string(req.Type)),
	)

	// Publish just the job ID to the stream as a notification.
	// Trace context is propagated via NATS message headers automatically by nats-client.
	if err := c.natsClient.Publish(pubCtx, subject, []byte(jobID)); err != nil {
		return "", nil, opspan.Status(
			pubSpan,
			fmt.Errorf("failed to publish notification: %w", err),
		)
	}

	if c.jobsCreated != nil {
		c.jobsCreated.Add(ctx, 1)
	}

	return jobID, expectedHostnames, nil
}

// timedOut is the response of a host that did not answer the job in time. It
// is not failed: reporting that as a failure tells an operator the operation
// ran and did not succeed, which nobody knows.
func timedOut(
	jobID string,
	hostname string,
) *job.Response {
	return &job.Response{
		JobID:     jobID,
		Hostname:  hostname,
		Status:    types.AgentJobStatusTimeout,
		ErrorCode: job.ErrorCodeTimeout,
		Error:     "timeout: agent did not respond",
	}
}

// allAnswered reports whether responses holds a row for each expected
// hostname.
func allAnswered(
	expected []string,
	responses map[string]*job.Response,
) bool {
	for _, hostname := range expected {
		if _, ok := responses[hostname]; !ok {
			return false
		}
	}

	return true
}

// operation is the operation of the job data in the KV: its type, its
// data, the subject of the token that made it, and the sealed job keys
// when the data has sealed secrets. The agent reads the job from it.
func operation(
	req *job.Request,
) map[string]interface{} {
	op := map[string]interface{}{
		"type":  req.Operation,
		keyData: req.Data,
	}
	if req.RequestedBy != "" {
		op["requested_by"] = req.RequestedBy
	}
	if req.Match != "" {
		op["match"] = req.Match
	}
	if req.Limit != 0 {
		op["limit"] = req.Limit
	}
	if len(req.SealedKeys) > 0 {
		op["sealed_keys"] = req.SealedKeys
	}

	return op
}

// maxPayload is the default maximum payload of a NATS message, 1 MiB.
const maxPayload = 1 << 20

// newSealer makes the Sealer of a job. A test replaces it.
var newSealer = seal.New

// request is the job of data for target, which resolves to resolved, with
// a new job ID. When data holds a secret, each secret is sealed with a new
// job key, and the job key is sealed to each agent that the target can
// reach and that has an encryption key: JetStream and the job KV never see
// the value. A job client with no agent keys, which only the controller
// has, refuses a job with a secret, so no secret goes in plain text.
func (c *Client) request(
	ctx context.Context,
	typ types.JobType,
	target string,
	resolved string,
	category string,
	operation job.OperationType,
	data any,
) (*job.Request, error) {
	req := &job.Request{
		JobID:       uuid.New().String(),
		Type:        typ,
		Category:    category,
		Operation:   operation,
		RequestedBy: authtoken.SubjectFrom(ctx),
	}
	req.Match, req.Limit = job.ListOf(ctx)
	if !secret.Has(data) {
		dataBytes, err := json.Marshal(secret.Plain(data))
		if err != nil {
			return nil, fmt.Errorf("marshal data: %w", err)
		}
		req.Data = dataBytes

		return req, nil
	}

	if c.agentKeyStore == nil {
		return nil, ErrNoAgentKeys
	}

	sealer, err := newSealer(req.JobID)
	if err != nil {
		return nil, err
	}
	dataBytes, err := json.Marshal(secret.PlainFunc(data, sealer.Value))
	if err != nil {
		return nil, fmt.Errorf("marshal data: %w", err)
	}
	req.Data = dataBytes
	req.SealedKeys = map[string]string{}

	agents, err := c.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the agents to seal the job to: %w", err)
	}
	for _, a := range job.Recipients(agents, target, resolved) {
		key, err := c.agentKeyStore.LookupAgentKey(ctx, a.MachineID)
		if err != nil || key.EncryptionKey == "" {
			// The agent reports the job as not sealed to it, and does
			// not run it.
			c.logger.WarnContext(ctx, "the job is not sealed to an agent with no encryption key",
				slog.String(keyJobID, req.JobID),
				slog.String("machine_id", a.MachineID))

			continue
		}
		sealed, err := sealer.KeyFor(key.EncryptionKey)
		if err != nil {
			return nil, err
		}
		req.SealedKeys[a.MachineID] = sealed
	}

	// The envelope encodes the payload in base64 again, so a job sealed to
	// too many agents is larger than NATS takes.
	size := len(req.Data)
	for id, key := range req.SealedKeys {
		size += len(id) + len(key) + len(`"":"",`)
	}
	if base64.StdEncoding.EncodedLen(size) > maxPayload {
		return nil, fmt.Errorf(
			"%w: the job is sealed to %d agents, and is larger than the %d-byte maximum payload of NATS; target fewer agents",
			ErrTooLarge,
			len(req.SealedKeys),
			maxPayload,
		)
	}

	return req, nil
}

// sign is payload in a signed envelope, with the key of this job client.
// A job client with no signer writes nothing: PKI is always on, and a
// reader refuses an unsigned value.
func (c *Client) sign(
	ctx context.Context,
	payload []byte,
) ([]byte, error) {
	if c.pkiSigner == nil {
		return nil, ErrNoSigner
	}

	return wrapInSignedEnvelope(ctx, c.pkiSigner, c.machineID, payload)
}

// verifyResponse is the response of an agent to the job jobID on subject,
// verified against the key stored for the agent that claims to have sent it. A job client with no
// agent keys refuses each response, so no unsigned response is read as an
// answer.
func (c *Client) verifyResponse(
	ctx context.Context,
	jobID string,
	subject string,
	data []byte,
) (*job.Response, error) {
	if c.agentKeyStore == nil {
		return nil, ErrNoAgentKeys
	}

	return verifyAgentResponse(ctx, c.agentKeyStore, jobID, subject, data)
}
