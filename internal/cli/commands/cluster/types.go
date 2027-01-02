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

package cluster

import (
	"slices"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
)

// ApplyInput is the cluster file of osapi cluster apply.
type ApplyInput struct {
	File          string `json:"file"           validate:"omitempty"                     doc:"The cluster file, as YAML. The default is osapi-cluster.yaml in the directory of the osapi config file, which --osapi-file or OSAPI_OSAPIFILE names. It has url, the URL of the controller, which is https with the address of its host and port 8080 when the file has none; ssh, the user, the private key, which the SSH agent at SSH_AUTH_SOCK can replace, and a jump host; tracing, the otlp_endpoint of the traces of each component, its tls (enabled, server_name and ca_file), and the url where a person views the traces and the controller reads them; tls, the cert_file and the key_file on its host that the API (api) and NATS (nats) serve, which the unit of each loads as credentials; config, the keys of osapi config of nats, of controller and of agent, each with its value, which the Cluster reconciler writes; hosts, each with its address, its roles, its labels and the behaviors that its root broker runs work for, or with remove: true for a host that leaves the cluster, whose line can have its machine_id; binaries, a path for each platform of another OS or CPU; and rollout, which changes the hosts with only the role agent in batches, with max_failures, the failed hosts that it allows, and batches, each with a size, a count such as 1 or a percent such as 25%, and the gates that open it, such as kind: approval. The last item repeats until each host has a batch."`
	Wait          bool   `json:"wait"           validate:"omitempty"                     doc:"After the Cluster reconciler is done, wait until the agent of each host of the file that stays is Ready in the list of the agents, or exit 1 with the state of each one that is not after --wait-timeout."`
	WaitTimeout   string `json:"wait_timeout"   validate:"go_duration,positive_duration" doc:"How long --wait waits for the agents to be Ready, as a Go duration such as 5m."                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             default:"5m"`
	Interval      string `json:"interval"       validate:"go_duration,positive_duration" doc:"How often the run reads the results of the hosts, the rollout and the agents while it waits, as a Go duration such as 2s."                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  default:"2s"`
	DryRun        bool   `json:"dry_run"        validate:"omitempty"                     doc:"Print what the install of this build would change on each host, and change nothing: a copy of this build that only root can write runs its install --dry-run on each host, and the run removes it."`
	AllowUnsigned bool   `json:"allow_unsigned" validate:"omitempty"                     doc:"Install the binaries with no signature of the fleet: a development build. The run asks the controller to sign nothing, each install of a host gets --allow-unsigned, and the spec allows it for the upgrades of the agents. Each host gets /etc/osapi/privileged/allow-unsigned."`
}

// ApplyOutput is where a person reaches the controller, its first admin
// token, the config of the CLI that has both, and what the command did on each
// host.
type ApplyOutput struct {
	_        struct{} `title:"Cluster"`
	URL      string   `                json:"url"      label:"URL"`
	Token    string   `                json:"token"    label:"Admin token"`
	Revision int      `                json:"revision" label:"Revision"    doc:"The revision of the Cluster spec that the command wrote, or of the spec of the controller when it was the same."`
	Config   string   `                json:"config"   label:"Config"      doc:"The config of the CLI that the command wrote, with the URL, the fingerprint of the certificate and the token. Give it to osapi with -f. It is empty when the run installed an agent on this computer whose config has that path: the command leaves the config of the agent as it is." none:"none: the file is now the config of the agent of this computer, so keep the token"`
	// StateCounts is the count of the hosts of the file in each state.
	StateCounts map[HostState]int `json:"state_counts" label:"Hosts" doc:"The count of the hosts of the file in each state."`
	// Hosts is each host of the file, with what the run did on it. Only
	// --json shows the list: a person reads the counts and Attention.
	Hosts []HostResult `json:"hosts" render:"-"`
	// Attention is each host of Hosts with an error: a late host, a failed
	// or held host of the rollout, or an agent that is not Ready.
	Attention []HostResult `json:"attention,omitempty" label:"Hosts that need attention" doc:"Each host with an error: late, failed or held in the rollout, or with an agent that is not Ready. The error tells what to do."`
	// Binaries are the binaries that the run installed, by platform.
	Binaries []BinaryResult `json:"binaries"`
	// Dropped are the hosts that the spec had and that the file does not
	// have.
	Dropped []DroppedHost `json:"dropped,omitempty" doc:"The hosts that the Cluster spec had, that the file does not have, and that the controller still admits. Each one keeps osapi. Its line, in the hosts of the file, removes it." label:"Dropped hosts, which keep osapi" table:"blocks"`
	// Rollout is the rollout of the spec at the end of the wait, for a spec
	// with a plan.
	Rollout *RolloutResult `json:"rollout,omitempty" doc:"The rollout of the plan of the spec, at the end of the wait: its state, the gate that waits for an admin, the failures, the failures that it allows, and the command that it waits for." label:"Rollout"`
	// Removed are the binaries that the run removed from the object store.
	Removed []string `json:"removed,omitempty" doc:"The binaries of osapi, osapi-<version>-<os>-<arch>, that the run removed from the object store before its uploads: the Cluster spec on the controller did not name them, so no host moves to them, and the run did not upload them. A file with another name stays." label:"Removed binaries"`
}

