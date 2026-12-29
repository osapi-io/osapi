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

package timeline

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ListInput is a page of the timeline: the kind and the host to filter by,
// and the one thing whose timeline it is. Each filter that is set narrows
// the page.
type ListInput struct {
	Kind        types.EventKind     `json:"kind,omitempty"        in:"query" validate:"omitempty,enum"          doc:"Only the events of one kind: agent, job, reconciler or audit."`
	Host        string              `json:"host,omitempty"        in:"query" validate:"omitempty,min=1,max=255" doc:"Only the events of one host."                                                                                                  example:"web-01"`
	Agent       string              `json:"agent,omitempty"       in:"query" validate:"omitempty,min=1,max=255" doc:"Only the timeline of one agent, by its hostname: its events, and the changes of it in the audit log."                          example:"web-01"`
	Machine     string              `json:"machine,omitempty"     in:"query" validate:"omitempty,min=1,max=64"  doc:"Only the timeline of one machine, by its machine ID: the events of its agent, and its admission in the audit log."             example:"4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b"`
	Job         string              `json:"job,omitempty"         in:"query" validate:"omitempty,uuid"          doc:"Only the timeline of one job, by its ID: its status events, and the request that made it and the changes of it."               example:"550e8400-e29b-41d4-a716-446655440000"`
	Reconciler  string              `json:"reconciler,omitempty"  in:"query" validate:"omitempty,min=1,max=64"  doc:"Only the timeline of one reconciler, by its name: each of its results, and the changes of it and by it in the audit log."      example:"cluster"`
	Certificate string              `json:"certificate,omitempty" in:"query" validate:"omitempty,min=1,max=255" doc:"Only the timeline of one certificate, by its name: the changes of it in the audit log."                                        example:"nats"`
	Component   types.ComponentType `json:"component,omitempty"   in:"query" validate:"omitempty,enum"          doc:"Only the timeline of one process of osapi, controller or nats: the changes of its keys and its certificates in the audit log." example:"controller"`
	Secret      string              `json:"secret,omitempty"      in:"query" validate:"omitempty,max=193"       doc:"Only the timeline of one key of a vault, as <vault>/<key>: the changes of it in the audit log."                                example:"default/registry-token"               pattern:"^([^/]+/[^/]+)?$"`
	Limit       int                 `json:"limit,omitempty"       in:"query" validate:"min=1,max=500"           doc:"The most events of the page (1-500)."                                                                                                                                                                           default:"100"`
	After       string              `json:"after,omitempty"       in:"query" validate:"omitempty,max=41"        doc:"The next of the page before: the page has the events older than it. Empty for the first page."                                                                                pattern:"^([0-9]+([.][0-9]+)?)?$"`
}

// ListResponse is a page of the timeline, newest first.
type ListResponse struct {
	_     struct{} `schema:"Timeline" title:"Timeline"`
	Items []Item   `                                   json:"items"          doc:"The events of the page, newest first."                                                                                                                                                                empty:"No event matches."`
	Next  string   `                                   json:"next,omitempty" doc:"The after of the next page: the time of the last event of the page, in unix nanoseconds, and, after a dot, the sequence of the audit log below which the next page reads it. Empty on the last page."`
}

// Item is one event: when it happened, its record, its host, why, what it
// is about, and who made it.
type Item struct {
	_       struct{}        `schema:"Event"`
	Time    time.Time       `               json:"time"            doc:"When it happened."                                                                                                                                                                                                                                                      label:"Age" render:"age"`
	Kind    types.EventKind `               json:"kind"            doc:"The record of the event: agent, job, reconciler or audit."                                                                                                                                                                                                                                          example:"agent"`
	Host    string          `               json:"host,omitempty"  doc:"The hostname of an agent event, the target of a job or the agent that wrote its event, or the host that ran a reconciler. A machine ID that osapi knows is its hostname. None for an audit entry."                                                                                                  example:"web-01"                           none:"-"`
	Reason  string          `               json:"reason"          doc:"The event of an agent, the status of a job or its status event, the outcome of a reconciler, the action of a change that no request made, or the result of a request: ok, refused for 401 and 403, rejected for another 4xx, or failed for a 5xx."                                  render:"status" example:"drain"`
	Message string          `               json:"message"         doc:"What happened: the message of an agent event or of a job event, the operation and the error of a failed job, the key and the error of a reconciler, with the hostname in place of the machine ID at the end of the key, or the words of an audit entry and its target."`
	Agent   string          `               json:"agent,omitempty" doc:"The hostname of the agent that the key of a reconciler names by the machine ID at its end, when osapi knows the machine ID. Its page is the page of the agent."                                                                                                                                     example:"web-01"                                    table:"-"`
	Actor   Actor           `               json:"actor,omitzero"  doc:"Who made the event."                                                                                                                                                                                                                                                    label:"By"`
	Object  string          `               json:"object"          doc:"What the event is about: the machine ID of an agent, the ID of a job, the name of a reconciler, or the ID of an audit entry."                                                                                                                                                                       example:"4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b"          table:"-"`
}

// Actor is who made an event: its kind and its name.
type Actor struct {
	_    struct{} `schema:"EventActor"`
	Kind string   `                    json:"kind"           doc:"user: a request through the API. join-token, system, local, agent or reconciler: a change that no request made. agent also for the events that an agent wrote."`
	Name string   `                    json:"name,omitempty" doc:"The subject of the token of a user, the ID of a join token, what acted for system, such as auto_admit or the controller, the user of local, the machine ID or the hostname of an agent, and the principal of a reconciler, such as reconciler:cluster."`
}
