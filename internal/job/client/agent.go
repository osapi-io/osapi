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

package client

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// HasJobResponse reports whether this agent has already written a response
// for the given job. A redelivered message must not re-execute an operation
// this agent has already answered, so the handler checks this before running
// the operation. The check is scoped to the machine ID of the client, so
// broadcast jobs, where every targeted agent responds independently, remain
// unaffected, also for two hosts with the same hostname.
func (c *Client) HasJobResponse(
	ctx context.Context,
	jobID string,
) (bool, error) {
	filter := fmt.Sprintf("responses.%s.%s.>", jobID, sanitizeKeyForNATS(c.machineID))
	keys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, filter)
	if err != nil {
		return false, fmt.Errorf("failed to check for existing job response: %w", err)
	}
	return len(keys) > 0, nil
}

// WriteStatusEvent writes an append-only status event for a job, of the
// host of the client: its key has the machine ID of the client, and the
// event has hostname. This eliminates race conditions by never updating
// existing keys.
func (c *Client) WriteStatusEvent(
	ctx context.Context,
	jobID string,
	event types.AgentJobStatus,
	hostname string,
	data map[string]interface{},
) error {
	return c.writeStatusEvent(ctx, jobID, event, c.machineID, hostname, data)
}

// writeStatusEvent writes the status event of the host with machineID and
// hostname, status.<job>.<event>.<machine ID>.<unix nanoseconds>. An agent
// can write only the keys of its own machine ID.
func (c *Client) writeStatusEvent(
	ctx context.Context,
	jobID string,
	event types.AgentJobStatus,
	machineID string,
	hostname string,
	data map[string]interface{},
) error {
	// Capture time once for consistency across key and payload
	now := time.Now()

	// Create unique key with nanosecond timestamp to ensure uniqueness
	statusKey := fmt.Sprintf("status.%s.%s.%s.%d",
		jobID, event, sanitizeKeyForNATS(machineID), now.UnixNano())

	// Build event data
	eventData := map[string]interface{}{
		"job_id":    jobID,
		"event":     event,
		"hostname":  hostname,
		"timestamp": now.Format(time.RFC3339Nano),
		"unix_nano": now.UnixNano(),
	}

	// Add any additional data
	if data != nil {
		eventData["data"] = data
	}

	// Marshal event data
	eventJSON, err := json.Marshal(eventData)
	if err != nil {
		return fmt.Errorf("failed to marshal status event: %w", err)
	}

	// Write to KV - this always succeeds due to unique key
	_, err = c.natsClient.KVPut(ctx, c.jobsBucket, statusKey, eventJSON)
	if err != nil {
		return fmt.Errorf("failed to write status event: %w", err)
	}

	c.logger.Debug(
		"wrote status event",
		slog.String("job_id", jobID),
		slog.String("event", string(event)),
		slog.String("hostname", hostname),
		slog.String("key", statusKey),
	)

	return nil
}

// WriteJobResponse stores agent response data for a job.
func (c *Client) WriteJobResponse(
	ctx context.Context,
	jobID, hostname string,
	responseData []byte,
	status types.AgentJobStatus,
	errorMsg string,
	errorCode job.ErrorCode,
	changed *bool,
	steps []types.Step,
	truncated bool,
) error {
	// The key has the machine ID of the client, the only one that its agent
	// can write, and a timestamp to ensure uniqueness.
	responseKey := fmt.Sprintf("responses.%s.%s.%d",
		jobID, sanitizeKeyForNATS(c.machineID), time.Now().UnixNano())

	// Build response structure
	response := job.Response{
		JobID:     jobID,
		Status:    status,
		Data:      responseData,
		Error:     errorMsg,
		ErrorCode: errorCode,
		Changed:   changed,
		Truncated: truncated,
		Steps:     steps,
		Hostname:  hostname,
		Timestamp: time.Now(),
	}

	// Marshal response (Response fields are always marshalable)
	responseJSON, _ := json.Marshal(response)

	// Sign the response with the key of the agent.
	kvPayload, err := c.sign(ctx, responseJSON)
	if err != nil {
		return fmt.Errorf("failed to sign response: %w", err)
	}

	// Store in KV
	_, err = c.natsClient.KVPut(ctx, c.jobsBucket, responseKey, kvPayload)
	if err != nil {
		return fmt.Errorf("failed to store job response: %w", err)
	}
	// A pending change has a marker beside its result, which the
	// pending-confirm reconciler of the controller watches. It comes after
	// the result, so the reconcile that it starts reads the result. A
	// marker that does not write fails the result, so the agent writes the
	// two again.
	if status == types.AgentJobStatusPending {
		marker := pendingPrefix + jobID + "." + sanitizeKeyForNATS(c.machineID)
		if _, err := c.natsClient.KVPut(ctx, c.jobsBucket, marker, []byte("{}")); err != nil {
			return fmt.Errorf("failed to store the marker of the pending change: %w", err)
		}
	}

	c.logger.Debug(
		"wrote job response",
		slog.String("job_id", jobID),
		slog.String("hostname", hostname),
		slog.String("status", string(status)),
		slog.String("key", responseKey),
	)

	return nil
}

