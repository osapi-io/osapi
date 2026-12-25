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

// Package health is the endpoint group for the controller's health: the
// liveness and readiness probes, and the status of each component.
package health

import (
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the health group's definition.
var Group = endpoint.Register(endpoint.Define(
	"health", "Check the health of the controller",
	endpoint.Area(area.Fleet),
	endpoint.Title("Health Check API"),
	endpoint.Tag("health", "Health",
		"Health check endpoints for liveness, readiness, and detailed status."),
	endpoint.SubDoc("timeline", "Read the events of the controllers and the NATS servers"),
	endpoint.Uses[Deps](),
	endpoint.Doc[types.ConditionType]("A condition that an agent or a component evaluates."),
	endpoint.Get[LivenessInput, Response]("liveness").
		Handle(Liveness).
		ID("GetHealth").
		Public().
		Describe("Liveness probe").
		Explain("Returns 200 if the process is alive. No checks performed.").
		Returns("Process is alive.").
		Command("Liveness probe", "").
		Example("").
		Prints(sampleLiveness).
		Example("--json").
		Check("client health liveness", "", "status", "ok"),
	endpoint.Get[ReadyInput, ReadyResponse]("ready").
		Handle(Ready).
		Sub("ready").
		ID("GetHealthReady").
		Public().
		Describe("Readiness probe").
		Explain("Returns 200 when the service is ready to accept traffic.").
		Returns("Service is ready.").
		Answers(http.StatusServiceUnavailable, "Service is not ready.").
		Command("Readiness probe",
			"The command checks that the controller can reach NATS and the KV buckets.").
		Example("").
		Prints(sampleReady).
		Example("--json").
		Check("client health ready", "", "status", "ready"),
	endpoint.Get[StatusInput, StatusResponse]("status").
		Handle(Status).
		Sub("status").
		ID("GetHealthStatus").
		Permission(types.PermHealthRead).
		Describe("System status and component health").
		Explain("Returns per-component health status with system metrics. "+
			"Requires authentication.").
		Returns("The status of each component. A component that is not healthy makes the overall status degraded; the request still succeeds.").
		Command("System status and component health",
			"The table has each component that registered: its status, its active\n"+
				"conditions, its uptime, and the CPU and memory of its process.").
		Notes("Each sub-component is under its component, as a tree, with its address\n"+
			"and its URL. The checks tell if the controller can reach NATS and the KV\n"+
			"buckets. The output also has the counts of the job queue, the streams, the\n"+
			"KV buckets and the Object Stores. The command needs a token. --component\n"+
			"shows one type of component: controller, nats or agent. Use\n"+
			"`osapi client agent list` for the labels and the OS of each agent. When a\n"+
			"check fails, the overall status is `degraded`, and the check shows the error.\n"+
			"The check `reconcilers` names each reconciler that has an error or is paused.\n"+
			"`osapi client reconciler get --name <name>` shows the error. A pause does not\n"+
			"change the overall status.").
		Example("").
		Prints(sampleStatus).
		Example("--component agent").
		Example("--json").
		Check("client health status", "", "status", "ok").
		Fails("a component that is not controller, nats or agent", StatusInput{Component: "disk"}),
	endpoint.Get[TimelineInput, TimelineResponse]("timeline").
		Pages("after", "next").
		Fails("a component that is not one", TimelineInput{Component: "disk"}).
		Fails("a host over 255 characters", TimelineInput{Host: strings.Repeat("a", 256)}).
		Fails("an after that is not a number", TimelineInput{After: "abc"}).
		Fails("an after over 19 digits", TimelineInput{After: strings.Repeat("9", 20)}).
		Fails("a limit below 1", TimelineInput{Limit: -1}).
		Fails("a limit over 500", TimelineInput{Limit: 501}).
		Handle(Timeline).
		Sub("timeline").
		Use("list").
		ID("GetHealthTimeline").
		Permission(types.PermHealthRead).
		Describe("The timeline of the controllers and the NATS servers").
		Explain("Returns the events of each controller and each NATS server, newest first, a page "+
			"at a time: at most limit events, 100 when the request names none. Each process writes "+
			"its own events: started, stopped, health_changed for a part whose status changed, "+
			"lease_taken and lease_lost for the lease of a reconciler, and cert_rotated for a switch "+
			"of the certificate of NATS. next is the after of the page that follows, and it is empty "+
			"on the last page. A token with a target scope gets only the events of its hosts.").
		Returns("A page of the events.").
		Command("List the timeline of the controllers and the NATS servers",
			"Each controller and each NATS server writes the events of its process:\n"+
				"started, stopped, health_changed with the old and the new status of a part,\n"+
				"lease_taken and lease_lost with the reconciler, and cert_rotated. The\n"+
				"command reads each page, and prints each page as it reads it. The timeline\n"+
				"of an agent is in osapi client agent get.").
		Example("").
		Prints(sampleTimeline).
		Example("--component nats --host osapi-01 --json"),
))
