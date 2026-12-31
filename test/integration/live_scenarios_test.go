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

// liveWriteScenarios run the write methods that no example runs on a live
// host: a signal to a process that the scenario starts, a command on an
// agent that refuses commands, a timer of a schedule that runs its command,
// the limits of a schedule in its unit and of a container, a start of a
// service that does not stay up, the packages that an install and a removal
// changed, a refresh of the package index, and a reboot of a lab VM.
func liveWriteScenarios() []scenario {
	return []scenario{
		scheduleScenario(),
		workloadLimitsScenario(),
		containerLimitsScenario(),
		serviceSettleScenario(),
		packageChangesScenario(),
		{
			name: "a signal stops a process that a command started", writeOp: "PROCESS",
			steps: []step{
				{
					// The unit of the command ends each process that the command
					// starts, so the sleep runs in a unit of its own.
					name: "start a sleep in its own unit",
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "u=osapi-int-sleep-$$; systemd-run --quiet --collect " +
							"--unit=$u sleep 300 && " +
							"printf %s \"$(systemctl show --property=MainPID --value $u)\"",
					},
					checks:  []check{{path: "results[0].stdout", op: "nonempty"}},
					capture: map[string]string{"pid": "results[0].stdout"},
				},
				{
					name: "the process runs",
					cli: []string{
						"client",
						"node",
						"process",
						"get",
						"--target",
						"{target}",
						"--pid",
						"{pid}",
						"--json",
					},
					checks: []check{{path: "results[0].name", op: "==", want: "sleep"}},
				},
				{
					name: "send it TERM",
					cli: []string{
						"client", "node", "process", "signal", "--target", "{target}",
						"--pid", "{pid}", "--signal", "TERM", "--json",
					},
					checks: []check{
						{path: "results[0].signal", op: "==", want: "TERM"},
						{path: "results[0].changed", op: "==", want: "true"},
					},
				},
				{
					name:  "the process is gone",
					fails: true,
					wait:  15 * time.Second,
					pause: time.Second,
					cli: []string{
						"client",
						"node",
						"process",
						"get",
						"--target",
						"{target}",
						"--pid",
						"{pid}",
						"--json",
					},
					checks: []check{{path: "!all", op: "contains", want: "not found"}},
				},
			},
			cleanup: []step{{
				name: "stop the sleep",
				cli: []string{
					"client", "node", "process", "signal", "--target", "{target}",
					"--pid", "{pid}", "--signal", "KILL", "--json",
				},
			}},
		},
		// The examples of updates update are NotLive: a mirror can publish
		// between two refreshes, so changed can be true. The status is not.
		{
			name: "a refresh of the package index ends ok", writeOp: "UPDATES",
			steps: []step{{
				name: "refresh the index of the target",
				cli: []string{
					"client", "node", "package", "updates", "update", "--target", "{target}",
					"--json",
				},
				checks: []check{{path: "results[0].status", op: "==", want: "ok"}},
			}},
		},
		{
			name: "a reboot of a lab VM brings its agent back on a new boot", writeOp: "POWER",
			labOnly: true,
			steps: []step{
				{
					name: "read the boot ID",
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "tr -d '\\n' < /proc/sys/kernel/random/boot_id",
					},
					checks:  []check{{path: "results[0].stdout", op: "nonempty"}},
					capture: map[string]string{"boot": "results[0].stdout"},
				},
				{
					name: "reboot in one minute",
					cli: []string{
						"client",
						"node",
						"power",
						"reboot",
						"--target",
						"{target}",
						"--json",
					},
					checks: []check{{path: "results[0].action", op: "==", want: "reboot"}},
				},
				{
					name:  "the agent answers from a new boot",
					wait:  6 * time.Minute,
					pause: 10 * time.Second,
					cli: []string{
						"client", "node", "command", "shell", "--target", "{target}", "--json",
						"--command", "tr -d '\\n' < /proc/sys/kernel/random/boot_id",
					},
					checks: []check{
						{path: "results[0].stdout", op: "nonempty"},
						{path: "results[0].stdout", op: "!=", want: "{boot}"},
					},
				},
			},
		},
	}
}

// serviceSettleScenario deploys a service whose process fails at once, and
// starts it. systemctl start returns, and the start watches the service for
// behaviors.service.settle: it fails with the state of the service and the
// newest lines of its journal.
func serviceSettleScenario() scenario {
	name := "osapiintdies{stamp}"
	service := func(verb string, flags ...string) []string {
		return append([]string{
			"client", "node", "service", verb, "--target", "{target}", "--name", name,
		}, append(flags, "--json")...)
	}

	return scenario{
		name:    "a start of a service that does not stay up fails with its journal",
		writeOp: "SERVICE",
		steps: []step{
			{
				name: "deploy a service that fails at once",
				cli: service("create", "--content", "[Unit]\nDescription=osapi int dies\n\n"+
					"[Service]\nExecStart=/bin/sh -c 'echo osapi-int cannot start; exit 1'\n"),
				checks: []check{{path: "results[0].changed", op: "==", want: "true"}},
			},
			{
				name:    "the start fails with the state and the journal of the service",
				cli:     service("start"),
				anyExit: true,
				checks: []check{
					{path: "!all", op: "contains", want: "did not stay up: it is failed"},
					{path: "!all", op: "contains", want: "osapi-int cannot start"},
				},
			},
		},
		cleanup: []step{{name: "delete the service", cli: service("delete")}},
	}
}

