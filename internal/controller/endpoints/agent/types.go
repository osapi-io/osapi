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
	"time"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ListInput is the input of list, which has none.
type ListInput struct {
	Target string `json:"target,omitempty" in:"query" validate:"omitempty,max=255" doc:"Only the agents that a job to this target reaches, by the rule of the job routing: _all or _any, each agent that takes jobs; a label such as group:web, each agent whose value is web or starts with web., such as web.dev; or a hostname or a machine ID. A drained or a cordoned agent counts: it gets the job after its undrain." flag:"target" short:"T"`
}

// GetInput names the agent to read.
type GetInput struct {
	Hostname string `json:"hostname" in:"path" validate:"required,min=1,max=255" doc:"The hostname of the agent to retrieve."`
}

// DrainInput names the agent to drain.
type DrainInput struct {
	Hostname string `json:"hostname" in:"path" validate:"required,min=1,max=255" doc:"The hostname of the agent to drain."`
}

// UndrainInput names the agent to undrain.
type UndrainInput struct {
	Hostname string `json:"hostname" in:"path" validate:"required,min=1,max=255" doc:"The hostname of the agent to undrain."`
}

// Message is the answer of an action: a sentence that says what occurred.
// It is an alias of a struct with no name, so the spec has it in place, as
// the hand-written spec does.
type Message = struct {
	Message string `json:"message"`
}

// ListAgentsResponse is the agents that report.
type ListAgentsResponse struct {
	Items      []Info `json:"items"       doc:"The active agents."             empty:"An agent appears here once it starts and connects."`
	TotalItems int    `json:"total_items" doc:"Total number of active agents."`
}

