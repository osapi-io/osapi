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

// Package clusterspec is the Cluster spec: the hosts of osapi, what each
// one runs, and the config of each component. The cluster endpoint group
// writes it, and the Cluster reconciler reads it.
package clusterspec

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// Spec is the desired state of each host of osapi.
type Spec struct {
	_ struct{} `schema:"ClusterSpec"`

	URL      string   `json:"url"                validate:"required,url"           doc:"Where a person reaches the controller: its API and its UI."                                             example:"https://ops.example.com"`
	Version  string   `json:"version"            validate:"required,min=1,max=128" doc:"The version of osapi on each host: the version of the binary of osapi cluster apply."                   example:"v0.3.0"`
	Binaries []Binary `json:"binaries,omitempty" validate:"omitempty,max=2,dive"   doc:"The binary of each platform in the object store, for an upgrade. A platform with none gets no upgrade."`
	// AllowUnsigned is true when a person installs a development build: the
	// agents install the binaries with no signature of the fleet.
	AllowUnsigned bool   `json:"allow_unsigned,omitempty" validate:"omitempty"                                    doc:"The agents install the binaries with no signature of the fleet: a development build, which osapi cluster apply --allow-unsigned installs. Without it, an agent installs only a binary that a build key of the fleet signed."`
	Hosts         []Host `json:"hosts"                    validate:"required,min=1,max=1000,cluster_servers,dive" doc:"Each host of osapi."`
	Config        Config `json:"config,omitzero"`
	// Rollout is the plan of a staged rollout of the spec, which osapi
	// cluster apply fixes. With none, the reconciler changes each host at the
	// same time.
	Rollout *Rollout `json:"rollout,omitempty"`

	// Written is when the spec was written to its bucket, which Store.Get
	// gives. It is not a part of the spec.
	Written time.Time `json:"-"`
}

// LabelsOf are the labels of the host of s whose agent has machineID: the
// label keys that the cluster file owns for that agent, and whether s has
// the machine. A machine that s does not have has none, and each of its
// keys belongs to a person.
func (s Spec) LabelsOf(
	machineID string,
) (map[string]string, bool) {
	i := slices.IndexFunc(s.Hosts, func(h Host) bool { return h.MachineID == machineID })
	if i < 0 {
		return nil, false
	}

	return s.Hosts[i].Labels, true
}

// Binary is the binary of osapi of one platform in the object store.
type Binary struct {
	_ struct{} `schema:"ClusterBinary"`

	Platform Platform `json:"platform" validate:"required,enum"          doc:"The OS and the CPU of the binary."           example:"linux/arm64"`
	Object   string   `json:"object"   validate:"required,min=1,max=255" doc:"The name of the binary in the object store." example:"osapi-v0.3.0-linux-arm64"`
	SHA256   string   `json:"sha256"   validate:"required,len=64"        doc:"The SHA-256 of the binary."                  example:"9f2c4e7a1b8d3f6e0c5a9b2d7e4f1a8c3b6d9e2f5a8c1b4d7e0f3a6b9c2d5e8f" pattern:"^[0-9a-f]{64}$"`
}

// Host is one host of osapi: how a person reaches it, the agent that it
// runs, its components, its labels, its enabled list, and whether it leaves
// the cluster.
type Host struct {
	_ struct{} `schema:"ClusterHost"`

	Address   string            `json:"address"           validate:"required,min=1,max=255"             doc:"The address of the host, a host or host:port."                                                                                                                                                                              example:"192.0.2.11"`
	MachineID string            `json:"machine_id"        validate:"required,len=32"                    doc:"The machine ID of the agent of the host."                                                                                                                                                                                   example:"d530664edc1c431eb5ef1e9dfd6617a5" pattern:"^[0-9a-f]{32}$"`
	Roles     []HostRole        `json:"roles"             validate:"required,min=1,max=3,dive,enum"     doc:"The components that the host runs."`
	Labels    map[string]string `json:"labels,omitempty"  validate:"omitempty,max=5"                    doc:"The labels of the agent of the host."`
	Enabled   []string          `json:"enabled,omitempty" validate:"omitempty,max=64,dive,min=1,max=64" doc:"The behaviors that the host enables with osapi agent privileged enable."`
	Remove    bool              `json:"remove,omitempty"                                                doc:"Whether the host leaves the cluster. The Cluster reconciler then removes osapi from the host, with its configs and its state, and deletes the admission record of its agent. Only a host with no role but agent can leave."`
	// Config is the keys of the host, each over the same key of the config
	// of the spec, for this host.
	Config Config `json:"config,omitzero"`
}

