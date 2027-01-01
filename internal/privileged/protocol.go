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

package privileged

import (
	"encoding/json"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
)

// MaxRequest is the most bytes of a request that the broker reads, with
// its newline: the input of a step, at most behavior.MaxStepInput bytes,
// and room for the other fields.
const MaxRequest = behavior.MaxStepInput + 16<<10

// RequestTimeout is the longest that the broker waits for the request.
const RequestTimeout = 5 * time.Second

// MaxOutput is the most bytes of the standard output and the standard
// error of a call or a step, together, that the broker keeps. It drops
// the rest, and marks the response Truncated.
const MaxOutput = 1 << 20

// MaxResponse is the most bytes of a response that the agent reads: the
// output, encoded as JSON, which can escape each byte as six, and the
// other fields.
const MaxResponse = 6*MaxOutput + 64<<10

// StopGrace is how long the broker waits after the runtime of a call or a
// step, before it stops the transient unit itself. The unit's own
// RuntimeMaxSec stops it first.
const StopGrace = 10 * time.Second

// Socket is the path of the socket of the root broker. The group of the
// agent may connect to it, and no other.
const Socket = "/run/osapi/privileged.sock"

// Streams is the directory of the runtime directory of each broker: systemd
// makes /run/osapi/privileged/<instance> for the RuntimeDirectory= of its
// unit, and the broker puts the standard input, output and error of each
// transient unit there.
const Streams = "/run/osapi/privileged"

// EnabledPath is the list of the behaviors that the broker runs calls and
// steps for, one name on each line. Only root may write it.
const EnabledPath = "/etc/osapi/privileged/enabled"

// Request is one request of the agent to the broker: one declared call of
// a behavior, or one privileged step. It names what to run. It never holds
// a program, a path or a setting: the broker finds each in the
// declarations that it has compiled in. The agent sends it as one line of
// JSON, and keeps the connection open until the response: when it closes
// the connection, the broker stops the call or the step.
type Request struct {
	// Hash is behavior.DeclarationsHash of the agent.
	Hash string `json:"hash"`
	// Requester is the behavior whose method runs. The enabled list must
	// name it.
	Requester string `json:"requester"`
	// Owner is the behavior that declares the call or the step: the
	// requester, or a behavior that it requires.
	Owner string `json:"owner"`
	// Call is the index of the call in the GrantedCalls of the requester,
	// for a call.
	Call *int `json:"call,omitempty"`
	// Args are the arguments of the call.
	Args []string `json:"args,omitempty"`
	// Stdin is the standard input of a call that declares Stdin.
	Stdin string `json:"stdin,omitempty"`
	// Step is the name of the privileged step of the owner, for a step.
	Step string `json:"step,omitempty"`
	// Input is the JSON of the input of the step.
	Input json.RawMessage `json:"input,omitempty"`
	// JobID is the ID of the job whose method sent the request, or empty
	// outside a job. The broker records it as the agent states it.
	JobID string `json:"job_id,omitempty"`
	// RequestedBy is the subject of the API token that made the job, or
	// empty. The broker records it as the agent states it.
	RequestedBy string `json:"requested_by,omitempty"`
	// Traceparent is the W3C Trace Context of the span of the agent for
	// the request, or empty outside a trace.
	Traceparent string `json:"traceparent,omitempty"`
}

// MaxRequestedBy is the most bytes of the RequestedBy of a request.
const MaxRequestedBy = 256

// Response is the answer of the broker: the result of a call, the output
// of a step, or the reason that it refused or failed.
type Response struct {
	Stdout string          `json:"stdout,omitempty"`
	Stderr string          `json:"stderr,omitempty"`
	Exit   int             `json:"exit"`
	Output json.RawMessage `json:"output,omitempty"`
	Error  string          `json:"error,omitempty"`
	// Kind is the kind of the error of a step that failed, such as invalid
	// or not_found, from the exit code of its run, so that the client wraps
	// the error of behavior again. Empty for an error of no kind.
	Kind string `json:"kind,omitempty"`
	// Truncated is true when the call or the step wrote more than
	// MaxOutput bytes, and the broker dropped the rest.
	Truncated bool `json:"truncated,omitempty"`
	// Received is when the broker read the request. The broker has no
	// exporter, so the agent makes the spans of the broker from these
	// times.
	Received time.Time `json:"received,omitzero"`
	// Unit is the name of the transient unit of the call or the step.
	Unit string `json:"unit,omitempty"`
	// RunStart and RunEnd are the run of the transient unit.
	RunStart time.Time `json:"run_start,omitzero"`
	RunEnd   time.Time `json:"run_end,omitzero"`
	// PeerUID is the user ID of the peer, from SO_PEERCRED.
	PeerUID uint32 `json:"peer_uid,omitempty"`
	// Staging is the staging directory that the broker names to each step,
	// in the answer to a ping.
	Staging string `json:"staging,omitempty"`
}
