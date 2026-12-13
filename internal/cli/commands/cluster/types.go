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

import "slices"

// ApplyInput is the cluster file of osapi cluster apply.
type ApplyInput struct {
	File string `json:"file" validate:"required" doc:"The cluster file, as YAML: url, the URL of the controller; ssh, the user, the private key, which the SSH agent at SSH_AUTH_SOCK can replace, and a jump host; tracing, the otlp_endpoint of the traces of each component and its tls (enabled, server_name and ca_file); hosts, each with its address, its roles, its labels and the behaviors that its root broker runs work for, and, for a host of the controller that runs osapi itself, external with the paths of its binary and its config on the computer that runs apply; and binaries, a path for each platform of another OS or CPU."`
}

// ApplyOutput is where a person reaches the controller, its first admin
// token, and what the command did on each host.
type ApplyOutput struct {
	_        struct{}     `title:"Cluster"`
	URL      string       `                json:"url"      label:"URL"`
	Token    string       `                json:"token"    label:"Admin token"`
	Revision int          `                json:"revision" label:"Revision"    doc:"The revision of the Cluster spec that the command wrote."`
	Hosts    []HostResult `                json:"hosts"`
}

// ResetInput is the cluster file of osapi cluster reset.
type ResetInput struct {
	File string `json:"file" validate:"required" doc:"The cluster file of osapi cluster apply."`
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
}

// HostState is what the command did on a host.
type HostState string

// The states of a host.
const (
	// HostInstalled is a host that got osapi from this run.
	HostInstalled HostState = "installed"
	// HostUpdated is a host that had the config of an agent, which apply
	// installed again with the build of this run and the values of the
	// file.
	HostUpdated HostState = "updated"
	// HostSkipped is a host with external, which apply and reset do not
	// change, or a host with no osapi, which reset has nothing to remove
	// from.
	HostSkipped HostState = "skipped"
	// HostRemoved is a host whose osapi reset removed.
	HostRemoved HostState = "removed"
)

// File is a cluster file: the hosts of osapi, and how to reach them.
type File struct {
	// URL is where a person reaches the controller: its API and its UI.
	URL string `yaml:"url" validate:"required,http_url"`
	// SSH is how the command reaches each host.
	SSH SSH `yaml:"ssh"`
	// Hosts are the hosts of the cluster.
	Hosts []Host `yaml:"hosts" validate:"required,min=1,dive"`
	// Tracing is where each new component sends its traces, with the keys of
	// telemetry.tracing of the config of a component. None sends none.
	Tracing *Tracing `yaml:"tracing"`
	// Binaries are the binaries of osapi for a host of another OS or CPU
	// than this binary, by platform, linux/amd64 or linux/arm64, to a
	// path. A platform with none gets the binary of the release of this
	// binary.
	Binaries map[string]string `yaml:"binaries"`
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
// connection.
type Tracing struct {
	OTLPEndpoint string     `yaml:"otlp_endpoint" validate:"required,hostname_port"`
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

// Host is one host of a cluster file: its address, a host or host:port,
// the components that it runs, its labels, and the behaviors that the root
// broker of its agent runs work for. External is a host of the controller
// that runs osapi itself, such as a Mac under launchd.
type Host struct {
	Address    string            `yaml:"address"    validate:"required"`
	Roles      []Role            `yaml:"roles"      validate:"required,min=1,dive,enum"`
	Labels     map[string]string `yaml:"labels"     validate:"omitempty,max=5"`
	Privileged []string          `yaml:"privileged" validate:"omitempty,dive,max=64,resource_name"`
	External   *External         `yaml:"external"`
}

// External is the osapi of a host that the command does not install, which
// runs on the computer that runs the command: the absolute paths of its
// binary and of the config of its controller there. The command runs the
// token commands of the controller with them on this computer, with no SSH
// and no sudo.
type External struct {
	Binary string `yaml:"binary" validate:"required,startswith=/"`
	Config string `yaml:"config" validate:"required,startswith=/"`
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
	// osapi are the words that run osapi with the config of the
	// controller.
	osapi []string
}
