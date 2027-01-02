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

package job

import (
	"context"
	"encoding/json"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/provider/node/disk"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	"github.com/osapi-io/osapi/internal/provider/node/memory"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// CategoryBehavior is the job category every registered behavior runs under.
// Its operation is "<behavior>.<method>", such as "sysctl.get".
const CategoryBehavior = "behavior"

// PendingCategory is the job category of the controller's confirm of a
// pending change, which the agent runs.
const PendingCategory = "pending"

// PendingConfirm is the operation of PendingCategory that confirms the
// pending change of a job.
const PendingConfirm = "confirm"

// StatusPriority is the rank of each status event of a host, which the
// controller uses to compute the state of the host from append-only events.
// A higher rank takes precedence: a completed event (4) is never
// overwritten by a started event (2) that sorts later in KV.
var StatusPriority = map[types.AgentJobStatus]int{
	types.AgentJobStatusSubmitted:    0,
	types.AgentJobStatusAcknowledged: 1,
	types.AgentJobStatusStarted:      2,
	// A pending change ranks under its final result, which a confirm or
	// the rescue writes after it.
	types.AgentJobStatusPending: 3,
	types.AgentJobStatusFailed:  4,
	types.AgentJobStatusSkipped: 4,
	// A read that found no item is final, as a failure and a skip are.
	types.AgentJobStatusNotFound:  4,
	types.AgentJobStatusCompleted: 5,
	types.AgentJobStatusRetried:   5,
	// The controller's refusal of the result outranks what the agent said.
	types.AgentJobStatusRefused: 6,
}

// SignedEnvelope wraps a job or response payload with a signature of the suite of its key.
type SignedEnvelope struct {
	// Payload is the raw JSON payload (job data or response data).
	Payload []byte `json:"payload"`
	// Signature is the signature of the payload.
	Signature []byte `json:"signature"`
	// Fingerprint is the SHA256 fingerprint of the signer's public key.
	Fingerprint string `json:"fingerprint"`
	// MachineID identifies the signer so a verifier can find the key to
	// check the signature against. It is self-reported and therefore only
	// an index: it selects which stored record to verify against, and a
	// signature that does not match that record's key is rejected. Empty
	// for controller-signed payloads, which agents verify against the
	// controller key they were given at enrollment.
	MachineID string `json:"machine_id,omitempty"`
}

// Request represents a request to perform a job operation.
type Request struct {
	// JobID is a unique identifier for this job.
	JobID string `json:"job_id"`
	// Type specifies whether this is a query or modify operation.
	Type types.JobType `json:"type"`
	// Category specifies the operation category (node, network, etc.).
	Category string `json:"category"`
	// Operation specifies the specific operation to perform.
	Operation OperationType `json:"operation"`
	// Data contains operation-specific parameters as raw JSON.
	Data json.RawMessage `json:"data,omitempty"`
	// SealedKeys is the job key, sealed to each target agent, by machine
	// ID, when Data has sealed secrets. Empty when it has none. Each starts
	// with its suite ID and its own encapsulation.
	SealedKeys map[string]string `json:"sealed_keys,omitempty"`
	// RequestedBy is the subject of the API token that made the job, such
	// as ops@example.com, or empty for a job of the controller. The agent
	// sends it to the root broker, which records it.
	RequestedBy string `json:"requested_by,omitempty"`
	// Match and Limit are the cut of a list on each host: the items whose
	// name matches the pattern Match, then the first Limit of them. Empty
	// and zero for a job that is not a list.
	Match string `json:"match,omitempty"`
	Limit int    `json:"limit,omitempty"`
	// Timestamp indicates when the request was created.
	Timestamp time.Time `json:"timestamp"`
}

// Response represents the response from a job operation.
type Response struct {
	// JobID matches the original job ID.
	JobID string `json:"job_id"`
	// Status is how the job ended on the host.
	Status types.AgentJobStatus `json:"status"`
	// Data contains the operation results as raw JSON.
	Data json.RawMessage `json:"data,omitempty"`
	// Error contains error information if the job failed.
	Error string `json:"error,omitempty"`
	// ErrorCode names the cause of the failure, so the controller can answer
	// differently without reading the message. Empty when the failure has no
	// cause the API distinguishes.
	ErrorCode ErrorCode `json:"error_code,omitempty"`
	// Changed indicates whether the operation modified system state.
	// Nil for query operations; set for mutation operations.
	Changed *bool `json:"changed,omitempty"`
	// Truncated is true when the host cut a list at the limit of the
	// request, and had more items that matched.
	Truncated bool `json:"truncated,omitempty"`
	// Steps are the calls of other behaviors that the job's method made on
	// the host, also when one failed. Empty for a method that calls none.
	Steps []types.Step `json:"steps,omitempty"`
	// Hostname identifies which agent processed this job.
	Hostname string `json:"hostname"`
	// Timestamp indicates when the response was created.
	Timestamp time.Time `json:"timestamp"`
	// MachineID is the machine whose stored key verified the response. The
	// controller sets it after verification; the payload cannot.
	MachineID string `json:"-"`
}

// Operation type definitions for hierarchical job routing
// These support the new dot-notation format used by the jobs CLI

// OperationType is the operation of a job, in dot notation, such as
// behavior.dns.update.
type OperationType = string

// Operation represents an operation in the new hierarchical format
type Operation struct {
	// Type specifies the type of operation using hierarchical format
	// (e.g., "node.hostname.get", "network.dns.update")
	Type OperationType `json:"type"`
	// Data contains the operation-specific data as raw JSON
	Data json.RawMessage `json:"data"`
}

// QueuedJob represents a job stored in the KV queue with metadata
type QueuedJob struct {
	// ID is the unique identifier for this job
	ID string `json:"id"`
	// Status is the status of the job, computed from its status events.
	Status types.JobStatus `json:"status"`
	// Created is the timestamp when the job was created
	Created string `json:"created"`
	// Subject is the NATS subject for this job (optional)
	Subject string `json:"subject,omitempty"`
	// Target is the target the request gave, such as _all, a hostname or a
	// label, as the controller stored it with the job.
	Target string `json:"target,omitempty"`
	// Operation contains the actual work to be performed (stored as flexible JSON)
	Operation map[string]interface{} `json:"operation"`
	// StatusHistory tracks status transitions (optional)
	StatusHistory []interface{} `json:"status_history,omitempty"`
	// Result contains the output when the job is completed (optional)
	Result json.RawMessage `json:"result,omitempty"`
	// Changed indicates whether the operation modified system state.
	// Nil for query operations; set for mutation operations.
	Changed *bool `json:"changed,omitempty"`
	// Error contains error details if the job failed (optional)
	Error string `json:"error,omitempty"`
	// Hostname identifies which agent processed this job (optional)
	Hostname string `json:"hostname,omitempty"`
	// UpdatedAt is the timestamp when the job was last updated (optional)
	UpdatedAt string `json:"updated_at,omitempty"`
	// AgentStates contains detailed state for each agent that processed this job
	AgentStates map[string]AgentState `json:"agent_states,omitempty"`
	// Timeline contains the chronological sequence of events for this job
	Timeline []TimelineEvent `json:"timeline,omitempty"`
	// Responses contains the actual response data from each agent
	Responses map[string]Response `json:"responses,omitempty"`
	// HostsExpected is how many hosts the job expects: the length of the
	// expected of its definition, or 1 for one host or _any.
	HostsExpected int `json:"hosts_expected,omitempty"`
	// HostsDone is how many hosts of AgentStates have a final status.
	HostsDone int `json:"hosts_done,omitempty"`
}

// AgentState represents the state of a specific agent processing a job
type AgentState struct {
	Status    types.AgentJobStatus `json:"status"`
	Error     string               `json:"error,omitempty"`
	Duration  string               `json:"duration,omitempty"`
	StartTime time.Time            `json:"start_time,omitempty"`
	EndTime   time.Time            `json:"end_time,omitempty"`
}

// TimelineEvent represents a single event in the job timeline
type TimelineEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Event     string    `json:"event"`
	Actor     Actor     `json:"actor,omitzero"`
	Hostname  string    `json:"hostname"`
	Message   string    `json:"message"`
	Error     string    `json:"error,omitempty"`
	// MachineID is the machine ID of the key of the event, which
	// SanitizeHostname made: a reader of each timeline sets it.
	MachineID string `json:"-"`
}

