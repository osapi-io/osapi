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

package audit

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// LocalInput is the entry of a change that osapi cluster made on the
// computer that ran it.
type LocalInput struct {
	Body LocalEntry `in:"body" validate:"required"`
}

// LocalEntry is the entry that a run of osapi cluster apply or reset
// keeps until the controller of its cluster takes it.
type LocalEntry struct {
	_            struct{}          `schema:"AuditLocalEntry"`
	ID           string            `                         json:"id"            validate:"required,uuid"    doc:"The ID of the entry, which the run made. The log keeps the entry under an ID that the controller makes from it and the subject of the token, and does not write that ID again."`
	Timestamp    time.Time         `                         json:"timestamp"     validate:"required"         doc:"When the run made the change. The entry has it as occurred_at, and its timestamp is when the controller wrote it."`
	User         string            `                         json:"user"          validate:"required,max=256" doc:"The user of the operating system that ran the command. The entry has it as run_user, and its user is the subject of the token."`
	Action       types.LocalAction `                         json:"action"        validate:"enum"             doc:"What the run did: cluster.apply or cluster.reset."`
	Target       string            `                         json:"target"        validate:"required,max=256" doc:"The URL of the cluster."`
	ResponseCode int               `                         json:"response_code" validate:"min=100,max=599"  doc:"The result of the run: 200, or 500 for a run that failed."`
	Summary      string            `                         json:"summary"       validate:"max=2048"         doc:"The machine that ran the command, the version of osapi, the hosts, and the error of a run that failed."`
}

// ListInput is a page of the audit log.
type ListInput struct {
	Limit  int `json:"limit"  in:"query" validate:"min=1,max=100" default:"20" doc:"Maximum number of entries to return."`
	Offset int `json:"offset" in:"query" validate:"min=0"         default:"0"  doc:"Number of entries to skip."`
	// The filters. An entry is listed when it matches each filter that is
	// set. The list reads the whole log and counts the entries that match.
	Writes    bool   `json:"writes,omitempty"    in:"query" validate:"omitempty"                 doc:"Only the requests that change something: each method but GET."`
	User      string `json:"user,omitempty"      in:"query" validate:"omitempty,max=256"         doc:"Only the entries of this user, the subject of the token."`
	Operation string `json:"operation,omitempty" in:"query" validate:"omitempty,max=256"         doc:"Only the entries whose operation ID or path has this text, such as hostname."`
	Status    int    `json:"status,omitempty"    in:"query" validate:"omitempty,min=100,max=599" doc:"Only the entries with this response status, such as 403."`
	Target    string `json:"target,omitempty"    in:"query" validate:"omitempty,max=256"         doc:"Only the entries whose target is exactly this, such as a machine ID or the name of a certificate."`
}

// ExportInput is a page of the export of the audit log: the entries older
// than the cursor after, newest first.
type ExportInput struct {
	After string `json:"after,omitempty" in:"query" validate:"omitempty,max=20" pattern:"^[0-9]*$" doc:"The next of the page before: the page has the entries after it. Empty for the first page."`
	Limit int    `json:"limit,omitempty" in:"query" validate:"min=1,max=1000"                      doc:"The most entries of the page."                                                             default:"1000"`
}

// GetInput names the audit entry to read.
type GetInput struct {
	ID string `json:"id" in:"path" validate:"uuid" doc:"The audit entry ID."`
}

// ListAuditResponse is a page of the audit log, or all of it, with the
// counts of the entries that match the filters.
type ListAuditResponse struct {
	_            struct{}       `title:"Audit entries"`
	TotalItems   int            `                      json:"total_items"   doc:"The number of audit entries that match each filter."                                                                                                              example:"150"`
	Writes       int            `                      json:"writes"        doc:"The number of requests that change something (each method but GET) that match each filter but writes."                                                            example:"40"`
	Reads        int            `                      json:"reads"         doc:"The number of GET requests that match each filter but writes. With writes set, the list does not have them."                                                      example:"110"`
	ResultCounts map[string]int `                      json:"result_counts" doc:"The number of the entries that match each filter, by result: ok, refused for 401 and 403, rejected for another 4xx and failed for a 5xx. The sum is total_items."`
	Items        []Entry        `                      json:"items"         doc:"The audit entries for this page."`
}

