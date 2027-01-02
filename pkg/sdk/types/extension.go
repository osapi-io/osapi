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

import (
	"slices"
	"time"
)

// ExtensionKind is the kind of an extension: a gohai collector, or a part
// of osapi.
type ExtensionKind string

// The kinds of an extension.
const (
	// ExtensionCollector is a gohai collector, whose fact the agent keeps.
	ExtensionCollector ExtensionKind = "collector"
	// ExtensionBehavior is a behavior, which runs in the agent.
	ExtensionBehavior ExtensionKind = "behavior"
	// ExtensionEndpoint is an endpoint group, which runs in the controller.
	ExtensionEndpoint ExtensionKind = "endpoint"
	// ExtensionReconciler is a reconciler, which runs in the controller.
	ExtensionReconciler ExtensionKind = "reconciler"
	// ExtensionSink is a sink type of the audit log, which the controller
	// pushes the log to.
	ExtensionSink ExtensionKind = "sink"
	// ExtensionVault is a vault type, a backend that keeps the secrets of
	// the fleet, which the controller reads and writes.
	ExtensionVault ExtensionKind = "vault"
	// ExtensionMigration is a migration of a release of an extension, which
	// osapi install runs as root in a transient unit of its own domain.
	ExtensionMigration ExtensionKind = "migration"
)

// Values are the kinds of an extension.
func (ExtensionKind) Values() []ExtensionKind {
	return []ExtensionKind{
		ExtensionCollector, ExtensionBehavior, ExtensionEndpoint, ExtensionReconciler,
		ExtensionSink, ExtensionVault, ExtensionMigration,
	}
}

// Valid reports whether k is one of the kinds.
func (k ExtensionKind) Valid() bool {
	return slices.Contains(k.Values(), k)
}

// SumStatus is what the Go checksum database says of the go.sum hash of the
// module of an extension.
type SumStatus string

// The statuses of the hash of a module.
const (
	// SumVerified is a hash that the public log of the Go checksum database
	// has for the module at its version.
	SumVerified SumStatus = "verified"
	// SumPrivate is a hash that the public log does not have: a private
	// module, a module of GONOSUMDB or GOPRIVATE, or a log that the
	// controller cannot reach.
	SumPrivate SumStatus = "private"
	// SumDevel is a module with no hash, such as a module that a replace
	// directive points to a directory.
	SumDevel SumStatus = "devel"
)

// Values are the statuses of the hash of a module.
func (SumStatus) Values() []SumStatus {
	return []SumStatus{SumVerified, SumPrivate, SumDevel}
}

// Valid reports whether s is one of the statuses.
func (s SumStatus) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// Extension is an extension of a binary: the item of osapi extension list,
// of the extensions of an agent and of a controller, and of the extensions
// of the fleet.
type Extension struct {
	// Name is the name of the extension, <vendor>.<name>.
	Name string `json:"name" doc:"The name of the extension, <vendor>.<name>." example:"acme.backup"`
	// Kind is the kind of the extension: collector, behavior, endpoint,
	// reconciler, sink, vault or migration.
	Kind ExtensionKind `json:"kind" doc:"The kind of the extension: collector, behavior, endpoint, reconciler, sink, vault or migration." example:"behavior"`
	// Module is the Go module of the package of the extension, from the build
	// information of the binary.
	Module string `json:"module" doc:"The Go module of the package of the extension, from the build information of the binary." example:"github.com/acme/osapi-backup"`
	// ModuleVersion is the version of the module. (devel) is a module that a
	// replace directive points to a directory.
	ModuleVersion string `json:"module_version" doc:"The version of the module. (devel) is a module that a replace directive points to a directory." example:"v0.4.0" label:"Module version"`
	// Sum is the go.sum hash of the module, h1:..., from the build
	// information of the binary. It is empty for a module with no hash.
	Sum string `json:"sum,omitempty" doc:"The go.sum hash of the module, h1:..., from the build information of the binary. Absent for a module with no hash." example:"h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=" render:"short=16" table:"-"`
	// SumStatus is what the Go checksum database says of the hash: verified,
	// private or devel. The API computes it.
	SumStatus SumStatus `json:"sum_status,omitempty" doc:"What the Go checksum database says of the hash: verified, private or devel. The API computes it." example:"verified" label:"Sum status"`
	// Differs is how the extension of an agent differs from the extensions of
	// the controller, such as only on this agent, only on the controller, or
	// the controller has v0.5.0. It is empty when it does not differ.
	Differs string `json:"differs,omitempty" doc:"How the extension of an agent differs from the extensions of the controller, such as only on this agent, only on the controller, or the controller has v0.5.0. Absent when it does not differ."`
	// Disabled is who disabled the extension in the fleet, when and why. It is
	// nil for an extension that is not disabled.
	Disabled *ExtensionDenial `json:"disabled,omitempty" doc:"Who disabled the extension in the fleet, when and why. Absent for an extension that is not disabled."`
}