// ComponentEvent is an event of the timeline of a controller or of a NATS
// server. The process writes it to the state bucket, as an agent writes its
// TimelineEvent, under ComponentEventKey.
type ComponentEvent struct {
	Timestamp time.Time `json:"timestamp"`
	// Component is controller or nats.
	Component string `json:"component"`
	Hostname  string `json:"hostname"`
	Event     string `json:"event"`
	Message   string `json:"message,omitempty"`
}

// Actor is who made an event of an agent's timeline: its kind and its name.
// The message of the event says only what happened.
type Actor struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// The kinds of an Actor. audit.Actor uses these values for the same actors.
const (
	// ActorUser is a request through the API, named by the subject of its
	// token.
	ActorUser = "user"
	// ActorJoinToken is a join token that admitted a machine, named by its
	// ID, which is not its secret.
	ActorJoinToken = "join-token"
	// ActorSystem is osapi itself, named by what acted: auto_admit,
	// delete_after or the controller.
	ActorSystem = "system"
	// ActorReconciler is a reconciler of the controller, named by its
	// principal, such as reconciler:cluster.
	ActorReconciler = "reconciler"
	// ActorAgent is a machine that reported a change itself, named by its
	// machine ID.
	ActorAgent = "agent"
)

// UserActor is the user of the request of ctx, named by the subject of its
// token.
func UserActor(
	ctx context.Context,
) Actor {
	return Actor{Kind: ActorUser, Name: authtoken.SubjectFrom(ctx)}
}

