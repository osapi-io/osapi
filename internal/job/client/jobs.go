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
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The keys of the JSON of a job and of its events, which the log names
// too, and the host of an event that the API wrote.
const (
	keyJobID     = "job_id"
	keyEvent     = "event"
	keyHostname  = "hostname"
	keyTimestamp = "timestamp"
	keyUnixNano  = "unix_nano"
	keyStatus    = "status"
	keyCreated   = "created"
	keySubject   = "subject"
	keyTarget    = "target"
	keyOperation = "operation"
	keyExpected  = "expected"
	keyData      = "data"
	apiHost      = "_api"
)

// CreateJob creates a new job of jobType from operation data and stores it
// in the KV bucket. The type picks the queue: a query or a modify.
func (c *Client) CreateJob(
	ctx context.Context,
	jobType types.JobType,
	operationData map[string]interface{},
	targetHostname string,
) (*CreateJobResult, error) {
	operationType, ok := operationData["type"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid operation format: missing type field")
	}

	// With no hostname, the job goes to one agent: the first that can run it.
	if targetHostname == "" {
		targetHostname = job.AnyHost
	}

	var prefix string
	switch jobType {
	case types.JobTypeQuery:
		prefix = job.JobsQueryPrefix
	case types.JobTypeModify:
		prefix = job.JobsModifyPrefix
	default:
		return nil, fmt.Errorf("invalid job type %q", jobType)
	}

	// An agent consumes the jobs of its machine ID, not of its hostname.
	notificationSubject := job.BuildSubjectFromTarget(
		prefix, c.resolveTarget(ctx, targetHostname))

	// Generate job ID
	jobID := uuid.New().String()
	// Tell the audit trail which job answered this request, as
	// publishAndWait does, so the entry of a retry names its new job.
	audit.RecordJobID(ctx, jobID)

	// Create job with status metadata
	createdTime := time.Now().Format(time.RFC3339)
	jobWithStatus := map[string]interface{}{
		"id":         jobID,
		keyStatus:    types.JobStatusSubmitted,
		keyCreated:   createdTime,
		keySubject:   notificationSubject,
		keyTarget:    targetHostname,
		keyOperation: operationData,
		"status_history": []interface{}{
			map[string]interface{}{
				keyStatus:    types.JobStatusSubmitted,
				keyTimestamp: createdTime,
			},
		},
	}
	// A retry of a broadcast or a label target expects the agents of now.
	if job.IsBroadcastTarget(targetHostname) {
		c.expect(ctx, jobWithStatus, targetHostname)
	}

	jobWithStatusJSON, err := json.Marshal(jobWithStatus)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal job with status: %w", err)
	}

	// Sign the job data with the key of the controller.
	kvPayload, err := c.sign(jobWithStatusJSON)
	if err != nil {
		return nil, fmt.Errorf("failed to sign job data: %w", err)
	}

	// Store job in KV with immutable key format
	kvKey := "jobs." + jobID
	c.logger.DebugContext(
		ctx, "storing job and sending notification",
		slog.String("kv_bucket", c.jobsBucket),
		slog.String("key", kvKey),
		slog.String(keySubject, notificationSubject),
		slog.String(keyJobID, jobID),
	)

	revision, err := c.putJob(ctx, kvKey, kvPayload)
	if err != nil {
		return nil, fmt.Errorf("failed to store job in KV: %w", err)
	}

	// Write initial submitted status event
	statusKey := fmt.Sprintf("status.%s.submitted._api.%d", jobID, time.Now().UnixNano())
	statusEvent := map[string]interface{}{
		keyJobID:     jobID,
		keyEvent:     types.AgentJobStatusSubmitted,
		keyHostname:  apiHost, // API server hostname could be added here
		keyTimestamp: createdTime,
		keyUnixNano:  time.Now().UnixNano(),
		keyData: map[string]interface{}{
			"target_hostname": targetHostname,
			"operation_type":  operationType,
		},
	}
	//nolint:errcheck // an event of strings and a time always marshals
	statusEventJSON, _ := json.Marshal(statusEvent)
	if _, err := c.natsClient.KVPut(ctx, c.jobsBucket, statusKey, statusEventJSON); err != nil {
		c.logger.ErrorContext(
			ctx,
			"failed to write submitted event",
			slog.String("error", err.Error()),
		)
	}

	// Send notification via stream.
	// Trace context is propagated via NATS message headers automatically by nats-client.
	err = c.natsClient.Publish(ctx, notificationSubject, []byte(jobID))
	if err != nil {
		return nil, fmt.Errorf("failed to send notification: %w", err)
	}

	c.logger.DebugContext(
		ctx, "job created successfully",
		slog.String(keyJobID, jobID),
		slog.Uint64("revision", revision),
		slog.String(keySubject, notificationSubject),
		slog.String("target_hostname", targetHostname),
	)

	return &CreateJobResult{
		JobID:     jobID,
		Status:    types.JobStatusSubmitted,
		Revision:  revision,
		Timestamp: createdTime,
	}, nil
}

