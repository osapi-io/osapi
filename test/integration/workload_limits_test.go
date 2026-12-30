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

// workloadLimitsScenario deploys a schedule with limits, and reads them back
// from the schedule, from its unit through service, and from systemd. The
// unit runs in system.slice, outside the slices of osapi. service refuses a
// unit file in osapi.slice (ADR 0060).
func workloadLimitsScenario() scenario {
	object := "osapi-int-limits-{stamp}.cmd"
	name := "osapiintlim{stamp}"
	unit := "osapi-" + name + ".service"
	schedule := func(verb string, flags ...string) []string {
		return append([]string{
			"client", "node", "schedule", verb, "--target", "{target}", "--name", name,
		}, append(flags, "--json")...)
	}
	show := func(property string) []string {
		return []string{
			"client", "node", "command", "shell", "--target", "{target}", "--json",
			"--command", "systemctl show -P " + property + " " + unit,
		}
	}

	return scenario{
		name:    "a schedule writes its limits in its unit, outside osapi.slice",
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
				name: "create a schedule with limits",
				cli: schedule("create", "--object", object, "--schedule", "daily",
					"--limits-memory", "256M", "--limits-cpus", "0.5", "--limits-tasks", "32"),
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].limits.memory", op: "==", want: "256M"},
				},
			},
			{
				name: "the schedule reads its limits back",
				cli:  schedule("get"),
				checks: []check{
					{path: "results[0].limits.memory", op: "==", want: "256M"},
					{path: "results[0].limits.cpus", op: "==", want: "0.5"},
					{path: "results[0].limits.tasks", op: "==", want: "32"},
				},
			},
			{
				name: "service reads the limits from the unit file",
				cli: []string{
					"client", "node", "service", "get", "--target", "{target}",
					"--name", name, "--json",
				},
				checks: []check{
					{path: "results[0].limits.memory", op: "==", want: "256M"},
					{path: "results[0].limits.tasks", op: "==", want: "32"},
				},
			},
			{
				name:   "systemd has the memory limit",
				cli:    show("MemoryMax"),
				checks: []check{{path: "results[0].stdout", op: "contains", want: "268435456"}},
			},
			{
				name:   "systemd has the limit of tasks",
				cli:    show("TasksMax"),
				checks: []check{{path: "results[0].stdout", op: "contains", want: "32"}},
			},
			{
				name:   "the unit runs in system.slice, outside the slices of osapi",
				cli:    show("Slice"),
				checks: []check{{path: "results[0].stdout", op: "contains", want: "system.slice"}},
			},
			{
				name: "service refuses a unit file in osapi.slice",
				cli: []string{
					"client", "node", "service", "create", "--target", "{target}",
					"--name", name + "x", "--json",
					"--content", "[Service]\nExecStart=/usr/bin/true\nSlice=osapi.slice\n",
				},
				anyExit: true,
				checks:  []check{{path: "!all", op: "contains", want: "no_osapi_slice"}},
			},
			{
				name: "delete the schedule",
				cli:  schedule("delete"),
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].changed", op: "==", want: "true"},
				},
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
