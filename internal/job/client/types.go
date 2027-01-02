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

package client

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// PKISigner signs and verifies payloads. Nil until the controller, or the
// agent at enrollment, sets it.
type PKISigner interface {
	// SignContext signs data with the signer's private key: through the
	// signer process, for the controller (ADR 0044).
	SignContext(ctx context.Context, data []byte) ([]byte, error)
	// Fingerprint returns the SHA256 fingerprint of the signer's public key.
	Fingerprint() string
	// ControllerPublicKey returns the controller's public key for verifying
	// controller-signed messages. Returns nil if not set.
	ControllerPublicKey() pki.PublicKey
	// StoredRecordKeys returns each controller key that verifies a record
	// the controller stored, such as a job: the current one and each one a
	// rotation replaced.
	StoredRecordKeys() []pki.PublicKey
	// PublicKey returns the public key of the signer, which verifies the
	// records that it signed.
	PublicKey() pki.PublicKey
}

// AgentKey is what the controller holds for an accepted agent: the key its
// messages are verified against, and the hostname it enrolled under.
type AgentKey struct {
	// MachineID is the permanent host identifier the record is keyed by.
	MachineID string
	// Hostname is the hostname recorded at acceptance. A response claiming
	// a different hostname is not this agent's to answer for.
	Hostname string
	// PublicKey is the key recorded at acceptance.
	PublicKey pki.PublicKey
	// SupersededKey is the key a rotation replaced, kept acceptable until
	// SupersededUntil so a message signed moments before the rotation is not
	// rejected for arriving late. Absent outside a rotation window.
	SupersededKey pki.PublicKey
	// SupersededUntil is the instant the superseded key stops being accepted.
	SupersededUntil time.Time
	// EncryptionKey is the public encryption key of the agent, in
	// pki.EncryptionKeyEncoding, that the controller seals the secrets of a job to. Empty for an
	// agent that enrolled before agents had one.
	EncryptionKey string
	// JoinLabels are the labels of the join token that admitted the agent,
	// and none when a person or auto_admit admitted it.
	JoinLabels map[string]string
}

// AcceptableKeys returns the keys a message from this agent may be signed with:
// the current one, and the key a rotation replaced while it is still inside its
// grace period.
//
// An expired superseded key is simply not returned, so a signature matching only
// it fails as a mismatch rather than as its own outcome. That is deliberate:
// after the window, that key is no longer this agent's.
func (k *AgentKey) AcceptableKeys(
	now time.Time,
) []pki.PublicKey {
	if k == nil {
		return nil
	}

	keys := make([]pki.PublicKey, 0, 2)

	if len(k.PublicKey) > 0 {
		keys = append(keys, k.PublicKey)
	}

	if len(k.SupersededKey) > 0 && now.Before(k.SupersededUntil) {
		keys = append(keys, k.SupersededKey)
	}

	return keys
}

// AgentKeyStore looks up an accepted agent's key by machine ID. A job client
// with no store refuses each response of an agent.
//
// Implemented on the controller by the enrollment watcher, which is the only
// thing allowed to write the underlying records.
type AgentKeyStore interface {
	LookupAgentKey(
		ctx context.Context,
		machineID string,
	) (*AgentKey, error)
	// RenameAgentKey records hostname as the name that machineID answers
	// as, after an operator renamed the host through osapi.
	RenameAgentKey(
		ctx context.Context,
		machineID string,
		hostname string,
	) error
	// RefuseHeldHostname is a job.HostnameHeldError when an admitted machine
	// other than machineID, online or offline, has hostname.
	RefuseHeldHostname(
		ctx context.Context,
		machineID string,
		hostname string,
	) error
}