// expect lists the agents that a job to target expects, and gives their
// hostnames. For a broadcast or a label target, it also adds them to data,
// the definition of the job, as expected. When the agents do not list, data
// has no expected, and the log says so.
func (c *Client) expect(
	ctx context.Context,
	data map[string]interface{},
	target string,
) []string {
	agents, err := c.ListAgents(ctx)
	if err != nil {
		c.logger.WarnContext(
			ctx, "failed to list the agents that a job expects",
			slog.String("error", err.Error()),
		)

		return nil
	}
	hosts := job.ExpectedAgentHostnames(agents, target)
	if job.IsBroadcastTarget(target) {
		data[keyExpected] = hosts
	}

	return hosts
}

// jobKeys is each key of the jobs bucket. It lists them one read at a time.
// NATS lets each list have up to 32 MiB in flight, and two or more lists of
// a large bucket at the same time pass the 64 MiB that the one connection of
// the controller can hold. Then NATS drops the connection, and each request
// in flight fails with it.
func (c *Client) jobKeys(
	ctx context.Context,
) ([]string, error) {
	c.keysMu.Lock()
	defer c.keysMu.Unlock()

	return c.natsClient.KVKeys(ctx, c.jobsBucket)
}

// GetQueueSummary returns job queue statistics derived from KV key names
// only, with no entry reads.
func (c *Client) queueSummary(
	ctx context.Context,
) (*job.QueueStats, error) {
	keys, err := c.jobKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("error fetching keys: %w", err)
	}

	// The jobs are the jobs.* keys, as listJobs counts them: a job that has
	// no status event yet is submitted, and the events of a deleted job
	// count for nothing.
	jobIDs, jobStatuses := computeStatusFromKeyNames(keys)

	statusCounts := zeroCounts()

	for _, id := range jobIDs {
		status := types.JobStatusSubmitted
		if info, ok := jobStatuses[id]; ok {
			status = info.Status
		}
		statusCounts[status]++
	}

	total := len(jobIDs)

	// DLQ count
	dlqCount := 0
	dlqName := c.streamName + "-DLQ"
	dlqInfo, err := c.natsClient.StreamInfo(ctx, dlqName)
	if err == nil {
		dlqCount = int(dlqInfo.State.Msgs)
	}

	return &job.QueueStats{
		TotalJobs:    total,
		StatusCounts: statusCounts,
		DLQCount:     dlqCount,
	}, nil
}

// GetJobStatus returns information about a specific job.
func (c *Client) jobStatus(
	ctx context.Context,
	jobID string,
) (*job.QueuedJob, error) {
	// Get the immutable job data
	jobKey := "jobs." + jobID
	c.logger.Debug(
		"kv.get",
		slog.String("key", jobKey),
	)
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, jobKey)
	if err != nil {
		return nil, readError("job", jobID, err)
	}

	jobData, err := c.jobRecord(jobID, entry.Value())
	if err != nil {
		return nil, err
	}

	// Get status event keys for this job (server-side filtered)
	statusKeys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, "status."+jobID+".>")
	if err != nil {
		return nil, fmt.Errorf("failed to get status events: %w", err)
	}

	// Get response keys for this job (server-side filtered)
	responseKeys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, "responses."+jobID+".>")
	if err != nil {
		return nil, fmt.Errorf("failed to get response keys: %w", err)
	}

	// Get response data for this job. A result that does not verify is the
	// refusal of its host, as the wait records it. A refusal that this read
	// records is a status event, so the status reads the events again.
	responses, refusals := c.getJobResponses(
		ctx, responseKeys, jobID, getStringField(jobData, keySubject))
	if c.refuseOnce(ctx, jobID, refusals, statusKeys) {
		statusKeys, err = c.natsClient.KVKeys(ctx, c.jobsBucket, "status."+jobID+".>")
		if err != nil {
			return nil, fmt.Errorf("failed to get status events: %w", err)
		}
	}

	// Compute current status from events
	computedStatus := c.computeStatusFromEvents(ctx, statusKeys, jobID)

	queuedJob := &job.QueuedJob{
		ID:          jobID,
		Status:      computedStatus.Status,
		Created:     getStringField(jobData, keyCreated),
		Subject:     getStringField(jobData, keySubject),
		Target:      getStringField(jobData, keyTarget),
		Hostname:    computedStatus.Hostname,
		Error:       computedStatus.Error,
		UpdatedAt:   computedStatus.UpdatedAt,
		AgentStates: computedStatus.AgentStates,
		Timeline:    computedStatus.Timeline,
		Responses:   responses,
	}

	if operation, ok := jobData[keyOperation].(map[string]interface{}); ok {
		queuedJob.Operation = operation
	}
	countHosts(queuedJob, jobData)

	// Populate Result and Changed from responses.
	switch len(responses) {
	case 1:
		for _, resp := range responses {
			queuedJob.Result = resp.Data
			queuedJob.Changed = resp.Changed
		}
	default:
		// Broadcast: aggregate Changed as OR of all per-host values.
		anyChanged := false
		for _, resp := range responses {
			if resp.Changed != nil && *resp.Changed {
				anyChanged = true

				break
			}
		}

		if anyChanged {
			queuedJob.Changed = &anyChanged
		}
	}

	return queuedJob, nil
}