// Info is one agent: its identity, its host's facts and its state. The
// spec names its schema for the type, so the name stays Info, as the
// hand-written spec and the clients made from it have it.
type Info struct {
	_ struct{} `schema:"AgentInfo"`

	Hostname          string                      `json:"hostname"                      doc:"The hostname of the agent."`
	MachineID         string                      `json:"machine_id,omitempty"          doc:"The permanent machine identifier."`
	State             types.AgentState            `json:"state"                         doc:"The scheduling state of the agent: Ready, Draining, Cordoned, Pending, or Refused when the controller refuses its results because its keys are not the admitted keys. A drain that the agent has not applied yet is Draining."                                                                                                                                                                              render:"status"`
	Conditions        []NodeCondition             `json:"conditions,omitempty"          doc:"The conditions that hold now, such as HighLoad. A condition that does not hold is not in the list."                                                                                                                                                                                                                                                                                                                           none:"-"`
	Labels            map[string]string           `json:"labels,omitempty"              doc:"The labels that select the agent: the labels of its join token, then the labels of the controller's config of the agent over them, less each key of the join token that the config removes. They select the hosts of a label target, the agents that open the secrets of a job, and the hosts of the scope of a token or a vault. A registration that the admitted key of the agent did not sign has none."`
	LabelOwners       map[string]types.LabelOwner `json:"label_owners,omitempty"        doc:"The owner of each label of labels: file, a key that the stored Cluster spec declares for the host of the agent, which osapi cluster apply changes, or hand, a key that a person sets with osapi client agent config update. Absent when the controller cannot read the spec."                                                                                                                                                                label:"Label owners"`
	ReportedLabels    map[string]string           `json:"reported_labels,omitempty"     doc:"The labels that the agent reports and that the controller does not count: a key that neither its join token nor the controller's config sets, or a different value."                                                                                                                                                                                                                                                                         label:"Reported labels"       table:"-"`
	StartedAt         time.Time                   `json:"started_at,omitzero"           doc:"When the agent process started."                                                                                                                                                                                                                                                                                                                                                                            render:"age"                     label:"Age"`
	LoadAverage       *LoadAverageResponse        `json:"load_average,omitempty"                                                                                                                                                                                                                                                                                                                                                                                                                                                          label:"Load"`
	OSInfo            *OSInfoResponse             `json:"os_info,omitempty"                                                                                                                                                                                                                                                                                                                                                                                                                                                               label:"OS"`
	Version           string                      `json:"version,omitempty"             doc:"The build version of the agent binary. Absent for an agent that does not report it."                                                                                                                                                                                                                                                                                                                                                                                                 example:"v1.4.0"`
	Build             string                      `json:"build,omitempty"               doc:"Who built the binary of the agent, from the signature of the fleet of its SHA-256: release vX, built by this fleet, key N, signed by a key that is revoked or that the fleet does not have, or not signed. Absent for an agent that does not report the SHA-256 of its binary, or when the controller cannot read the signatures."                                                                                                                                                   example:"built by this fleet, key 2"`
	BinarySHA256      string                      `json:"binary_sha256,omitempty"       doc:"The SHA-256 of the binary of the agent. Absent for an agent that does not report it."                                                                                                                                                                                                                                                                                                                       render:"short=16"                label:"Binary SHA-256"        table:"-"`
	ExtensionCount    string                      `json:"extension_count,omitempty"     doc:"The count of the extensions of the agent, then differs when its list is different from the list of the controller that answered, such as 3 differs. Absent when the agent and the controller have no extension."                                                                                                                                                                                                                             label:"Extensions"`
	ExtensionsDiffer  bool                        `json:"extensions_differ,omitempty"   doc:"The list of the extensions of the agent is different from the list of the controller that answered: an extension that only one has, or one at another module version. Each row of extensions says how."                                                                                                                                                                                                                                                                    table:"-"`
	GohaiVersion      string                      `json:"gohai_version,omitempty"       doc:"The version of gohai in the agent binary, which collects the facts. Absent for an agent that does not report it."                                                                                                                                                                                                                                                                                                                            label:"Gohai version"         table:"-" example:"v1.33.0"`
	Extensions        []types.Extension           `json:"extensions,omitempty"          doc:"The extensions of the agent binary, each kind, with what the Go checksum database says of each hash and how each differs from the extensions of the controller that answered, then each extension that only the controller has."                                                                                                                                                                                                             label:"Extension list"        table:"-"`
	ConfigVersion     int                         `json:"config_version,omitempty"      doc:"The version of the controller's config of the agent that the agent applied. Absent when it applied none."                                                                                                                                                                                                                                                                                                                                                                            example:"2"`
	ConfigWanted      int                         `json:"config_wanted,omitempty"       doc:"The version of the config that the controller holds for the agent. Absent when it holds none."                                                                                                                                                                                                                                                                                                                                                                                       example:"3"`
	ConfigBehind      bool                        `json:"config_behind,omitempty"       doc:"The agent has not applied the newest config that the controller holds for it yet: it applies it in 10 seconds, or it cannot reach the controller's config."`
	Fingerprint       string                      `json:"fingerprint,omitempty"         doc:"The SHA256 fingerprint of the agent's PKI public key. Empty until the agent loads its keys."                                                                                                                                                                                                                                                                                                                                                                               table:"-"`
	ControllerKey     string                      `json:"controller_key,omitempty"      doc:"The fingerprint of the controller key that the agent verifies jobs with."                                                                                                                                                                                                                                                                                                                                                                    label:"Controller key"        table:"-"`
	ControllerKeyNext string                      `json:"controller_key_next,omitempty" doc:"The fingerprint of the key that the controller switches to, which the agent has: empty when no rotation of the controller's key is in progress, or the agent has not taken it yet."                                                                                                                                                                                                                                                          label:"Controller key next"   table:"-"`
	NATSCertNext      string                      `json:"nats_cert_next,omitempty"      doc:"The fingerprint of the NATS server's next certificate, which the agent trusts during a rotation of it."                                                                                                                                                                                                                                                                                                                                      label:"NATS certificate next" table:"-"`
	FIPS              string                      `json:"fips,omitempty"                doc:"The FIPS 140-3 mode of the agent's process, then what is not approved, by kind, such as off · 1 TLS listener not approved, or approved. pki tls has the section, with each reason."                                                                                                                                                                                                                                                          label:"FIPS"`
	FIPSMode          types.FIPSMode              `json:"fips_mode,omitempty"           doc:"The FIPS 140-3 mode of the agent's process: off, on or only."                                                                                                                                                                                                                                                                                                                                                                                label:"FIPS mode"             table:"-"`
	FIPSApproved      *bool                       `json:"fips_approved"                 doc:"Whether the agent's process is in FIPS 140-3 mode and each TLS listener and each algorithm is approved: the FIPS verdict that ends in approved. Null when the agent reports no crypto."                                                                                                                                                                                                                                       none:"unknown" label:"FIPS approved"         table:"-"`
	PendingChanges    *int                        `json:"pending_changes"               doc:"The number of the changes on the host that wait for the controller's confirm, which osapi client node pending list shows: 0 when the host has none. Null when the agent could not read them."                                                                                                                                                                                                                                 none:"unknown" label:"Pending"                         example:"1"`
	Crypto            *cryptoreport.Report        `json:"crypto,omitempty"              doc:"The crypto of the agent's process: the Go Cryptographic Module, its FIPS 140-3 mode, each TLS listener, and each algorithm with whether it is approved."                                                                                                                                                                                                                                                                                                                   table:"-"`
	NATS              *natsconn.Connection        `json:"nats,omitempty"                doc:"The NATS server that the agent is on, from its heartbeat."                                                                                                                                                                                                                                                                                                                                                                                   label:"NATS"`
	RegisteredAt      time.Time                   `json:"registered_at,omitzero"        doc:"When the agent last refreshed its heartbeat."                                                                                                                                                                                                                                                                                                                                                               render:"age"                     label:"Last seen"             table:"-"`
	Uptime            string                      `json:"uptime,omitempty"              doc:"The system uptime."                                                                                                                                                                                                                                                                                                                                                                                                                                                        table:"-"`
	Memory            *MemoryResponse             `json:"memory,omitempty"                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              table:"-"`
	Architecture      string                      `json:"architecture,omitempty"        doc:"CPU architecture."                                                                                                                                                                                                                                                                                                                                                                                                                                                         table:"-" example:"amd64"`
	KernelVersion     string                      `json:"kernel_version,omitempty"      doc:"OS kernel version."                                                                                                                                                                                                                                                                                                                                                                                                                                                        table:"-" example:"5.15.0-91-generic"`
	CPUCount          int                         `json:"cpu_count,omitempty"           doc:"Number of logical CPUs."                                                                                                                                                                                                                                                                                                                                                                                                                                                   table:"-" example:"4"`
	FQDN              string                      `json:"fqdn,omitempty"                doc:"Fully qualified domain name."                                                                                                                                                                                                                                                                                                                                                                                                                                              table:"-" example:"web-01.example.com"`
	ServiceMgr        string                      `json:"service_mgr,omitempty"         doc:"Init system."                                                                                                                                                                                                                                                                                                                                                                                                                                label:"Service manager"       table:"-" example:"systemd"`
	PackageMgr        string                      `json:"package_mgr,omitempty"         doc:"Package manager."                                                                                                                                                                                                                                                                                                                                                                                                                            label:"Package manager"       table:"-" example:"apt"`
	PrimaryInterface  string                      `json:"primary_interface,omitempty"   doc:"Name of the interface used for the default route."                                                                                                                                                                                                                                                                                                                                                                                                                         table:"-" example:"eth0"`
	Interfaces        []NetworkInterfaceResponse  `json:"interfaces,omitempty"                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          table:"-"`
	Routes            []RouteResponse             `json:"routes,omitempty"              doc:"Network routing table entries."                                                                                                                                                                                                                                                                                                                                                                                                                                            table:"-"`
	Limits            *limits.Host                `json:"limits,omitempty"              doc:"The resource limits of each component on the host, the use of osapi.slice and the pressure of the host, and why a directive has no effect there. Absent in the list."                                                                                                                                                                                                                                                                                                      table:"-"`
	LimitConditions   []limits.HostCondition      `json:"limit_conditions,omitempty"    doc:"The conditions of the resource limits that hold now on the host: LimitsDiffer and LimitsNear of the agent and of each controller and NATS server on it. The Limits chip of the Agents page lists each host that has one."`
	Migrations        []MigrationRow              `json:"migrations,omitempty"          doc:"The ledger of the migrations of the host, oldest first: each run of each migration that osapi install ran, as the agent sends it with its registration. A failed run has its error as the result. Absent when the host ran no migration or the agent could not read the ledger."                                                                                                                                                                                           table:"-"`
	BuildMigrations   []clusterspec.HostMigration `json:"build_migrations,omitempty"    doc:"The state of each migration of the build of the controller on the host, from its ledger: each one that did not run, and each one that the build of the controller ran. Absent when there is none."                                                                                                                                                                                                                                                                         table:"-"`
	MissingPrograms   []string                    `json:"missing_programs,omitempty"    doc:"The programs that the agent's behaviors declare and that the host lacks. A behavior fails until its program is installed."                                                                                                                                                                                                                                                                                                                   label:"Missing programs"      table:"-"`
	Facts             map[string]any              `json:"facts,omitempty"               doc:"The fact of each gohai extension, as JSON under its name. The text has one line for each dotted key, such as acme.raid.disks: 2, as gohai's Facts.Flat gives them."                                                                                                                                                                                                                                         render:"flat"                                                  table:"-"`
	Timeline          []TimelineEvent             `json:"timeline,omitempty"            doc:"Agent state transition history."                                                                                                                                                                                                                                                                                                                                                                                                                                           table:"-"`
	KeyStored         bool                        `json:"key_stored"                    doc:"Whether the controller holds this agent's public key, recorded when its enrollment was accepted. False for an agent that has not enrolled since the key store existed, which is what to re-enrol before enabling enforcement."                                                                                                                                                                              render:"-"`
	Verified          bool                        `json:"verified"                      doc:"Whether this agent's registration was signed by its stored key and claims the hostname it enrolled under. Only a verified registration decides where work is routed. True when the controller is not enforcing verification."                                                                                                                                                                               render:"-"`
}