// The causes of a rejected response stay distinct so an operator can tell an
// agent that has not re-enrolled yet from one whose messages are being
// forged, and both from a store that cannot be read. None of them ever means
// "treat as verified".
var (
	// ErrNoSigner means a job client with no signing key: it writes no job
	// and no response, and reads no record or response, because each one
	// is signed. The controller and an enrolled agent always have one.
	ErrNoSigner = errors.New("the job client has no signing key")

	// ErrNoAgentKeys means a job client with no agent keys: it refuses a
	// job with a secret, which it cannot seal, and each response of an
	// agent, which it cannot verify. The controller always has them.
	ErrNoAgentKeys = errors.New("the job client has no agent keys")
	// ErrTooLarge is a job with a secret, sealed to so many agents that it
	// is larger than the maximum payload of NATS.
	ErrTooLarge = errors.New("the sealed job is too large")

	// ErrNotSigned means a stored value that is not a signed envelope. A
	// reader refuses it.
	ErrNotSigned = errors.New("the value is not a signed envelope")

	// ErrRecordNotForJob means the stored record of a job verified, but its
	// signed ID is of a different job.
	ErrRecordNotForJob = errors.New("the record is not of this job")

	// ErrResponseNotSigned means the response carried no signed envelope.
	// Expected from an agent that has not been upgraded; never accepted
	// while enforcing.
	ErrResponseNotSigned = errors.New("response is not a signed envelope")

	// ErrResponseKeyUnknown means no key is stored for the machine ID the
	// response claims. Expected during a rollout, before that agent
	// re-enrolls.
	ErrResponseKeyUnknown = errors.New("no stored key for responding agent")

	// ErrResponseNotForJob means the response verified, but it is of a
	// different job, or of a machine that the job did not go to.
	ErrResponseNotForJob = errors.New("response is not of this job")

	// ErrResponseStoreUnavailable means the store could not be read. It is
	// never mistaken for "no stored key".
	ErrResponseStoreUnavailable = errors.New("agent key store unavailable")

	// ErrResponseSignatureInvalid means a key that is not the stored key
	// for that agent signed the response.
	ErrResponseSignatureInvalid = errors.New("invalid agent signature on response")

	// ErrRecordIgnored means a record of a machine that the reader does not
	// take. The error also holds the cause, a cause of package record, such
	// as record.ErrBadSignature.
	ErrRecordIgnored = errors.New("the record is ignored")
)

const (
	// MaxPageSize is the maximum allowed page size.
	MaxPageSize = 100
)