// ListJobs returns jobs filtered by status with server-side pagination.
// Uses a two-pass approach: Pass 1 derives status from key names only (fast),
// Pass 2 fetches full details for the paginated page only.
// Jobs are returned newest-first (reverse insertion order).
//
// writes drops each job that is not on the modify queue, and a non-nil keep
// drops each job whose target it rejects, before the jobs are counted and
// paged. Thus the totals count only the jobs that are left. Each costs a
// read of each job, which a list with neither does not.
func (c *Client) listJobs(
	ctx context.Context,
	statusFilter types.JobStatus,
	writes bool,
	limit int,
	offset int,
	keep func(target string) bool,
) (*ListJobsResult, error) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	// Cap limit to MaxPageSize
	limit = min(limit, MaxPageSize)

	c.logger.Debug(
		"kv.keys",
		slog.String(keyOperation, "list_jobs"),
		slog.String("status_filter", string(statusFilter)),
		slog.Int("limit", limit),
		slog.Int("offset", offset),
	)

	allKeys, err := c.jobKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("error fetching jobs: %w", err)
	}

	// Pass 1: Light. Key names only, no kv.Get()
	orderedJobIDs, jobStatuses := computeStatusFromKeyNames(allKeys)
	if writes || keep != nil {
		orderedJobIDs = c.keepJobs(ctx, orderedJobIDs, writes, keep)
	}

	// Compute status counts from key-name-derived statuses (free: no extra reads)
	statusCounts := zeroCounts()
	for _, id := range orderedJobIDs {
		// Jobs with no status events are "submitted" but not in jobStatuses
		info, exists := jobStatuses[id]
		if !exists {
			info = lightJobInfo{Status: types.JobStatusSubmitted}
		}
		statusCounts[info.Status]++
	}

	// Filter + count (fast, no reads)
	var matchingIDs []string
	for _, id := range orderedJobIDs {
		if statusFilter != "" {
			info, exists := jobStatuses[id]
			if !exists {
				info = lightJobInfo{Status: types.JobStatusSubmitted}
			}
			if info.Status != statusFilter {
				continue
			}
		}
		matchingIDs = append(matchingIDs, id)
	}
	totalCount := len(matchingIDs)

	// Apply offset
	if offset >= len(matchingIDs) {
		return &ListJobsResult{
			Jobs:         []*job.QueuedJob{},
			TotalCount:   totalCount,
			StatusCounts: statusCounts,
		}, nil
	}
	matchingIDs = matchingIDs[offset:]

	// Apply limit
	if len(matchingIDs) > limit {
		matchingIDs = matchingIDs[:limit]
	}

	c.logger.Debug(
		"kv.keys",
		slog.Int("total_matching", totalCount),
		slog.Int("page_size", len(matchingIDs)),
		slog.Int("all_keys", len(allKeys)),
	)

	// Pass 2: Heavy. kv.Get() only for the page
	jobs := make([]*job.QueuedJob, 0, len(matchingIDs))
	for _, id := range matchingIDs {
		jobKey := "jobs." + id
		jobInfo, err := c.getJobStatusFromKeys(ctx, allKeys, jobKey, id)
		if err != nil {
			// The page shows each job that it counts: a job that cannot be
			// read is listed with its status from the key names and the
			// reason, so it can be seen and deleted.
			c.logger.Warn(
				"failed to read a job for the list",
				slog.String(keyJobID, id),
				slog.String("error", err.Error()),
			)
			jobInfo = unreadableJob(id, jobStatuses, err)
		}
		jobs = append(jobs, jobInfo)
	}

	return &ListJobsResult{
		Jobs:         jobs,
		TotalCount:   totalCount,
		StatusCounts: statusCounts,
	}, nil
}

// keepJobs is the IDs of ids whose job is on the modify queue, when writes
// is true, and has a target that a non-nil keep accepts, in the same order.
// A job that cannot be read is dropped.
func (c *Client) keepJobs(
	ctx context.Context,
	ids []string,
	writes bool,
	keep func(target string) bool,
) []string {
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, "jobs."+id)
		if err != nil {
			continue
		}
		jobData, err := c.jobRecord(id, entry.Value())
		if err != nil {
			continue
		}
		if writes {
			// A job on no queue is not a write.
			if queue, err := queueOf(getStringField(jobData, keySubject)); err != nil ||
				queue != types.JobTypeModify {
				continue
			}
		}
		if keep == nil || keep(getStringField(jobData, keyTarget)) {
			kept = append(kept, id)
		}
	}

	return kept
}

