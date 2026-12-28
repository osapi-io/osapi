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

package reconcilers

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ListInput is the input of list, which has none.
type ListInput struct{}

// NameInput names a reconciler.
type NameInput struct {
	Name string `json:"name" in:"path" validate:"required,min=1,max=64" doc:"The reconciler, from osapi client reconciler list."`
}

// TimelineInput is a page of the timeline of a reconciler: the results older
// than the cursor after, newest first, with the filters.
type TimelineInput struct {
	Name    string                  `json:"name"              in:"path"  validate:"required,min=1,max=64"   doc:"The reconciler, from osapi client reconciler list."`
	Key     string                  `json:"key,omitempty"     in:"query" validate:"omitempty,max=1024"      doc:"Only the results of this key, such as agents.web-01."`
	Outcome types.ReconcilerOutcome `json:"outcome,omitempty" in:"query" validate:"omitempty,enum"          doc:"Only the results with this outcome: done, requeue, error or ended."`
	After   string                  `json:"after,omitempty"   in:"query" validate:"omitempty,max=19"        doc:"The next of the page before: the page has the results older than it. Empty for the first page." pattern:"^[0-9]*$"`
	Limit   int                     `json:"limit,omitempty"   in:"query" validate:"omitempty,min=1,max=500" doc:"The most results of the page."                                                                                     default:"100"`
}

// RunInput names a reconciler, and the key to run.
type RunInput struct {
	Name string     `json:"name" in:"path" validate:"required,min=1,max=64" doc:"The reconciler, from osapi client reconciler list."`
	Body RunRequest `            in:"body" validate:"required"`
}

// RunRequest is the key to run, or none for each key.
type RunRequest struct {
	_   struct{} `schema:"ReconcilerRunRequest"`
	Key string   `                              json:"key,omitempty" validate:"omitempty,max=1024" doc:"The key to put in the queue, such as agents.web-01. Empty is each key that the reconciler saw." example:"agents.web-01" flag:"key"`
}

// ListResponse is the reconcilers.
type ListResponse struct {
	_            struct{}                      `schema:"ReconcilerList"`
	TotalItems   int                           `                        json:"total_items"             doc:"The number of reconcilers."                   example:"1"`
	StatusCounts map[types.ReconcilerState]int `                        json:"status_counts,omitempty" doc:"The count of the reconcilers of each status."`
	Items        []Reconciler                  `                        json:"items"                   doc:"The reconcilers, by name."`
}

// Reconciler is the status of one reconciler.
type Reconciler struct {
	_           struct{}              `schema:"ReconcilerStatus"`
	Name        string                `                          json:"name"                 doc:"The reconciler."                                                                                                                                       example:"hostname"`
	Description string                `                          json:"description"          doc:"What it does, in one sentence."                                                                                                                        example:"Renames the record of each admitted machine to the hostname that its signed registration reports." table:"-"`
	Kind        string                `                          json:"kind"                 doc:"The thing that it owns."                                                                                                                               example:"AgentHostname"`
	Process     string                `                          json:"process"              doc:"Where it runs: controller, agent or nats."                                                                                                             example:"controller"`
	Mode        string                `                          json:"mode"                 doc:"leader: only the controller that holds its lease runs it. each: each controller, each agent or each NATS server runs it."                              example:"leader"`
	Status      types.ReconcilerState `                          json:"status,omitempty"     doc:"paused, when a person paused it; else error, when its last error is set; else healthy."                                                                example:"healthy"                                                                                                     render:"status"`
	Leader      string                `                          json:"leader,omitempty"     doc:"The host of the controller that holds the lease, or each."                                                                                             example:"controller-01"                                                                                                               none:"none"`
	RunsOn      string                `                          json:"runs_on"              doc:"Where it runs, in words: the controller that holds its lease, or each controller, each agent or each NATS server, with the first three hosts by name." example:"the controller that holds the lease: controller-01"`
	Paused      bool                  `                          json:"paused"               doc:"Whether a person paused it."`
	NoPause     bool                  `                          json:"no_pause"             doc:"Whether it refuses a pause: the process does not work without it, or an agent or NATS runs it."                                                                                                                                                                    table:"-"`
	Queue       int                   `                          json:"queue"                doc:"The keys that wait in its queue."                                                                                                                      example:"0"`
	Keys        int                   `                          json:"keys"                 doc:"The keys that its sources saw."                                                                                                                        example:"3"`
	Ready       int                   `                          json:"ready,omitempty"      doc:"The keys whose last outcome is done, at most keys. In mode each, the smallest of the hosts."                                                           example:"3"                                                                                                                           none:"0"`
	LastRun     *time.Time            `                          json:"last_run,omitempty"   doc:"When it last reconciled a key."                                                                                                                                                                                                                                              render:"age"    none:"never"`
	LastError   string                `                          json:"last_error,omitempty" doc:"The error of the first key, by name, whose last outcome is error or ended. In mode each, it starts with the host."                                                                                                                                                                           none:"none"`
	Source      string                `                          json:"source,omitempty"     doc:"Where a reconciler of an extension comes from: its vendor and its module@version, as osapi dsl reconciler list shows it. Absent for a built-in."       example:"acme github.com/acme/osapi-backup@v0.4.0"                                                                                    none:"built-in"`
}

