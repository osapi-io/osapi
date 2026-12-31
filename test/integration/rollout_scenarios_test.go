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

package integration_test

import "time"

// stagedHost is the machine ID of the host of the gated rollout that has only
// the role agent. No agent of it joins, so its batch changes no host.
const stagedHost = "00000000000000000000000000000002"

// gatedSpec is a Cluster spec of the fixture's host, with each role, and
// stagedHost, in one batch behind an approval gate. The printf of the exec
// step writes it to its file, with the machine ID of the fixture.
const gatedSpec = `url: https://ops.example.com
version: 0.3.0
hosts:
  - address: 192.0.2.1
    machine_id: "{mid}"
    roles: [nats, controller, agent]
  - address: 192.0.2.2
    machine_id: "` + stagedHost + `"
    roles: [agent]
rollout:
  max_failures: 0
  batches:
    - gates:
        - kind: approval
      hosts: ["` + stagedHost + `"]
`

// rolloutScenarios are the decisions of the rollout of the Cluster spec, its
// health check, and osapi cluster status. gatedRollout decides on the gate
// of a spec with a host that has only an agent, on a fixture. The other is on
// a controller whose spec has no rollout block, such as the spec of the
// suite's own server: no record of a rollout, so no gate to decide and no
// revision to resume. The batches and the budget are in TestReconcile of
// internal/reconcilers/cluster, and the watch through a gate in TestStatus of
// internal/cli/commands/cluster.
func rolloutScenarios() []scenario {
	return []scenario{gatedRollout(), {
		name: "a spec with no rollout has no gate to decide and nothing to resume",
		steps: []step{
			{
				name:  "the approval of a gate that the rollout does not have is not found",
				fails: true,
				cli:   []string{"client", "cluster", "rollout", "approve", "--id", "1-1"},
				checks: []check{
					{path: "!all", op: "contains", want: "api error (404)"},
					{
						path: "!all", op: "contains",
						want: "the rollout has no pending gate with the ID 1-1",
					},
				},
			},
			{
				name:  "the denial of a gate that the rollout does not have is not found",
				fails: true,
				cli: []string{
					"client", "cluster", "rollout", "deny", "--id", "1-1",
					"--reason", "the canary logs errors",
				},
				checks: []check{
					{path: "!all", op: "contains", want: "api error (404)"},
					{
						path: "!all", op: "contains",
						want: "the rollout has no pending gate with the ID 1-1",
					},
				},
			},
			{
				name:  "the resume of a revision that the rollout is not of is a conflict",
				fails: true,
				cli:   []string{"client", "cluster", "rollout", "resume", "--revision", "1"},
				checks: []check{
					{path: "!all", op: "contains", want: "api error (409)"},
					{path: "!all", op: "contains", want: "the rollout is of another revision"},
				},
			},
			{
				name: "the status of the spec has its revision, the count of its hosts, and no rollout",
				cli:  []string{"cluster", "status", "--json"},
				checks: []check{
					{path: "revision", op: "nonempty"},
					{path: "hosts", op: "nonempty"},
					{path: "", op: "absent", want: `"rollout"`},
					{path: "", op: "absent", want: `"event"`},
				},
			},
			{
				// The reconciler of the suite's own server can be paused, which
				// ends the watch with exit 1 and the reason. The watch has no
				// stall, so a host of a deployment that is late and not ended,
				// such as one that is stopped, keeps it with no end: the step
				// runs only on the suite's own server.
				name:      "the watch of the spec prints its events, then its result",
				cli:       []string{"cluster", "status", "--watch", "--json"},
				anyExit:   true,
				ownServer: true,
				checks: []check{
					{path: "", op: "contains", want: `{"event":"phase","time":`},
					{path: "", op: "contains", want: `"phase":"wait","state":"running"`},
					{path: "revision", op: "nonempty"},
					{path: "", op: "absent", want: `"rollout":`},
				},
			},
			{
				name: "the health check of the rollout is ok",
				cli:  []string{"client", "health", "status", "--json"},
				checks: []check{
					{path: "checks[name=rollout].status", op: "==", want: "ok"},
				},
			},
		},
	}}
}

