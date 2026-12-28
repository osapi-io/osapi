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
)

// Values are the kinds of an extension.
func (ExtensionKind) Values() []ExtensionKind {
	return []ExtensionKind{
		ExtensionCollector, ExtensionBehavior, ExtensionEndpoint, ExtensionReconciler,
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
	Name          string           `json:"name"                 doc:"The name of the extension, <vendor>.<name>."                                                                                                                                                    example:"acme.backup"`
	// Kind is the kind of the extension: collector, behavior, endpoint or
	// reconciler.
	Kind          ExtensionKind    `json:"kind"                 doc:"The kind of the extension: collector, behavior, endpoint or reconciler."                                                                                                                        example:"behavior"`
	// Module is the Go module of the package of the extension, from the build
	// information of the binary.
	Module        string           `json:"module"               doc:"The Go module of the package of the extension, from the build information of the binary."                                                                                                       example:"github.com/acme/osapi-backup"`
	// ModuleVersion is the version of the module. (devel) is a module that a
	// replace directive points to a directory.
	ModuleVersion string           `json:"module_version"       doc:"The version of the module. (devel) is a module that a replace directive points to a directory."                                                                                                 example:"v0.4.0"                                          label:"Module version"`
	// Sum is the go.sum hash of the module, h1:..., from the build
	// information of the binary. It is empty for a module with no hash.
	Sum           string           `json:"sum,omitempty"        doc:"The go.sum hash of the module, h1:..., from the build information of the binary. Absent for a module with no hash."                                                                             example:"h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs="                        render:"short=16" table:"-"`
	// SumStatus is what the Go checksum database says of the hash: verified,
	// private or devel. The API computes it.
	SumStatus     SumStatus        `json:"sum_status,omitempty" doc:"What the Go checksum database says of the hash: verified, private or devel. The API computes it."                                                                                               example:"verified"                                        label:"Sum status"`
	// Differs is how the extension of an agent differs from the extensions of
	// the controller, such as only on this agent, only on the controller, or
	// the controller has v0.5.0. It is empty when it does not differ.
	Differs       string           `json:"differs,omitempty"    doc:"How the extension of an agent differs from the extensions of the controller, such as only on this agent, only on the controller, or the controller has v0.5.0. Absent when it does not differ."`
	// Disabled is who disabled the extension in the fleet, when and why. It is
	// nil for an extension that is not disabled.
	Disabled      *ExtensionDenial `json:"disabled,omitempty"   doc:"Who disabled the extension in the fleet, when and why. Absent for an extension that is not disabled."`
}

// ExtensionDenial is an extension that a person disabled in the fleet: an entry
// of the deny list of the controller.
type ExtensionDenial struct {
	// Name is the name of the extension, <vendor>.<name>.
	Name    string    `json:"name"              doc:"The name of the extension, <vendor>.<name>."                                example:"acme.backup"                  table:"-"`
	// Version is the module version that is disabled. It is empty when each
	// version is disabled.
	Version string    `json:"version,omitempty" doc:"The module version that is disabled. Absent when each version is disabled." example:"v0.4.0"`
	// By is the subject of the token that disabled the extension.
	By      string    `json:"by"                doc:"The subject of the token that disabled the extension."                      example:"alice"`
	// At is when the extension was disabled.
	At      time.Time `json:"at"                doc:"When the extension was disabled."`
	// Reason is why a person disabled the extension.
	Reason  string    `json:"reason"            doc:"Why a person disabled the extension."                                       example:"it deletes the wrong backups"`
}
