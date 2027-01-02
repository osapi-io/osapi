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

package install

import "github.com/osapi-io/osapi/internal/secret"

// Part is a component of osapi that the install puts on a host as a
// service: nats, controller or agent. Its schema in the spec is Part, as
// Component is the component of a certificate of the PKI API.
type Part string

// The components, in the order that the install makes them.
const (
	// NATS is the NATS server.
	NATS Part = "nats"
	// Controller is the controller.
	Controller Part = "controller"
	// Agent is the agent, with its root broker and its rescue.
	Agent Part = "agent"
)

// Values are the components, in the order that the install makes them.
func (Part) Values() []Part {
	return []Part{NATS, Controller, Agent}
}

// Valid reports whether c is one of the values.
func (c Part) Valid() bool {
	for _, v := range c.Values() {
		if c == v {
			return true
		}
	}

	return false
}

// UpdateInput is what osapi install puts on the host.
type UpdateInput struct {
	Components        []Part            `json:"components"                    validate:"required,min=1,dive,enum"                                  doc:"The components to install: nats, controller and agent"                                                                                                                                                                          telemetry:"attr"`
	Binary            string            `json:"binary"                        validate:"required,startswith=/"                                     doc:"The absolute path of the osapi binary that each unit runs"`
	Join              secret.Value      `json:"join,omitempty"                validate:"omitempty,no_linebreak"                                    doc:"The NATS join string (nats:// or tls://) of the agent, which its new config gets; refused when the host has the config of the agent, or when it is not a NATS join string"`
	Privileged        []string          `json:"privileged,omitempty"          validate:"omitempty,has_install,dive,min=1,max=64"                   doc:"The behaviors of the enabled list of the root broker, with install; the list stays as it is when empty"`
	Labels            map[string]string `json:"labels,omitempty"              validate:"omitempty,max=5"                                           doc:"The labels of the host in the config of the agent, at most five; the install removes each other label"`
	Tracing           string            `json:"tracing,omitempty"             validate:"omitempty,max=255,no_linebreak"                            doc:"The OTLP endpoint, host:port, that each component sends its traces to, in the new config of NATS and of the controller and in the config of the agent"`
	TracingTLS        bool              `json:"tracing_tls,omitempty"         validate:"omitempty"                                                 doc:"Send the traces with TLS: telemetry.tracing.tls.enabled in the config of each component, as tracing"`
	TracingServerName string            `json:"tracing_server_name,omitempty" validate:"omitempty,max=255,no_linebreak"                            doc:"The name to check the certificate of the collector against: telemetry.tracing.tls.server_name in the config of each component, as tracing"`
	TracingCAFile     string            `json:"tracing_ca_file,omitempty"     validate:"omitempty,startswith=/,max=4096,no_linebreak"              doc:"A PEM certificate on the host to trust for the collector: telemetry.tracing.tls.ca_file in the config of each component, as tracing"`
	Restart           bool              `json:"restart,omitempty"             validate:"omitempty"                                                 doc:"Restart each component, also when nothing of it changed"`
	URL               string            `json:"url,omitempty"                 validate:"omitempty,http_url"                                        doc:"Where a person reaches the API and the UI of the controller, in the new config of the controller"`
	Object            string            `json:"object,omitempty"              validate:"omitempty,min=1,max=255,install_object"                    doc:"The object of the new osapi binary, from osapi client file upload, which the install copies to binary first"`
	SHA256            string            `json:"sha256,omitempty"              validate:"required_with=Object,omitempty,sha256_hex"                 doc:"The SHA-256 of the object, which the install checks as root before the copy; give it with object"`
	AllowUnsigned     bool              `json:"allow_unsigned,omitempty"      validate:"omitempty"                                                 doc:"Install the binary of object with no signature of the fleet: a development build. Without it, the agent installs only a binary that a build key of the fleet signed, which osapi cluster apply and osapi xbuild --sign ask for"`
	Managed           bool              `json:"managed,omitempty"             validate:"omitempty"                                                 doc:"The host is a host of the Cluster spec: the install writes the config of each component from the NATS settings of its file and the keys of the input, not only when the host has none"`
	NATSKeys          map[string]any    `json:"nats_keys,omitempty"           validate:"omitempty,max=256,dive,keys,nats_config_key,endkeys"       doc:"With managed, the keys of the config of NATS, by their names in osapi config, each with its value as the type of its key"`
	ControllerKeys    map[string]any    `json:"controller_keys,omitempty"     validate:"omitempty,max=256,dive,keys,controller_config_key,endkeys" doc:"With managed, the keys of the config of the controller, by their names in osapi config, each with its value as the type of its key"`
	AgentKeys         map[string]any    `json:"agent_keys,omitempty"          validate:"omitempty,max=256,dive,keys,agent_config_key,endkeys"      doc:"With managed, the keys of the config of the agent, by their names in osapi config, each with its value as the type of its key"`
	// KeepConfig leaves the config of the agent that the host has as it is,
	// with its labels and its tracing: the run is for the units. Only a
	// caller in this process sets it: no request, flag or page has it.
	KeepConfig bool `json:"-"`
	// Signature is the signature of the fleet of the object, as JSON, which
	// the agent read for the step: the step checks it against BinarySignature. No
	// request, flag or page has it.
	Signature string `json:"-"`
	// NATSURL is where each host reaches NATS, when NATS and the controller
	// are on two hosts, such as tls://192.0.2.10:4222. NATSAuth is what the
	// controller then takes from the host of NATS: a JSON object of each file
	// of credentials and natsCert, with its content. Only osapi install sets
	// them, and runs the chain in its own process: no request, flag of the
	// client or privileged step has them.
	NATSURL  string       `json:"-"`
	NATSAuth secret.Value `json:"-"`
	// Credentials are the servers, api and nats, whose certificate and key
	// the unit of each component loads with LoadCredential=, as name.crt and
	// name.key, from a drop-in that the host has. The TLS of the config of
	// the component names them, also in a config that the host has. Only
	// osapi install sets it, as NATSURL.
	Credentials []string `json:"-"`
}