// JobClient defines the interface for interacting with the jobs system.
type JobClient interface {
	// Generic dispatch operations, which API handlers use to submit jobs
	// without importing typed wrapper methods.
	Query(
		ctx context.Context,
		target string,
		category string,
		operation job.OperationType,
		data any,
	) (string, *job.Response, error)
	QueryBroadcast(
		ctx context.Context,
		target string,
		category string,
		operation job.OperationType,
		data any,
	) (string, map[string]*job.Response, error)
	Modify(
		ctx context.Context,
		target string,
		category string,
		operation job.OperationType,
		data any,
	) (string, *job.Response, error)
	ModifyBroadcast(
		ctx context.Context,
		target string,
		category string,
		operation job.OperationType,
		data any,
	) (string, map[string]*job.Response, error)
	// Publish sends a job and returns its ID at once, for a request that
	// does not wait.
	Publish(
		ctx context.Context,
		jobType types.JobType,
		target string,
		category string,
		operation job.OperationType,
		data any,
	) (string, error)

	// Job queue management operations
	GetQueueSummary(
		ctx context.Context,
	) (*job.QueueStats, error)
	GetJobStatus(
		ctx context.Context,
		jobID string,
	) (*job.QueuedJob, error)
	ListJobs(
		ctx context.Context,
		statusFilter types.JobStatus,
		writes bool,
		limit int,
		offset int,
		keep func(target string) bool,
	) (*ListJobsResult, error)

	// Agent discovery
	ListAgents(
		ctx context.Context,
	) ([]job.AgentInfo, error)
	GetAgent(
		ctx context.Context,
		hostname string,
	) (*job.AgentInfo, error)
	// ListComponents is the registration of each controller and NATS
	// server in the registry.
	ListComponents(
		ctx context.Context,
	) ([]job.ComponentRegistration, error)
	// ComponentTimeline is the timeline of the controllers and the NATS
	// servers, newest first, of one type and one host, or of each.
	ComponentTimeline(
		ctx context.Context,
		component string,
		hostname string,
	) ([]job.ComponentEvent, error)

	// Agent config, which the controller holds for each agent.
	GetAgentConfig(ctx context.Context, machineID, hostname string) (job.AgentConfig, error)
	SetAgentConfig(
		ctx context.Context,
		machineID string,
		set job.AgentConfig,
	) (job.AgentConfig, error)

	// The approval list of the extensions: each module that a signature of
	// a build asked for, with its state, and each extension that a person
	// disabled in the fleet. Its denied side is the deny list, which the
	// agents follow. Only the controller writes it, and the agents read it.
	ExtensionApprovals(ctx context.Context) ([]types.ExtensionApproval, error)
	RequestExtensionApprovals(
		ctx context.Context,
		requests []types.ExtensionApproval,
	) ([]types.ExtensionApproval, error)
	DecideExtensionApproval(
		ctx context.Context,
		d types.ExtensionApproval,
	) (types.ExtensionApproval, error)
	ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
	DisableExtension(ctx context.Context, d types.ExtensionDenial) error
	EnableExtension(ctx context.Context, name string, version string) error

	// The build keys of the fleet, and the signature of each build that a
	// build key signed. Only the controller writes them.
	BuildKeys(ctx context.Context) ([]types.BuildKey, error)
	ChangeBuildKeys(
		ctx context.Context,
		change func([]types.BuildKey) ([]types.BuildKey, error),
	) error
	BuildSignature(ctx context.Context, sha256 string) (types.BuildSignature, error)
	PutBuildSignature(ctx context.Context, s types.BuildSignature) error

	// ControllerKey is the record of the rotation of the controller's key,
	// which each agent follows.
	ControllerKey(ctx context.Context) (pki.ControllerKeyRecord, bool, error)
	// NATSCert is the record of the rotation of the NATS server's
	// certificate, and false when there is none.
	NATSCert(ctx context.Context) (pki.CertRecord, bool, error)

	// Agent timeline
	WriteAgentTimelineEvent(
		ctx context.Context,
		machineID, hostname, event, message string,
		actor job.Actor,
	) error
	GetAgentTimeline(
		ctx context.Context,
		machineID string,
		hostname string,
	) ([]job.TimelineEvent, error)
	TimelineEvents(
		ctx context.Context,
		before int64,
		fn func(job.TimelineEvent) bool,
	) error
	// FailedJobs gives fn each failed and partly failed job of the index
	// of the jobs, newest change first.
	FailedJobs(
		ctx context.Context,
		before int64,
		fn func(*job.QueuedJob) bool,
	) error

	// The signed records of a machine. PutRecord signs a value as the
	// record of this client's machine and writes it; OwnRecord reads one
	// back, verified with the client's own key. AgentRegistration is the
	// registration at a key of the registry, and whether the admitted key
	// of its machine signed it. IgnoredRecords counts each record of an
	// admitted machine that this client did not take.
	PutRecord(ctx context.Context, bucket string, key string, value []byte) error
	OwnRecord(ctx context.Context, bucket string, key string) ([]byte, error)
	AgentRegistration(
		ctx context.Context,
		key string,
	) (*job.AgentRegistration, bool, error)
	IgnoredRecords() []job.IgnoredRecord

	// Agent last seen, for admission: an admitted agent that is offline
	// keeps when it last reported, which its registry entry does not.
	WriteAgentSeen(
		ctx context.Context,
		machineID string,
	) error
	AgentsLastSeen(
		ctx context.Context,
	) (map[string]time.Time, error)

	// Agent drain flag
	CheckDrainFlag(
		ctx context.Context,
		hostname string,
	) (string, error)
	SetDrainFlag(
		ctx context.Context,
		hostname string,
	) error
	DeleteDrainFlag(
		ctx context.Context,
		hostname string,
	) error

	// The cut of a job at the stop of its agent.
	WriteCut(
		ctx context.Context,
		jobID string,
		machineID string,
		operation string,
	) error

	// Job deletion
	DeleteJob(
		ctx context.Context,
		jobID string,
	) error

	// Job retry
	ListDeadLetters(
		ctx context.Context,
		limit int,
		offset int,
	) ([]job.DeadLetter, int, error)
	GetDeadLetter(
		ctx context.Context,
		seq uint64,
	) (job.DeadLetter, error)
	RecordDeadLetters(
		ctx context.Context,
	) error
	RetryJob(
		ctx context.Context,
		jobID string,
		targetHostname string,
	) (*CreateJobResult, error)

	// Agent operations - used by agents for processing
	// HasJobResponse reports whether this agent has already recorded a
	// response for the given job. Used to detect a redelivered message
	// for a job this agent has already executed, so the operation is not
	// run a second time.
	HasJobResponse(
		ctx context.Context,
		jobID string,
		hostname string,
	) (bool, error)
	WriteStatusEvent(
		ctx context.Context,
		jobID string,
		event types.AgentJobStatus,
		hostname string,
		data map[string]interface{},
	) error
	WriteJobResponse(
		ctx context.Context,
		jobID string,
		hostname string,
		responseData []byte,
		status types.AgentJobStatus,
		errorMsg string,
		errorCode job.ErrorCode,
		changed *bool,
		steps []types.Step,
		truncated bool,
	) error
	ConsumeJobs(
		ctx context.Context,
		streamName string,
		consumerName string,
		handler natsclient.JetStreamMessageHandler,
		opts *natsclient.ConsumeOptions,
	) error
	GetJobData(
		ctx context.Context,
		jobKey string,
	) ([]byte, error)
	CreateOrUpdateConsumer(
		ctx context.Context,
		streamName string,
		consumerConfig jetstream.ConsumerConfig,
	) error

	// SetPKISigner wires the signer used to sign outgoing job and response
	// payloads and to verify incoming ones. The keypair a signer needs is
	// not always available at client construction time, so this is called
	// once one is: on the controller when the enrollment watcher loads the
	// controller keypair, and on the agent when PKI enrollment loads the
	// agent keypair. Until then, or with nil, the job client writes no job
	// and no response, and reads no job record.
	SetPKISigner(
		signer PKISigner,
	)

	// SetAgentKeyStore wires the store used to verify agent responses. Like
	// the signer, it is not available at construction: on the controller it
	// arrives with the enrollment watcher. Until then, or with nil, the job
	// client refuses each response of an agent.
	SetAgentKeyStore(
		store AgentKeyStore,
	)

	// SetAudit wires the audit log, where the client records a change that
	// no request made, such as a hostname that an agent reported. With nil,
	// it records none.
	SetAudit(
		w audit.Writer,
	)

	// SetMachineID records the identity stamped on payloads this client
	// signs, so the verifier knows which stored key to check them against.
	// Set on the agent once its identity is resolved; empty on the
	// controller, whose payloads agents verify against the controller key.
	SetMachineID(
		machineID string,
	)
}

