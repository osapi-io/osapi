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

// Package audit provides audit logging types and storage.
package audit

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Entry represents a single audit log record.
type Entry struct {
	// ID is the unique identifier for this audit entry.
	ID string `json:"id"`
	// Timestamp is when the request was processed.
	Timestamp time.Time `json:"timestamp"`
	// User is who did it: the authenticated subject (from JWT sub claim) of
	// a request, or the name of the actor of another kind.
	User string `json:"user"`
	// RunUser is the user of the operating system of a run of osapi cluster
	// that gave the entry through the API. User is then the subject of the
	// token of the run.
	RunUser string `json:"run_user,omitempty"`
	// OccurredAt is when a run of osapi cluster made the change, as the run
	// gave it. Timestamp is then when the controller wrote the entry.
	OccurredAt time.Time `json:"occurred_at,omitzero"`
	// Actor is the kind of who did it: empty for a request through the API,
	// or system, join-token or local (osapi-io/osapi#1425).
	Actor Actor `json:"actor,omitempty"`
	// Action is what a change that did not go through the API did, such as
	// agent.admit or jointoken.create.
	Action string `json:"action,omitempty"`
	// Target is what the action was on, such as a machine ID or a token ID.
	Target string `json:"target,omitempty"`
	// Roles are the roles from the JWT token.
	Roles []types.Role `json:"roles"`
	// Targets are the target scope from the JWT token, empty when the token
	// acts on each host.
	Targets []string `json:"targets,omitempty"`
	// Method is the HTTP method (GET, POST, PUT, DELETE).
	Method string `json:"method"`
	// Path is the request URL path.
	Path string `json:"path"`
	// OperationID is the OpenAPI operation ID (if available).
	OperationID string `json:"operation_id,omitempty"`
	// SourceIP is the client's IP address.
	SourceIP string `json:"source_ip"`
	// ResponseCode is the HTTP response status code.
	ResponseCode int `json:"response_code"`
	// DurationMs is the request processing time in milliseconds.
	DurationMs int64 `json:"duration_ms"`
	// TraceID is the OpenTelemetry trace ID for correlation.
	TraceID string `json:"trace_id,omitempty"`
	// JobID is the job the request created, empty for a request that created
	// none. It is what joins an audit entry to the job's own status timeline.
	JobID string `json:"job_id,omitempty"`
	// Steps are the calls of other behaviors that the job's method made, for
	// at most MaxHostSteps hosts that answered before the request returned,
	// the failed first. For a request with no job, they are its write of a
	// key that a host applies, such as the config of an agent, with the
	// version of the key. Empty when no host made a call.
	Steps []HostSteps `json:"steps,omitempty"`
	// Hosts is the count of the hosts of Steps by result: changed,
	// unchanged or failed, also of the hosts that Steps leaves out. The job
	// keeps the steps of each host.
	Hosts map[string]int `json:"hosts,omitempty"`
	// RequestSummary is what the request asked for, with sensitive values
	// replaced. Recorded for methods that change something, because "who ran
	// command/shell against which host" without the command is not an answer.
	RequestSummary string `json:"request_summary,omitempty"`
	// Seq is the sequence of the entry in the audit stream, which a read
	// sets. It is not stored: an export pages the log by it.
	Seq uint64 `json:"-"`
}

// HostSteps are the calls of other behaviors that the job's method made on one
// host.
type HostSteps struct {
	// Hostname is the host that answered the job, or the host of the key that
	// a request with no job wrote.
	Hostname string `json:"hostname"`
	// Steps are the calls, in the order that the method made them.
	Steps []types.Step `json:"steps"`
}
