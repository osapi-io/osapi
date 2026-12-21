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

// Package event is the endpoint group of the event list: what happened on
// the fleet, newest first, from the records that osapi already keeps.
package event

import (
	"errors"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrKindNotPermitted is a kind of event whose record the token cannot
// read.
var ErrKindNotPermitted = errors.New("the token does not have the read permission of the kind")

// Group is the event group's definition.
var Group = endpoint.Register(endpoint.Define(
	"event", "The events of the fleet",
	endpoint.Area(area.Fleet),
	endpoint.Title("Event API"),
	endpoint.Tag("event", "Event",
		"What happened on the fleet, from the records that osapi already keeps."),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Permission(types.PermAgentRead).
		Pages("after", "next").
		Fails("a kind that is not a kind of event", ListInput{Kind: "pod"}).
		Fails("a host over 255 characters", ListInput{Host: strings.Repeat("a", 256)}).
		Fails("a limit below 1", ListInput{Limit: -1}).
		Fails("a limit over 500", ListInput{Limit: 501}).
		Fails("an after that is not a number", ListInput{After: "abc"}).
		Fails("an after over 20 digits", ListInput{After: strings.Repeat("9", 21)}).
		Handle(List).
		ID("GetEvents").
		Describe("List the events of the fleet").
		Explain("Returns a page of the events of the fleet, newest first. The kinds are agent, "+
			"the timeline of each agent; job, the failed and partly failed jobs; reconciler, "+
			"the keys whose last outcome is error or ended; and system, the audit entries of "+
			"the changes that no request made. Each kind needs the read permission of its "+
			"record: agent:read, job:read, reconciler:read and audit:read. The list leaves out "+
			"a kind that the token cannot read, and a request for such a kind is a 403. next "+
			"is the after of the page that follows, and it is empty on the last page. A page "+
			"does not end between two events with the same time. A token with a target scope "+
			"gets only the events of the hosts in its scope, and no system event. Each event "+
			"stays as long as its record keeps it.").
		Returns("A page of the events.").
		Command("List the events of the fleet",
			"The list shows what happened, newest first: the events of the agents, the\n"+
				"failed jobs, the errors of the reconcilers and the changes of the system.\n"+
				"--kind and --host narrow it. The command reads each page, and prints each\n"+
				"page as it reads it. With --json, each page is one JSON document.").
		Example("").
		Prints(sampleList).
		Example("--kind agent --host web-01").
		Example("--kind agent --host web-01 --json").
		Errors(endpoint.Forbidden(ErrKindNotPermitted,
			"The token does not have the read permission of the kind: job:read, "+
				"reconciler:read or audit:read.")),
))