// ExportAuditResponse is a page of the export of the audit log.
type ExportAuditResponse struct {
	_     struct{} `title:"Audit export"`
	Items []Entry  `                     json:"items"          doc:"The audit entries of this page, newest first."`
	Next  string   `                     json:"next,omitempty" doc:"The after of the next page. Empty on the last page."`
}

// EntryResponse is one audit entry.
type EntryResponse struct {
	_ struct{} `schema:"AuditEntryResponse"`

	Entry Entry `json:"entry"`
}

// Entry is the record of one request.
type Entry struct {
	_              struct{}       `title:"Audit entry" schema:"AuditEntry"`
	ID             string         `                                        json:"id"                        doc:"Unique identifier for the audit entry."                                                                                                                                                                                                                                                                                                               example:"550e8400-e29b-41d4-a716-446655440000" validate:"uuid"`
	Timestamp      time.Time      `                                        json:"timestamp"                 doc:"When the request was processed."                                                                                                                                                                                                                                                                                                                      example:"2026-02-21T10:30:00Z"`
	User           string         `                                        json:"user"                      doc:"Who did it: the authenticated user (JWT subject), or the name of another actor."                                                                                                                                                                                                                                                                      example:"ops@example.com"`
	Actor          string         `                                        json:"actor,omitempty"           doc:"The kind of who made the change: user, a request through the API, named by the subject of its token; or system, join-token, agent, local or reconciler."                                                                                                                                                                                              example:"system"`
	What           string         `                                        json:"what"                      doc:"What the entry did, in plain words, from the method and the path of a request, such as Paused reconciler cluster, or from the action of a change that did not go through the API, such as Made a certificate."                                                                                                                                        example:"Paused reconciler cluster"`
	Action         string         `                                        json:"action,omitempty"          doc:"What a change that did not go through the API did, such as agent.admit or jointoken.create."                                                                                                                                                                                                                                                          example:"agent.admit"                                          table:"-"`
	Target         string         `                                        json:"target,omitempty"          doc:"What the action was on, such as a machine ID or a join token's ID."                                                                                                                                                                                                                                                                                   example:"5f3c9a2b8d7e4f60a1b2c3d4e5f60718"                     table:"-"`
	Hostname       string         `                                        json:"hostname,omitempty"        doc:"The hostname of the machine that the entry names by its machine ID: the user of an agent, else the target. Absent when it names no machine that osapi knows."                                                                                                                                                                                         example:"web-01"`
	Roles          []types.Role   `                                        json:"roles"                     doc:"Roles from the JWT token."                                                                                                                                                                                                                                                                                                                                                                                           table:"-"`
	Targets        []string       `                                        json:"targets,omitempty"         doc:"The target scope of the JWT token, absent when the token acts on each host."                                                                                                                                                                                                                                                                                                                                         table:"-"`
	Method         string         `                                        json:"method"                    doc:"HTTP method."                                                                                                                                                                                                                                                                                                                                         example:"GET"`
	Path           string         `                                        json:"path"                      doc:"Request URL path."                                                                                                                                                                                                                                                                                                                                    example:"/node/hostname"`
	ResponseCode   int            `                                        json:"response_code"             doc:"HTTP response status code."                                                                                                                                                                                                                                                                                                                           example:"200"                                                            label:"Status"`
	Result         string         `                                        json:"result"                    doc:"The result of the request in a word, from its status: ok, refused for 401 and 403, rejected for another 4xx, or failed for a 5xx."                                                                                                                                                                                                                    example:"ok"                                                                               render:"status"`
	DurationMs     int64          `                                        json:"duration_ms"               doc:"Request duration in milliseconds."                                                                                                                                                                                                                                                                                                                    example:"42"                                                             label:"Duration"  render:"duration=ms"`
	SourceIP       string         `                                        json:"source_ip"                 doc:"Client IP address."                                                                                                                                                                                                                                                                                                                                   example:"192.0.2.100"                                          table:"-"`
	OperationID    string         `                                        json:"operation_id,omitempty"    doc:"OpenAPI operation ID."                                                                                                                                                                                                                                                                                                                                example:"GetNodeHostname"                                                label:"Operation"`
	TraceID        string         `                                        json:"trace_id,omitempty"        doc:"OpenTelemetry trace ID for correlation."                                                                                                                                                                                                                                                                                                              example:"4bf92f3577b34da6a3ce929d0e0e4736"                                                 render:"short=16"`
	JobID          string         `                                        json:"job_id,omitempty"          doc:"The job this request created, absent when it created none. Joins the entry to that job's own status timeline."                                                                                                                                                                                                                                        example:"7c9e6679-7425-40de-944b-e07fc1f90ae7"                 table:"-"`
	RequestSummary string         `                                        json:"request_summary,omitempty" doc:"What the request asked for, with sensitive values replaced. Recorded for methods that change something."                                                                                                                                                                                                                                                                                                             table:"-"`
	Steps          []HostSteps    `                                        json:"steps,omitempty"           doc:"The calls of other behaviors that the method of the job made, for at most 20 hosts that answered before the request returned, the failed first. The job has the calls of each host. For a request with no job, its write of a key that a host applies, such as the config of an agent, with the version of the key. Absent when no host made a call."                                                                                            render:"-"`
	Chain          []string       `                                        json:"chain,omitempty"           doc:"The steps on one line for each host, such as web-01: managedfile update (changed)."                                                                                                                                                                                                                                                                                                                                  table:"-"`
	Hosts          map[string]int `                                        json:"hosts,omitempty"           doc:"The count of the hosts that answered the job with calls, by result: changed, unchanged or failed, also of the hosts that steps leaves out."                                                                                                                                                                                                                                                                          table:"-"`
	RunUser        string         `                                        json:"run_user,omitempty"        doc:"The user of the operating system of a run of osapi cluster that gave the entry, whose user is then the subject of the token of the run."                                                                                                                                                                                                                                                                             table:"-"`
	OccurredAt     time.Time      `                                        json:"occurred_at,omitzero"      doc:"When a run of osapi cluster made the change, as the run gave it. The timestamp is then when the controller wrote the entry."                                                                                                                                                                                                                                                                                         table:"-"`
}

