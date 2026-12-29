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

package extension

import "github.com/osapi-io/osapi/pkg/sdk/types"

// ListInput is the input of list, which has none.
type ListInput struct{}

// ListResponse is each extension of the fleet, one item for each version
// of each extension.
type ListResponse struct {
	_ struct{} `schema:"FleetExtensionList"`

	Items      []Item `json:"items"       doc:"Each extension of the fleet at one module version, by name and then by version." empty:"An extension shows when an agent or a controller with it reports."`
	TotalItems int    `json:"total_items" doc:"The number of the items."`
}

// Item is one extension of the fleet at one module version, and the hosts
// that have it.
type Item struct {
	_ struct{} `schema:"FleetExtension"`

	Name          string                 `json:"name"                  doc:"The name of the extension, <vendor>.<name>."                                                                                         example:"acme.backup"`
	Kind          types.ExtensionKind    `json:"kind"                  doc:"The kind of the extension: collector, behavior, endpoint or reconciler."                                                             example:"behavior"`
	Vendor        string                 `json:"vendor"                doc:"The vendor of the extension: its name before the dot. With the module, it is the source of the extension."                           example:"acme"`
	Module        string                 `json:"module"                doc:"The Go module of the package of the extension."                                                                                      example:"github.com/acme/osapi-backup"`
	ModuleVersion string                 `json:"module_version"        doc:"The version of the module that the hosts of the item have. (devel) is a module that a replace directive points to a directory."      example:"v0.4.0"                       label:"Module version"`
	Sum           string                 `json:"sum,omitempty"         doc:"The go.sum hash of the module at the version, h1:..., from the build information of the binaries. Absent for a module with no hash."                                                               table:"-"`
	SumStatus     types.SumStatus        `json:"sum_status"            doc:"What the Go checksum database says of the hash: verified, private or devel."                                                         example:"verified"                     label:"Sum status"`
	Hosts         []string               `json:"hosts"                 doc:"The hostname of each agent that has the extension at the version."`
	Controllers   []string               `json:"controllers,omitempty" doc:"The hostname of each controller that has the extension at the version. Absent when no controller has it."`
	Disabled      *types.ExtensionDenial `json:"disabled,omitempty"    doc:"Who disabled the extension at the version in the fleet, when and why. Absent for an extension that is not disabled."`
}

// DisableInput names the extension to disable in the fleet, and why.
type DisableInput struct {
	Name string         `json:"name" in:"path" validate:"required,max=129,extension_name" doc:"The extension, <vendor>.<name>, as osapi client extension list names it." example:"acme.backup"`
	Body DisableRequest `json:"body" in:"body" validate:"required"`
}

// DisableRequest is the version to disable, and why.
type DisableRequest struct {
	Version string `json:"version,omitempty" validate:"omitempty,max=128"       doc:"Only this module version, such as v0.4.0. Empty disables each version."                              example:"v0.4.0"`
	Reason  string `json:"reason"            validate:"required,min=1,max=1024" doc:"Why the extension is disabled, which osapi client agent get, extension list and health status show." example:"it deletes the wrong backups"`
}

// EnableInput names the extension to enable in the fleet again.
type EnableInput struct {
	Name string        `json:"name" in:"path" validate:"required,max=129,extension_name" doc:"The extension, <vendor>.<name>, as osapi client extension list names it." example:"acme.backup"`
	Body EnableRequest `json:"body" in:"body" validate:"required"`
}

// EnableRequest is the version to enable again.
type EnableRequest struct {
	Version string `json:"version,omitempty" validate:"omitempty,max=128" doc:"The module version of the entry to remove, as it was disabled. Empty is the entry of each version." example:"v0.4.0"`
}

// ApprovalListInput filters the approval list by state.
type ApprovalListInput struct {
	State types.ExtensionApprovalState `json:"state" in:"query" validate:"omitempty,enum" doc:"Only the entries in this state: pending, approved or denied."`
}

// ApprovalList is the approval list of the extensions, with the count of
// each state.
type ApprovalList struct {
	_ struct{} `schema:"ExtensionApprovalList" title:"Approvals"`

	TotalItems  int                                  `json:"total_items"            doc:"The number of the entries."                                                                  example:"3"`
	StateCounts map[types.ExtensionApprovalState]int `json:"state_counts,omitempty" doc:"The count of the entries in each state, of all states: the state filter does not change it."`
	Items       []types.ExtensionApproval            `json:"items"                  doc:"The entries, pending first, then approved, then denied, each by module and version."                     empty:"A signature of a build with an extension asks for its approval."`
}

// ApprovalInput names an entry of the approval list.
type ApprovalInput struct {
	ID string `json:"id" in:"path" validate:"required,max=64" doc:"The ID of the entry, as osapi client extension approval list and the answer of a signature give it." example:"3f2a9c1d0b7e4a56"`
}

// ApproveInput names the pending entry that an admin approves. With
// controller.extensions.separate_approver, the admin is not the subject that
// asked for the signature of the build.
type ApproveInput struct {
	ID string `json:"id" in:"path" validate:"required,max=64,separate_approver" doc:"The ID of the entry, as osapi client extension approval list and the answer of a signature give it." example:"3f2a9c1d0b7e4a56"`
}

// DenyInput names a pending entry, and why an admin denies it.
type DenyInput struct {
	ID   string      `json:"id"   in:"path" validate:"required,max=64" doc:"The ID of the entry, as osapi client extension approval list and the answer of a signature give it." example:"3f2a9c1d0b7e4a56"`
	Body DenyRequest `json:"body" in:"body" validate:"required"`
}

// DenyRequest is why an admin denies the module.
type DenyRequest struct {
	Reason string `json:"reason" validate:"required,min=1,max=1024" doc:"Why the module is denied, which the entry, the refusal of a signature and the deny list of the agents show." example:"it reads the keys of the agent"`
}