// ConsumeJobs sets up message consumption for job processing.
func (c *Client) ConsumeJobs(
	ctx context.Context,
	streamName, consumerName string,
	handler natsclient.JetStreamMessageHandler,
	opts *natsclient.ConsumeOptions,
) error {
	// Use the natsClient to consume messages with the provided consumer name
	return c.natsClient.Consume(ctx, streamName, consumerName, handler, opts)
}

// GetJobData retrieves raw job data from the KV store.
func (c *Client) GetJobData(
	ctx context.Context,
	jobKey string,
) ([]byte, error) {
	c.logger.Debug(
		"kv.get",
		slog.String("key", jobKey),
	)
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, jobKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get job data for key %s: %w", jobKey, err)
	}
	return entry.Value(), nil
}

// CreateOrUpdateConsumer creates or updates a JetStream consumer.
//
// NATS refuses to change the deliver policy or the max waiting of a
// consumer that exists. When the update fails and the existing consumer has
// a different deliver policy, such as a consumer that an earlier build made,
// or a lower max waiting than consumerConfig sets, the client removes it and
// makes it again with consumerConfig. Thus an upgraded agent gets its
// consumers without a person. The new consumer starts at its own deliver
// policy, not at the position of the old one.
//
// The agents share the consumer of _any, so the consumer keeps the highest
// max waiting of them: when the existing value is higher, the client updates
// the consumer with that value and does not remove it. Agents with
// different values thus do not remove the consumer of each other.
func (c *Client) CreateOrUpdateConsumer(
	ctx context.Context,
	streamName string,
	consumerConfig jetstream.ConsumerConfig,
) error {
	err := c.natsClient.ConsumerCreateOrUpdate(ctx, streamName, consumerConfig)
	if err == nil || c.consumers == nil {
		return err
	}

	name := consumerConfig.Durable
	existing, lookupErr := c.consumers.ConsumerInfo(ctx, streamName, name)
	if lookupErr != nil {
		return err
	}
	old := existing.Config
	// A max waiting of 0 is the default of NATS, which the consumer has.
	if consumerConfig.MaxWaiting != 0 && consumerConfig.MaxWaiting < old.MaxWaiting {
		consumerConfig.MaxWaiting = old.MaxWaiting
		if old.DeliverPolicy == consumerConfig.DeliverPolicy {
			return c.natsClient.ConsumerCreateOrUpdate(ctx, streamName, consumerConfig)
		}
	}
	higher := consumerConfig.MaxWaiting > old.MaxWaiting
	if old.DeliverPolicy == consumerConfig.DeliverPolicy && !higher {
		return err
	}

	if err := c.consumers.ConsumerDelete(ctx, streamName, name); err != nil {
		return fmt.Errorf("delete consumer %s to change its deliver policy or max waiting: %w",
			name, err)
	}

	c.logger.Warn(
		"made the consumer again with a new deliver policy or max waiting",
		slog.String("stream", streamName),
		slog.String("consumer", name),
		slog.String("old_deliver_policy", old.DeliverPolicy.String()),
		slog.String("new_deliver_policy", consumerConfig.DeliverPolicy.String()),
		slog.Int("old_max_waiting", old.MaxWaiting),
		slog.Int("new_max_waiting", consumerConfig.MaxWaiting),
	)

	return c.natsClient.ConsumerCreateOrUpdate(ctx, streamName, consumerConfig)
}

