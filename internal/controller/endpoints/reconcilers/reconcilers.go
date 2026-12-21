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

// Package reconcilers is the endpoint group of the reconcilers: the status of
// each one, of the controller, of the agents and of NATS, and the pause, the
// resume and the run of those of the controller. The reconcilers themselves are
// in internal/reconcilers.
package reconcilers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotFound is a name that no reconciler has.
var ErrNotFound = errors.New("reconciler not found")

// ErrNoControl is a control that the reconciler does not have: a pause of one
// that the process does not work without, or any control of one that an agent or
// NATS runs.
var ErrNoControl = errors.New("the reconciler does not have the control")

// Group is the reconciler group's definition.
var Group = endpoint.Register(endpoint.Define(
	"reconciler", "The reconcilers of osapi",
	endpoint.Area(area.Fleet),
	endpoint.Title("Reconciler API"),
	endpoint.Tag("reconciler", "Reconciler",
		"Show the background loops of osapi, and pause, resume and run those of the controller."),
	endpoint.SubDoc("timeline", "Read the results of a reconciler, newest first"),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Handle(List).
		ID("GetReconcilers").
		Describe("List the reconcilers").
		Explain("Returns each reconciler: what it owns, the process that runs it, the controller "+
			"that holds its lease, whether it is paused, its queue and its last error. The loops of "+
			"an agent come from its registration, when the key of the agent signed it.").
		Returns("The reconcilers.").
		Command("List the reconcilers",
			"A reconciler is a background loop of osapi, such as the heartbeat of each\n"+
				"agent. Process names where it runs: the controller, an agent or NATS. Mode\n"+
				"leader runs it only in the controller that holds its lease, which Leader\n"+
				"names. Mode each runs it in each controller, in each agent or in each NATS\n"+
				"server. It is the first command for a loop that has an error: Last Error\n"+
				"starts with the host of the first one that failed.").
		Example("").
		Prints(sampleList).
		Example("--json").
		Check("client reconciler list", "", "items.[name=hostname].mode", "leader"),
	endpoint.Get[NameInput, Detail]("get").
		Fails("a name over 64 characters", NameInput{Name: long}).
		Handle(Get).
		ID("GetReconciler").
		Describe("Get a reconciler").
		Explain("Returns one reconciler, and the result of the last reconcile of each of its keys.").
		Returns("The reconciler.").
		Command("Get a reconciler",
			"The results have each key that the reconciler reconciled: done, requeue,\n"+
				"error, which runs again after a backoff, or ended, which runs again only\n"+
				"when the key changes. A reconciler in mode each has the status and the\n"+
				"results of each host that runs it.").
		Example("--name hostname").
		Prints(sampleDetail).
		Example("--name hostname --json").
		Example("--name revocation").
		Prints(sampleEach).
		Example("--name cluster").
		Prints(sampleCluster).
		Example("--name nats-heartbeat").
		Prints(sampleLoop).
		Errors(endpoint.NotFound(ErrNotFound, "No reconciler with the name.")),
	endpoint.Get[TimelineInput, TimelineResponse]("timeline").
		Pages("after", "next").
		Fails("a name over 64 characters", TimelineInput{Name: long}).
		Fails("an outcome that is not one", TimelineInput{Name: sampleReconciler, Outcome: types.ReconcilerOutcome("failed")}).
		Fails("a key over 1024 characters", TimelineInput{Name: sampleReconciler, Key: strings.Repeat("a", 1025)}).
		Fails("an after that is not a number", TimelineInput{Name: sampleReconciler, After: "abc"}).
		Fails("an after over 19 digits", TimelineInput{Name: sampleReconciler, After: strings.Repeat("9", 20)}).
		Fails("a limit below 1", TimelineInput{Name: sampleReconciler, Limit: -1}).
		Fails("a limit over 500", TimelineInput{Name: sampleReconciler, Limit: 501}).
		Handle(Timeline).
		Action("timeline").
		CommandSub("timeline").
		Use("list").
		ID("GetReconcilerTimeline").
		Describe("List the timeline of a reconciler").
		Explain("Returns the results of the reconciler, newest first, a page at a time: at most "+
			"limit results, 100 when the request names none. Each controller keeps the last 200 "+
			"results of each reconciler that it runs. A loop of an agent or of NATS keeps none, so "+
			"its timeline is the last result on each host. next is the after of the page that "+
			"follows, and it is empty on the last page.").
		Returns("A page of the results.").
		Command("List the timeline of a reconciler",
			"Each controller keeps the last 200 results of each reconciler that it runs,\n"+
				"in each key. --key and --outcome show only the results of one key or of one\n"+
				"outcome. The command reads each page, and prints each page as it reads it.\n"+
				"The pause, the resume and the run of a person are in the audit log.").
		Example("--name hostname").
		Prints(sampleTimeline).
		Example("--name hostname --outcome error --json").
		Example("--name cluster --key 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46").
		Errors(endpoint.NotFound(ErrNotFound, "No reconciler with the name.")),
	endpoint.Post[NameInput, struct{}]("pause").
		AdminOnly().
		Fails("a name over 64 characters", NameInput{Name: long}).
		Status(http.StatusNoContent).
		Handle(Pause).
		Action("pause").
		ID("PauseReconciler").
		Describe("Pause a reconciler").
		Explain("Pauses the reconciler in each controller, also after a restart. It keeps its "+
			"queue, and its sources still add to it, but it fixes nothing until it is resumed.").
		Returns("The reconciler is paused.").
		Command("Pause a reconciler",
			"Use it to fix a host by hand while the reconciler does not change it back.\n"+
				"Resume it after. A loop that the process does not work without, such as a\n"+
				"heartbeat, and a loop of an agent or of NATS do not pause.").
		Example("--name hostname").
		Check("client reconciler get", "--name hostname", "paused", true).
		Errors(
			endpoint.Invalid(ErrNoControl, "The reconciler does not pause, or an agent or NATS runs it."),
			endpoint.NotFound(ErrNotFound, "No reconciler with the name."),
		),
	endpoint.Post[NameInput, struct{}]("resume").
		AdminOnly().
		Fails("a name over 64 characters", NameInput{Name: long}).
		Status(http.StatusNoContent).
		Handle(Resume).
		Action("resume").
		ID("ResumeReconciler").
		Describe("Resume a reconciler").
		Explain("Resumes a paused reconciler in each controller. It reconciles the keys of its queue.").
		Returns("The reconciler runs.").
		Command("Resume a reconciler", "").
		Example("--name hostname").
		Check("client reconciler get", "--name hostname", "paused", false).
		Errors(
			endpoint.Invalid(ErrNoControl, "An agent or NATS runs the reconciler."),
			endpoint.NotFound(ErrNotFound, "No reconciler with the name."),
		),
	endpoint.Post[RunInput, struct{}]("run").
		AdminOnly().
		Fails("a name over 64 characters", RunInput{Name: long}).
		Fails("a key over 1024 characters", RunInput{Name: sampleReconciler, Body: RunRequest{Key: strings.Repeat("a", 1025)}}).
		Status(http.StatusNoContent).
		Handle(Run).
		Action("run").
		Says("queued").
		ID("RunReconciler").
		Describe("Run a reconciler now").
		Explain("Puts one key, or each key that the reconciler saw, in its queue now. It does not "+
			"wait for the resync. The controller that runs the reconciler reconciles them.").
		Returns("The keys are in the queue.").
		Command("Run a reconciler now",
			"With no --key, each key that the reconciler saw goes in its queue. The\n"+
				"command returns at once: get shows the results.").
		Example("--name hostname").
		Example("--name hostname --key agents.web-01").
		NoCheck("the run puts keys in a queue, and changes nothing that a read shows at once").
		Errors(
			endpoint.Invalid(ErrNoControl, "An agent or NATS runs the reconciler."),
			endpoint.NotFound(ErrNotFound, "No reconciler with the name."),
		),
))

// long is a name over the 64 characters that a name may have, for the
// inputs that Fails declares.
var long = strings.Repeat("a", 65)