// actorKey is the context key of the actor that WithActor sets.
type actorKey struct{}

// WithActor is ctx whose jobs have the actor a, such as a reconciler, which
// sends a job with no token.
func WithActor(
	ctx context.Context,
	a Actor,
) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorOf is the actor of a job that ctx sends: the one that WithActor set,
// else the user of the token of the request, else the controller.
func ActorOf(
	ctx context.Context,
) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok {
		return a
	}
	if subject := authtoken.SubjectFrom(ctx); subject != "" {
		return Actor{Kind: ActorUser, Name: subject}
	}

	return Actor{Kind: ActorSystem, Name: "controller"}
}

// QueueStats represents statistics about the job queue.
type QueueStats struct {
	TotalJobs    int                     `json:"total_jobs"`
	StatusCounts map[types.JobStatus]int `json:"status_counts"`
	DLQCount     int                     `json:"dlq_count"`
}

// Operation data structures for specific operations

// NodeHostnameGetData represents data for hostname retrieval
type NodeHostnameGetData struct {
	// No additional data needed for hostname retrieval
}

// NodeShutdownData represents data for node shutdown/reboot operations
type NodeShutdownData struct {
	// Action specifies whether to reboot or shutdown the system
	Action string `json:"action"` // "reboot" or "shutdown"
	// DelaySeconds is an optional field to specify a delay in seconds before reboot/shutdown
	DelaySeconds int32 `json:"delay_seconds,omitempty"`
	// Message is an optional message to log or display before reboot/shutdown
	Message string `json:"message,omitempty"`
}

