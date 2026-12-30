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
