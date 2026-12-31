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

// shell is a command shell step on the target.
func shell(
	name string,
	command string,
) step {
	return step{
		name: name,
		cli: []string{
			"client", "node", "command", "shell", "--target", "{target}", "--json",
			"--command", command,
		},
	}
}

// hasNetplan skips a scenario on a host that has no netplan.
func hasNetplan() step {
	st := shell("the target has netplan", "command -v netplan || true")
	st.skipIf = &check{path: "results[0].stdout", op: "==", want: ""}

	return st
}

// pendingScenarios run the netplan changes that wait for the controller's
// confirm on a lab VM: a good change waits while the confirm is paused, so
// pending get reads it, and is then confirmed, and a change that cuts the
// agent off from NATS is rolled back by the rescue on the host.
func pendingScenarios() []scenario {
	// cut is the interface that cuts the agent off. Its name has the run's
	// stamp, so each run makes its own.
	cut := "osapi{stamp}"

	return []scenario{
		{
			name: "a good netplan change is pending, then confirmed", writeOp: "NETPLAN",
			labOnly: true,
			steps: []step{
				hasNetplan(),
				// While pending-confirm is paused, the change waits for its
				// confirm, so pending get can read it: the rescue is at 45s.
				{
					name: "pause the confirm of the controller",
					cli: []string{
						"client", "reconciler", "pause", "--name", "pending-confirm", "--json",
					},
				},
				{
					name: "create a dummy interface: its first result is pending",
					cli: []string{
						"client", "node", "interface", "create", "--target", "{target}", "--json",
						"--name", "osapi9", "--type", "dummy", "--addresses", "198.51.100.1/24",
						"--rescue-after", "45s",
					},
					checks: []check{
						{path: "results[0].status", op: "==", want: "pending"},
						{
							path: "results[0].error",
							op:   "contains",
							want: "unless the controller confirms it",
						},
					},
					capture: map[string]string{"created": "job_id"},
				},
				{
					name: "pending get reads the change and its rescue",
					cli: []string{
						"client", "node", "pending", "get", "--target", "{target}", "--json",
						"--job", "{created}",
					},
					checks: []check{
						{path: "results[0].job", op: "==", want: "{created}"},
						{path: "results[0].behavior", op: "==", want: "netconfig"},
						{path: "results[0].rescue_at", op: "nonempty"},
						{path: "results[0].rescue", op: "nonempty"},
					},
				},
				{
					name: "resume the confirm",
					cli: []string{
						"client", "reconciler", "resume", "--name", "pending-confirm", "--json",
					},
				},
				{
					name:  "the controller confirms it",
					wait:  30 * time.Second,
					pause: 2 * time.Second,
					cli:   []string{"client", "job", "get", "--id", "{created}", "--json"},
					checks: []check{
						{path: "status", op: "==", want: "completed"},
						{path: "timeline[*].event", op: "has", want: "pending"},
					},
				},
				{
					name: "the file is managed",
					cli: []string{
						"client", "node", "file", "get", "--target", "{target}", "--json",
						"--path", "/etc/netplan/osapi-osapi9.yaml",
					},
					checks: []check{{path: "results[0].state", op: "==", want: "in-sync"}},
				},
				{
					name: "edit the file: the change is pending, then confirmed",
					cli: []string{
						"client", "node", "interface", "update", "--target", "{target}", "--json",
						"--name", "osapi9", "--type", "dummy", "--addresses", "203.0.113.1/24",
					},
					checks:  []check{{path: "results[0].status", op: "==", want: "pending"}},
					capture: map[string]string{"edited": "job_id"},
				},
				{
					name:   "the edit is confirmed",
					wait:   30 * time.Second,
					pause:  2 * time.Second,
					cli:    []string{"client", "job", "get", "--id", "{edited}", "--json"},
					checks: []check{{path: "status", op: "==", want: "completed"}},
				},
				{
					name: "the host has the new address",
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "ip -br addr show osapi9",
					},
					checks: []check{
						{path: "results[0].stdout", op: "contains", want: "203.0.113.1/24"},
					},
				},
				{
					name: "nothing waits",
					cli: []string{
						"client",
						"node",
						"pending",
						"list",
						"--target",
						"{target}",
						"--json",
					},
					checks: []check{{path: "results[0].job", op: "empty"}},
				},
			},
			cleanup: []step{
				{
					name: "resume the confirm, when a step failed before it",
					cli: []string{
						"client", "reconciler", "resume", "--name", "pending-confirm", "--json",
					},
				},
				{
					name: "delete the interface",
					cli: []string{
						"client", "node", "interface", "delete", "--target", "{target}", "--json",
						"--name", "osapi9",
					},
				},
			},
		},
		{
			name:    "a netplan change that cuts NATS is rolled back by the rescue",
			writeOp: "NETPLAN",
			labOnly: true,
			steps: []step{
				hasNetplan(),
				func() step {
					st := shell(
						"read the address of NATS",
						"ss -Htn state established '( dport = :4222 )' | awk '{print $4}' | sed 's/:4222$//' | head -1",
					)
					st.checks = []check{{path: "results[0].stdout", op: "nonempty"}}
					st.capture = map[string]string{"nats": "results[0].stdout"}

					return st
				}(),
				shell("arm a safety net that removes the change in 5 minutes",
					"systemd-run --on-active=300 --unit osapi-int-safety sh -c "+
						"'rm -f /etc/netplan/osapi-"+cut+".yaml; netplan apply; ip link del "+cut+"'"),
				{
					name: "give the dummy interface the address of NATS, which cuts the agent off",
					cli: []string{
						"client", "node", "interface", "create", "--target", "{target}", "--json",
						"--name", cut, "--type", "dummy", "--addresses", "{nats}/32",
						"--rescue-after", "30s",
					},
					// The answer has the job_id also when the controller stops
					// waiting before the agent answers: its row is then a timeout.
					capture: map[string]string{"tried": "job_id"},
				},
				{
					name:  "the agent answers again after the rescue",
					wait:  4 * time.Minute,
					pause: 5 * time.Second,
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "ip -br link show " + cut + " 2>&1 || true",
					},
					checks: []check{
						{path: "results[0].stdout", op: "contains", want: "does not exist"},
					},
				},
				{
					name:  "the job failed as rolled back, within the delay that it asked for",
					wait:  time.Minute,
					pause: 5 * time.Second,
					cli:   []string{"client", "job", "get", "--id", "{tried}", "--json"},
					checks: []check{
						{path: "status", op: "==", want: "failed"},
						{path: "error", op: "contains", want: "rolled back"},
						{path: "error", op: "contains", want: "within 30s"},
					},
				},
				func() step {
					st := shell(
						"the file is gone",
						"test -e /etc/netplan/osapi-"+cut+".yaml && echo present || echo absent",
					)
					st.checks = []check{{path: "results[0].stdout", op: "==", want: "absent"}}

					return st
				}(),
				{
					name: "the path has no file",
					cli: []string{
						"client", "node", "file", "get", "--target", "{target}", "--json",
						"--path", "/etc/netplan/osapi-" + cut + ".yaml",
					},
					checks: []check{{path: "results[0].state", op: "==", want: "missing"}},
				},
				{
					name: "nothing waits",
					cli: []string{
						"client",
						"node",
						"pending",
						"list",
						"--target",
						"{target}",
						"--json",
					},
					checks: []check{{path: "results[0].job", op: "empty"}},
				},
				{
					name:  "nothing applies the change again",
					pause: 20 * time.Second,
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "ip -br link show " + cut + " 2>&1 || true",
					},
					checks: []check{
						{path: "results[0].stdout", op: "contains", want: "does not exist"},
					},
				},
			},
			cleanup: []step{
				shell("disarm the safety net", "systemctl stop osapi-int-safety.timer || true"),
			},
		},
	}
}
