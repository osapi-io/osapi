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

package job

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ListInput is a page of the job queue, and the status to filter by, and
// whether to list only the jobs that change a host.
type ListInput struct {
	Status types.JobStatus `json:"status"           in:"query" validate:"omitempty,enum"          doc:"Filter jobs by status."`
	Writes bool            `json:"writes,omitempty" in:"query" validate:"omitempty"               doc:"Only the jobs that change a host: the jobs on the modify queue."`
	Limit  int             `json:"limit"            in:"query" validate:"omitempty,min=1,max=100" doc:"Maximum number of jobs per page (1-100)."                        default:"10"`
	Offset int             `json:"offset"           in:"query" validate:"omitempty,min=0"         doc:"Number of jobs to skip for pagination."                          default:"0"`
}

// GetInput names the job to read.
type GetInput struct {
	ID string `json:"id" in:"path" validate:"uuid" doc:"UUID of the job to retrieve."`
}

// DeleteInput names the job to delete.
type DeleteInput struct {
	ID string `json:"id" in:"path" validate:"uuid" doc:"UUID of the job to delete."`
}

// RetryInput names the job to retry, and where the new job goes. Its body
// has no omitempty, so that retry_job checks an empty body too.
type RetryInput struct {
	ID   string          `json:"id" in:"path" validate:"uuid,retry_job" doc:"UUID of the job to retry."`
	Body RetryJobRequest `          in:"body" validate:""`
}

// RetryJobRequest is where a retried job goes.
type RetryJobRequest struct {
	TargetHostname string `json:"target_hostname,omitempty" validate:"retry_job,omitempty,min=1,valid_target" doc:"The target of the retried job: _any, _all, a hostname, or a label such as group:web.dev." example:"_any" flag:"target" short:"T" default:"_any"`
}

// CreateJobResponse is the job that a request created.
type CreateJobResponse struct {
	JobID     string          `json:"job_id"              validate:"uuid" doc:"Unique identifier for the created job." example:"550e8400-e29b-41d4-a716-446655440000"`
	Status    types.JobStatus `json:"status"                              doc:"Initial status of the job."             example:"submitted"`
	Revision  int64           `json:"revision,omitempty"                  doc:"The KV revision number."                example:"1"`
	Timestamp string          `json:"timestamp,omitempty"                 doc:"Creation timestamp."                    example:"2025-06-14T10:00:00Z"                 render:"-"`
}

// ListJobsResponse is a page of the job queue.
type ListJobsResponse struct {
	_            struct{}                `title:"Jobs"`
	TotalItems   int                     `             json:"total_items,omitempty"   doc:"Total number of jobs matching the filter."                                       example:"42"`
	StatusCounts map[types.JobStatus]int `             json:"status_counts,omitempty" doc:"Count of the jobs of each status, from the index of the jobs on the controller."`
	Items        []DetailResponse        `             json:"items,omitempty"`
}

// DetailResponse is one job, with what each agent did with it. The
// fields of a list come first, in the order of its columns.
type DetailResponse struct {
	_ struct{} `schema:"JobDetailResponse"`

	ID            string          `json:"id,omitempty"             validate:"uuid" doc:"Unique identifier of the job."                                                                                                                                                                    label:"Job ID"`
	Status        types.JobStatus `json:"status,omitempty"                         doc:"Current status of the job."                                                                                                                                                                                        render:"status"`
	Created       string          `json:"created,omitempty"                        doc:"Creation timestamp."                                                                                                                                                                                               render:"time"`
	Target        string          `json:"target,omitempty"                         doc:"The target the request gave: _any, _all, a hostname, or a label such as group:web.dev. A job stored before targets were kept has the host that answered."`
	TargetHost    string          `json:"target_host,omitempty"                    doc:"The hostname of the target when the target is a machine ID that osapi knows."                                                                                                                                                      table:"-"`
	Operation     *Operation      `json:"operation,omitempty"                      doc:"What the job asked for, with each secret masked."`
	HostsDone     int             `json:"hosts_done,omitempty"                     doc:"The hosts that finished the job: each host whose state is final, such as completed, failed, skipped, not found or refused."                                                                       label:"Done"                               none:"0"`
	HostsExpected int             `json:"hosts_expected,omitempty"                 doc:"The hosts that the job expects: the agents that a broadcast or a label target expected when the job was stored, 1 for one host or _any, or the hosts that answered a broadcast with no expected." label:"Expected"                           none:"0"`
	Hostname      string          `json:"hostname,omitempty"                       doc:"Agent hostname that processed the job."                                                                                                                                                                                            table:"-"`
	UpdatedAt     string          `json:"updated_at,omitempty"                     doc:"Last update timestamp."                                                                                                                                                                           label:"Updated"  render:"time"   table:"-"`
	Changed       *bool           `json:"changed,omitempty"                        doc:"Whether the operation modified system state. Null for pending/failed jobs; true/false for completed jobs."                                                                                                                         table:"-"`
	Error         string          `json:"error,omitempty"                          doc:"Error message if failed."                                                                                                                                                                                                          table:"-"`
	DeadLetter    bool            `json:"dead_letter,omitempty"                    doc:"Whether a dead letter carries the job: its delivery to an agent used up its retries, and job retry runs it again. Only job get answers it."                                                                                        table:"-"`
	Result        any             `json:"result,omitempty"                         doc:"The result data if completed."                                                                                                                                                                                                     table:"-"`
	Responses     []Response      `json:"responses,omitempty"                      doc:"What each agent answered, by hostname."                                                                                                                                                                                            table:"-"`
	Chain         []string        `json:"chain,omitempty"                          doc:"The calls of other behaviors that the method made on each host, one line for each host, such as web-01: netconfig update (changed) → managedfile update (changed)."`
	AgentStates   []AgentState    `json:"agent_states,omitempty"                   doc:"How far each agent got, by hostname."                                                                                                                                                                                              table:"-"`
	Timeline      []TimelineEvent `json:"timeline,omitempty"                       doc:"Chronological sequence of job lifecycle events."                                                                                                                                                                                   table:"-"`
}

