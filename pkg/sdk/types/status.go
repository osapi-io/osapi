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

package types

import "slices"

// JobStatus is the status of a job: what the controller computes from the
// status events of each agent that the job went to. It is one of Values.
type JobStatus string

// The statuses of a job.
const (
	// JobStatusSubmitted is a job in the queue that no agent has taken.
	JobStatusSubmitted JobStatus = "submitted"
	// JobStatusProcessing is a job that an agent acknowledged or started.
	JobStatusProcessing JobStatus = "processing"
	// JobStatusCompleted is a job that one or more agents completed, and each
	// other agent skipped or did not find the item that it reads.
	JobStatusCompleted JobStatus = "completed"
	// JobStatusFailed is a job that failed on one or more agents and
	// completed on none.
	JobStatusFailed JobStatus = "failed"
	// JobStatusPartialFailure is a job that completed on some agents and
	// failed on others.
	JobStatusPartialFailure JobStatus = "partial_failure"
	// JobStatusSkipped is a job that each agent skipped, because the
	// operation is not supported on its OS family.
	JobStatusSkipped JobStatus = "skipped"
	// JobStatusNotFound is a read that found no item on one or more agents,
	// and that each other agent skipped. It is an answer, not a failure: the
	// hosts do not have the item.
	JobStatusNotFound JobStatus = "not_found"
)

// Values are the statuses of a job, in the order of their life.
func (JobStatus) Values() []JobStatus {
	return []JobStatus{
		JobStatusSubmitted,
		JobStatusProcessing,
		JobStatusCompleted,
		JobStatusFailed,
		JobStatusPartialFailure,
		JobStatusSkipped,
		JobStatusNotFound,
	}
}

// Valid is whether s is one of Values.
func (s JobStatus) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// AgentJobStatus is the status of a job on one host: the event that a
// status key of the job records, the state of an agent, and the status of an
// agent's response. The controller records submitted and retried for the
// host _api, and an agent records the others. It is one of Values.
type AgentJobStatus string

// The statuses of a job on a host.
const (
	// AgentJobStatusSubmitted is the event of the controller that put the
	// job in the queue.
	AgentJobStatusSubmitted AgentJobStatus = "submitted"
	// AgentJobStatusAcknowledged is an agent that received the job.
	AgentJobStatusAcknowledged AgentJobStatus = "acknowledged"
	// AgentJobStatusStarted is an agent that started the operation.
	AgentJobStatusStarted AgentJobStatus = "started"
	// AgentJobStatusCompleted is an agent that completed the operation.
	AgentJobStatusCompleted AgentJobStatus = "completed"
	// AgentJobStatusFailed is an agent on which the operation failed.
	AgentJobStatusFailed AgentJobStatus = "failed"
	// AgentJobStatusPending is a change that can cut the host off, which ran
	// and waits for the controller to confirm it. A confirm or the rescue on
	// the host writes the final result after it.
	AgentJobStatusPending AgentJobStatus = "pending"
	// AgentJobStatusSkipped is an agent that skipped the operation, because
	// it is not supported on the OS family of the host.
	AgentJobStatusSkipped AgentJobStatus = "skipped"
	// AgentJobStatusNotFound is an agent on which a read found no item: the
	// host does not have what the read names. It is an answer, not a
	// failure. A write or an action on an item that is not there is failed,
	// with the cause not_found.
	AgentJobStatusNotFound AgentJobStatus = "not_found"
	// AgentJobStatusRetried is the event of the controller that sent the
	// job again as a new job.
	AgentJobStatusRetried AgentJobStatus = "retried"
	// AgentJobStatusTimeout is a host whose agent did not answer in time.
	// The controller sets it on the response, and no event records it.
	// Distinct from failed, which means the operation ran and did not
	// succeed: a timeout says nothing about whether it ran.
	AgentJobStatusTimeout AgentJobStatus = "timeout"
	// AgentJobStatusRefused is a host whose result the controller refused,
	// because the agent's signature is not the admitted key's. Whatever the
	// agent reported for the job, the controller did not take its result
	// (osapi-io/osapi#1484).
	AgentJobStatusRefused AgentJobStatus = "refused"
)

// Values are the statuses of a job on a host, in the order of their life.
func (AgentJobStatus) Values() []AgentJobStatus {
	return []AgentJobStatus{
		AgentJobStatusSubmitted,
		AgentJobStatusAcknowledged,
		AgentJobStatusStarted,
		AgentJobStatusPending,
		AgentJobStatusCompleted,
		AgentJobStatusFailed,
		AgentJobStatusSkipped,
		AgentJobStatusNotFound,
		AgentJobStatusRetried,
		AgentJobStatusTimeout,
		AgentJobStatusRefused,
	}
}

// Valid is whether s is one of Values.
func (s AgentJobStatus) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// AgentState is the scheduling state of an agent, one of its Values.
type AgentState string