// FileState represents a deployed file's state in the file-state KV.
// Keyed by <hostname>.<sha256-of-path>.
type FileState struct {
	ObjectName   string            `json:"object_name"`
	Path         string            `json:"path"`
	SHA256       string            `json:"sha256"`
	Mode         string            `json:"mode,omitempty"`
	Owner        string            `json:"owner,omitempty"`
	Group        string            `json:"group,omitempty"`
	DeployedAt   string            `json:"deployed_at"`
	ContentType  types.ContentType `json:"content_type"`
	UndeployedAt string            `json:"undeployed_at,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// Condition represents a node condition evaluated agent-side.
type Condition struct {
	Type               types.ConditionType `json:"type"`
	Status             bool                `json:"status"`
	Reason             string              `json:"reason,omitempty"`
	LastTransitionTime time.Time           `json:"last_transition_time"`
}

// ProcessMetrics holds process-level resource usage.
type ProcessMetrics struct {
	// CPUPercent is the process CPU usage as a percentage.
	CPUPercent float64 `json:"cpu_percent"`
	// RSSBytes is the resident set size in bytes.
	RSSBytes int64 `json:"rss_bytes"`
	// Goroutines is the number of active goroutines.
	Goroutines int `json:"goroutines"`
}

// SubComponentInfo holds the status and optional address of a sub-component.
type SubComponentInfo struct {
	// Status is the sub-component status (e.g., "ok", "disabled").
	Status string `json:"status"`
	// Address is the optional network endpoint (e.g., "http://0.0.0.0:9090").
	Address string `json:"address,omitempty"`
	// URL is where a person opens the sub-component, from its url config key.
	// An agent of an older version sends none.
	URL string `json:"url,omitempty"`
	// Error is why the status is error, such as the loop that failed.
	Error string `json:"error,omitempty"`
}

// Loop is the state of one background loop of a process, which a reconciler
// of that process runs (internal/reconciler).
type Loop struct {
	// Name is the reconciler, such as agent-facts.
	Name string `json:"name"`
	// LastRun is when the last run ended, or zero before the first one.
	LastRun time.Time `json:"last_run,omitzero"`
	// LastErr is the error of the last run, or of the run that is past its
	// deadline, or "".
	LastErr string `json:"last_error,omitempty"`
	// Retries is the count of failures since the last success.
	Retries int `json:"retries,omitempty"`
}

// ProcessLoops are the loops of one agent or of one NATS server, as its
// registration reports them.
type ProcessLoops struct {
	// Process is agent or nats.
	Process string
	// Hostname is the host of the process.
	Hostname string
	// Loops are its loops, by name.
	Loops []Loop
}

// ComponentRegistration represents a non-agent component's heartbeat
// entry in the KV registry. Used by API server and NATS server.
type ComponentRegistration struct {
	// Type is the component type: "controller" or "nats".
	Type string `json:"type"`
	// Hostname is the hostname of the component.
	Hostname string `json:"hostname"`
	// MachineID is the machine ID of that host, which stays the same when the
	// host gets a new name. The cluster group compares it with the host of
	// NATS in the Cluster spec. It is empty for a host whose machine ID does
	// not read.
	MachineID string `json:"machine_id,omitempty"`
	// StartedAt is the timestamp when the component process started.
	StartedAt time.Time `json:"started_at"`
	// RegisteredAt is the timestamp of the last heartbeat.
	RegisteredAt time.Time `json:"registered_at"`
	// Process holds process-level resource usage.
	Process *ProcessMetrics `json:"process,omitempty"`
	// Conditions contains evaluated process conditions.
	Conditions []Condition `json:"conditions,omitempty"`
	// Version is the component binary version.
	Version string `json:"version,omitempty"`
	// SubComponents reports the status of internal services.
	SubComponents map[string]SubComponentInfo `json:"sub_components,omitempty"`
	// Crypto is the crypto of the component's process, which it reports at
	// its start.
	Crypto *cryptoreport.Report `json:"crypto,omitempty"`
	// NATS is the NATS server that the process is on, a report that the
	// heartbeat reads again at each write. It is not signed.
	NATS *natsconn.Connection `json:"nats,omitempty"`
	// Loops are the state of the loops of the NATS server. It is a report that
	// nothing signs. The loops of a controller are in the reconcile bucket.
	Loops []Loop `json:"loops,omitempty"`
	// Extensions are the extensions of the binary of a controller, each
	// kind, as osapi extension list gives them, with no status of the hash.
	Extensions []types.Extension `json:"extensions,omitempty"`
	// GohaiVersion is the version of gohai in the binary of a controller.
	GohaiVersion string `json:"gohai_version,omitempty"`
	// BinarySHA256 is the SHA-256 of the binary of a controller, which the
	// API looks up in the signatures of the fleet. It is not signed.
	BinarySHA256 string `json:"binary_sha256,omitempty"`
	// Limits are the resource limits of the unit of the component, as the
	// install read them back after the restart (ADR 0050).
	Limits []Limit `json:"limits,omitempty"`
}

// Limit is one resource directive of a unit of osapi, as the install wrote
// it and as systemctl show read it back after the restart (ADR 0050). The
// install writes the limits of each component in its state, in this shape,
// and the heartbeat of the component reads them.
type Limit struct {
	// Unit is the unit, such as osapi-nats.service or osapi-work.slice.
	Unit string `json:"unit"`
	// Directive is the resource directive of systemd, such as MemoryHigh.
	Directive string `json:"directive"`
	// Set is the value in the unit, such as 512M.
	Set string `json:"set"`
	// Read is the value that systemctl show read back, such as 536870912,
	// or empty when the systemd of the host does not have the directive.
	Read string `json:"read"`
	// Differs is why systemd does not apply the value as set, such as the
	// host has no memory controller, or empty when it applies it.
	Differs string `json:"differs,omitempty"`
}

// Cgroup are the cgroup facts of a host that the limits of osapi read
// (ADR 0050), from the last facts of its agent: the cgroup fact of gohai,
// and the IO scheduler of each disk from its block_device fact.
type Cgroup struct {
	cgroup.Info
	// Schedulers are the IO scheduler of each disk, by its name, such as
	// vda: mq-deadline.
	Schedulers map[string]string `json:"schedulers,omitempty"`
	// IOCostDisks are the disks, by name, on which io.cost is on: the
	// disks of the block_device fact whose major:minor is in IOCost.
	IOCostDisks []string `json:"io_cost_disks,omitempty"`
}

// AgentRegistration represents an agent's registration entry in the KV registry.
type AgentRegistration struct {
	// MachineID is the permanent host identifier.
	MachineID string `json:"machine_id"`
	// Hostname is the hostname of the agent.
	Hostname string `json:"hostname"`
	// Labels are the key-value labels configured on the agent.
	Labels map[string]string `json:"labels,omitempty"`
	// RegisteredAt is the timestamp when the agent last registered.
	RegisteredAt time.Time `json:"registered_at"`
	// StartedAt is the timestamp when the agent process started.
	StartedAt time.Time `json:"started_at"`
	// OSInfo contains operating system information.
	OSInfo *host.Result `json:"os_info,omitempty"`
	// Uptime is the system uptime.
	Uptime time.Duration `json:"uptime,omitempty"`
	// LoadAverages contains the system load averages.
	LoadAverages *load.Result `json:"load_averages,omitempty"`
	// MemoryStats contains memory usage information.
	MemoryStats *memory.Result `json:"memory_stats,omitempty"`
	// AgentVersion is the version of the agent binary.
	AgentVersion string `json:"agent_version,omitempty"`
	// BinarySHA256 is the SHA-256 of the agent binary, which the controller
	// looks up in the signatures of the fleet. The signature covers it.
	BinarySHA256 string `json:"binary_sha256,omitempty"`
	// GohaiVersion is the version of gohai in the agent binary.
	GohaiVersion string `json:"gohai_version,omitempty"`
	// Extensions are the extensions of the agent binary, each kind, as osapi
	// extension list gives them, with no status of the hash. The signature
	// covers them, because the controller sends the job of an extension
	// only to an agent that has it.
	Extensions []types.Extension `json:"extensions,omitempty"`
	// ConfigVersion is the version of the controller's config of the agent
	// that the agent applied, 0 for none.
	ConfigVersion int `json:"config_version,omitempty"`
	// MissingPrograms are the programs that the agent's behaviors declare
	// and that the host lacks.
	MissingPrograms []string `json:"missing_programs,omitempty"`
	// Limits are the resource limits of the unit of the agent and of
	// osapi-work.slice, as the install read them back after the restart.
	Limits []Limit `json:"limits,omitempty"`
	// Migrations are the rows of the ledger of the migrations of the host,
	// oldest first, or none when the agent cannot read it.
	Migrations []migration.Row `json:"migrations,omitempty"`
	// Cgroup are the cgroup facts of the host from the last facts of the
	// agent, or nil on a host with no cgroups, such as macOS.
	Cgroup *Cgroup `json:"cgroup,omitempty"`
	// PendingChanges is the number of the changes on the host that wait for
	// the controller's confirm, as pending list reads them, or nil when the
	// agent could not read them.
	PendingChanges *int `json:"pending_changes,omitempty"`
	// RunningJobs is the number of the jobs that the agent runs now. The
	// Cluster reconciler drains for its upgrade only an agent that reports
	// it, because the drain of such an agent lets a job of the system through.
	RunningJobs *int `json:"running_jobs,omitempty"`
	// Trace is the W3C traceparent of the heartbeat that wrote the
	// registration, or empty outside a trace.
	Trace string `json:"trace,omitempty"`
	// Process holds process-level resource usage.
	Process *ProcessMetrics `json:"process,omitempty"`
	// Conditions contains the evaluated node conditions.
	Conditions []Condition `json:"conditions,omitempty"`
	// State is the agent's scheduling state (Ready, Draining, Cordoned, Pending).
	State types.AgentState `json:"state,omitempty"`
	// Fingerprint is the SHA256 fingerprint of the agent's PKI public key.
	// Empty until the agent loads its keys.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Certificates are the certificates that the agent serves, such as the
	// one of its metrics server, read at each heartbeat.
	Certificates []pki.Cert `json:"certificates,omitempty"`
	// ControllerKey is the fingerprint of the controller key that the agent
	// verifies jobs with.
	ControllerKey string `json:"controller_key,omitempty"`
	// ControllerKeyNext is the fingerprint of the key that the controller
	// switches to, which the agent has from the rotation record: empty when
	// no rotation is in progress, or the agent has not read it yet.
	ControllerKeyNext string `json:"controller_key_next,omitempty"`
	// NATSCertNext is the fingerprint of the NATS server's next certificate,
	// which the agent trusts during a rotation of it: empty when no rotation
	// is in progress, or the agent does not trust it yet.
	NATSCertNext string `json:"nats_cert_next,omitempty"`
	// SubComponents reports the status of internal services.
	SubComponents map[string]SubComponentInfo `json:"sub_components,omitempty"`
	// Crypto is the crypto of the agent's process, which it reports at its
	// start.
	Crypto *cryptoreport.Report `json:"crypto,omitempty"`
	// NATS is the NATS server that the process is on, a report that the
	// heartbeat reads again at each write.
	NATS *natsconn.Connection `json:"nats,omitempty"`
	// Loops are the state of the loops of the agent.
	Loops []Loop `json:"loops,omitempty"`
}

// AgentInfo represents information about an active agent.
type AgentInfo struct {
	// MachineID is the permanent host identifier.
	MachineID string `json:"machine_id"`
	// Hostname is the hostname of the agent.
	Hostname string `json:"hostname"`
	// Labels are the labels that select the agent: the labels of its join
	// token, then the labels of the controller's signed config over them,
	// less the keys that the config removes. A registration that the
	// admitted key of the agent did not sign has none.
	Labels map[string]string `json:"labels,omitempty"`
	// ReportedLabels are the labels that the agent reports and that are not
	// in Labels: a key that neither its join token nor the controller's
	// config sets, or a different value. The controller does not count them.
	ReportedLabels map[string]string `json:"reported_labels,omitempty"`
	// RegisteredAt is the timestamp when the agent last registered (heartbeat).
	RegisteredAt time.Time `json:"registered_at"`
	// StartedAt is the timestamp when the agent process started.
	StartedAt time.Time `json:"started_at"`
	// OSInfo contains operating system information.
	OSInfo *host.Result `json:"os_info,omitempty"`
	// Uptime is the system uptime.
	Uptime time.Duration `json:"uptime,omitempty"`
	// LoadAverages contains the system load averages.
	LoadAverages *load.Result `json:"load_averages,omitempty"`
	// MemoryStats contains memory usage information.
	MemoryStats *memory.Result `json:"memory_stats,omitempty"`
	// AgentVersion is the version of the agent binary.
	AgentVersion string `json:"agent_version,omitempty"`
	// BinarySHA256 is the SHA-256 of the agent binary, from its
	// registration.
	BinarySHA256 string `json:"binary_sha256,omitempty"`
	// GohaiVersion is the version of gohai in the agent binary.
	GohaiVersion string `json:"gohai_version,omitempty"`
	// Extensions are the extensions of the agent binary, each kind.
	Extensions []types.Extension `json:"extensions,omitempty"`
	// ConfigVersion is the version of the controller's config of the agent
	// that the agent applied, 0 for none.
	ConfigVersion int `json:"config_version,omitempty"`
	// ControllerKey is the fingerprint of the controller key that the agent
	// verifies jobs with.
	ControllerKey string `json:"controller_key,omitempty"`
	// ControllerKeyNext is the fingerprint of the key that the controller
	// switches to, as the agent reports it during a rotation.
	ControllerKeyNext string `json:"controller_key_next,omitempty"`
	// NATSCertNext is the fingerprint of the NATS server's next certificate,
	// which the agent trusts during a rotation of it: empty when no rotation
	// is in progress, or the agent does not trust it yet.
	NATSCertNext string `json:"nats_cert_next,omitempty"`
	// MissingPrograms are the programs that the agent's behaviors declare
	// and that the host lacks.
	MissingPrograms []string `json:"missing_programs,omitempty"`
	// PendingChanges is the number of the changes on the host that wait for
	// the controller's confirm, or nil when the agent could not read them.
	PendingChanges *int `json:"pending_changes,omitempty"`
	// RunningJobs is the number of the jobs that the agent ran at its last
	// heartbeat, or nil from an agent that does not report it.
	RunningJobs *int `json:"running_jobs,omitempty"`
	// Trace is the W3C traceparent of the heartbeat that wrote the
	// registration: the Cluster reconciler links the wait for a new agent to
	// its first heartbeat.
	Trace string `json:"trace,omitempty"`
	// Architecture is the CPU architecture (e.g., x86_64, aarch64).
	Architecture string `json:"architecture,omitempty"`
	// KernelVersion is the kernel version string.
	KernelVersion string `json:"kernel_version,omitempty"`
	// CPUCount is the number of logical CPUs.
	CPUCount int `json:"cpu_count,omitempty"`
	// FQDN is the fully qualified domain name.
	FQDN string `json:"fqdn,omitempty"`
	// ServiceMgr is the init/service manager (e.g., systemd).
	ServiceMgr string `json:"service_mgr,omitempty"`
	// PackageMgr is the package manager (e.g., apt, yum).
	PackageMgr string `json:"package_mgr,omitempty"`
	// Interfaces contains network interface information.
	Interfaces []types.NetworkInterface `json:"interfaces,omitempty"`
	// PrimaryInterface is the name of the interface used for the default route.
	PrimaryInterface string `json:"primary_interface,omitempty"`
	// Routes contains the network routing table.
	Routes []types.Route `json:"routes,omitempty"`
	// Facts contains arbitrary key-value facts collected by the agent.
	Facts map[string]any `json:"facts,omitempty"`
	// Conditions contains the evaluated node conditions.
	Conditions []Condition `json:"conditions,omitempty"`
	// Limits are the resource limits of the unit of the agent and of
	// osapi-work.slice, from its registration.
	Limits []Limit `json:"limits,omitempty"`
	// Migrations are the rows of the ledger of the migrations of the host,
	// from its registration.
	Migrations []migration.Row `json:"migrations,omitempty"`
	// Cgroup are the cgroup facts of the host, from its registration.
	Cgroup *Cgroup `json:"cgroup,omitempty"`
	// State is the agent's scheduling state (Ready, Draining, Cordoned, Pending).
	State types.AgentState `json:"state,omitempty"`
	// Fingerprint is the SHA256 fingerprint of the agent's PKI public key.
	// Empty until the agent loads its keys.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Certificates are the certificates that the agent serves.
	Certificates []pki.Cert `json:"certificates,omitempty"`
	// Crypto is the crypto of the agent's process.
	Crypto *cryptoreport.Report `json:"crypto,omitempty"`
	// NATS is the NATS server that the process is on, a report that the
	// heartbeat reads again at each write.
	NATS *natsconn.Connection `json:"nats,omitempty"`
	// Timeline contains the chronological sequence of state transition events.
	Timeline []TimelineEvent `json:"timeline,omitempty"`
	// Verified reports whether the admitted key of the machine signed this
	// registration, and its hostname is the hostname of the record. Only a
	// verified registration may decide where work goes.
	Verified bool `json:"verified"`
	// KeyStored reports whether the controller holds a key for this agent at
	// all, so an operator can tell an agent that is not admitted from one
	// that is. A registration that the admitted key did not sign is not in
	// the list.
	KeyStored bool `json:"key_stored"`
	// Signed reports whether the key stored for the machine ID signed this
	// registration. Verified is that too, with the hostname of the record: a
	// registration that is signed and not verified has a hostname that the
	// controller did not take.
	Signed bool `json:"signed"`
	// HostnameHeldBy is the machine ID of the different admitted machine that
	// has the hostname of a signed registration, or empty.
	HostnameHeldBy string `json:"hostname_held_by,omitempty"`
}

// NodeDiskResponse represents the response for node.disk.get operations.
type NodeDiskResponse struct {
	Disks []disk.Result `json:"disks"`
}

// NodeUptimeResponse represents the response for node.uptime.get operations.
type NodeUptimeResponse struct {
	UptimeSeconds float64 `json:"uptime_seconds"`
	Uptime        string  `json:"uptime"`
}

// DeadLetter is a job whose delivery to an agent used up its retries: the
// advisory that NATS wrote to the dead letter stream when a consumer reached
// its max deliveries, with the job that the delivery carried.
type DeadLetter struct {
	// Seq is the dead letter's sequence in the dead letter stream.
	Seq uint64 `json:"seq"`
	// Time is when NATS gave up on the delivery.
	Time time.Time `json:"time"`
	// JobID is the job that the delivery carried, from its record or from
	// the message of the job stream, or empty when neither has it.
	JobID string `json:"job_id,omitempty"`
	// Consumer is the consumer of the agents that the delivery was for.
	Consumer string `json:"consumer"`
	// Deliveries is how often NATS delivered it.
	Deliveries uint64 `json:"deliveries"`
	// StreamSeq is the sequence of the job's message in the job stream.
	StreamSeq uint64 `json:"stream_seq"`
	// Record is what the controller kept of the job, or nil when it kept
	// nothing.
	Record *DeadLetterRecord `json:"record,omitempty"`
}

// DeadLetterRecord is what the controller keeps of the job of a dead letter
// while the job is in the store, so that the dead letter shows its job after
// the job is gone: the job, its target, the type of its operation and its
// error. It has no data of the operation, so it has no secret.
type DeadLetterRecord struct {
	// JobID is the job that the delivery carried.
	JobID string `json:"job_id"`
	// Target is the target of the job, or empty when the job was gone.
	Target string `json:"target,omitempty"`
	// Operation is the type of the operation of the job, such as
	// behavior.hostname.get.
	Operation string `json:"operation,omitempty"`
	// Error is the error of the job, when it has one.
	Error string `json:"error,omitempty"`
}

// AgentConfig is the config of an agent that the controller holds, under
// the agent's machine ID: what an operator set for the agent without its
// config file. The agent watches it, and applies a change at once.
type AgentConfig struct {
	// Version is one more at each change, and 0 when nothing was set.
	Version int `json:"version"`
	// Labels replace the labels of the agent's config file with the same
	// keys.
	Labels map[string]string `json:"labels,omitempty"`
	// RemovedLabels are the keys of the join token of a host of the Cluster
	// spec that neither the spec nor a person sets: they do not count, and
	// the agent does not take the jobs of their labels.
	RemovedLabels []string `json:"removed_labels,omitempty"`
	// MaxJobs replaces the max_jobs of the agent's config file, and 0 keeps
	// it.
	MaxJobs int `json:"max_jobs,omitempty"`
	// LogLevel is the level that the agent logs at, debug, info, warn or
	// error, and empty keeps the level of its config file.
	LogLevel types.LogLevel `json:"log_level,omitempty"`
	// FactsInterval is how often the agent collects its facts, as a Go
	// duration, and empty keeps the interval of its config file.
	FactsInterval string `json:"facts_interval,omitempty"`
	// UpdatedAt is when the config last changed.
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// IgnoredRecord is a count of the records of one kind of one admitted
// machine that a reader ignored for one reason, such as the registrations
// of web-01 with a bad signature.
type IgnoredRecord struct {
	// MachineID is the machine of the records, as their keys hold it.
	MachineID string `json:"machine_id"`
	// Hostname is the hostname of the admitted record of the machine.
	Hostname string `json:"hostname"`
	// Kind is the kind of the records: registration, facts, seen or
	// timeline.
	Kind string `json:"kind"`
	// Reason is why the reader ignored them, such as "bad signature".
	Reason string `json:"reason"`
	// Count is how many different records the reader ignored.
	Count int `json:"count"`
}
