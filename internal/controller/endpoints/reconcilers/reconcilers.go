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

// Package reconcilers is the endpoint group of the reconcilers of the
// controller: the status of each one, and its pause, resume and run. The
// reconcilers themselves are in internal/reconcilers.
package reconcilers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// ErrNotFound is a name that no reconciler has.
var ErrNotFound = errors.New("reconciler not found")

// Group is the reconciler group's definition.
var Group = endpoint.Register(endpoint.Define(
	"reconciler", "The reconcilers of the controller",
	endpoint.Area(area.Fleet),
	endpoint.Title("Reconciler API"),
	endpoint.Tag("reconciler", "Reconciler",
		"Show, pause, resume and run the reconcilers of the controller."),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Handle(List).
		ID("GetReconcilers").
		Describe("List the reconcilers").
		Explain("Returns each reconciler of the controller: what it owns, where it runs, "+
			"the controller that holds its lease, whether it is paused, its queue and its last error.").
		Returns("The reconcilers.").
		Command("List the reconcilers",
			"A reconciler is a loop of the controller that makes the observed state of\n"+
				"osapi equal to a desired state. Mode leader runs it only in the controller\n"+
				"that holds its lease, which Leader names. Mode each runs it in each\n"+
				"controller.").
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
				"results of each controller.").
		Example("--name hostname").
		Prints(sampleDetail).
		Example("--name hostname --json").
		Example("--name revocation").
		Prints(sampleEach).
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
				"Resume it after.").
		Example("--name hostname").
		Check("client reconciler get", "--name hostname", "paused", true).
		Errors(endpoint.NotFound(ErrNotFound, "No reconciler with the name.")),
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
		Errors(endpoint.NotFound(ErrNotFound, "No reconciler with the name.")),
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
		Errors(endpoint.NotFound(ErrNotFound, "No reconciler with the name.")),
))

// long is a name over the 64 characters that a name may have, for the
// inputs that Fails declares.
var long = strings.Repeat("a", 65)