// ExtensionApprovalState is the state of an entry of the approval list of
// the extensions.
type ExtensionApprovalState string

// The states of an entry of the approval list.
const (
	// ExtensionPending is a module that a signature of a build asked for, and
	// that no admin decided on.
	ExtensionPending ExtensionApprovalState = "pending"
	// ExtensionApproved is a module that an admin approved: the controller
	// signs a build that has it.
	ExtensionApproved ExtensionApprovalState = "approved"
	// ExtensionDenied is a module that an admin denied, or an extension that
	// a person disabled in the fleet: the deny list of the kill switch.
	ExtensionDenied ExtensionApprovalState = "denied"
)

// Values are the states of an entry of the approval list, in their order.
func (ExtensionApprovalState) Values() []ExtensionApprovalState {
	return []ExtensionApprovalState{ExtensionPending, ExtensionApproved, ExtensionDenied}
}

// Valid reports whether s is one of the states.
func (s ExtensionApprovalState) Valid() bool {
	return slices.Contains(s.Values(), s)
}

// ExtensionApproval is an entry of the approval list of the extensions. An
// entry of a module is a module of an extension at one version with its
// go.sum hash, which a signature of a build asked for, with the declared
// powers of its parts and the decision of an admin. An entry of the kill
// switch has no module: it is the extension that a person disabled.
type ExtensionApproval struct {
	// ID names the entry: osapi client extension approval approve --id.
	ID string `json:"id" doc:"The ID of the entry, which approve, deny and get take." example:"3f2a9c1d0b7e4a56"`
	// State is pending, approved or denied.
	State ExtensionApprovalState `json:"state" doc:"pending, approved or denied." example:"pending"`
	// Module is the Go module of the extension. It is empty on an entry of
	// the kill switch.
	Module string `json:"module,omitempty" doc:"The Go module of the extension. Absent on an entry that osapi client extension disable wrote." example:"github.com/acme/osapi-backup"`
	// ModuleVersion is the version of the module. On an entry of the kill
	// switch, it is empty for each version.
	ModuleVersion string `json:"module_version,omitempty" doc:"The version of the module. Absent on an entry of the kill switch that disables each version." example:"v0.4.0" label:"Module version"`
	// Sum is the go.sum hash of the module, h1:..., which the approval
	// covers.
	Sum string `json:"sum,omitempty" doc:"The go.sum hash of the module, h1:..., which the approval covers." example:"h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=" render:"short=16" table:"-"`
	// Parts are the extensions of the module, each with the powers that the
	// request declared. An entry of the kill switch has the name only.
	Parts []ExtensionPart `json:"parts" doc:"Each extension of the module, with the powers that its definition declares, as the request gave them." table:"sections" label:"Extensions"`
	// RequestedBy is the subject of the token that asked for the approval.
	RequestedBy string `json:"requested_by,omitempty" doc:"The subject of the token that asked for the signature of the build. Absent on an entry of the kill switch." example:"alice" label:"Requested by"`
	// RequestedAt is when the signature of a build asked for the approval.
	RequestedAt time.Time `json:"requested_at,omitzero" doc:"When the signature of a build asked for the approval." label:"Requested" render:"age"`
	// DecidedBy is the subject of the token that decided.
	DecidedBy string `json:"decided_by,omitempty" doc:"The subject of the token that approved, denied or disabled. Absent on a pending entry." example:"bob" label:"Decided by"`
	// DecidedAt is when the entry was approved, denied or disabled.
	DecidedAt time.Time `json:"decided_at,omitzero" doc:"When the entry was approved, denied or disabled." label:"Decided" render:"age"`
	// Reason is why an admin denied the module or disabled the extension.
	Reason string `json:"reason,omitempty" doc:"Why the module was denied or the extension disabled." example:"it deletes the wrong backups" table:"-"`
}