// Staged reports whether h is a host that a rollout stages: a host with only
// the role agent that stays in the cluster. The hosts of NATS and of the
// controller go first, and a host with remove leaves at once.
func (h Host) Staged() bool {
	return !h.Remove && len(h.Roles) > 0 &&
		!slices.ContainsFunc(h.Roles, func(r HostRole) bool { return r != RoleAgent })
}

// Rollout is the plan of a staged rollout: the batches of the hosts, in
// order, and the count of failed hosts that it allows.
type Rollout struct {
	_ struct{} `schema:"ClusterRollout"`

	MaxFailures int     `json:"max_failures" validate:"min=0,max=1000"               doc:"The count of failed hosts that the rollout allows. One more stops it: no other host starts."                                         example:"1"`
	Batches     []Batch `json:"batches"      validate:"required,min=1,max=1000,dive" doc:"The batches of the hosts, in order. A batch starts when each host of the batch before it has an end, and each of its gates is open."`
}

// Batch is one batch of a rollout: the gates that open it, and the machine
// IDs of its hosts.
type Batch struct {
	_ struct{} `schema:"ClusterBatch"`

	Gates []Gate   `json:"gates,omitempty" validate:"omitempty,max=4,dive"                doc:"The gates that must open before the batch starts, each kind one time."`
	Hosts []string `json:"hosts"           validate:"required,min=1,max=1000,dive,len=32" doc:"The machine ID of each host of the batch: a host of the spec with only the role agent and no remove."`
}

// Gate is a gate of a batch: what must be true before the batch starts. A
// later kind adds its own fields, such as the time of a condition.
type Gate struct {
	_ struct{} `schema:"ClusterGate"`

	Kind GateKind `json:"kind" validate:"required,enum" doc:"The kind of the gate. approval waits for an admin to approve it." example:"approval"`
}

// GateKind is the kind of a gate of a batch.
type GateKind string

// The kinds of a gate.
const (
	// GateApproval waits until an admin approves it, as a pending approval.
	GateApproval GateKind = "approval"
)

// Values are the kinds of a gate.
func (GateKind) Values() []GateKind {
	return []GateKind{GateApproval}
}

// Valid reports whether k is a kind of a gate.
func (k GateKind) Valid() bool {
	return slices.Contains(k.Values(), k)
}

// Config is the config keys of each component that apply at its start, by
// their names in osapi config, each with its value as the type of its key:
// a bool, a number, a text, a list or a map.
type Config struct {
	_ struct{} `schema:"ClusterConfig"`

	NATS       map[string]any `json:"nats,omitempty"       validate:"omitempty,max=256" doc:"The keys of the NATS server, each as the type of its key."`
	Controller map[string]any `json:"controller,omitempty" validate:"omitempty,max=256" doc:"The keys of the controller, each as the type of its key."`
	Agent      map[string]any `json:"agent,omitempty"      validate:"omitempty,max=256" doc:"The keys of the agent, each as the type of its key."`
}

// Of is the keys of role in c.
func (c Config) Of(
	role HostRole,
) map[string]any {
	return map[HostRole]map[string]any{
		RoleNATS: c.NATS, RoleController: c.Controller, RoleAgent: c.Agent,
	}[role]
}

// KeysOf are the keys of role for h, a host of s: the keys of the config of
// s, with the keys of the config of h over them.
func (s Spec) KeysOf(
	h Host,
	role HostRole,
) map[string]any {
	keys := maps.Clone(s.Config.Of(role))
	if keys == nil && len(h.Config.Of(role)) > 0 {
		keys = map[string]any{}
	}
	maps.Copy(keys, h.Config.Of(role))

	return keys
}

// HostRole is a component of osapi that a host runs.
type HostRole string

// The roles of a host.
const (
	RoleNATS       HostRole = "nats"
	RoleController HostRole = "controller"
	RoleAgent      HostRole = "agent"
)

// Values are the roles of a host.
func (HostRole) Values() []HostRole {
	return []HostRole{RoleNATS, RoleController, RoleAgent}
}

// Valid reports whether r is a role of a host.
func (r HostRole) Valid() bool {
	return slices.Contains(r.Values(), r)
}

// Platform is the OS and the CPU of a binary of osapi.
type Platform string

// The platforms of a binary of osapi.
const (
	PlatformLinuxAMD64 Platform = "linux/amd64"
	PlatformLinuxARM64 Platform = "linux/arm64"
)