// StatusInput is whether osapi cluster status watches the Cluster spec, and
// how often it reads it.
type StatusInput struct {
	Watch    bool   `json:"watch"    validate:"omitempty"                     doc:"Show the live view of the hosts and of the rollout until each host of the spec is done at its revision, or the rollout is done or stopped. A gate that waits for an admin does not end it. It exits 1 when the rollout stopped, or when the reconciler cannot get a late host done."`
	Interval string `json:"interval" validate:"go_duration,positive_duration" doc:"How often --watch reads the Cluster spec, the results of the hosts and the rollout, as a Go duration such as 2s."                                                                                                                                                                    default:"2s"`
}

// StatusOutput is the state of each host of the Cluster spec at its
// revision, and the rollout of the spec.
type StatusOutput struct {
	_ struct{} `title:"Cluster"`
	// Revision is the revision of the Cluster spec.
	Revision int `json:"revision" doc:"The revision of the Cluster spec, 0 when the controller has none."`
	// StateCounts is the count of the hosts of the spec in each state.
	StateCounts map[HostState]int `json:"state_counts" label:"Hosts" doc:"The count of the hosts of the spec that stay, in each state: done, waiting, running, late, failed or held."`
	// Hosts is each host of the spec that stays, with its state. Only
	// --json shows the list.
	Hosts []HostResult `json:"hosts" render:"-"`
	// Attention is each host of Hosts with an error.
	Attention []HostResult `json:"attention,omitempty" label:"Hosts that need attention" doc:"Each host that is late, or failed or held in the rollout. The error tells what to do."`
	// Rollout is the rollout of the spec, for a spec with a plan.
	Rollout *RolloutResult `json:"rollout,omitempty" doc:"The rollout of the plan of the spec: its state, the gate that waits for an admin, the failures, the failures that it allows, and the command that it waits for." label:"Rollout"`
}

// RolloutResult is the rollout of the spec that apply wrote, at the end of
// its wait, and the command that it waits for.
type RolloutResult struct {
	Revision    int    `json:"revision"`
	State       string `json:"state"          render:"status"`
	Gate        string `json:"gate,omitempty"                 doc:"The gate that waits for an admin."                                                                          none:"none"`
	Failures    int    `json:"failures"`
	MaxFailures int    `json:"max_failures"                                                                                                                                                label:"Max failures"`
	Next        string `json:"next,omitempty"                 doc:"The command that the rollout waits for: an approval of its gate, or a resume of its failed and held hosts." none:"none"`
}

// BinaryResult is the binary of osapi for one platform of the run, and
// whether the run verified it.
type BinaryResult struct {
	Platform string `json:"platform"`
	Source   string `json:"source"             doc:"The release that the binary is from, or its path on this computer."`
	Verified bool   `json:"verified,omitempty" doc:"Whether the binary has the SHA-256 that the release gives, and the release workflow of osapi signed the release. A binary on this computer has no such check." none:"not a verified release"`
	Key      int    `json:"key,omitempty"      doc:"The number of the build key of the fleet that signed the binary, which an agent checks before it installs it."                                                 none:"not signed"             label:"Build key"`
}