// getJobStatusFromKeys builds a QueuedJob using pre-fetched keys (no inner kv.Keys() call).
func (c *Client) getJobStatusFromKeys(
	ctx context.Context,
	allKeys []string,
	jobKey string,
	jobID string,
) (*job.QueuedJob, error) {
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, jobKey)
	if err != nil {
		return nil, readError("job", jobID, err)
	}

	jobData, err := c.jobRecord(jobID, entry.Value())
	if err != nil {
		return nil, err
	}

	computedStatus := c.computeStatusFromEvents(ctx, allKeys, jobID)
	responses, _ := c.getJobResponses(ctx, allKeys, jobID, getStringField(jobData, keySubject))

	queuedJob := &job.QueuedJob{
		ID:          jobID,
		Status:      computedStatus.Status,
		Created:     getStringField(jobData, keyCreated),
		Subject:     getStringField(jobData, keySubject),
		Target:      getStringField(jobData, keyTarget),
		Hostname:    computedStatus.Hostname,
		Error:       computedStatus.Error,
		UpdatedAt:   computedStatus.UpdatedAt,
		AgentStates: computedStatus.AgentStates,
		Timeline:    computedStatus.Timeline,
		Responses:   responses,
	}

	if operation, ok := jobData[keyOperation].(map[string]interface{}); ok {
		queuedJob.Operation = operation
	}
	countHosts(queuedJob, jobData)

	if len(responses) == 1 {
		for _, resp := range responses {
			queuedJob.Result = resp.Data
			break
		}
	}

	return queuedJob, nil
}

// countHosts sets the hosts that qj expects and the hosts that are done,
// from data, its definition, and its agent states. A target of one host or
// _any expects one host, and a broadcast with no expected expects the hosts
// that have a state. A host is done at a final status: rank 4, failed, or
// more. A host that the controller stopped waiting for is not done.
func countHosts(
	qj *job.QueuedJob,
	data map[string]interface{},
) {
	for _, st := range qj.AgentStates {
		if job.StatusPriority[st.Status] >= job.StatusPriority[types.AgentJobStatusFailed] {
			qj.HostsDone++
		}
	}
	expected, _ := data[keyExpected].([]interface{})
	switch {
	case !job.IsBroadcastTarget(qj.Target):
		qj.HostsExpected = 1
	case len(expected) > 0:
		qj.HostsExpected = len(expected)
	default:
		qj.HostsExpected = len(qj.AgentStates)
	}
}

// getStringField safely extracts a string field from a map.
func getStringField(
	data map[string]interface{},
	field string,
) string {
	if value, ok := data[field].(string); ok {
		return value
	}
	return ""
}