// ListAgents reads the agent registry KV bucket and returns all registered
// agents. Agents register via heartbeat, so only live agents appear.
func (c *Client) listAgents(
	ctx context.Context,
) ([]job.AgentInfo, error) {
	if c.registryBucket == "" {
		return nil, fmt.Errorf("agent registry not configured")
	}

	keys, err := c.natsClient.KVKeys(ctx, c.registryBucket)
	if err != nil {
		return nil, fmt.Errorf("failed to list registry keys: %w", err)
	}

	agents := make([]job.AgentInfo, 0, len(keys))
	for _, key := range keys {
		if !strings.HasPrefix(key, "agents.") {
			continue
		}

		// A registration that expired after the list is an agent that left.
		// Another failed read is the error: the expected hosts of a broadcast
		// come from this list, so a host that it hides gets no row.
		entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, readError("agent registration", key, err)
		}

		// A value that does not decode is not the registration of an agent:
		// it is skipped, and the rest of the fleet lists.
		var reg job.AgentRegistration
		if err := json.Unmarshal(entry.Value(), &reg); err != nil {
			c.logger.WarnContext(ctx, "an agent registration does not decode",
				slog.String("key", key), slog.String("error", err.Error()))
			trace.SpanFromContext(ctx).AddEvent("agent.registration_invalid",
				trace.WithAttributes(attribute.String("osapi.agent.machine_id",
					strings.TrimPrefix(key, "agents."))))

			continue
		}

		info := agentInfoFromRegistration(&reg)
		c.withLabels(ctx, &info, c.applyRegistrationTrust(ctx, &reg, &info))
		c.mergeFacts(ctx, &info)
		c.overlayDrainState(ctx, &info)

		agents = append(agents, info)
	}

	return agents, nil
}

// getAgent reads the registration of the agent that target names, a machine
// ID or a hostname. It selects the agent as claimant in internal/validation
// selects the target of a job: a verified registration first, then the
// machine ID, then one that is not pending, then the lowest machine ID. A
// registration whose name a different admitted machine holds is not the agent
// of that name, also when the machine that holds it is offline.
func (c *Client) getAgent(
	ctx context.Context,
	target string,
) (*job.AgentInfo, error) {
	if c.registryBucket == "" {
		return nil, fmt.Errorf("agent registry not configured")
	}

	// Try as machine ID first (direct KV lookup).
	key := "agents." + target
	entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
	if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, readError("agent", target, err)
	}
	if err == nil {
		var reg job.AgentRegistration
		if err := json.Unmarshal(entry.Value(), &reg); err != nil {
			return nil, fmt.Errorf("failed to unmarshal agent registration: %w", err)
		}

		info := agentInfoFromRegistration(&reg)
		c.withLabels(ctx, &info, c.applyRegistrationTrust(ctx, &reg, &info))
		if c.refuseClaim(ctx, &info, target) == nil {
			c.mergeFacts(ctx, &info)
			c.overlayDrainState(ctx, &info)

			return c.withTimeline(ctx, &info)
		}
	}

	// Fall back to a scan of each registration.
	agents, listErr := c.ListAgents(ctx)
	if listErr != nil {
		return nil, fmt.Errorf("agent %s: %w", target, listErr)
	}

	var claims []*job.AgentInfo
	for i := range agents {
		if agents[i].MachineID == target || agents[i].Hostname == target {
			claims = append(claims, &agents[i])
		}
	}
	rank := func(a *job.AgentInfo) int {
		switch {
		case a.Verified:
			return 0
		case a.MachineID == target:
			return 1
		case a.State != types.AgentPending:
			return 2
		default:
			return 3
		}
	}
	slices.SortFunc(claims, func(a, b *job.AgentInfo) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.MachineID, b.MachineID))
	})

	refused := fmt.Errorf("agent %s: %w", target, job.ErrNotFound)
	for _, a := range claims {
		if refused = c.refuseClaim(ctx, a, target); refused == nil {
			return c.withTimeline(ctx, a)
		}
	}

	return nil, refused
}

// refuseClaim is an error when target is the name of an admitted machine that
// is not the machine of a. A verified registration has its own name, and a
// signed one has its machine ID. With no store, there is no admitted machine
// to compare with.
func (c *Client) refuseClaim(
	ctx context.Context,
	a *job.AgentInfo,
	target string,
) error {
	if a.Verified || a.Signed && a.MachineID == target || c.agentKeyStore == nil {
		return nil
	}
	err := c.agentKeyStore.RefuseHeldHostname(ctx, a.MachineID, target)
	var held *job.HostnameHeldError
	if errors.As(err, &held) {
		return fmt.Errorf(
			"agent %s: %w: machine %s holds the name and has no registration with it, "+
				"and machine %s reports it too; use the machine ID",
			target, job.ErrNotFound, held.MachineID, a.MachineID,
		)
	}

	return err
}