// packageChangesScenario installs tree and removes it, as the examples of
// package do, and checks that each reports tree in its packages: a new
// version with no old one for the install, and an old version with no new
// one for the removal. The versions are what the runner's index has.
func packageChangesScenario() scenario {
	pkg := func(verb string) []string {
		return []string{
			"client", "node", "package", verb, "--target", "{target}", "--name", "tree", "--json",
		}
	}

	return scenario{
		name:    "an install and a removal of a package report each package that changed",
		writeOp: "PACKAGE",
		steps: []step{
			{name: "start from no tree", cli: pkg("delete"), anyExit: true},
			{
				name: "the install reports tree with its new version",
				cli:  pkg("create"),
				checks: []check{
					{path: "results[0].changed", op: "==", want: "true"},
					{path: "results[0].packages[name=tree].new_version", op: "nonempty"},
					{path: "results[0].packages[name=tree].old_version", op: "empty"},
				},
			},
			{
				name: "the removal reports tree with its old version",
				cli:  pkg("delete"),
				checks: []check{
					{path: "results[0].changed", op: "==", want: "true"},
					{path: "results[0].packages[name=tree].old_version", op: "nonempty"},
					{path: "results[0].packages[name=tree].new_version", op: "empty"},
				},
			},
		},
		cleanup: []step{{name: "remove tree", cli: pkg("delete")}},
	}
}

// scheduleScenario deploys a schedule that runs each minute, and waits for
// its timer to run the command: systemd records an exit of the service, with
// status 0. systemd can start a timer up to a minute after its time, so the
// wait is longer than two minutes. service reads the units of the schedule,
// and refuses to remove them.
func scheduleScenario() scenario {
	object := "osapi-int-schedule-{stamp}.cmd"
	name := "osapiint{stamp}"
	unit := "osapi-" + name + ".service"
	schedule := func(verb string, flags ...string) []string {
		return append([]string{
			"client", "node", "schedule", verb, "--target", "{target}", "--name", name,
		}, append(flags, "--json")...)
	}
	service := func(verb string) []string {
		return []string{
			"client", "node", "service", verb, "--target", "{target}",
			"--name", name + ".timer", "--json",
		}
	}

	return scenario{
		name:    "a timer of a schedule runs its command, and service does not remove it",
		writeOp: "SCHEDULE",
		steps: []step{
			{
				name:  "store the command",
				stdin: "/usr/bin/true\n",
				cli: []string{
					"client", "file", "upload", "--name", object, "--file", "/dev/stdin", "--json",
				},
			},
			{
				name: "create a schedule of each minute",
				cli:  schedule("create", "--object", object, "--schedule", "*:*:00"),
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].changed", op: "==", want: "true"},
				},
			},
			{
				name: "the schedule reads back",
				cli:  schedule("get"),
				checks: []check{
					{path: "results[0].schedule", op: "==", want: "*:*:00"},
					{path: "results[0].object", op: "==", want: object},
					{path: "results[0].user", op: "==", want: "root"},
				},
			},
			{
				name: "service reads the timer as a unit of schedule",
				cli:  service("get"),
				checks: []check{
					{path: "results[0].kind", op: "==", want: "timer"},
					{path: "results[0].behavior", op: "==", want: "schedule"},
					{path: "results[0].managed", op: "==", want: "false"},
				},
			},
			{
				name:    "service does not remove the timer",
				cli:     service("delete"),
				anyExit: true,
				checks:  []check{{path: "!all", op: "contains", want: "is a unit of schedule"}},
			},
			{
				name:  "the timer runs the command",
				wait:  150 * time.Second,
				pause: 5 * time.Second,
				cli: []string{
					"client", "node", "command", "shell", "--target", "{target}", "--json",
					"--command", "test \"$(systemctl show -P ExecMainExitTimestampMonotonic " +
						unit + ")\" != 0 && echo \"ran status=$(systemctl show -P ExecMainStatus " +
						unit + ")\"",
				},
				checks: []check{{path: "results[0].stdout", op: "contains", want: "ran status=0"}},
			},
			{
				name: "delete the schedule",
				cli:  schedule("delete"),
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].changed", op: "==", want: "true"},
				},
			},
			{
				name:    "the schedule is gone",
				cli:     schedule("get"),
				anyExit: true,
				checks:  []check{{path: "!all", op: "contains", want: "not found"}},
			},
		},
		cleanup: []step{
			{name: "delete the schedule", cli: schedule("delete")},
			{
				name: "delete the command",
				cli:  []string{"client", "file", "delete", "--name", object},
			},
		},
	}
}