// GetInput names the components whose install to read. The plan reads the
// binary that runs.
type GetInput struct {
	Components []Part   `json:"components"           validate:"required,min=1,dive,enum"    doc:"The components to read: nats, controller and agent"`
	Privileged []string `json:"privileged,omitempty" validate:"omitempty,dive,min=1,max=64" doc:"The behaviors of the enabled list of the root broker; the list stays as it is when empty"`
	Restart    bool     `json:"restart,omitempty"    validate:"omitempty"                   doc:"Restart each component, also when nothing of it changed"`
	URL        string   `json:"url,omitempty"        validate:"omitempty,http_url"          doc:"Where a person reaches the API and the UI of the controller, in the new config of the controller"`
	// NATSAuth and Credentials are as UpdateInput has them: only osapi
	// install sets them. With Credentials, the plan has the change of the
	// TLS keys of each config that the host has.
	NATSAuth    secret.Value `json:"-"`
	Credentials []string     `json:"-"`
}

// DeleteInput names the components to remove.
type DeleteInput struct {
	Components []Part `json:"components"      validate:"required,min=1,idle_components,dive,enum" doc:"The components to remove: nats, controller and agent"   telemetry:"attr"`
	Purge      bool   `json:"purge,omitempty" validate:"omitempty"                                doc:"Also remove the config files and the state directories"`
}

// Step is one call of a behavior that the install made, or would make.
type Step struct {
	_        struct{} `schema:"InstallStep"`
	Behavior string   `                     json:"behavior" doc:"The behavior, such as service"`
	Method   string   `                     json:"method"   doc:"Its method, such as create"`
	Item     string   `                     json:"item"     doc:"What the step acts on, such as nats or /etc/osapi/nats.yaml"`
	Changed  bool     `                     json:"changed"  doc:"Whether the step changed the host, or would change it in a read"`
	// Fingerprint is set for a file of a secret, which no record holds.
	Fingerprint string `json:"fingerprint,omitempty" doc:"For a file of a secret: the first 16 hex digits of the SHA-256 of its content, never the content"`
}

// Limit is one resource directive of a unit of osapi, as the install wrote
// it and as systemctl show read it back after the restart (ADR 0050).
type Limit struct {
	_         struct{} `schema:"InstallLimit"`
	Unit      string   `                      json:"unit"              doc:"The unit, such as osapi-nats.service or osapi-work.slice"`
	Directive string   `                      json:"directive"         doc:"The resource directive of systemd, such as MemoryHigh"`
	Set       string   `                      json:"set"               doc:"The value in the unit, such as 512M"`
	Read      string   `                      json:"read"              doc:"The value that systemctl show read back after the restart, such as 536870912; empty when the systemd of the host does not have the directive"`
	Differs   string   `                      json:"differs,omitempty" doc:"Why systemd does not apply the value as set, such as the host has no memory controller; empty when it applies it"`
}

// Result is what the install did, or would do.
type Result struct {
	Changed    bool        `json:"changed"              doc:"Whether a step changed the host, or would change it in a read"`
	Steps      []Step      `json:"steps"                doc:"Each step, in order"`
	Restarted  []string    `json:"restarted,omitempty"  doc:"The services that the install started again"`
	Limits     []Limit     `json:"limits,omitempty"     doc:"Each resource directive of the units that the install wrote, as systemctl show read it back after the restart"`
	Replaced   bool        `json:"replaced,omitempty"   doc:"Whether the broker put the binary of the upgrade in place and stopped there: the broker of the new build runs the install"`
	Migrations []Migration `json:"migrations,omitempty" doc:"Each migration of the build on the host, in the order that the install runs them, with its state: ran, pending or failed"`
}

// Migration is one migration of the build on the host, with its state, as
// the install ran it or would run it (ADR 0068).
type Migration struct {
	_       struct{} `schema:"InstallMigration"`
	Number  int      `                          json:"number"            doc:"The order of the migration in its module"`
	Name    string   `                          json:"name"              doc:"The name of the migration, such as move-audit-log, or acme.move-store of an extension"`
	Module  string   `                          json:"module"            doc:"The Go module of the migration: osapi, or the module of an extension"`
	Doc     string   `                          json:"doc"               doc:"What the migration does"`
	Stops   []string `                          json:"stops,omitempty"   doc:"The units whose state the migration moves: a unit does not start while the migration is pending"`
	State   string   `                          json:"state"             doc:"ran, pending or failed"`
	Time    string   `                          json:"time,omitempty"    doc:"When the run of the ledger ran it, or failed, in RFC 3339"`
	Build   string   `                          json:"build,omitempty"   doc:"The version of the build that ran it, or failed"`
	Why     string   `                          json:"why,omitempty"     doc:"Why the migration did not run: the error of its last run, the error of its plan, or the migration that failed before it"`
	Changes []string `                          json:"changes,omitempty" doc:"What a pending migration would change on the host, from its plan, or what the run changed, each as path: what"`
}
