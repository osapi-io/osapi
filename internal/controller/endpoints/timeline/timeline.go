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

// Package timeline is the endpoint group of the timeline: what happened on
// the fleet, or to one thing, newest first, from the records that osapi
// already keeps.
package timeline

import (
	"errors"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrKindNotPermitted is a kind of event whose record the token cannot
// read.
var ErrKindNotPermitted = errors.New("the token does not have the read permission of the kind")

// Group is the timeline group's definition.
var Group = endpoint.Register(endpoint.Define(
	"timeline", "The timeline of the fleet, or of one thing",
	endpoint.Area(types.AreaFleet),
	endpoint.Title("Timeline API"),
	endpoint.Tag("timeline", "Timeline",
		"What happened on the fleet, or to one thing, from the records that osapi already keeps."),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Pages("after", "next").
		Fails("a kind that is not a kind of event", ListInput{Kind: "pod"}).
		Fails("a host over 255 characters", ListInput{Host: strings.Repeat("a", 256)}).
		Fails("an agent over 255 characters", ListInput{Agent: strings.Repeat("a", 256)}).
		Fails("a machine over 64 characters", ListInput{Machine: strings.Repeat("a", 65)}).
		Fails("a job that is not a UUID", ListInput{Job: "abc*"}).
		Fails("a reconciler over 64 characters", ListInput{Reconciler: strings.Repeat("a", 65)}).
		Fails("a certificate over 255 characters", ListInput{Certificate: strings.Repeat("a", 256)}).
		Fails("a component that is not a component", ListInput{Component: "pod"}).
		Fails("a secret with no key", ListInput{Secret: "default"}).
		Fails("a secret over 193 characters", ListInput{Secret: "a/" + strings.Repeat("a", 192)}).
		Fails("a limit below 1", ListInput{Limit: -1}).
		Fails("a limit over 500", ListInput{Limit: 501}).
		Fails("an after that is not a number", ListInput{After: "abc"}).
		Fails("an after with no sequence after its dot", ListInput{After: "9."}).
		Fails("an after over 41 characters", ListInput{After: strings.Repeat("9", 42)}).
		Handle(List).
		ID("GetTimeline").
		Describe("List the timeline of the fleet, or of one thing").
		Explain("Returns a page of the timeline, newest first. The kinds are agent, the timeline "+
			"of each agent; job, the failed and partly failed jobs; reconciler, the keys whose "+
			"last outcome is error or ended; and audit, the audit entries of the changes that "+
			"no request made. agent, machine, job, reconciler, certificate, component and "+
			"secret make it the timeline of one thing: the events of its agent, its job or its "+
			"reconciler, and each change of it in the audit log, also by a request. component "+
			"is the controller or a NATS server: the changes of its keys and its certificates. "+
			"secret is a key of a vault, as <vault>/<key>. Each filter that is set "+
			"narrows the page. Each event has its actor: who made it. The list needs "+
			"timeline:read, and each kind needs the read permission of its record: agent:read, "+
			"job:read, reconciler:read and audit:read. "+
			"The list leaves out a kind that the token cannot read, and a request for such a "+
			"kind is a 403. next is the after of the page that follows, and it is empty on the "+
			"last page. A page does not end between two events with the same time. A token "+
			"with a target scope gets only the events of the hosts in its scope, and no audit "+
			"event. Each event stays as long as its record keeps it.").
		Returns("A page of the timeline.").
		Command("List the timeline of the fleet, or of one thing",
			"The list shows what happened, newest first: the events of the agents, the\n"+
				"failed jobs, the errors of the reconcilers and the changes of the system.\n"+
				"--agent, --machine, --job, --reconciler, --certificate, --component or\n"+
				"--secret shows the timeline of one thing, with each change of it in the\n"+
				"audit log. --kind and --host narrow it. The command reads each page, and\n"+
				"prints each page as it reads it. With --json, each page is one JSON\n"+
				"document.").
		Example("").
		Prints(sampleList).
		Example("--kind agent --host web-01").
		Example("--reconciler cluster").
		Example("--component controller").
		Example("--secret default/registry-token").
		Example("--job 550e8400-e29b-41d4-a716-446655440000 --json").
		Errors(endpoint.Forbidden(ErrKindNotPermitted,
			"The token does not have the read permission of the kind: agent:read, "+
				"job:read, reconciler:read or audit:read.")),
))
