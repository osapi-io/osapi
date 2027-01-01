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

// stopScenarios are the stop of an agent while it runs a job, on a fixture:
// the stop waits for the job up to agent.shutdown_timeout before the agent
// leaves the registry, and cuts a job that runs longer, which the
// controller audits as job.cut (osapi-io/osapi#2459). The cordon of a host
// for its upgrade is in TestReconcile of internal/reconcilers/cluster and in
// TestHandleDrainDetection of internal/agent: a fixture runs one agent, and no
// rollout.
func stopScenarios() []scenario {
	// job sends a ping of an address that does not answer, and keeps its ID
	// as job: the agent runs it for 6s, three requests of 2s, with no root.
	// A command does not fit: the broker runs it only for the agent of the
	// host's unit, as osapi, and not for the agent of a fixture.
	job := step{
		name: "send a job that runs 6 seconds",
		on:   onFixture,
		cli: []string{
			"client", "node", "connectivity", "ping", "--target", "{host}",
			"--address", "192.0.2.1", "--no-wait", "--json",
		},
		checks:  []check{{path: "job_id", op: "nonempty"}},
		capture: map[string]string{"job": "job_id"},
		// The agent takes the job before the stop.
		pause: 2 * time.Second,
	}

	return []scenario{
		{
			name:             "a stop of the agent waits for the job that it runs, which sends its answer",
			writeOp:          "AGENT_STOP",
			fixture:          true,
			fixtureAutoAdmit: true,
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				job,
				{name: "stop the agent while the job runs", stop: "agent"},
				{
					name:   "the job completed before the agent stopped",
					on:     onFixture,
					cli:    []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{{path: "status", op: "==", want: "completed"}},
				},
				{
					name:   "no job was cut",
					on:     onFixture,
					cli:    []string{"client", "audit", "list", "--limit", "100", "--json"},
					checks: []check{{path: "", op: "absent", want: `"job.cut"`}},
				},
			},
		},
		{
			name: "a stop of the agent cuts a job that runs past agent.shutdown_timeout, " +
				"and the next start runs it again",
			writeOp:          "AGENT_STOP",
			fixture:          true,
			fixtureAutoAdmit: true,
			// The stop cuts the job 3s into its 6s.
			fixtureAgent: map[string]any{"shutdown_timeout": "1s"},
			// The message of the cut job comes back 1s, back_off[0], after
			// the last keepalive of the agent that the stop cut it in.
			fixtureConsumer: map[string]any{"ack_wait": "5s", "back_off": []string{"1s"}},
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				job,
				{name: "stop the agent while the job runs", stop: "agent"},
				{
					name:  "the controller audits the cut of the job as the agent",
					on:    onFixture,
					cli:   []string{"client", "audit", "list", "--limit", "100", "--json"},
					wait:  30 * time.Second,
					pause: time.Second,
					checks: []check{
						{path: "items[action=job.cut].target", op: "==", want: "{job}"},
						{path: "items[action=job.cut].actor", op: "==", want: "agent"},
					},
				},
				{
					name:   "the job did not complete",
					on:     onFixture,
					cli:    []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{{path: "status", op: "!=", want: "completed"}},
				},
				{name: "start the agent again", start: "again", keyDir: "{dir:agent}"},
				{
					name:   "NATS gives the cut job to the new start, which runs it to its end",
					on:     onFixture,
					cli:    []string{"client", "job", "get", "--id", "{job}", "--json"},
					wait:   60 * time.Second,
					pause:  time.Second,
					checks: []check{{path: "status", op: "==", want: "completed"}},
				},
			},
		},
	}
}