// CreateJobResult represents the result of creating a job.
type CreateJobResult struct {
	JobID     string          `json:"job_id"`
	Status    types.JobStatus `json:"status"`
	Revision  uint64          `json:"revision"`
	Timestamp string          `json:"timestamp"`
}

// ListJobsResult represents the result of listing jobs with pagination.
type ListJobsResult struct {
	Jobs         []*job.QueuedJob
	TotalCount   int
	StatusCounts map[types.JobStatus]int
}

// computedJobStatus represents the computed status from events
type computedJobStatus struct {
	Status      types.JobStatus
	Error       string
	Hostname    string
	UpdatedAt   string
	AgentStates map[string]job.AgentState
	Timeline    []job.TimelineEvent
}

// recordKind is a kind of the records that a machine writes, as a reader
// checks it.
type recordKind struct {
	// name is the kind in a count, a metric and a row of health.
	name string
	// maxAge is how old a record can be: the TTL of its bucket and
	// pki.Skew, or 0 for no limit.
	maxAge time.Duration
	// rewritten is a key that its machine writes again, which the guard of
	// the sequence keeps.
	rewritten bool
	// controller is a kind that a controller key can also sign.
	controller bool
}

// ignoredRecords is each record of a machine that the client did not take.
type ignoredRecords struct {
	mu sync.Mutex
	// last is the SHA-256 of the last record that the client ignored at
	// each place, a bucket and a key, so a second read of it does not
	// count again.
	last map[string][32]byte
	// counts are the records of each admitted machine, by kind and reason.
	counts map[ignoredKey]*job.IgnoredRecord
}

// ignoredKey is the machine, the kind and the reason of a count.
type ignoredKey struct {
	machineID string
	kind      string
	reason    string
}

// recordTally counts the records that one read of many keys verified and
// ignored, for the attributes of its span.
type recordTally struct {
	mu       sync.Mutex
	verified int
	ignored  int
	reasons  map[string]struct{}
}

// tallyKey is the key of the recordTally of a read in its ctx.
type tallyKey struct{}

// Ensure Client implements JobClient interface
var _ JobClient = (*Client)(nil)