// withTimeline is info with its timeline, or none when the client has no
// state bucket. A timeline that does not read is the error: an agent with no
// events and an agent whose events nobody can read are not the same.
func (c *Client) withTimeline(
	ctx context.Context,
	info *job.AgentInfo,
) (*job.AgentInfo, error) {
	if c.stateBucket == "" {
		return info, nil
	}
	timeline, err := c.GetAgentTimeline(ctx, info.MachineID, info.Hostname)
	if err != nil {
		return nil, fmt.Errorf("agent %s: %w", info.MachineID, err)
	}
	if len(timeline) > 0 {
		info.Timeline = timeline
	}

	return info, nil
}

// overlayDrainState sets the agent's state by job.EffectiveState, from the
// state the agent reported at its last heartbeat and its drain flag. A
// drain the agent has not applied yet is Draining. Drain flags are stored
// in the reconcile bucket (no TTL), which only the controller writes.
func (c *Client) overlayDrainState(
	ctx context.Context,
	info *job.AgentInfo,
) {
	if c.configBucket == "" {
		return
	}

	flag, err := c.CheckDrainFlag(ctx, info.MachineID)
	if err != nil {
		c.logger.Warn(
			"agent state shown without its drain flag",
			slog.String("machine_id", info.MachineID),
			slog.String("error", err.Error()),
		)
	}
	info.State = job.EffectiveState(info.State, flag != "")
}

// mergeFacts reads facts from the facts KV bucket and merges them into the
// AgentInfo. If factsKV is nil or the read fails, this is a no-op.
func (c *Client) mergeFacts(
	ctx context.Context,
	info *job.AgentInfo,
) {
	if c.factsBucket == "" {
		return
	}

	key := "facts." + info.MachineID
	entry, err := c.natsClient.KVGet(ctx, c.factsBucket, key)
	if err != nil {
		return
	}

	var facts types.Facts
	if err := json.Unmarshal(entry.Value(), &facts); err != nil {
		return
	}

	info.Architecture = facts.Architecture
	info.KernelVersion = facts.KernelVersion
	info.CPUCount = facts.CPUCount
	info.FQDN = facts.FQDN
	info.ServiceMgr = facts.ServiceMgr
	info.PackageMgr = facts.PackageMgr
	info.Interfaces = facts.Interfaces
	info.PrimaryInterface = facts.PrimaryInterface
	info.Routes = facts.Routes
	info.Facts = facts.Facts
}

// agentInfoFromRegistration maps an AgentRegistration to an AgentInfo. The
// labels of the registration are only reported: withLabels sets the labels
// that count.
func agentInfoFromRegistration(
	reg *job.AgentRegistration,
) job.AgentInfo {
	return job.AgentInfo{
		MachineID:         reg.MachineID,
		Hostname:          reg.Hostname,
		ReportedLabels:    maps.Clone(reg.Labels),
		RegisteredAt:      reg.RegisteredAt,
		StartedAt:         reg.StartedAt,
		OSInfo:            reg.OSInfo,
		Uptime:            reg.Uptime,
		LoadAverages:      reg.LoadAverages,
		MemoryStats:       reg.MemoryStats,
		AgentVersion:      reg.AgentVersion,
		BinarySHA256:      reg.BinarySHA256,
		GohaiVersion:      reg.GohaiVersion,
		Extensions:        reg.Extensions,
		ConfigVersion:     reg.ConfigVersion,
		ControllerKey:     reg.ControllerKey,
		ControllerKeyNext: reg.ControllerKeyNext,
		NATSCertNext:      reg.NATSCertNext,
		MissingPrograms:   reg.MissingPrograms,
		PendingChanges:    reg.PendingChanges,
		RunningJobs:       reg.RunningJobs,
		Trace:             reg.Trace,
		Conditions:        reg.Conditions,
		Limits:            reg.Limits,
		Migrations:        reg.Migrations,
		Cgroup:            reg.Cgroup,
		State:             reg.State,
		Fingerprint:       reg.Fingerprint,
		Certificates:      reg.Certificates,
		Crypto:            reg.Crypto,
		NATS:              reg.NATS,
	}
}