// Operation is what a job asked for: its type, such as node.hostname.get,
// and its data, in place in the spec.
type Operation = struct {
	Type  string `json:"type"           doc:"The operation, such as node.hostname.get."                                 table:"-"`
	Words string `json:"words"          doc:"The operation in words, such as pending · list for behavior.pending.list."`
	Data  any    `json:"data,omitempty" doc:"The data of the operation, with each secret masked."                       table:"-" label:"Operation data"`
}

// Response is what one agent answered, in place in the spec.
type Response = struct {
	Hostname string               `json:"hostname"`
	Status   types.AgentJobStatus `json:"status,omitempty"  render:"status"`
	Changed  *bool                `json:"changed,omitempty"`
	Error    string               `json:"error,omitempty"`
	Data     any                  `json:"data,omitempty"                    doc:"Agent result data."`
	Steps    []types.Step         `json:"steps,omitempty"                   doc:"The calls of other behaviors that the method made on the host, also when one failed."`
}

// AgentState is how far one agent got, in place in the spec.
type AgentState = struct {
	Hostname string               `json:"hostname"`
	Status   types.AgentJobStatus `json:"status,omitempty"   render:"status"   doc:"How far the agent got."`
	Duration string               `json:"duration,omitempty" render:"duration"`
	Error    string               `json:"error,omitempty"`
}

// TimelineEvent is one event of a job's life, in place in the spec.
type TimelineEvent = struct {
	Timestamp string               `json:"timestamp,omitempty" doc:"ISO 8601 timestamp of the event."          render:"time"`
	Event     types.AgentJobStatus `json:"event,omitempty"     doc:"The status event."`
	Hostname  string               `json:"hostname,omitempty"  doc:"Agent or source that generated the event."`
	Message   string               `json:"message,omitempty"   doc:"Human-readable description of the event."`
	Error     string               `json:"error,omitempty"     doc:"Error details if applicable."`
}

// DeadLetterListInput is a page of the dead letters.
type DeadLetterListInput struct {
	Limit  int `json:"limit"  in:"query" validate:"omitempty,min=1,max=100" doc:"The most dead letters to list, the newest first (1-100)." default:"20"`
	Offset int `json:"offset" in:"query" validate:"omitempty,min=0"         doc:"Number of dead letters to skip for pagination."           default:"0"`
}

// DeadLetterGetInput names one dead letter.
type DeadLetterGetInput struct {
	Seq int `json:"seq" in:"path" validate:"required,min=1" doc:"The sequence of the dead letter in the dead letter stream, as the dead letter list gives it." example:"654"`
}

// DeadLetterList is a page of the dead letters, with the count of them all.
type DeadLetterList struct {
	_          struct{}     `title:"Dead letters"`
	TotalItems int          `                     json:"total_items" doc:"The number of dead letters that the stream holds."`
	Items      []DeadLetter `                     json:"items"`
}

// DeadLetter is a job whose delivery to an agent used up its retries.
type DeadLetter struct {
	_          struct{}        `title:"Dead letter"`
	Seq        uint64          `                    json:"seq"                   doc:"The dead letter's sequence in the dead letter stream."                                                                                                          example:"654"`
	Time       time.Time       `                    json:"time"                  doc:"When NATS gave up on the delivery."`
	JobID      string          `                    json:"job_id,omitempty"      doc:"The job that the delivery carried, from the record that the controller kept of it, or empty when the controller kept none and the job stream no longer has it." example:"550e8400-e29b-41d4-a716-446655440000"`
	JobStatus  types.JobStatus `                    json:"job_status,omitempty"  doc:"The status of the job while the job store has it, and empty when the job is gone."                                                                                                                             table:"-"`
	Operation  *Operation      `                    json:"operation,omitempty"   doc:"What the job asked for: the type of its operation, and its words."`
	Target     string          `                    json:"target,omitempty"      doc:"The target of the job."                                                                                                                                         example:"_all"`
	TargetHost string          `                    json:"target_host,omitempty" doc:"The hostname of the target when the target is a machine ID that osapi knows."                                                                                                                                  table:"-"`
	Error      string          `                    json:"error,omitempty"       doc:"The error of the job, when it has one."`
	Deliveries uint64          `                    json:"deliveries"            doc:"How often NATS delivered the job before it gave up."                                                                                                            example:"5"`
	Consumer   string          `                    json:"consumer"              doc:"The consumer of the agents that the delivery was for."                                                                                                                                                         table:"-"`
}