// HostSteps are the calls of other behaviors that the method of the job made
// on one host, in place in the spec.
type HostSteps = struct {
	Hostname string       `json:"hostname" doc:"The host that answered the job, or the host of the key that a request with no job wrote."`
	Steps    []types.Step `json:"steps"    doc:"The calls, in the order that the method made them."`
}

// SinksInput is the input of sinks, which has none.
type SinksInput struct{}

// Sink is the state of one sink of the audit log.
type Sink struct {
	_           struct{}  `title:"Audit sink" schema:"AuditSink"`
	Name        string    `                                      json:"name"                  doc:"The name of the sink, from controller.audit.sinks."                                                    example:"siem"`
	Type        string    `                                      json:"type"                  doc:"The type of the sink: webhook, syslog, otlp, or the type of an extension, such as acme.relay."         example:"webhook"`
	Destination string    `                                      json:"destination"           doc:"Where the sink sends, from its type, with no secret and no query, such as the URL of a webhook."       example:"https://siem.example.com/osapi"`
	Reconciler  string    `                                      json:"reconciler"            doc:"The reconciler of the sink, audit-sink-<name>, which osapi client reconciler get shows with its loop." example:"audit-sink-siem"`
	Position    uint64    `                                      json:"position"              doc:"The seq of the last entry of the audit stream that the sink took, 0 before its first."                 example:"1287"`
	Backlog     uint64    `                                      json:"backlog"               doc:"The entries of the audit stream that the sink did not take yet."                                       example:"0"`
	DeliveredAt time.Time `                                      json:"delivered_at,omitzero" doc:"When the sink took its last delivery. Absent before its first."                                        example:"2026-12-29T10:00:00Z"`
	Error       string    `                                      json:"error,omitempty"       doc:"The error of the last delivery to the sink that failed. Absent when none failed."                      example:"post to https://siem.example.com/osapi: the sink answered 503 Service Unavailable"`
	ErrorAt     time.Time `                                      json:"error_at,omitzero"     doc:"When the last delivery to the sink failed. Absent when none failed."                                   example:"2026-12-29T09:58:00Z"`
}

// SinksResponse is each sink of the audit log, with its state.
type SinksResponse struct {
	_          struct{} `title:"Audit sinks"`
	Items      []Sink   `                    json:"items"       doc:"Each sink of controller.audit.sinks, in the order of the config." empty:"The controller has no sink: add one to controller.audit.sinks."`
	TotalItems int      `                    json:"total_items" doc:"The number of sinks."                                                                                                                    example:"1"`
}