// gatedRollout writes gatedSpec on a fixture, and denies, resumes and
// approves the gate of its batch. The fixture's agent runs only to give the
// machine ID of the host, which the roles nats and controller must have: it
// stops before the write, so the reconcile of its host waits for it and runs
// no install update.
func gatedRollout() scenario {
	rollout := func(name string, checks ...check) step {
		return step{
			name: name, on: onFixture, wait: 60 * time.Second, pause: time.Second,
			cli:    []string{"client", "cluster", "rollout", "get", "--json"},
			checks: checks,
		}
	}

	return scenario{
		name:             gatedScenario,
		writeOp:          "ROLLOUT",
		fixture:          true,
		fixtureAutoAdmit: true,
		steps: []step{
			{name: "start the agent of the host", start: "agent", keyDir: "{dir:agent}"},
			ready("the agent of the host is Ready"),
			{name: "stop the agent of the host", stop: "agent"},
			{
				// A clean stop deletes the key of the agent, and its TTL of 30s
				// ends a key that the stop left.
				name: "the registry has no agent of the host", on: onFixture,
				wait: 45 * time.Second, pause: time.Second,
				cli:    []string{"client", "agent", "list", "--json"},
				checks: []check{{path: "", op: "absent", want: "{mid}"}},
			},
			{
				name: "write the spec with the gated batch to a file",
				exec: []string{
					"sh",
					"-c",
					`printf '%s' "$1" > "$2"`,
					"sh",
					gatedSpec,
					"{dir:spec}/cluster.yaml",
				},
			},
			{
				// The rule cluster_servers refuses a spec until the registry has
				// the machine ID of the fixture's NATS server.
				name: "the controller takes the spec", on: onFixture,
				wait: 30 * time.Second, pause: time.Second,
				cli: []string{
					"client", "cluster", "update", "--file", "{dir:spec}/cluster.yaml",
					"--revision", "0", "--json",
				},
				checks:  []check{{path: "revision", op: "nonempty"}},
				capture: map[string]string{"rev": "revision"},
			},
			rollout("the batch of the host waits for its gate",
				check{path: "state", op: "==", want: "waiting"},
				check{path: "gate", op: "==", want: "{rev}-1"},
				check{path: "batches[0].state", op: "==", want: "pending"},
				check{path: "batches[0].gates[0].state", op: "==", want: "pending"},
				check{path: "batches[0].hosts[0].machine_id", op: "==", want: stagedHost},
			),
			{
				name: "deny the gate", on: onFixture,
				cli: []string{
					"client", "cluster", "rollout", "deny", "--id", "{rev}-1",
					"--reason", "the canary logs errors",
				},
			},
			rollout("the denied gate stops the rollout",
				check{path: "state", op: "==", want: "stopped"},
				check{path: "batches[0].gates[0].state", op: "==", want: "denied"},
				check{path: "batches[0].gates[0].reason", op: "==", want: "the canary logs errors"},
			),
			{
				name: "resume the rollout", on: onFixture,
				cli: []string{"client", "cluster", "rollout", "resume", "--revision", "{rev}"},
			},
			rollout("the resume puts the gate back to pending",
				check{path: "state", op: "==", want: "waiting"},
				check{path: "batches[0].gates[0].state", op: "==", want: "pending"},
			),
			{
				name: "approve the gate", on: onFixture,
				cli: []string{"client", "cluster", "rollout", "approve", "--id", "{rev}-1"},
			},
			rollout("the approved gate starts the batch of the host",
				check{path: "state", op: "==", want: "running"},
				check{path: "batches[0].gates[0].state", op: "==", want: "approved"},
				check{path: "batches[0].state", op: "==", want: "running"},
			),
		},
	}
}