// computeStatusFromEvents computes the current job status from status events
func (c *Client) computeStatusFromEvents(
	ctx context.Context,
	eventKeys []string,
	jobID string,
) computedJobStatus {
	result := computedJobStatus{
		Status:      types.JobStatusSubmitted, // Default if no events
		AgentStates: make(map[string]job.AgentState),
		Timeline:    []job.TimelineEvent{},
	}

	// Filter keys to only status events for this job
	statusPrefix := "status." + jobID + "."
	var relevantKeys []string
	for _, key := range eventKeys {
		if strings.HasPrefix(key, statusPrefix) {
			relevantKeys = append(relevantKeys, key)
		}
	}

	// If no events, return default
	if len(relevantKeys) == 0 {
		return result
	}

	// Track status by agent. Events are processed in alphabetical key
	// order (e.g., "completed" before "started") so we use priority to
	// ensure only higher-priority events overwrite lower ones.
	agentStates := make(map[string]types.AgentJobStatus)
	agentStartTimes := make(map[string]time.Time)
	agentEndTimes := make(map[string]time.Time)
	agentErrors := make(map[string]string)
	var latestEvent time.Time
	var latestError string
	var timeline []job.TimelineEvent

	// Process each event
	for _, key := range relevantKeys {
		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
		if err != nil {
			continue
		}

		var event map[string]interface{}
		if err := json.Unmarshal(entry.Value(), &event); err != nil {
			continue
		}

		hostname := getStringField(event, keyHostname)
		eventType := types.AgentJobStatus(getStringField(event, keyEvent))
		timestamp := getStringField(event, keyTimestamp)

		// Parse timestamp (supports both RFC3339 and RFC3339Nano)
		t, timestampErr := time.Parse(time.RFC3339Nano, timestamp)
		if timestampErr != nil {
			continue
		}

		// Add to timeline
		timelineEvent := job.TimelineEvent{
			Timestamp: t,
			Event:     string(eventType),
			Hostname:  hostname,
		}

		// Set message based on event type
		switch eventType {
		case types.AgentJobStatusSubmitted:
			timelineEvent.Message = "Job submitted to queue"
		case types.AgentJobStatusAcknowledged:
			timelineEvent.Message = fmt.Sprintf("Job acknowledged by agent %s", hostname)
		case types.AgentJobStatusStarted:
			timelineEvent.Message = fmt.Sprintf("Job processing started on %s", hostname)
		case types.AgentJobStatusCompleted:
			timelineEvent.Message = fmt.Sprintf("Job completed successfully on %s", hostname)
		case types.AgentJobStatusSkipped:
			timelineEvent.Message = fmt.Sprintf(
				"Job skipped on %s (unsupported OS family)",
				hostname,
			)
			if data, ok := event[keyData].(map[string]interface{}); ok {
				if errMsg, ok := data["error"].(string); ok {
					timelineEvent.Error = errMsg
					agentErrors[hostname] = errMsg
					latestError = errMsg
				}
			}
		case types.AgentJobStatusFailed, types.AgentJobStatusNotFound:
			timelineEvent.Message = fmt.Sprintf("Job failed on %s", hostname)
			if eventType == types.AgentJobStatusNotFound {
				timelineEvent.Message = fmt.Sprintf("Not found on %s", hostname)
			}
			if data, ok := event[keyData].(map[string]interface{}); ok {
				if errMsg, ok := data["error"].(string); ok {
					timelineEvent.Error = errMsg
					agentErrors[hostname] = errMsg
					latestError = errMsg
				}
			}
		case types.AgentJobStatusRetried:
			if data, ok := event[keyData].(map[string]interface{}); ok {
				if newJobID, ok := data["new_job_id"].(string); ok {
					timelineEvent.Message = fmt.Sprintf("Job retried as %s", newJobID)
				}
			}
			if timelineEvent.Message == "" {
				timelineEvent.Message = "Job retried"
			}
		}

		timeline = append(timeline, timelineEvent)

		// Track agent state. Only upgrade to higher-priority events.
		if hostname != "" && hostname != apiHost {
			cur, exists := agentStates[hostname]
			if !exists || job.StatusPriority[eventType] > job.StatusPriority[cur] {
				agentStates[hostname] = eventType
			}

			// Track first start time for duration calculation
			if eventType == types.AgentJobStatusStarted {
				if _, exists := agentStartTimes[hostname]; !exists {
					agentStartTimes[hostname] = t
				}
			}

			// Track last end time for duration calculation
			if eventType == types.AgentJobStatusCompleted ||
				eventType == types.AgentJobStatusFailed ||
				eventType == types.AgentJobStatusNotFound {
				agentEndTimes[hostname] = t
				result.Hostname = hostname
			}
		}

		// Track latest timestamp
		if t.After(latestEvent) {
			latestEvent = t
			result.UpdatedAt = timestamp
		}
	}

	// Sort timeline by timestamp.
	sort.SliceStable(timeline, func(i, j int) bool {
		return timeline[i].Timestamp.Before(timeline[j].Timestamp)
	})
	result.Timeline = timeline

	// Build agent states with detailed information
	for hostname, state := range agentStates {
		agentState := job.AgentState{
			Status: state,
		}

		// Add error if agent failed
		if errorMsg, hasError := agentErrors[hostname]; hasError {
			agentState.Error = errorMsg
		}

		// Calculate duration from first start to last end
		if startTime, hasStart := agentStartTimes[hostname]; hasStart {
			agentState.StartTime = startTime

			if endTime, hasEnd := agentEndTimes[hostname]; hasEnd {
				agentState.EndTime = endTime
				duration := endTime.Sub(startTime)
				agentState.Duration = duration.String()
			}
		}

		result.AgentStates[hostname] = agentState
	}

	result.Status = jobStatusOf(agentStates)
	switch result.Status {
	case types.JobStatusFailed, types.JobStatusSkipped, types.JobStatusNotFound:
		result.Error = latestError
	}

	return result
}

// RetryJob creates a new job using the same operation data as an existing job.
// The original job is preserved. A "retried" status event is written to the
// original job's timeline linking to the new job.
func (c *Client) retryJob(
	ctx context.Context,
	jobID string,
	targetHostname string,
) (*CreateJobResult, error) {
	// Read original job from KV
	jobKey := "jobs." + jobID
	c.logger.Debug(
		"kv.get",
		slog.String("key", jobKey),
		slog.String(keyOperation, "retry_job"),
	)

	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, jobKey)
	if err != nil {
		return nil, readError("job", jobID, err)
	}

	jobData, err := c.jobRecord(jobID, entry.Value())
	if err != nil {
		return nil, err
	}

	// Extract operation data
	operationData, ok := jobData[keyOperation].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("job %s: %w", jobID, job.ErrNoOperationData)
	}
	// The secrets of a sealed job are sealed to its own job ID, and the
	// controller does not keep their values, so a new job cannot carry
	// them.
	if _, sealed := operationData["sealed_keys"]; sealed {
		return nil, fmt.Errorf("job %s: %w", jobID, job.ErrSealedJob)
	}
	// The new job goes to the queue of the old one, which its subject
	// names, not to a queue that the operation's name suggests.
	jobType, err := queueOf(getStringField(jobData, keySubject))
	if err != nil {
		return nil, fmt.Errorf("job %s: %w", jobID, err)
	}

	// Create new job with the same operation data
	result, err := c.CreateJob(ctx, jobType, operationData, targetHostname)
	if err != nil {
		return nil, fmt.Errorf("failed to create retry job: %w", err)
	}

	// Write "retried" status event on the original job's timeline
	retriedKey := fmt.Sprintf("status.%s.retried._api.%d", jobID, time.Now().UnixNano())
	retriedEvent := map[string]interface{}{
		keyJobID:     jobID,
		keyEvent:     types.AgentJobStatusRetried,
		keyHostname:  apiHost,
		keyTimestamp: time.Now().Format(time.RFC3339Nano),
		keyUnixNano:  time.Now().UnixNano(),
		keyData: map[string]interface{}{
			"new_job_id":      result.JobID,
			"target_hostname": targetHostname,
		},
	}
	//nolint:errcheck // an event of strings and a time always marshals
	retriedEventJSON, _ := json.Marshal(retriedEvent)
	if _, err := c.natsClient.KVPut(ctx, c.jobsBucket, retriedKey, retriedEventJSON); err != nil {
		c.logger.Error(
			"failed to write retried event",
			slog.String("error", err.Error()),
		)
	}

	c.logger.Debug(
		"job retried successfully",
		slog.String("original_job_id", jobID),
		slog.String("new_job_id", result.JobID),
		slog.String("target_hostname", targetHostname),
	)

	return result, nil
}