// OSInfoResponse is the host's operating system.
type OSInfoResponse struct {
	Distribution string `json:"distribution"     doc:"The name of the Linux distribution."                                                                                                                                   example:"Ubuntu"`
	Version      string `json:"version"          doc:"The version of the Linux distribution."                                                                                                                                example:"20.04"`
	Family       string `json:"family,omitempty" doc:"The platform family that the agent picks providers by, as gohai names it: debian, suse, rhel and so on. A method runs on a host whose family is one of its platforms." example:"debian"`
}

// LoadAverageResponse is the host's load over 1, 5 and 15 minutes.
type LoadAverageResponse struct {
	OneMin     float32 `json:"1min"  doc:"Load average for the last 1 minute."   example:"0.32" label:"1 min"`
	FiveMin    float32 `json:"5min"  doc:"Load average for the last 5 minutes."  example:"0.28" label:"5 min"`
	FifteenMin float32 `json:"15min" doc:"Load average for the last 15 minutes." example:"0.25" label:"15 min"`
}

// MemoryResponse is the host's memory, in bytes.
type MemoryResponse struct {
	Total int `json:"total" doc:"Total memory in bytes." example:"8388608" render:"bytes"`
	Free  int `json:"free"  doc:"Free memory in bytes."  example:"2097152" render:"bytes"`
	Used  int `json:"used"  doc:"Used memory in bytes."  example:"4194304" render:"bytes"`
}