// applyRegistrationTrust records whether this registration may decide where
// work goes.
//
// The machine ID selects which stored record to check against, so a
// registration naming another agent is verified against that agent's key and
// fails unless it was actually signed by it. The hostname must also match the
// one recorded at acceptance: an accepted agent is not entitled to answer for
// a host it did not enrol as, which is the claim GHSA-j73r describes. A
// hostname changes, though: a person renames a host, or cloud-init does.
// FollowHostname renames the record for a signed registration with a new
// hostname. A read changes nothing: until the record follows, such a
// registration is not verified. It is Signed, so a target that is its machine
// ID still reaches it, and HostnameHeldBy names the machine that holds its
// hostname, which is why the record does not follow.
//
// The fingerprint needs no separate check. It is inside the signed bytes, so a
// wrong one would have to be signed by the right key.
//
// A job client with no store, which is not the controller's, trusts no
// registration: PKI is always on.
//
// It returns the stored record of the machine when its key signed reg, and
// nil when it did not.
func (c *Client) applyRegistrationTrust(
	ctx context.Context,
	reg *job.AgentRegistration,
	info *job.AgentInfo,
) *AgentKey {
	if c.agentKeyStore == nil {
		info.Verified = false
		info.KeyStored = false

		return nil
	}

	record, err := c.agentKeyStore.LookupAgentKey(ctx, reg.MachineID)
	if err != nil {
		// No stored key, or the store could not be read. Either way this
		// registration is not authoritative, and the fleet view shows why.
		info.Verified = false
		info.KeyStored = false

		return nil
	}

	info.KeyStored = true

	signedByStoredKey := false

	for _, key := range record.AcceptableKeys(nowFn()) {
		if job.VerifyRegistration(reg, key) {
			signedByStoredKey = true

			break
		}
	}

	if !signedByStoredKey {
		info.Verified = false

		return nil
	}

	info.Signed = true
	info.Verified = reg.Hostname == record.Hostname
	if info.Verified {
		return record
	}
	var held *job.HostnameHeldError
	if errors.As(
		c.agentKeyStore.RefuseHeldHostname(ctx, reg.MachineID, reg.Hostname), &held,
	) {
		info.HostnameHeldBy = held.MachineID
	}

	return record
}

// withLabels gives info the labels that count, from record, the stored
// record of a machine whose key signed the registration. The labels select
// the recipients of a secret and the hosts of a scope, so the join and the
// controller decide them, and a label that only the agent reports selects
// nothing. ReportedLabels keeps each label of the report that does not
// count. With no record, no label counts.
func (c *Client) withLabels(
	ctx context.Context,
	info *job.AgentInfo,
	record *AgentKey,
) {
	if record != nil {
		info.Labels = c.labelsOf(ctx, record)
	}
	maps.DeleteFunc(info.ReportedLabels, func(k, v string) bool {
		counted, ok := info.Labels[k]

		return ok && counted == v
	})
	if len(info.ReportedLabels) == 0 {
		info.ReportedLabels = nil
	}
}

// labelsOf are the labels of the machine of record that count: the labels
// of its join token, then the labels of the controller's signed config over
// them, less the keys that the config removes. A config that does not read
// gives none, so a label that the config changed or removed does not come
// back from the join.
func (c *Client) labelsOf(
	ctx context.Context,
	record *AgentKey,
) map[string]string {
	cfg, err := c.agentConfig(ctx, record.MachineID)
	if err != nil {
		c.logger.WarnContext(ctx, "no label of the agent counts: its config does not read",
			slog.String("machine_id", record.MachineID),
			slog.String("error", err.Error()))

		return nil
	}
	labels := map[string]string{}
	maps.Copy(labels, record.JoinLabels)
	maps.Copy(labels, cfg.Labels)
	for _, k := range cfg.RemovedLabels {
		delete(labels, k)
	}
	if len(labels) == 0 {
		return nil
	}

	return labels
}

