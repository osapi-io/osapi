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

// rolloutScenarios are the refusals of the decisions of the rollout of the
// Cluster spec, its health check, and osapi cluster status, on a controller
// whose spec has no rollout block, such as the spec of the suite's own
// server: no record of a rollout, so no gate to decide and no revision to
// resume. The gates, the batches and the budget are in TestReconcile of
// internal/reconcilers/cluster, and the watch through a gate in TestStatus of
// internal/cli/commands/cluster.
func rolloutScenarios() []scenario {
	return []scenario{{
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