// DroppedHost is a host that keeps osapi after its line left the file, and
// the line that removes it.
type DroppedHost struct {
	Address   string `json:"address"`
	MachineID string `json:"machine_id" label:"Machine ID"`
	Line      string `json:"line"       label:"Line that removes it" doc:"The line that takes the host out of the cluster."`
}

// ValidateInput is the cluster file of osapi cluster validate.
type ValidateInput struct {
	File string `json:"file" validate:"omitempty" doc:"The cluster file of osapi cluster apply. The default is osapi-cluster.yaml in the directory of the osapi config file."`
}

// ValidateOutput is whether the cluster file is valid, each problem, and the
// fix of each rule that a problem breaks, in the shape of osapi config
// validate.
type ValidateOutput struct {
	_        struct{}              `title:"Cluster file"`
	File     string                `                     json:"file"`
	Valid    bool                  `                     json:"valid"`
	Problems []clusterspec.Problem `                     json:"problems"`
	// Fixes are the fix of each rule a problem breaks, by rule.
	Fixes map[string]any `json:"fixes,omitempty"`
}

// ResetInput is the cluster file of osapi cluster reset, and the
// confirmation of the person.
type ResetInput struct {
	File string `json:"file" validate:"required" doc:"The cluster file of osapi cluster apply."`
	Yes  bool   `json:"yes"  validate:"required" doc:"Confirm the reset, which removes osapi and all of its state from each host of the file, the audit log and the keys included. Without it, the command changes nothing."`
}

// ResetOutput is what osapi cluster reset did on each host.
type ResetOutput struct {
	_     struct{}     `title:"Cluster"`
	Hosts []HostResult `                json:"hosts"`
}

// HostResult is what a command of the cluster group did on one host of the
// file.
type HostResult struct {
	Address string    `json:"address"`
	Roles   []Role    `json:"roles"`
	State   HostState `json:"state"   render:"status"`
	// Error is why apply did not see the host at the revision of the spec, or why
	// reset did not reach a host with remove.
	Error string `json:"error,omitempty"`
	// Changes are the steps that the install of this build would change on
	// the host, with --dry-run, each as behavior method item.
	Changes []string `json:"changes,omitempty"`
	// Migrations are the migrations of this build on the host, with
	// --dry-run: the state of each one, and what each pending one changes.
	Migrations []install.Migration `json:"migrations,omitempty"`
}

// HostState is what a command of the cluster group did on a host, or the
// state of the host at the revision of the Cluster spec.
type HostState string

// The states of a host.
const (
	// HostInstalled is a host that got osapi from this run.
	HostInstalled HostState = "installed"
	// HostUpdated is a host that had the config of an agent, which apply
	// installed again with the build of this run and the values of the
	// file.
	HostUpdated HostState = "updated"
	// HostUnchanged is a host that had the config of an agent, and whose
	// build, configs, units, drop-ins and labels had the values of the run
	// already: apply changed nothing on it.
	HostUnchanged HostState = "unchanged"
	// HostPlanned is a host of the plan of a rollout that had the config of
	// an agent: apply changed nothing on it, and the Cluster reconciler
	// updates it in its batch.
	HostPlanned HostState = "planned"
	// HostChanges is a host that the install of this build would change: the
	// state of apply --dry-run.
	HostChanges HostState = "changes"
	// HostSkipped is a host with no osapi, which reset has nothing to
	// remove from.
	HostSkipped HostState = "skipped"
	// HostRemoved is a host whose osapi reset removed.
	HostRemoved HostState = "removed"
	// HostLeaving is a host with remove, which apply does not connect to:
	// the Cluster reconciler removes osapi from it through its agent.
	HostLeaving HostState = "leaving"
	// HostUnreachable is a host with remove that reset cannot connect to.
	HostUnreachable HostState = "unreachable"
	// HostDone is a host that the Cluster reconciler is done with at the
	// revision of the spec.
	HostDone HostState = "done"
	// HostWaiting is a host that waits for the Cluster reconciler, for its
	// batch, or for its agent to be Ready.
	HostWaiting HostState = "waiting"
	// HostRunning is a host of a batch that runs, whose update has no end.
	HostRunning HostState = "running"
	// HostLate is a host that the Cluster reconciler ran at the revision and
	// is not done with, or that a paused reconciler does not run.
	HostLate HostState = "late"
	// HostFailed is a host whose update ended with an error.
	HostFailed HostState = "failed"
	// HostHeld is a host of the rollout whose agent was not in the registry
	// one minute after its batch started.
	HostHeld HostState = "held"
	// HostReady is a host whose agent is Ready.
	HostReady HostState = "ready"
)

