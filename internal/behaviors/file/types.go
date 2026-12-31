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

package file

import "github.com/osapi-io/osapi/pkg/sdk/types"

// UpdateInput is what update writes: an object of the object store, at a
// path, with its mode and ownership.
type UpdateInput struct {
	ObjectName  string            `json:"object_name,omitempty"  validate:"required_without=Content,excluded_with=Content,omitempty,min=1,max=255"                   doc:"The object of the object store, from osapi client file list; give it or content"`
	Content     string            `json:"content,omitempty"      validate:"required_without=ObjectName,excluded_with=ObjectName,omitempty,max=1048576,template=vars" doc:"The whole content of the file, at most 1 MiB, in place of an object; give it or object_name"                                                                   form:"text"`
	Path        string            `json:"path"                   validate:"required,clean_path,not_osapi_path,file_writes"                                           doc:"Absolute path of the file on the host"                                                                                                                                     telemetry:"attr"`
	Mode        string            `json:"mode,omitempty"         validate:"omitempty,file_mode,plain_mode"                                                           doc:"Permissions in octal, such as 0644; when empty, a file keeps its mode and a new file gets 0644"`
	Owner       string            `json:"owner,omitempty"        validate:"omitempty,account_name"                                                                   doc:"User that owns the file; left as written when empty"`
	Group       string            `json:"group,omitempty"        validate:"omitempty,account_name"                                                                   doc:"Group that owns the file; left as written when empty"`
	ContentType types.ContentType `json:"content_type,omitempty" validate:"omitempty,enum"                                                                           doc:"How the object or the content is written: raw as it is, or template rendered with .Fact, .Vars and .Hostname; the object's own when empty, or raw for content"`
	Vars        map[string]string `json:"vars,omitempty"         validate:"omitempty,dive,keys,no_linebreak,endkeys,no_linebreak"                                    doc:"The vars of a template, as key=value; a key or a value has no line breaks"`
}

// UpdateResult is the file that update wrote.
type UpdateResult struct {
	Path    string `json:"path"    doc:"Absolute path of the file"`
	SHA256  string `json:"sha256"  doc:"SHA-256 of the content that the file holds"`
	Changed bool   `json:"changed" doc:"Whether the host changed"`
}

// DeleteInput names the file that delete removes.
type DeleteInput struct {
	Path string `json:"path" validate:"required,clean_path,not_osapi_path,file_writes" doc:"Absolute path of the file on the host" telemetry:"attr"`
}

// DeleteResult is the file that delete removed.
type DeleteResult struct {
	Path    string `json:"path"    doc:"Absolute path of the file"`
	Changed bool   `json:"changed" doc:"Whether the host changed"`
}

// StatusInput names the file that status reads.
type StatusInput struct {
	Path string `json:"path" validate:"required,clean_path" doc:"Absolute path of the file on the host"`
}

// The states of a deployed file.
const (
	// InSync is a file that holds what osapi deployed.
	InSync = "in-sync"
	// Drifted is a file that something changed after osapi deployed it.
	Drifted = "drifted"
	// Missing is a path with no file: osapi deployed the file and it is
	// gone, or nothing is there.
	Missing = "missing"
	// Unmanaged is a file that osapi did not deploy, or that it undeployed.
	Unmanaged = "unmanaged"
	// Pending is a file whose change waits for the controller's confirm.
	Pending = "pending"
)

// Status is how a file is against what osapi deployed.
type Status struct {
	Path   string `json:"path"             doc:"Absolute path of the file"`
	State  string `json:"state"            doc:"in-sync, drifted, missing, unmanaged, or pending while a change waits for the controller's confirm"`
	SHA256 string `json:"sha256,omitempty" doc:"SHA-256 of the file on the host, when it is there"`
}
