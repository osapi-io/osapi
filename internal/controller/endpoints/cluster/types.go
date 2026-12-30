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

import "github.com/osapi-io/osapi/internal/clusterspec"

// GetInput is get's input, which has none: a controller has one spec.
type GetInput struct{}

// Detail is the spec and its revision: revision 0 and no spec when the
// controller has none.
type Detail struct {
	_ struct{} `schema:"ClusterDetail" title:"Cluster spec"`

	Revision int              `json:"revision"      doc:"The revision of the spec, which an update names." example:"3"`
	Spec     clusterspec.Spec `json:"spec,omitzero"                                                                    table:"-"`
}

// UpdateInput is the spec to write, as a file of YAML or JSON, and the
// revision that the writer read.
type UpdateInput struct {
	Revision int    `json:"revision" in:"form" validate:"min=0"                                   doc:"The revision that the writer read, 0 when the controller has no spec. A different revision is 409." default:"0"`
	File     []byte `json:"file"     in:"form" validate:"required,min=1,max=1048576,cluster_spec" doc:"The spec, as YAML or JSON."`
}

// DeleteInput is the revision of the spec to delete, which the caller read.
type DeleteInput struct {
	Revision int `json:"revision" in:"query" validate:"required,min=1" doc:"The revision that the caller read. A different revision is 409." example:"3"`
}

// UpdateResult is the new revision of the spec.
type UpdateResult struct {
	_ struct{} `schema:"ClusterUpdateResult"`

	Revision int `json:"revision" doc:"The revision of the spec that the update wrote." example:"4"`
}

// RolloutInput is the input of rollout, which has none: a spec has one
// rollout.
type RolloutInput struct{}

// GateInput names the pending gate that an admin approves.
type GateInput struct {
	ID string `json:"id" in:"path" validate:"required,max=24" doc:"The ID of the gate: the revision of the spec and the number of its batch, as osapi client cluster rollout get gives it." example:"7-2"`
}

// DenyGateInput names a pending gate, and why an admin denies it.
type DenyGateInput struct {
	ID   string          `json:"id"   in:"path" validate:"required,max=24" doc:"The ID of the gate: the revision of the spec and the number of its batch, as osapi client cluster rollout get gives it." example:"7-2"`
	Body DenyGateRequest `json:"body" in:"body" validate:"required"`
}

// DenyGateRequest is why an admin denies a gate.
type DenyGateRequest struct {
	Reason string `json:"reason" validate:"required,min=1,max=1024" doc:"Why the gate is denied, which the rollout shows." example:"the canary logs errors"`
}

// ResumeInput is the revision of the rollout to resume, which the caller
// read.
type ResumeInput struct {
	Revision int `json:"revision" in:"path" validate:"required,min=1" doc:"The revision of the rollout that the caller read, as osapi client cluster rollout get gives it. A different revision is 409." example:"7"`
}
