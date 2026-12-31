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

package managedfile

import (
	"io/fs"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// UpdateInput is a file to write and keep a record of.
type UpdateInput struct {
	Path     string            `json:"path"     validate:"required,startswith=/"   doc:"Absolute path of the file"                                                                      telemetry:"attr"`
	Content  string            `json:"content"  validate:"required_without=Staged" doc:"The file's whole content, or empty for a staged file"                                                            form:"text"`
	Mode     string            `json:"mode"     validate:"omitempty,file_mode"     doc:"Permissions in octal, such as 0600; when empty, a file keeps its mode and a new file gets 0644"`
	Owner    string            `json:"owner"    validate:"omitempty,account_name"  doc:"User that owns the file; left as written when empty"`
	Group    string            `json:"group"    validate:"omitempty,account_name"  doc:"Group that owns the file; left as written when empty"`
	Secret   bool              `json:"secret"   validate:"omitempty"               doc:"The content is a secret: its record keeps no checksum of it"`
	Metadata map[string]string `json:"metadata" validate:"omitempty"               doc:"What the caller keeps in the file's record, such as the setting it holds"`
	// Object is the object of the object store that the content came from,
	// which the controller's stale check compares with the object now.
	Object string `json:"object" validate:"omitempty" doc:"The object of the object store that the content came from; empty when it came from no object"`
	// ContentType is how the content was made from the object: as it is, or
	// rendered as a template.
	ContentType types.ContentType `json:"content_type" validate:"omitempty,enum" doc:"How the content was made from its object: raw or template"`
	// ObjectSHA256 is the checksum of the object as it was read, which the
	// stale check compares with the object's now. The content's own checksum
	// is not it when the object is a template.
	ObjectSHA256 string `json:"object_sha256" validate:"omitempty" doc:"SHA-256 of the object that the content came from, in hex"`
	// Staged, Size and SHA256 are a staged file that holds the content in
	// place of Content: a file larger than MaxContent, which a Spool staged
	// and the copy step copies. A secret is never staged.
	Staged string `json:"staged" validate:"omitempty,len=32,excluded_with=Content Secret" doc:"The name of the staged file that holds the content, in place of content" telemetry:"attr"`
	Size   int64  `json:"size"   validate:"required_with=Staged,omitempty,min=1"          doc:"The length of the staged file, in bytes"                                 telemetry:"attr"`
	SHA256 string `json:"sha256" validate:"required_with=Staged,omitempty,sha256_hex"     doc:"SHA-256 of the staged file, in hex"                                      telemetry:"attr"`
}

// DeleteInput is a file to stop managing.
type DeleteInput struct {
	Path string `json:"path" validate:"required,startswith=/" doc:"Absolute path of the file" telemetry:"attr"`
}

// GetInput is a file whose record to read.
type GetInput struct {
	Path string `json:"path" validate:"required,startswith=/" doc:"Absolute path of the file" telemetry:"attr"`
}

// Result is what a change did.
type Result struct {
	Path    string `json:"path"    doc:"Absolute path of the file"`
	Changed bool   `json:"changed" doc:"Whether the host changed"`
}

// The states of a path, as Status reads it. Each one is an answer, not an
// error: an error means only that a read failed.
const (
	// StateManaged is a path that osapi deployed. Status does not look at
	// it, so the file can be gone.
	StateManaged = "managed"
	// StateUnmanaged is a file that is there, and that osapi did not deploy
	// or stopped managing.
	StateUnmanaged = "unmanaged"
	// StateMissing is a path that osapi does not manage, with nothing at it.
	StateMissing = "missing"
)

// StatusResult is the state of a path, with the record osapi keeps of it.
type StatusResult struct {
	State string `json:"state" doc:"managed: osapi deployed the path, which is not looked at; unmanaged: a file is there that osapi did not deploy, or stopped managing; missing: osapi does not manage the path, and nothing is there"`
	// Deployed is whether osapi manages the path: it keeps a record of it
	// and has not stopped. It is also true of a deployed file that is gone.
	Deployed bool   `json:"deployed" doc:"Whether osapi keeps a record of the file and still manages it, also when the file is gone"`
	Record   Record `json:"record"   doc:"The record osapi keeps of the file; only its path when osapi keeps none"`
}

// Record is what osapi keeps about a file it wrote.
type Record struct {
	Path       string            `json:"path"       doc:"Absolute path of the file"`
	SHA256     string            `json:"sha256"     doc:"Checksum of the content osapi wrote"`
	Metadata   map[string]string `json:"metadata"   doc:"What the caller keeps in the record"`
	Undeployed bool              `json:"undeployed" doc:"Whether osapi has stopped managing the file"`
	// ObjectSHA256 is the checksum of the object that the content came from,
	// so a caller that puts the file back keeps the stale check as it was.
	ObjectSHA256 string `json:"object_sha256,omitempty" doc:"SHA-256 of the object that the content came from, in hex; empty for a secret or a file from no object"`
	// Mode, Owner and Group are what osapi gave the file, so a reader finds
	// a file whose mode or owner changed after the write.
	Mode  string `json:"mode,omitempty"  doc:"Permissions that osapi gave the file, in octal, such as 0600"`
	Owner string `json:"owner,omitempty" doc:"User that osapi gave the file; empty when the write kept the owner"`
	Group string `json:"group,omitempty" doc:"Group that osapi gave the file; empty when the write kept the group"`
	// The pending fields are a change of the file that the controller has
	// not confirmed; the fields above are the managed version until then.
	PendingJob      string `json:"pending_job,omitempty"       doc:"The job of a pending change of the file; empty when no change is pending"`
	PendingSHA256   string `json:"pending_sha256,omitempty"    doc:"Checksum of the content of the pending change"`
	PendingRemoval  bool   `json:"pending_removal,omitempty"   doc:"Whether the pending change removes the file"`
	PendingRescueAt string `json:"pending_rescue_at,omitempty" doc:"When the rescue rolls the pending change back, in RFC 3339"`
}

// File is what Write makes a path hold.
type File struct {
	Path    string
	Content []byte
	// Mode is the file's permissions. Zero keeps the mode of a file that is
	// there, and gives a new file 0644.
	Mode fs.FileMode
	// Owner and Group own the file when set, applied with chown.
	Owner string
	Group string
	// Secret keeps a checksum of the content out of the record, where a short
	// secret's could be recovered by guessing.
	Secret   bool
	Metadata map[string]string
	// Object, ContentType and ObjectSHA256 are where the content came from,
	// for the record. A secret's record keeps no ObjectSHA256 either.
	Object       string
	ContentType  types.ContentType
	ObjectSHA256 string
	// Staged is the staged file that holds the content in place of
	// Content, or nil.
	Staged *Staged
}

// Staged is a staged file: its name in the staging directory, its length
// and its SHA-256, in hex.
type Staged struct {
	Name   string
	Size   int64
	SHA256 string
}
