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

// limitsScenarios read the limits of a host in agent get (ADR 0050): the
// directives of each component, the use of osapi.slice and the pressure of
// the host, from its cgroup facts. A host with no cgroups, such as macOS,
// has a reason and no table: an agent of a fixture that runs no cgroup and
// no init collector is such a host on each runner. Each host has the limit
// conditions that hold on it: the controller of the run server nears its
// MemoryHigh, as writeServerConfig sets it. A step with a skipIf has no
// checks, because the run reads the skip only when the checks of its step
// hold.
func limitsScenarios() []scenario {
	return []scenario{
		{
			name:             "agent get gives the reason of a host with no cgroups, not a table",
			fixture:          true,
			fixtureAutoAdmit: true,
			fixtureAgent: map[string]any{
				"facts": map[string]any{"disabled": []any{"cgroup", "init"}},
			},
			steps: []step{
				{
					name:   "start an agent that reports no cgroup and no service manager",
					start:  "agent",
					keyDir: "{dir:agent}",
				},
				ready("the agent is admitted"),
				{
					name: "the limits do not apply, with the reason, and no cgroup table",
					on:   onFixture,
					cli:  []string{"client", "agent", "get", "--hostname", "{host}", "--json"},
					checks: []check{
						{path: "limits.applies", op: "==", want: "false"},
						{path: "limits.reason", op: "==", want: "the host has no cgroups"},
						{path: "limits.cgroup_version", op: "absent"},
						{path: "limits.slice", op: "absent"},
						{path: "limits.pressure", op: "absent"},
					},
				},
			},
		},
		{
			name: "agent get shows the cgroup facts of a Linux host",
			steps: []step{
				{
					name:    "read a Ready agent",
					cli:     []string{"client", "agent", "list", "--json"},
					checks:  []check{{path: "items[state=Ready].hostname", op: "nonempty"}},
					capture: map[string]string{"agent": "items[state=Ready].hostname"},
				},
				{
					name:   "the agent reports the cgroup facts of the host",
					cli:    []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					skipIf: &check{path: "limits.cgroup_version", op: "absent"},
				},
				{
					name: "the limits apply, with the cgroup version and the version of systemd",
					cli:  []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					checks: []check{
						{path: "limits.applies", op: "==", want: "true"},
						{path: "limits.cgroup_version", op: "nonempty"},
						{path: "limits.systemd_version", op: "nonempty"},
						{path: "limits.reason", op: "absent"},
					},
				},
				{
					name: "the cgroup facts are fact keys of one value, which a reference takes",
					cli:  []string{"client", "agent", "facts", "list", "--json"},
					checks: []check{
						{path: "items[key=cgroup.version].reference", op: "==", want: "true"},
						{path: "items[key=cgroup.version].type", op: "==", want: "string"},
						{path: "items[key=systemd.version].reference", op: "==", want: "true"},
						{path: "items[key=systemd.version].type", op: "==", want: "int"},
					},
				},
				{
					name:   "the host has osapi.slice",
					cli:    []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					skipIf: &check{path: "limits.slice", op: "absent"},
				},
				{
					name:   "osapi.slice has its tasks, from pids.current",
					cli:    []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					checks: []check{{path: "limits.slice.tasks", op: "nonempty"}},
				},
			},
		},
		{
			name: "agent list and agent get give the limit conditions of a host",
			steps: []step{
				{
					name:    "read a Ready agent",
					cli:     []string{"client", "agent", "list", "--json"},
					checks:  []check{{path: "items[state=Ready].hostname", op: "nonempty"}},
					capture: map[string]string{"agent": "items[state=Ready].hostname"},
				},
				{
					name:   "a limit condition holds on the host",
					cli:    []string{"client", "agent", "list", "--json"},
					skipIf: &check{path: "items[hostname={agent}].limit_conditions", op: "absent"},
				},
				{
					name: "agent list gives the component and the type of each condition",
					cli:  []string{"client", "agent", "list", "--json"},
					checks: []check{
						{
							path: "items[hostname={agent}].limit_conditions[*].component",
							op:   "nonempty",
						},
						{path: "items[hostname={agent}].limit_conditions[*].type", op: "nonempty"},
					},
					capture: map[string]string{
						"type": "items[hostname={agent}].limit_conditions[0].type",
					},
				},
				{
					name: "agent get gives the same conditions",
					cli:  []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					checks: []check{
						{path: "limit_conditions[*].component", op: "nonempty"},
						{path: "limit_conditions[*].type", op: "has", want: "{type}"},
					},
				},
			},
		},
	}
}