// Values are the platforms of a binary.
func (Platform) Values() []Platform {
	return []Platform{PlatformLinuxAMD64, PlatformLinuxARM64}
}

// Valid reports whether p is a platform of a binary.
func (p Platform) Valid() bool {
	return slices.Contains(p.Values(), p)
}

// KV is the part of a NATS client that a Store uses.
type KV interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVCreate(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVUpdate(
		ctx context.Context,
		bucket string,
		key string,
		value []byte,
		revision uint64,
	) (uint64, error)
	KVDeleteRevision(ctx context.Context, bucket string, key string, revision uint64) error
}

// The errors of a spec.
var (
	// ErrConflict is a write whose revision is not the revision of the
	// spec: another writer changed it after the read.
	ErrConflict = errors.New("the Cluster spec changed after it was read")
	// ErrInvalid is a spec that breaks a rule.
	ErrInvalid = errors.New("the Cluster spec is not valid")
)

// Progress is the record of the rollout of the plan of one revision of the
// spec: the failures that it allows, when each batch started, the state of
// each gate, and the end of each host. Only the controller writes it.
type Progress struct {
	// Revision is the revision of the spec whose plan the record follows.
	Revision    uint64          `json:"revision"`
	MaxFailures int             `json:"max_failures"`
	Batches     []BatchProgress `json:"batches"`
	// Hosts are the ends of the hosts, by machine ID. A host with no end is
	// not in it.
	Hosts map[string]HostEnd `json:"hosts,omitempty"`
	// Runs are the upgrades of the hosts that run, by machine ID: its step,
	// its versions and its start. The end of a host takes its run.
	Runs map[string]HostRun `json:"runs,omitempty"`
}

// HostRun is the upgrade of a host of the plan while it runs: its step, the
// version of osapi of its agent before, the version of the spec, when it
// started, and the count of the rows of the ledger of the migrations of its
// host then.
type HostRun struct {
	Step    HostStep  `json:"step"`
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
	Started time.Time `json:"started"`
	Ledger  int       `json:"ledger,omitempty"`
}

// HostStep is the step of the upgrade of a host that runs.
type HostStep string

// The steps of the upgrade of a host.
const (
	// StepQuiet is a host that the reconciler drained: it waits for the jobs
	// that run on it.
	StepQuiet HostStep = "quiet"
	// StepSent is a host whose install update is sent.
	StepSent HostStep = "sent"
	// StepRestart is a host whose install update answered: its agent restarts,
	// and the reconciler waits for the new process to be Ready.
	StepRestart HostStep = "restart"
)

// Values are the steps of the upgrade of a host.
func (HostStep) Values() []HostStep {
	return []HostStep{StepQuiet, StepSent, StepRestart}
}

// Valid reports whether s is a step of the upgrade of a host.
func (s HostStep) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// BatchProgress is the record of one batch: its hosts, as the plan has them,
// its gates, and when it started, zero before.
type BatchProgress struct {
	Hosts   []string       `json:"hosts"`
	Gates   []GateProgress `json:"gates,omitempty"`
	Started time.Time      `json:"started,omitzero"`
}

// GateProgress is the record of one gate: the gate of the plan, with each of
// its fields, its state, which is empty until the rollout gets to its batch,
// and who decided, when and why.
type GateProgress struct {
	Gate

	State  GateState `json:"state,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at,omitzero"`
	Reason string    `json:"reason,omitempty"`
}

// HostEnd is the end of a host of a rollout: done, failed or held, the error
// of a host that failed or why it is held, and when.
type HostEnd struct {
	State HostState `json:"state"`
	Error string    `json:"error,omitempty"`
	At    time.Time `json:"at"`
	// From, To, Started and Ledger are of the run of the host, when it had
	// one.
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
	Started time.Time `json:"started,omitzero"`
	Ledger  int       `json:"ledger,omitempty"`
}

// HostState is the state of a host of a rollout.
type HostState string

// The states of a host of a rollout.
const (
	// HostWaiting is a host whose batch did not start.
	HostWaiting HostState = "waiting"
	// HostRunning is a host whose batch started, and whose update has no end.
	HostRunning HostState = "running"
	// HostDone is a host whose update ended with no error.
	HostDone HostState = "done"
	// HostFailed is a host whose update ended with an error.
	HostFailed HostState = "failed"
	// HostHeld is a host whose agent was not in the registry one minute after
	// its batch started. It is not a failure.
	HostHeld HostState = "held"
)

// Values are the states of a host of a rollout.
func (HostState) Values() []HostState {
	return []HostState{HostWaiting, HostRunning, HostDone, HostFailed, HostHeld}
}