// ExtensionPart is an extension of a module, with the powers that its
// definition declares, as osapi extension get gives them.
type ExtensionPart struct {
	// Name is the name of the extension, <vendor>.<name>.
	Name string `json:"name" validate:"required,max=129" doc:"The name of the extension, <vendor>.<name>." example:"acme.backup"`
	// Kind is the kind of the extension. It is empty on an entry of the
	// kill switch.
	Kind ExtensionKind `json:"kind,omitempty" validate:"omitempty,max=16" doc:"The kind of the extension: collector, behavior, endpoint, reconciler, sink, vault or migration." example:"behavior"`
	// Module is the Go module of the extension. A request for a signature
	// gives it, and the entry of the module has it as its own.
	Module string `json:"module,omitempty" validate:"omitempty,max=255" doc:"The Go module of the extension." example:"github.com/acme/osapi-backup" table:"-"`
	// Powers are what the definition of the extension declares.
	Powers ExtensionPowers `json:"powers" doc:"What the definition of the extension declares that it does."`
}

// ExtensionPowers are what the definition of an extension declares that it
// does: on a host, the policy of the agent and the root broker let it do
// only these things, and the controller serves its routes with its
// permissions. A part that relaxes the sandbox or is root-equivalent can do
// more than its lists of files and programs, and its powers say so. A root
// call that is not root-equivalent runs in a domain and a profile of its own.
type ExtensionPowers struct {
	// ReadsFiles are the files that it reads as the agent.
	ReadsFiles []string `json:"reads_files,omitempty" validate:"max=64,dive,max=512" doc:"The files that it reads as the agent." label:"Reads files"`
	// Writes are the paths that it writes, as path.Match patterns.
	Writes []string `json:"writes,omitempty" validate:"max=64,dive,max=512" doc:"The paths that it writes, as path.Match patterns."`
	// Runs are the programs that it runs as the agent.
	Runs []string `json:"runs,omitempty" validate:"max=64,dive,max=512" doc:"The programs that it runs as the agent."`
	// RunsAsRoot are the programs that it runs as root, through the root
	// broker.
	RunsAsRoot []string `json:"runs_as_root,omitempty" validate:"max=64,dive,max=512" doc:"The programs that it runs as root, through the root broker." label:"Runs as root"`
	// Capabilities are the capabilities that its programs need as root.
	Capabilities []string `json:"capabilities,omitempty" validate:"max=64,dive,max=512" doc:"The capabilities that its programs need as root, such as CAP_KILL."`
	// Relaxes are the settings of the sandbox of the agent that it turns off
	// for itself, a root call or a step, such as ProtectSystem, and those
	// that a required behavior turns off for the steps and the calls that it
	// grants.
	Relaxes []string `json:"relaxes,omitempty" validate:"max=64,dive,max=512" doc:"The settings of the sandbox of the agent that it turns off, such as ProtectSystem, which lets a program that it runs as root write each file of the host."`
	// Groups are the groups that the agent joins for it.
	Groups []string `json:"groups,omitempty" validate:"max=64,dive,max=512" doc:"The groups that the agent joins for it, such as systemd-journal."`
	// PrivilegedSteps are its privileged steps, which the root broker runs.
	PrivilegedSteps []string `json:"privileged_steps,omitempty" validate:"max=64,dive,max=512" doc:"Its privileged steps, which the root broker runs as root." label:"Privileged steps"`
	// RootEquivalent are its root calls, by program, and its steps that no
	// check makes safe.
	RootEquivalent []string `json:"root_equivalent,omitempty" validate:"max=64,dive,max=512" doc:"Its root calls, by program, and its privileged steps that no check makes safe: each one can do all that root can do." label:"Root equivalent"`
	// Confined are its root calls, by program, and its privileged steps,
	// each with its SELinux domain and its AppArmor profile, which the
	// policy makes from what the call or the step declares.
	Confined []string `json:"confined,omitempty" validate:"max=64,dive,max=512" doc:"Its root calls, by program, and its privileged steps, each with its SELinux domain and its AppArmor profile, such as rsync: osapi_call_acme_backup_rsync_t, osapi-call-acme.backup-rsync. The policy makes them from the files that the call or the step writes, the programs that it runs and its capabilities. A program with an SELinux domain of its own, such as dnf, keeps it."`
	// Routes are the routes that it serves, such as GET /api/acme/backup.
	Routes []string `json:"routes,omitempty" validate:"max=64,dive,max=512" doc:"The routes that it serves, such as POST /api/node/{hostname}/acme/backup."`
	// Permissions are the permissions of its routes.
	Permissions []string `json:"permissions,omitempty" validate:"max=64,dive,max=512" doc:"The permissions of its routes, such as acme.backup:write."`
	// SendsAuditLog are its sink types of the audit log. A sink of such a
	// type sends each entry of the audit log off the controller.
	SendsAuditLog []string `json:"sends_audit_log,omitempty" validate:"max=64,dive,max=512" doc:"Its sink types of the audit log. A sink of such a type sends each entry of the audit log off the controller, to the receiver of its config block." label:"Sends audit log"`
	// Stops are the units that its migrations stop before they move their
	// state.
	Stops []string `json:"stops,omitempty" validate:"max=64,dive,max=512" doc:"The units that its migration stops before it moves their state, such as osapi-controller. A unit does not start while the migration is pending."`
	// StoresSecrets are its vault types, each with the backend that it
	// names. A vault of such a type stores and reads the secrets of the
	// fleet in that backend.
	StoresSecrets []string `json:"stores_secrets,omitempty" validate:"max=64,dive,max=512" doc:"Its vault types, each with the backend that it names, such as acme.store: Each secret in the store of Acme. A vault of such a type stores and reads the secrets of the fleet in that backend, outside osapi." label:"Stores secrets"`
}

// ExtensionDenial is an extension that a person disabled in the fleet: an entry
// of the deny list of the controller.
type ExtensionDenial struct {
	// Name is the name of the extension, <vendor>.<name>.
	Name string `json:"name" doc:"The name of the extension, <vendor>.<name>." example:"acme.backup" table:"-"`
	// Version is the module version that is disabled. It is empty when each
	// version is disabled.
	Version string `json:"version,omitempty" doc:"The module version that is disabled. Absent when each version is disabled." example:"v0.4.0"`
	// By is the subject of the token that disabled the extension.
	By string `json:"by" doc:"The subject of the token that disabled the extension." example:"alice"`
	// At is when the extension was disabled.
	At time.Time `json:"at" doc:"When the extension was disabled."`
	// Reason is why a person disabled the extension.
	Reason string `json:"reason" doc:"Why a person disabled the extension." example:"it deletes the wrong backups"`
}