// deleteJob deletes a job from the KV store by its ID, with its status
// events and its responses.
func (c *Client) deleteJob(
	ctx context.Context,
	jobID string,
) error {
	jobKey := "jobs." + jobID
	c.logger.Debug(
		"kv.delete",
		slog.String("key", jobKey),
	)
	_, err := c.natsClient.KVGet(ctx, c.jobsBucket, jobKey)
	if err != nil {
		return readError("job", jobID, err)
	}

	if err := c.natsClient.KVDelete(ctx, c.jobsBucket, jobKey); err != nil {
		return fmt.Errorf("failed to delete job: %w", err)
	}

	// The job's events and answers go with it, so no count or read finds
	// them after the job is gone.
	keys, err := c.natsClient.KVKeys(
		ctx,
		c.jobsBucket,
		"status."+jobID+".>",
		"responses."+jobID+".>",
	)
	if err != nil {
		return fmt.Errorf("failed to list the events of job %s: %w", jobID, err)
	}
	for _, key := range keys {
		if err := c.natsClient.KVDelete(ctx, c.jobsBucket, key); err != nil {
			return fmt.Errorf("failed to delete %s: %w", key, err)
		}
	}

	return nil
}

// computeStatusFromKeyNames derives job statuses from KV key names only, with
// no kv.Get() calls. It returns ordered job IDs (newest-first from "jobs.*" keys)
// and a map of per-job status, by jobStatusOf as computeStatusFromEvents
// gives it, but parsed entirely from key names.
//
// Key format: status.<jobID>.<event>.<hostname>.<timestamp>
func computeStatusFromKeyNames(
	keys []string,
) ([]string, map[string]lightJobInfo) {
	// Extract job IDs from jobs.* keys
	var orderedJobIDs []string
	for _, key := range keys {
		if strings.HasPrefix(key, "jobs.") {
			jobID := strings.TrimPrefix(key, "jobs.")
			if jobID != "" {
				orderedJobIDs = append(orderedJobIDs, jobID)
			}
		}
	}

	// Reverse for newest-first (KV insertion order is chronological)
	for i, j := 0, len(orderedJobIDs)-1; i < j; i, j = i+1, j-1 {
		orderedJobIDs[i], orderedJobIDs[j] = orderedJobIDs[j], orderedJobIDs[i]
	}

	// Parse status keys and track highest-priority event per (jobID, hostname)
	// agentStates[jobID][hostname] = highest-priority event
	agentStates := make(map[string]map[string]types.AgentJobStatus)

	for _, key := range keys {
		if !strings.HasPrefix(key, "status.") {
			continue
		}
		parts := strings.SplitN(key, ".", 5)
		if len(parts) < 4 {
			continue
		}
		jobID := parts[1]
		event := types.AgentJobStatus(parts[2])
		hostname := parts[3]

		if _, exists := agentStates[jobID]; !exists {
			agentStates[jobID] = make(map[string]types.AgentJobStatus)
		}

		cur, exists := agentStates[jobID][hostname]
		if !exists || job.StatusPriority[event] > job.StatusPriority[cur] {
			agentStates[jobID][hostname] = event
		}
	}

	// Compute overall status per job using multi-agent logic
	jobStatuses := make(map[string]lightJobInfo, len(agentStates))

	for jobID, agents := range agentStates {
		jobStatuses[jobID] = lightJobInfo{Status: jobStatusOf(agents)}
	}

	return orderedJobIDs, jobStatuses
}

// zeroCounts is a count of 0 for each status of a job, so that a count with
// no job is in the answer.
func zeroCounts() map[types.JobStatus]int {
	counts := map[types.JobStatus]int{}
	for _, s := range types.JobStatus("").Values() {
		counts[s] = 0
	}

	return counts
}