// The scheduling states of an agent.
const (
	// AgentReady indicates the agent is accepting and processing jobs.
	AgentReady AgentState = "Ready"
	// AgentDraining indicates the agent is finishing in-flight jobs
	// but not accepting new ones.
	AgentDraining AgentState = "Draining"
	// AgentCordoned indicates the agent is blocked from receiving
	// new jobs until manually uncordoned.
	AgentCordoned AgentState = "Cordoned"
	// AgentPending indicates the agent is awaiting PKI enrollment
	// acceptance and will not process jobs until accepted.
	AgentPending AgentState = "Pending"
	// AgentRefused indicates the controller refuses each result that the
	// agent signs, because its keys are not the keys that the controller
	// admitted. The KeyMismatch condition says which.
	AgentRefused AgentState = "Refused"
)

// ConditionType is a node or process condition that the agent evaluates,
// one of its Values.
type ConditionType string

// The conditions that an agent evaluates.
const (
	ConditionMemoryPressure ConditionType = "MemoryPressure"
	ConditionHighLoad       ConditionType = "HighLoad"
	ConditionDiskPressure   ConditionType = "DiskPressure"
	// ConditionDrainStuck is set when a drain's consumers have not stopped
	// within the agent's limit, so the agent cannot reach Cordoned.
	ConditionDrainStuck ConditionType = "DrainStuck"
	// ConditionConsumersUnavailable is set while a job consumer of the
	// agent cannot be created or bound, so the agent does not get all of
	// its jobs.
	ConditionConsumersUnavailable ConditionType = "ConsumersUnavailable"
	// ConditionProcessMemoryPressure is set while the RSS of the osapi
	// process is over its limit.
	ConditionProcessMemoryPressure ConditionType = "ProcessMemoryPressure"
	// ConditionProcessHighCPU is set while the CPU use of the osapi process
	// is over its limit.
	ConditionProcessHighCPU ConditionType = "ProcessHighCPU"
	// ConditionKeyMismatch is set by the controller, not the agent, when the
	// agent's keys are not the keys that it admitted: the controller refuses
	// each result that the agent signs (osapi-io/osapi#1484).
	ConditionKeyMismatch ConditionType = "KeyMismatch"
	// ConditionFactsIncomplete is set while the last facts of the agent do
	// not have the full fact of a gohai extension: one that failed, is
	// partial or is over 64 KiB. Its reason names each one with its status.
	ConditionFactsIncomplete ConditionType = "FactsIncomplete"
	// ConditionAuditSinkBehind is set by the controller, not the agent,
	// while a sink of the audit log has controller.audit.behind entries or
	// more that it did not get. Its reason names each such sink.
	ConditionAuditSinkBehind ConditionType = "AuditSinkBehind"
	// ConditionLimitsDiffer is set while systemd does not apply a resource
	// limit of a unit of osapi as the config sets it: systemctl show read
	// another value back, or the host has no controller for it, or no
	// systemd. Its reason names each directive.
	ConditionLimitsDiffer ConditionType = "LimitsDiffer"
	// ConditionAuditBehind is set by the controller, not the agent, while
	// the entry of a request that changed something waits for the audit log,
	// or while the last write to the audit log failed. While an entry waits,
	// the controller refuses each request that changes something.
	ConditionAuditBehind ConditionType = "AuditBehind"
	// ConditionVaultUnreachable is set by the controller, not the agent,
	// while a vault of controller.secrets.vaults does not answer the read of
	// its health within controller.secrets.timeout. Its reason names each
	// such vault.
	ConditionVaultUnreachable ConditionType = "VaultUnreachable"
	// ConditionLimitsNear is set while a component is near a cap of its
	// unit: the RSS of its process is near_percent or more of MemoryHigh or
	// MemoryMax, or, for the agent, a pressure of the host is
	// agent.conditions.pressure_threshold or more. Its reason names each cap
	// and each pressure, with the numbers.
	ConditionLimitsNear ConditionType = "LimitsNear"
	// ConditionRevocationsNear is set by the controller, not the agent,
	// while the account of osapi in NATS operator mode, with the revocations
	// of the NATS users of the agents, is 80 percent or more of the largest
	// JWT that NATS takes. A revocation stays until the last JWT that it
	// refuses expires. Its reason gives the count and the size.
	ConditionRevocationsNear ConditionType = "RevocationsNear"
)

// Values are each scheduling state of an agent.
func (AgentState) Values() []AgentState {
	return []AgentState{AgentReady, AgentDraining, AgentCordoned, AgentPending, AgentRefused}
}

// Valid is whether s is one of Values.
func (s AgentState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// Values are each condition that an agent evaluates.
func (ConditionType) Values() []ConditionType {
	return []ConditionType{
		ConditionMemoryPressure, ConditionHighLoad, ConditionDiskPressure,
		ConditionDrainStuck, ConditionConsumersUnavailable,
		ConditionProcessMemoryPressure, ConditionProcessHighCPU, ConditionKeyMismatch,
		ConditionFactsIncomplete, ConditionAuditSinkBehind, ConditionLimitsDiffer,
		ConditionAuditBehind,
		ConditionVaultUnreachable,
		ConditionLimitsNear,
		ConditionRevocationsNear,
	}
}

// Valid is whether c is one of Values.
func (c ConditionType) Valid() bool {
	return slices.Contains(c.Values(), c)
}