// File is a cluster file: the hosts of osapi, and how to reach them.
type File struct {
	// URL is where a person reaches the controller: its API and its UI. Load
	// gives a file with none the address of the host of the controller.
	URL string `yaml:"url" validate:"omitempty,http_url"`
	// SSH is how the command reaches each host.
	SSH SSH `yaml:"ssh"`
	// Hosts are the hosts of the cluster.
	Hosts Hosts `yaml:"hosts" validate:"required,min=1,no_problem,dive"`
	// Tracing is where each new component sends its traces, with the keys of
	// telemetry.tracing of the config of a component. None sends none.
	Tracing *Tracing `yaml:"tracing"`
	// TLS are the certificates that the API and NATS serve in place of a
	// self-signed one, from files that their host has.
	TLS TLS `yaml:"tls"`
	// Config is the config of each component in the Cluster spec, which the
	// Cluster reconciler writes: the install does not set its keys.
	Config clusterspec.Config `yaml:"config"`
	// Binaries are the binaries of osapi for a host of another OS or CPU
	// than this binary, by platform, linux/amd64 or linux/arm64, to a
	// path. A platform with none gets the binary of the release of this
	// binary.
	Binaries map[string]string `yaml:"binaries"`
	// Rollout stages the change of the hosts with only the role agent in
	// batches, which the Cluster reconciler runs. None changes each host at
	// the same time.
	Rollout *Rollout `yaml:"rollout"`
}

// Rollout is the rollout block of a cluster file: the items that make the
// batches, and the count of failed hosts that the rollout allows. The block
// gives max_failures, as no value in the code takes its place.
type Rollout struct {
	MaxFailures *int    `yaml:"max_failures" validate:"required,min=0,max=1000"`
	Batches     []Batch `yaml:"batches"      validate:"required,min=1,max=64,dive"`
}

// Batch is one item of the batches of a rollout: its strategy, which makes
// the hosts of a batch, and the gates that open each batch that it makes.
// Size is the one strategy: a count of hosts, or a percent of the hosts of
// the plan. A later strategy, such as a label, is another field.
type Batch struct {
	Size  string             `yaml:"size"  validate:"required,max=5"`
	Gates []clusterspec.Gate `yaml:"gates" validate:"omitempty,max=4,dive"`
}

// SSH is the user and the private key of the connection to each host, and
// the jump host that it goes through, if any. The connection also offers
// the keys of the SSH agent at SSH_AUTH_SOCK, after the key, and with no
// key it offers only those.
type SSH struct {
	User string `yaml:"user" validate:"required"`
	Key  string `yaml:"key"`
	Jump *Jump  `yaml:"jump"`
}

// Jump is a jump host that the connection to each host goes through, as
// ProxyJump of OpenSSH, for hosts that this computer cannot reach: its
// address, a host or host:port, and the user and the private key of the
// connection to it, which are those of ssh when the file gives none. Its
// key must be in ~/.ssh/known_hosts, as the key of each host must.
type Jump struct {
	Address string `yaml:"address" validate:"required"`
	User    string `yaml:"user"`
	Key     string `yaml:"key"`
}

// Tracing is the OTLP endpoint, host:port, that NATS, the controller and
// each agent of a new install send their traces to, and the TLS of that
// connection. URL is where a person views the traces, and where the
// controller reads them.
type Tracing struct {
	OTLPEndpoint string     `yaml:"otlp_endpoint" validate:"required,hostname_port"`
	URL          string     `yaml:"url"           validate:"omitempty,http_url"`
	TLS          TracingTLS `yaml:"tls"`
}

// TracingTLS is the TLS of the connection to the collector of the traces,
// as telemetry.tracing.tls of the config of an agent has it: on or off, the
// name to check the certificate against, and a PEM certificate on each
// host to trust, besides the roots of the system.
type TracingTLS struct {
	Enabled    bool   `yaml:"enabled"`
	ServerName string `yaml:"server_name" validate:"omitempty,max=255"`
	CAFile     string `yaml:"ca_file"     validate:"omitempty,startswith=/,max=4096"`
}