// NetworkInterfaceResponse is one network interface of the host.
type NetworkInterfaceResponse struct {
	Name   string              `json:"name"             example:"eth0"`
	IPv4   string              `json:"ipv4,omitempty"   example:"192.0.2.10"`
	IPv6   string              `json:"ipv6,omitempty"   example:"fe80::1"`
	MAC    string              `json:"mac,omitempty"    example:"00:11:22:33:44:55"`
	Family types.AddressFamily `json:"family,omitempty" example:"dual"              doc:"IP address family." validate:"enum"`
}

// MigrationRow is one run of one migration on the host, from the ledger of
// the migrations that the agent sends with its registration.
type MigrationRow struct {
	_      struct{}  `schema:"AgentMigration"`
	Name   string    `                        json:"name"   doc:"The name of the migration, such as move-audit-log, or acme.move-store of an extension"`
	Number int       `                        json:"number" doc:"The order of the migration in its module"`
	Module string    `                        json:"module" doc:"The Go module of the migration: osapi, or the module of an extension"`
	Time   time.Time `                        json:"time"   doc:"When the install ran the migration"`
	Build  string    `                        json:"build"  doc:"The version of the build that ran the migration"`
	Result string    `                        json:"result" doc:"ok, or the error of the run"`
}

// NodeCondition is a condition the controller evaluated for the host.
type NodeCondition struct {
	Type               types.ConditionType `json:"type"`
	Reason             string              `json:"reason,omitempty"`
	LastTransitionTime time.Time           `json:"last_transition_time" label:"Since" render:"age"`
}