// Valid reports whether s is a state of a host of a rollout.
func (s HostState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// GateState is the state of a gate of a rollout.
type GateState string

// The states of a gate.
const (
	// GateWaiting is a gate whose batch the rollout did not get to.
	GateWaiting GateState = "waiting"
	// GatePending is a gate of the next batch that waits for an admin.
	GatePending GateState = "pending"
	// GateApproved is a gate that an admin approved.
	GateApproved GateState = "approved"
	// GateDenied is a gate that an admin denied: the rollout stops.
	GateDenied GateState = "denied"
)

// Values are the states of a gate.
func (GateState) Values() []GateState {
	return []GateState{GateWaiting, GatePending, GateApproved, GateDenied}
}

// Valid reports whether s is a state of a gate.
func (s GateState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// BatchState is the state of a batch of a rollout.
type BatchState string

// The states of a batch.
const (
	// BatchWaiting is a batch that the rollout did not get to.
	BatchWaiting BatchState = "waiting"
	// BatchPending is the next batch, with a gate that waits for an admin.
	BatchPending BatchState = "pending"
	// BatchRunning is a batch that started, with a host that has no end.
	BatchRunning BatchState = "running"
	// BatchDone is a batch that started, whose hosts each have an end.
	BatchDone BatchState = "done"
)

// Values are the states of a batch.
func (BatchState) Values() []BatchState {
	return []BatchState{BatchWaiting, BatchPending, BatchRunning, BatchDone}
}

// Valid reports whether s is a state of a batch.
func (s BatchState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// RolloutState is the state of the rollout of the spec.
type RolloutState string

// The states of a rollout.
const (
	// RolloutNone is a spec with no plan.
	RolloutNone RolloutState = "none"
	// RolloutRunning is a rollout with a batch that runs.
	RolloutRunning RolloutState = "running"
	// RolloutWaiting is a rollout whose next batch has a pending gate.
	RolloutWaiting RolloutState = "waiting"
	// RolloutStopped is a rollout with more failed hosts than it allows, or
	// with a denied gate: no other host starts.
	RolloutStopped RolloutState = "stopped"
	// RolloutDone is a rollout whose hosts each have an end.
	RolloutDone RolloutState = "done"
)

// Values are the states of a rollout.
func (RolloutState) Values() []RolloutState {
	return []RolloutState{RolloutNone, RolloutRunning, RolloutWaiting, RolloutStopped, RolloutDone}
}

// Valid reports whether s is a state of a rollout.
func (s RolloutState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// Status is the rollout of the spec as a person reads it: the state of the
// rollout, of each batch, of each gate and of each host, from the plan and
// the record. The API makes it, and the CLI and the UI print it.
type Status struct {
	_ struct{} `schema:"ClusterRolloutStatus" title:"Rollout"`

	Revision    int               `json:"revision"               doc:"The revision of the spec whose plan the rollout follows, which a resume names. 0 with no plan." example:"7"`
	State       RolloutState      `json:"state"                  doc:"The state of the rollout: none, running, waiting, stopped or done."                             example:"waiting" render:"status"`
	Failures    int               `json:"failures"               doc:"The count of failed hosts."                                                                     example:"0"`
	MaxFailures int               `json:"max_failures"           doc:"The count of failed hosts that the rollout allows. One more stops it."                          example:"1"                       label:"Max failures"`
	Gate        string            `json:"gate,omitempty"         doc:"The ID of the gate that waits for an admin, which approve and deny name."                       example:"7-2"                                          none:"none"`
	StateCounts map[HostState]int `json:"state_counts,omitempty" doc:"The count of the hosts in each state."                                                                                            label:"Hosts"`
	Resumable   bool              `json:"resumable,omitempty"    doc:"Whether the rollout has a failed host, a held host or a denied gate, which a resume retries."`
	Batches     []BatchStatus     `json:"batches"                doc:"Each batch, in order."                                                                                                                                             empty:"The Cluster spec has no rollout." table:"sections"`
}

// BatchStatus is one batch of a rollout: its number, its state, when it
// started, its gates and its hosts.
type BatchStatus struct {
	_ struct{} `schema:"ClusterBatchStatus"`

	Number  int          `json:"number"           doc:"The number of the batch, from 1."                            example:"2"`
	State   BatchState   `json:"state"            doc:"The state of the batch: waiting, pending, running or done."  example:"pending" render:"status"`
	Started time.Time    `json:"started,omitzero" doc:"When the batch started. Absent before."                                                        none:"not yet"`
	Ended   time.Time    `json:"ended,omitzero"   doc:"When the last host of the batch got its end. Absent before."                                   none:"not yet" label:"Ended"`
	Gates   []GateStatus `json:"gates,omitempty"  doc:"The gates that open the batch."`
	Hosts   []HostStatus `json:"hosts"            doc:"The hosts of the batch, in the order of the plan."`
}

// GateStatus is one gate of a batch: its ID, its kind, its state, and who
// decided, when and why.
type GateStatus struct {
	_ struct{} `schema:"ClusterGateStatus"`

	ID     string    `json:"id"               doc:"The ID of the gate: the revision of the spec and the number of its batch." example:"7-2"`
	Kind   GateKind  `json:"kind"             doc:"The kind of the gate."                                                     example:"approval"`
	State  GateState `json:"state"            doc:"The state of the gate: waiting, pending, approved or denied."              example:"pending"  render:"status"`
	By     string    `json:"by,omitempty"     doc:"The subject of the token that decided."                                                                       label:"Decided by"`
	At     time.Time `json:"at,omitzero"      doc:"When the gate became pending, or when an admin decided."`
	Reason string    `json:"reason,omitempty" doc:"Why an admin denied the gate."`
}

// HostStatus is one host of a rollout: who it is, its state, and its end.
type HostStatus struct {
	_ struct{} `schema:"ClusterHostStatus"`

	MachineID  string          `json:"machine_id"           doc:"The machine ID of the agent of the host."                                                                                                                                                                                   example:"d530664edc1c431eb5ef1e9dfd6617a5" label:"Machine ID" table:"-"`
	Address    string          `json:"address"              doc:"The address of the host in the spec."                                                                                                                                                                                       example:"192.0.2.11"`
	Hostname   string          `json:"hostname,omitempty"   doc:"The hostname of the agent of the host, from the registry. Absent when it is not there."                                                                                                                                     example:"web-01"                                                        none:"-"`
	State      HostState       `json:"state"                doc:"The state of the host: waiting, running, done, failed or held."                                                                                                                                                             example:"done"                                                                         render:"status"`
	Error      string          `json:"error,omitempty"      doc:"Why the update of the host failed, or why it is held."`
	At         time.Time       `json:"at,omitzero"          doc:"When the host got its end."                                                                                                                                                                                                                                            label:"Ended"`
	Step       HostStep        `json:"step,omitempty"       doc:"The step of the upgrade of a host that runs: quiet, the drain that waits for the jobs that run on it; sent, the install update; restart, the wait for the new agent."                                                       example:"quiet"                                                         none:"-"`
	From       string          `json:"from,omitempty"       doc:"The version of osapi of the agent of the host when its upgrade started."                                                                                                                                                    example:"0.2.0"                                                         none:"-"`
	To         string          `json:"to,omitempty"         doc:"The version of osapi of the spec that the upgrade installs."                                                                                                                                                                example:"0.3.0"                                                         none:"-"`
	Started    time.Time       `json:"started,omitzero"     doc:"When the upgrade of the host started. Absent before."                                                                                                                                                                                                                                               none:"not yet"`
	Jobs       *int            `json:"jobs,omitempty"       doc:"The count of the jobs that run on the agent of the host, from the registry, while its upgrade waits for them."                                                                                                              example:"2"                                                             none:"-"`
	Migrations []HostMigration `json:"migrations,omitempty" doc:"The migrations of the upgrade of the host: each migration of the build of the controller that did not run on the host before its upgrade started, with its state in the ledger that the agent sends with its registration."                                                               table:"-"`
}

// HostMigration is one migration of the upgrade of a host: its order, its
// name, its module, its state, when it ran or failed, and why it did not
// run.
type HostMigration struct {
	_ struct{} `schema:"ClusterHostMigration"`

	Number int       `json:"number"        doc:"The order of the migration in its module."                                                         example:"5"`
	Name   string    `json:"name"          doc:"The name of the migration, such as move-audit-log, or acme.move-store of an extension."            example:"move-audit-log"`
	Module string    `json:"module"        doc:"The Go module of the migration: osapi, or the module of an extension."                             example:"github.com/osapi-io/osapi"`
	State  string    `json:"state"         doc:"The state of the migration on the host: ran, pending or failed."                                   example:"ran"                       render:"status"`
	Time   time.Time `json:"time,omitzero" doc:"When the install ran the migration, or when it failed. Absent for a pending migration."`
	Why    string    `json:"why,omitempty" doc:"Why the migration did not run: the error of its last run, or the migration that failed before it."`
}