// TLS are the certificate and the key that the API serves, on the host of the
// controller, and those that NATS serves, on the host of NATS. The unit of
// each server loads them as credentials, so a file that only root reads works.
type TLS struct {
	API  TLSFiles `yaml:"api"`
	NATS TLSFiles `yaml:"nats"`
}

// TLSFiles are a PEM certificate and its key on a host, both or neither, each
// an absolute path.
type TLSFiles struct {
	CertFile string `yaml:"cert_file" validate:"required_with=KeyFile,omitempty,startswith=/,max=4096,no_linebreak,excludesall=% "`
	KeyFile  string `yaml:"key_file"  validate:"required_with=CertFile,omitempty,startswith=/,max=4096,no_linebreak,excludesall=% "`
}

// Hosts are the hosts of a cluster file.
type Hosts []Host

// Host is one host of a cluster file: its address, a host or host:port,
// the components that it runs, its labels, and the behaviors that the root
// broker of its agent runs work for. Remove takes it out of the cluster, and
// only its line can have the machine ID, for a host that the controller
// cannot tell from its address. Config is the keys of the host, each over
// the same key of the config of the file, for this host.
type Host struct {
	Address    string             `yaml:"address"    validate:"required"`
	Roles      []Role             `yaml:"roles"      validate:"required,min=1,dive,enum"`
	Labels     map[string]string  `yaml:"labels"     validate:"omitempty,max=5"`
	Privileged []string           `yaml:"privileged" validate:"omitempty,dive,max=64,behavior_name"`
	Remove     bool               `yaml:"remove"`
	MachineID  string             `yaml:"machine_id" validate:"omitempty,len=32,hexadecimal,lowercase"`
	Config     clusterspec.Config `yaml:"config"`
}

// Role is a component that a host runs.
type Role string

// The roles of a host.
const (
	RoleNATS       Role = "nats"
	RoleController Role = "controller"
	RoleAgent      Role = "agent"
)

// Values are the roles of a host.
func (Role) Values() []Role {
	return []Role{RoleNATS, RoleController, RoleAgent}
}

// Valid reports whether r is a role of a host.
func (r Role) Valid() bool {
	return slices.Contains(r.Values(), r)
}

// host is the host of the controller, which makes the join token of each
// other host.
type host struct {
	address string
	sh      Shell
	// pin is the fingerprint of the certificate of the API, which
	// controllerClient reads, or "" for an http URL.
	pin string
}

// MigrationStatusInput is the input of the deprecated osapi cluster
// migration status, which v0.6.0 removes.
type MigrationStatusInput struct {
	File string `json:"file" validate:"omitempty" doc:"Ignored: the command reads the API. v0.6.0 removes it with the command."`
}

// MigrationStatusOutput is the answer of GET /api/cluster/migration, in the
// shape that osapi cluster migration status had.
type MigrationStatusOutput struct {
	_     struct{}        `title:"Migrations"`
	Hosts []MigrationHost `                   json:"hosts"`
}

// MigrationHost is one host and its migrations, in the shape that osapi
// cluster migration status and get had, with the host and the note of the
// API after them.
type MigrationHost struct {
	Address    string              `json:"address"`
	Migrations []install.Migration `json:"migrations"     none:"none"`
	Host       string              `json:"host"`
	Note       string              `json:"note,omitempty"`
}

// MigrationGetInput is the input of the deprecated osapi cluster migration
// get, which v0.6.0 removes.
type MigrationGetInput struct {
	Name          string `json:"name"           validate:"required"  doc:"The migration, from osapi dsl migration list"`
	File          string `json:"file"           validate:"omitempty" doc:"Ignored: the command reads the API. v0.6.0 removes it with the command."`
	AllowUnsigned bool   `json:"allow_unsigned" validate:"omitempty" doc:"Ignored: the agent plans with its own build. v0.6.0 removes it with the command."`
}

// MigrationGetOutput is the answer of GET /api/cluster/migration/{name}, in
// the shape that osapi cluster migration get had.
type MigrationGetOutput struct {
	_     struct{}        `title:"Migration"`
	Name  string          `                  json:"name"`
	Hosts []MigrationHost `                  json:"hosts"`
}