// Detail is one reconciler, and the result of each of its keys.
type Detail struct {
	_           struct{}              `schema:"ReconcilerDetail"`
	Name        string                `                          json:"name"                 doc:"The reconciler."                                                                                                                                       example:"hostname"`
	Description string                `                          json:"description"          doc:"What it does, in one sentence."                                                                                                                        example:"Renames the record of each admitted machine to the hostname that its signed registration reports."`
	Kind        string                `                          json:"kind"                 doc:"The thing that it owns."                                                                                                                               example:"AgentHostname"`
	Process     string                `                          json:"process"              doc:"Where it runs: controller, agent or nats."                                                                                                             example:"controller"`
	Mode        string                `                          json:"mode"                 doc:"leader or each."                                                                                                                                       example:"leader"`
	Status      types.ReconcilerState `                          json:"status,omitempty"     doc:"paused, when a person paused it; else error, when its last error is set; else healthy."                                                                example:"healthy"                                                                                           render:"status"`
	Leader      string                `                          json:"leader,omitempty"     doc:"The host of the controller that holds the lease, or each."                                                                                             example:"controller-01"                                                                                                     none:"none"`
	RunsOn      string                `                          json:"runs_on"              doc:"Where it runs, in words: the controller that holds its lease, or each controller, each agent or each NATS server, with the first three hosts by name." example:"the controller that holds the lease: controller-01"`
	Paused      bool                  `                          json:"paused"               doc:"Whether a person paused it."`
	NoPause     bool                  `                          json:"no_pause"             doc:"Whether it refuses a pause: the process does not work without it, or an agent or NATS runs it."`
	Queue       int                   `                          json:"queue"                doc:"The keys that wait in its queue."                                                                                                                      example:"0"`
	Keys        int                   `                          json:"keys"                 doc:"The keys that its sources saw."                                                                                                                        example:"3"`
	Ready       int                   `                          json:"ready,omitempty"      doc:"The keys whose last outcome is done, at most keys. In mode each, the smallest of the hosts."                                                           example:"3"                                                                                                                 none:"0"`
	LastRun     *time.Time            `                          json:"last_run,omitempty"   doc:"When it last reconciled a key."                                                                                                                                                                                                                                    render:"age"    none:"never"`
	LastError   string                `                          json:"last_error,omitempty" doc:"The error of the first key, by name, whose last outcome is error or ended. In mode each, it starts with the host."`
	Source      string                `                          json:"source,omitempty"     doc:"Where a reconciler of an extension comes from: its vendor and its module@version, as osapi dsl reconciler list shows it. Absent for a built-in."       example:"acme github.com/acme/osapi-backup@v0.4.0"`
	Hosts       []Host                `                          json:"hosts,omitempty"      doc:"In mode each, the status on each host that runs it: of each controller, each agent or each NATS server."`
	Results     []KeyResult           `                          json:"results"              doc:"The result of the last reconcile of each key, by key. In mode each, the result of each key on each host."                                                                                                                                                                                       empty:"No key was reconciled yet." table:"sections"`
}

// Host is the status of a reconciler in mode each on one host.
type Host struct {
	_         struct{}   `schema:"ReconcilerHost"`
	Host      string     `                        json:"host"                 doc:"The host of the process."                                                   example:"controller-01"`
	Queue     int        `                        json:"queue"                doc:"The keys that wait in its queue."                                           example:"0"`
	Keys      int        `                        json:"keys"                 doc:"The keys that its sources saw."                                             example:"3"`
	Ready     int        `                        json:"ready,omitempty"      doc:"The keys whose last outcome is done, at most keys."                         example:"3"             none:"0"`
	LastRun   *time.Time `                        json:"last_run,omitempty"   doc:"When it last reconciled a key."                                                                     none:"never" render:"age"`
	LastError string     `                        json:"last_error,omitempty" doc:"The error of the first key, by name, whose last outcome is error or ended."`
}

// TimelineResponse is a page of the timeline of a reconciler.
type TimelineResponse struct {
	_     struct{}    `title:"Results" schema:"ReconcilerTimeline"`
	Items []KeyResult `                                            json:"items"          doc:"The results of the page, newest first."              empty:"The reconciler has no result yet."`
	Next  string      `                                            json:"next,omitempty" doc:"The after of the next page. Empty on the last page."`
}

// KeyResult is the result of one reconcile of one key.
type KeyResult struct {
	_        struct{}  `schema:"ReconcilerKeyResult"`
	Key      string    `                             json:"key"                doc:"The key."                                                                                                                                                          example:"agents.web-01"`
	KeyName  string    `                             json:"key_name,omitempty" doc:"The key with the hostname in place of the machine ID at its end, such as agents.web-01. Absent when its end is no machine ID that osapi knows."`
	Host     string    `                             json:"host,omitempty"     doc:"The host of the process that ran it."                                                                                                                              example:"controller-01"`
	Outcome  string    `                             json:"outcome"            doc:"done, requeue, error (runs again after a backoff) or ended (runs again when the key changes)."                                                                     example:"done"          render:"status"`
	Note     string    `                             json:"note,omitempty"     doc:"What the reconciler tells about the key, such as pending removal and removed for a host that leaves the cluster."                                                                                          none:"none"`
	Revision int       `                             json:"revision,omitempty" doc:"The revision of the desired state that the reconcile read, such as the revision of the Cluster spec. A reconciler whose desired state has no revision gives none." example:"3"                             none:"none"`
	Error    string    `                             json:"error,omitempty"    doc:"The error of the reconcile."                                                                                                                                                                               none:"none"`
	Retries  int       `                             json:"retries"            doc:"The failures since the last success."                                                                                                                              example:"0"`
	Time     time.Time `                             json:"time"               doc:"When it ran."                                                                                                                                                                              render:"age"`
}