// jobStatusOf is the status of a job from the status of each of its hosts,
// by hostname. The host _api, whose events are the controller's, does not
// count. The first rule that matches gives the status:
//
//   - no host has an event: submitted
//   - one or more acknowledged or started: processing
//   - one or more failed or refused, and one or more completed:
//     partial_failure
//   - one or more pending: processing, as the confirm or the rescue can
//     still change its result
//   - one or more failed or refused: failed
//   - one or more completed, and the rest skipped or not_found: completed
//   - one or more not_found, and the rest skipped: not_found
//   - each skipped: skipped
func jobStatusOf(
	hosts map[string]types.AgentJobStatus,
) types.JobStatus {
	n := map[types.AgentJobStatus]int{}
	total := 0
	for host, s := range hosts {
		if host == apiHost {
			continue
		}
		n[s]++
		total++
	}
	completed := n[types.AgentJobStatusCompleted] + n[types.AgentJobStatusRetried]
	failed := n[types.AgentJobStatusFailed] + n[types.AgentJobStatusRefused]

	switch {
	case total == 0:
		return types.JobStatusSubmitted
	case n[types.AgentJobStatusAcknowledged]+n[types.AgentJobStatusStarted] > 0:
		return types.JobStatusProcessing
	case failed > 0 && completed > 0:
		return types.JobStatusPartialFailure
	case n[types.AgentJobStatusPending] > 0:
		return types.JobStatusProcessing
	case failed > 0:
		return types.JobStatusFailed
	case completed > 0:
		return types.JobStatusCompleted
	case n[types.AgentJobStatusNotFound] > 0:
		return types.JobStatusNotFound
	case n[types.AgentJobStatusSkipped] > 0:
		return types.JobStatusSkipped
	default:
		return types.JobStatusSubmitted
	}
}

// getJobResponses is the final response of each host of a job on subject, by
// the hostname of the machine that signed it: the hostname in the key of a
// response is not signed. A host writes more than one response for a change
// that went pending: the pending one, then the final one after the confirm
// of the controller or after the rollback of the rescue. The final response
// keeps the steps of the pending one, with a step for the confirm or the
// rollback, so the chain of the job shows that the change was kept or rolled
// back. A response that does not verify against the stored key of the agent,
// or that is not of the job, is not reported. The refusal of each response
// that the admitted key did not sign is returned.
func (c *Client) getJobResponses(
	ctx context.Context,
	allKeys []string,
	jobID string,
	subject string,
) (map[string]job.Response, []*RefusedError) {
	type keyed struct {
		at       int64
		response job.Response
	}
	byHost := make(map[string][]keyed)
	var refusals []*RefusedError

	responsePrefix := "responses." + jobID + "."
	for _, key := range allKeys {
		if !strings.HasPrefix(key, responsePrefix) {
			continue
		}

		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
		if err != nil {
			continue
		}

		response, verifyErr := c.verifyResponse(ctx, jobID, subject, entry.Value())
		var refusal *RefusedError
		if errors.As(verifyErr, &refusal) {
			refusals = append(refusals, refusal)
		}
		if verifyErr != nil {
			continue
		}

		// The key is responses.{job-id}.{hostname}.{unix nanoseconds}.
		var at int64
		if keyParts := strings.Split(key, "."); len(keyParts) >= 4 {
			//nolint:errcheck // a key that osapi writes has the time there
			at, _ = strconv.ParseInt(keyParts[3], 10, 64)
		}
		byHost[response.Hostname] = append(byHost[response.Hostname], keyed{at, *response})
	}

	responses := make(map[string]job.Response, len(byHost))
	for hostname, list := range byHost {
		slices.SortStableFunc(list, func(a, b keyed) int { return cmp.Compare(a.at, b.at) })
		final := list[len(list)-1].response
		for i := len(list) - 2; i >= 0; i-- {
			if list[i].response.Status == types.AgentJobStatusPending {
				final.Steps = settledSteps(list[i].response.Steps, final)

				break
			}
		}
		responses[hostname] = final
	}

	return responses, refusals
}

// refuseOnce records each refusal as the wait does, for a host that has no
// refused event in statusKeys, and says whether it recorded one.
func (c *Client) refuseOnce(
	ctx context.Context,
	jobID string,
	refusals []*RefusedError,
	statusKeys []string,
) bool {
	recorded := map[string]bool{}
	for _, r := range refusals {
		prefix := fmt.Sprintf("status.%s.%s.%s.",
			jobID, types.AgentJobStatusRefused, sanitizeKeyForNATS(r.Hostname))
		if recorded[prefix] ||
			slices.ContainsFunc(
				statusKeys,
				func(k string) bool { return strings.HasPrefix(k, prefix) },
			) {
			continue
		}
		if _, ok := c.refused(ctx, jobID, r); ok {
			recorded[prefix] = true
		}
	}

	return len(recorded) > 0
}

