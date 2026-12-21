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

package event

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ListInput is a page of the events, and the kind and the host to filter
// by.
type ListInput struct {
	Kind  types.EventKind `json:"kind,omitempty"  in:"query" validate:"omitempty,enum"          doc:"Only the events of one kind: agent, job, reconciler or system."`
	Host  string          `json:"host,omitempty"  in:"query" validate:"omitempty,min=1,max=255" doc:"Only the events of one host."                                                                  example:"web-01"`
	Limit int             `json:"limit,omitempty" in:"query" validate:"omitempty,min=1,max=500" doc:"The most events of the page (1-500)."                                                                           default:"100"`
	After string          `json:"after,omitempty" in:"query" validate:"omitempty,max=20"        doc:"The next of the page before: the page has the events older than it. Empty for the first page."                                pattern:"^[0-9]*$"`
}

// ListResponse is a page of the events, newest first.
type ListResponse struct {
	_     struct{} `schema:"EventList" title:"Events"`
	Items []Item   `                                  json:"items"          doc:"The events of the page, newest first."                                                                            empty:"No event matches."`
	Next  string   `                                  json:"next,omitempty" doc:"The after of the next page: the time of the last event of the page, in unix nanoseconds. Empty on the last page."`
}

// Item is one event: when it happened, its record, its host, why, and what
// it is about.
type Item struct {
	_       struct{}        `schema:"FleetEvent"`
	Time    time.Time       `                    json:"time"           doc:"When it happened."                                                                                                                                                        label:"Age" render:"age"`
	Kind    types.EventKind `                    json:"kind"           doc:"The record of the event: agent, job, reconciler or system."                                                                                                                                           example:"agent"`
	Host    string          `                    json:"host,omitempty" doc:"The hostname of an agent event, the target of a job, or the host that ran a reconciler. None for a system event."                                                                                     example:"web-01"                           none:"-"`
	Reason  string          `                    json:"reason"         doc:"The event of an agent, the status of a job, the outcome of a reconciler, or the action of a system entry."                                                                            render:"status" example:"drain"`
	Message string          `                    json:"message"        doc:"What happened: the message of an agent event, the operation and the error of a job, the key and the error of a reconciler, or the user and the target of a system entry."`
	Object  string          `                    json:"object"         doc:"What the event is about: the machine ID of an agent, the ID of a job, the name of a reconciler, or the ID of an audit entry."                                                                         example:"4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b"          table:"-"`
}