// FollowHostname renames the record of the machine whose registration is
// key of the registry, when the registration, signed by the machine's key,
// has a new hostname. The store refuses a name that another admitted
// machine holds, online or offline, which is the claim that the pin
// refuses (GHSA-j73r): that is job.ErrHostnameHeld. The machine ID and the key
// are the identity; the hostname follows them. A key that is gone, or that
// does not decode, has nothing to follow. A job client with no store
// follows nothing. The reconciler hostname calls it for each key of the
// registry.
func (c *Client) FollowHostname(
	ctx context.Context,
	key string,
) error {
	if c.registryBucket == "" || c.agentKeyStore == nil {
		return nil
	}
	entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the registration %s: %w", key, err)
	}
	var reg job.AgentRegistration
	if json.Unmarshal(entry.Value(), &reg) != nil {
		return nil
	}

	return c.followRegistration(ctx, &reg)
}

// followRegistration renames the record of reg's machine to reg's hostname,
// when the two differ and the machine's key signed reg.
func (c *Client) followRegistration(
	ctx context.Context,
	reg *job.AgentRegistration,
) error {
	record, err := c.agentKeyStore.LookupAgentKey(ctx, reg.MachineID)
	if err != nil || reg.Hostname == record.Hostname {
		return nil
	}
	for _, key := range record.AcceptableKeys(nowFn()) {
		if job.VerifyRegistration(reg, key) {
			return c.followHostname(ctx, reg, record.Hostname)
		}
	}

	return nil
}

// followHostname renames the record of reg's machine to reg's hostname,
// which its key signed. The store reads each admitted record, and refuses
// a name that another admitted machine holds, also when that machine is
// offline: an agent may not take another host's target.
func (c *Client) followHostname(
	ctx context.Context,
	reg *job.AgentRegistration,
	was string,
) error {
	err := c.agentKeyStore.RenameAgentKey(ctx, reg.MachineID, reg.Hostname)
	if errors.Is(err, job.ErrHostnameHeld) {
		c.logger.WarnContext(
			ctx, "registration claims the hostname of another admitted machine",
			slog.String("machine_id", reg.MachineID),
			slog.String("enrolled_as", was),
			slog.String("claimed", reg.Hostname),
			slog.String("error", err.Error()),
		)

		return fmt.Errorf("follow the hostname of %s: %w", reg.MachineID, err)
	}
	if err != nil {
		return fmt.Errorf("record the new hostname of %s: %w", reg.MachineID, err)
	}
	c.logger.InfoContext(ctx, "an agent's hostname changed",
		slog.String("machine_id", reg.MachineID),
		slog.String("old_hostname", was),
		slog.String("new_hostname", reg.Hostname),
	)
	_ = c.WriteAgentTimelineEvent(ctx, reg.MachineID, reg.Hostname, "hostname_changed",
		fmt.Sprintf("hostname changed from %s to %s", was, reg.Hostname),
		job.Actor{Kind: job.ActorAgent, Name: reg.MachineID})
	// No request made this rename: the agent reported it, such as after a
	// rename by hand. A rename through the API has the request's entry.
	if c.auditLog != nil {
		if err := c.auditLog.Write(context.WithoutCancel(ctx), audit.Change(
			ctx, audit.ActorAgent, reg.MachineID, "agent.rename", reg.MachineID,
			http.StatusOK, fmt.Sprintf("hostname changed from %s to %s", was, reg.Hostname),
		)); err != nil {
			c.logger.WarnContext(ctx, "failed to write an audit entry",
				slog.String("action", "agent.rename"),
				slog.String("error", err.Error()),
			)
		}
	}

	return nil
}

// invalidKeyChars is each character that a NATS key token cannot hold.
var invalidKeyChars = pattern.New(`[^a-zA-Z0-9_\-]`)

// sanitizeKeyForNATS sanitizes a string for use as a NATS key.
func sanitizeKeyForNATS(
	input string,
) string {
	return invalidKeyChars.ReplaceAllString(input, "_")
}

// ListAgents returns each agent in the registry, in an agent.list span.
func (c *Client) ListAgents(
	ctx context.Context,
) ([]job.AgentInfo, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.list")
	defer span.End()
	agents, err := c.listAgents(ctx)
	if err == nil {
		span.SetAttributes(attribute.Int("osapi.agent.count", len(agents)))
	}

	return agents, opspan.Status(span, err)
}

// GetAgent returns one agent by its hostname or machine ID, in an agent.get
// span.
func (c *Client) GetAgent(
	ctx context.Context,
	target string,
) (*job.AgentInfo, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.get",
		trace.WithAttributes(
			attribute.String("osapi.target", target),
		),
	)
	defer span.End()
	info, err := c.getAgent(ctx, target)

	return info, opspan.Status(span, err)
}