// settledSteps are the steps of the final response of a change that went
// pending: the steps of the pending response, when the final one has none,
// and a step for how the change ended. The confirm step has the changed of
// the final response. A final response that is pending
// too, such as one that the agent wrote again, gets no step.
func settledSteps(
	pending []types.Step,
	final job.Response,
) []types.Step {
	steps := final.Steps
	if len(steps) == 0 {
		steps = slices.Clone(pending)
	}
	switch {
	case final.Status == types.AgentJobStatusCompleted:
		// A repeat of a pending change ends with changed: false, as its
		// confirm kept a change that the repeat did not make.
		steps = append(steps, types.Step{
			Behavior: job.PendingCategory, Method: job.PendingConfirm, Changed: final.Changed,
		})
	case final.Status == types.AgentJobStatusFailed && final.ErrorCode == job.ErrorCodeRolledBack:
		steps = append(steps, types.Step{
			Behavior: job.PendingCategory, Method: "rollback", Error: final.Error,
		})
	}

	return steps
}

// jobRecord is the stored record of a job. The controller writes the
// record inside a signed envelope, so the record is the envelope's
// payload, its signature checked with the controller's key. The record is
// the one of the job jobID only when its signed ID is jobID: the key of a
// record is not signed. A job client with no signer refuses each record.
func (c *Client) jobRecord(
	jobID string,
	value []byte,
) (map[string]interface{}, error) {
	if c.pkiSigner == nil {
		return nil, fmt.Errorf("failed to verify job data: %w", ErrNoSigner)
	}
	payload, err := unwrapStoredEnvelope(value, c.pkiSigner.StoredRecordKeys())
	if err != nil {
		return nil, fmt.Errorf("failed to verify job data: %w", err)
	}
	value = payload

	var jobData map[string]interface{}
	if err := json.Unmarshal(value, &jobData); err != nil {
		return nil, fmt.Errorf("failed to parse job data: %w", err)
	}
	if id := getStringField(jobData, "id"); id != jobID {
		return nil, fmt.Errorf("%w: signed id %q, job %q", ErrRecordNotForJob, id, jobID)
	}

	return jobData, nil
}

// GetQueueSummary returns the counts of the queue, in a job.summary span.
func (c *Client) GetQueueSummary(
	ctx context.Context,
) (*job.QueueStats, error) {
	ctx, span := opspan.Start(ctx, tracerName, "job.summary")
	stats, err := c.queueSummary(ctx)

	return stats, opspan.End(span, err)
}

// GetJobStatus returns one job and its computed status, in a job.get span.
func (c *Client) GetJobStatus(
	ctx context.Context,
	jobID string,
) (*job.QueuedJob, error) {
	ctx, span := opspan.Start(ctx, tracerName, "job.get", attribute.String("job.id", jobID))
	qj, err := c.jobStatus(ctx, jobID)

	return qj, opspan.End(span, err)
}

// ListJobs returns a page of jobs, in a job.list span that records how many
// jobs the page has. writes drops each job that is not on the modify queue,
// and a non-nil keep drops each job whose target it rejects, before the jobs
// are counted and paged.
func (c *Client) ListJobs(
	ctx context.Context,
	statusFilter types.JobStatus,
	writes bool,
	limit int,
	offset int,
	keep func(target string) bool,
) (*ListJobsResult, error) {
	ctx, span := opspan.Start(ctx, tracerName, "job.list",
		attribute.String("job.status_filter", string(statusFilter)),
		attribute.Bool("job.writes", writes),
	)
	result, err := c.listJobs(ctx, statusFilter, writes, limit, offset, keep)
	if err == nil {
		span.SetAttributes(attribute.Int("job.count", len(result.Jobs)))
	}

	return result, opspan.End(span, err)
}

// RetryJob creates a job with the operation of another, in a job.retry span.
func (c *Client) RetryJob(
	ctx context.Context,
	jobID string,
	targetHostname string,
) (*CreateJobResult, error) {
	ctx, span := opspan.Start(ctx, tracerName, "job.retry", attribute.String("job.id", jobID))
	result, err := c.retryJob(ctx, jobID, targetHostname)

	return result, opspan.End(span, err)
}

// DeleteJob deletes a job and its events, in a job.delete span.
func (c *Client) DeleteJob(
	ctx context.Context,
	jobID string,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "job.delete", attribute.String("job.id", jobID))

	return opspan.End(span, c.deleteJob(ctx, jobID))
}

// unreadableJob is the entry of a job that the list counts but cannot
// read: its ID, its status from the key names, and why it cannot be read.
func unreadableJob(
	id string,
	statuses map[string]lightJobInfo,
	err error,
) *job.QueuedJob {
	status := types.JobStatusSubmitted
	if info, ok := statuses[id]; ok {
		status = info.Status
	}

	return &job.QueuedJob{
		ID:     id,
		Status: status,
		Error:  "the job's record cannot be read: " + err.Error(),
	}
}

// queueOf is the job type of the queue that subject is on.
func queueOf(
	subject string,
) (types.JobType, error) {
	switch {
	case strings.HasPrefix(subject, job.JobsQueryPrefix+"."):
		return types.JobTypeQuery, nil
	case strings.HasPrefix(subject, job.JobsModifyPrefix+"."):
		return types.JobTypeModify, nil
	default:
		return "", fmt.Errorf("%q: %w", subject, job.ErrUnknownQueue)
	}
}
