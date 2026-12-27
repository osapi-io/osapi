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

// Package pending is the pending behavior: the changes on a host that wait
// for the controller's confirm, and what their rescue does when no confirm
// comes. The design is in specs, components/osapi/pending-changes.md.
package pending

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// job is the job of the examples.
const job = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"

// change is the snapshot of the examples, a netplan file that the change
// wrote new.
const change = `{"job_id":"` + job + `","hostname":"web-1","behavior":"netconfig",` +
	`"summary":"update /etc/netplan/osapi-dns.yaml","started":"2026-01-01T00:00:00Z",` +
	`"rescue_at":"2026-01-01T00:01:30Z",` +
	`"files":[{"path":"/etc/netplan/osapi-dns.yaml","existed":false}]}`

// Behavior is the pending definition. The routes, the agent's dispatch, the
// CLI commands, the spec, the docs pages and the tests of every layer above
// the provider are built from it. osapi dsl behavior spec get lists every option.
var Behavior = behavior.Register(behavior.Define(
	"pending", "The changes that wait for the controller's confirm",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNode),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Read("list", List).
		NotAFact("a pending change lasts seconds, and is not a fact of the host").
		Describe("List the changes that wait for the controller's confirm").
		Explain("Reads the snapshots in /var/lib/osapi/agent/pending. A change that can cut "+
			"the host off from osapi, such as a netplan change, stays pending until the "+
			"controller confirms it. Its rescue rolls it back at rescue_at otherwise. A "+
			"confirmed or a rolled-back change is not in the list: its job has the final result.").
		Example("No change waits", ListInput{}, []Entry{}).
		Example("A change of netconfig", ListInput{},
			[]Entry{{
				Job: job, Behavior: "netconfig", Summary: "update /etc/netplan/osapi-dns.yaml",
				RescueAt: "2026-01-01T00:01:30Z",
			}},
			behavior.Exists("/var/lib/osapi/agent/pending/"+job+"/change.json", change),
		),
	behavior.Read("get", Get).Key("job").
		NotAFact("a pending change lasts seconds, and is not a fact of the host").
		Describe("Get a pending change, and what its rescue does").
		Explain("Reads the snapshot of the job's change. rescue lists what the rescue does "+
			"when no confirm comes before rescue_at, in order: each file that it puts "+
			"back or removes, then the command that applies the restored config.").
		Example("A change of netconfig", GetInput{Job: job},
			Detail{
				Job: job, Behavior: "netconfig", Summary: "update /etc/netplan/osapi-dns.yaml",
				Started: "2026-01-01T00:00:00Z", RescueAt: "2026-01-01T00:01:30Z",
				// The example host is of the RHEL family, where netconfig has no
				// rescue command: the rescue only removes the file.
				Rescue: []string{"remove /etc/netplan/osapi-dns.yaml"},
			},
			behavior.Exists("/var/lib/osapi/agent/pending/"+job+"/change.json", change),
			behavior.NotLive("no write leaves a change pending on a live host: the controller confirms it"),
		).
		Fails("A job with no pending change", GetInput{Job: job}, "no pending change").
		Fails("A job that is not a UUID", GetInput{Job: "not-a-uuid"}, "(rule uuid)"),
))