// RouteResponse is one entry of the host's routing table.
type RouteResponse struct {
	Destination string `json:"destination"      doc:"Destination network address."   example:"0.0.0.0"`
	Gateway     string `json:"gateway"          doc:"Gateway address."               example:"192.0.2.1"`
	Interface   string `json:"interface"        doc:"Network interface name."        example:"eth0"`
	Mask        string `json:"mask,omitempty"   doc:"Network mask in CIDR notation." example:"/0"`
	Metric      int    `json:"metric,omitempty" doc:"Route metric."                  example:"100"`
}

// TimelineEvent is one change of the agent's state.
type TimelineEvent struct {
	Timestamp time.Time     `json:"timestamp"`
	Event     string        `json:"event"`
	Actor     TimelineActor `json:"actor,omitzero"     doc:"Who made the event."                                                     label:"By"`
	Hostname  string        `json:"hostname,omitempty"`
	Message   string        `json:"message,omitempty"  doc:"What happened, such as rejected: unknown host. Who did it is the actor."`
	Error     string        `json:"error,omitempty"`
}

// TimelineActor is who made an event of the timeline: its kind and its name.
type TimelineActor struct {
	Kind string `json:"kind"           doc:"user: a request through the API. join-token: a join token that admitted the machine. system: osapi itself. reconciler: a reconciler of the controller. agent: the machine itself."`
	Name string `json:"name,omitempty" doc:"The subject of the token of a user, the ID of a join token, what acted for system, such as auto_admit or delete_after, the principal of a reconciler, such as reconciler:cluster, and the machine ID of an agent."`
}

// JoinInput is an agent's join: its request, in the body.
type JoinInput struct {
	Body JoinRequest `in:"body" validate:"required"`
}

