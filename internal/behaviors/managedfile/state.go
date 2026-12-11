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
	"crypto/sha256"
	"encoding/hex"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// State is the record osapi keeps of a file it wrote, in the file-state
// store: what it wrote, where, with what checksum and when. SHA256 is the
// checksum of the file, for drift. ObjectSHA256 is the checksum of the object
// the file came from, for the stale check: the file of a template is the
// object rendered, so the two differ. Every part of
// osapi that writes files on a host records them this way, and the
// controller reads the records to report drift, so the format lives with the
// behavior that owns managed files.
type State struct {
	ObjectName   string            `json:"object_name"`
	Path         string            `json:"path"`
	SHA256       string            `json:"sha256"`
	ObjectSHA256 string            `json:"object_sha256,omitempty"`
	Mode         string            `json:"mode,omitempty"`
	Owner        string            `json:"owner,omitempty"`
	Group        string            `json:"group,omitempty"`
	DeployedAt   string            `json:"deployed_at"`
	ContentType  types.ContentType `json:"content_type"`
	UndeployedAt string            `json:"undeployed_at,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	// Pending is a change of the file that the controller has not
	// confirmed. The fields above stay the managed version until it does.
	Pending *PendingState `json:"pending,omitempty"`
}

// PendingState is a change of a file that is pending: the content that is on
// disk now, or its removal, and the job that made it.
type PendingState struct {
	SHA256   string            `json:"sha256,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Removal  bool              `json:"removal,omitempty"`
	JobID    string            `json:"job_id"`
	RescueAt string            `json:"rescue_at"`
}

// StateKey is where a file's State is kept: the host's machine ID, which a
// rename does not change, and the SHA-256 of the file's path, so a path's
// characters never reach the key.
func StateKey(
	machineID string,
	path string,
) string {
	sum := sha256.Sum256([]byte(path))

	return machineID + "." + hex.EncodeToString(sum[:])
}