// JoinRequest is what an agent sends to join: the join token, who it is, its
// two public keys, and its signature over them with its signing key.
type JoinRequest struct {
	Token         secret.Value `json:"token"          validate:"required,max=256"              mask:"password" doc:"The join token, osapi_jt_<id>.<secret>, from osapi controller join token create."`
	MachineID     string       `json:"machine_id"     validate:"required,min=1,max=255"                        doc:"The machine ID of the host."`
	Hostname      string       `json:"hostname"       validate:"required,min=1,max=255"                        doc:"The hostname of the host."`
	PublicKey     string       `json:"public_key"     validate:"required,suite_signing_key"                    doc:"The agent's public signing key, with its suite ID, in base64. The suite gives its size: 1,985 bytes for hybrid."`
	EncryptionKey string       `json:"encryption_key" validate:"required,suite_encryption_key"                 doc:"The agent's public encryption key: base64url, with no padding, of its suite ID and the key. The suite gives its size: 1,250 bytes for hybrid."`
	Signature     string       `json:"signature"      validate:"required,suite_signature"                      doc:"The signature of the request by the signing key, with its suite ID, in base64. The suite gives its size: 3,374 bytes for hybrid."`
}

// JoinResponse is the controller's answer to a join that admits.
type JoinResponse struct {
	_                   struct{} `title:"Join"`
	ControllerPublicKey string   `             json:"controller_public_key" doc:"The controller's public signing key, with its suite ID, in base64, which the agent keeps and checks each job with."`
}

// ConfigGetInput names the agent whose config is read.
type ConfigGetInput struct {
	Hostname string `json:"hostname" in:"path" validate:"required,min=1,max=255" doc:"The hostname of the agent."`
}

// ConfigSetInput names the agent and the labels of its config.
type ConfigSetInput struct {
	Hostname string        `json:"hostname" in:"path" validate:"required,min=1,max=255" doc:"The hostname of the agent."`
	Body     ConfigRequest `json:"body"     in:"body" validate:"required"`
}

// ConfigRequest is the config that the controller gives an agent.
type ConfigRequest struct {
	_ struct{} `schema:"AgentConfigRequest"`

	Labels        map[string]string `json:"labels,omitempty"         validate:"omitempty,hand_labels"       doc:"The labels that a person sets on the agent, as key=value. They replace the labels of the agent's config file with the same keys, and a key that the request does not have goes away. For a host of the Cluster spec, the labels of the spec for the host stay, and a key of them is refused: the cluster file owns it. A key of the join token of such a host that neither the spec nor the request has also goes away."`
	MaxJobs       int               `json:"max_jobs,omitempty"       validate:"omitempty,min=1,max=1000"    doc:"The most jobs of each kind, reads or changes, that the agent runs at the same time. It replaces max_jobs of the agent's config file; empty keeps the file's."`
	LogLevel      types.LogLevel    `json:"log_level,omitempty"      validate:"omitempty,enum"              doc:"The level that the agent logs at: debug, info, warn or error. Empty keeps the level of the agent's config file."`
	FactsInterval string            `json:"facts_interval,omitempty" validate:"omitempty,positive_duration" doc:"How often the agent collects its facts, as a Go duration such as 5m. Empty keeps the interval of the agent's config file."`
}

// ConfigResponse is the config that the controller holds for an
// agent.
type ConfigResponse struct {
	_             struct{}          `title:"Agent config" schema:"AgentConfigResponse"`
	Version       int               `                                                  json:"version"                  doc:"One more at each change; 0 when nothing was set."`
	Labels        map[string]string `                                                  json:"labels,omitempty"         doc:"The labels that the controller gives the agent."`
	MaxJobs       int               `                                                  json:"max_jobs,omitempty"       doc:"The most jobs of each kind, reads or changes, that the agent runs at the same time; empty keeps the agent's config file." label:"Max jobs"`
	LogLevel      types.LogLevel    `                                                  json:"log_level,omitempty"      doc:"The level that the agent logs at; empty keeps the agent's config file."                                                   label:"Log level"`
	FactsInterval string            `                                                  json:"facts_interval,omitempty" doc:"How often the agent collects its facts; empty keeps the agent's config file."                                             label:"Facts interval"`
	UpdatedAt     *time.Time        `                                                  json:"updated_at,omitempty"     doc:"When the config last changed."                                                                                            label:"Updated"        render:"time"`
}
