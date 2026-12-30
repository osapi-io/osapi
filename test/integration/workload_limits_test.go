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

// workloadLimitsScenario deploys a schedule with limits, and reads them back
// from the schedule, from its unit through service, and from systemd. The
// unit runs in system.slice, outside the slices of osapi. service refuses a
// unit file in osapi.slice (ADR 0062).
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

// containerLimitsScenario makes a container with limits, and reads them
// back from docker get, with no OOM kill. A second container uses more
// memory than its limit: docker get shows its OOM kill, and the next facts
// report of the agent writes the kill in the timeline of the host. A host
// with no docker skips it.
func containerLimitsScenario() scenario {
	name := "osapi-int-limits-{stamp}"
	oom := name + "-oom"
	dockerOf := func(container string, verb string, flags ...string) []string {
		return append([]string{
			"client", "node", "docker", verb, "--target", "{host}", "--name", container,
		}, append(flags, "--json")...)
	}
	docker := func(verb string, flags ...string) []string {
		return dockerOf(name, verb, flags...)
	}

	return scenario{
		name:    "a container has the limits of a workload",
		writeOp: "DOCKER",
		steps: []step{
			{
				name: "make a container with limits",
				cli: []string{
					"client", "node", "docker", "create", "--target", "{target}", "--name", name,
					"--image", "alpine:3.20", "--command", "sleep", "--command", "300",
					"--auto-start", "--limits-memory", "64M", "--limits-cpus", "0.5",
					"--limits-tasks", "32", "--json",
				},
				skipIf: &check{path: "results[0].status", op: "==", want: "skipped"},
				checks: []check{
					{path: "results[0].status", op: "!=", want: "failed"},
					{path: "results[0].limits.memory", op: "==", want: "64M"},
				},
				capture: map[string]string{"host": "results[0].hostname"},
			},
			{
				name: "docker get reads the limits back from docker inspect",
				cli:  docker("get"),
				checks: []check{
					{path: "results[0].limits.memory", op: "==", want: "64M"},
					{path: "results[0].limits.cpus", op: "==", want: "0.5"},
					{path: "results[0].limits.tasks", op: "==", want: "32"},
					{path: "results[0].oom_killed", op: "==", want: "false"},
				},
			},
			{
				// The kernel stops tail, and the shell keeps the container:
				// docker misses about half of the OOM kills of the main
				// process, as the container stops before docker reads the kill.
				name: "make a container that uses more memory than its limit",
				cli: dockerOf(oom, "create", "--image", "alpine:3.20",
					"--command", "sh", "--command=-c", "--command", "tail /dev/zero; sleep 300",
					"--auto-start", "--limits-memory", "16M"),
				checks: []check{{path: "results[0].status", op: "==", want: "ok"}},
			},
			{
				name:   "docker get shows the OOM kill",
				wait:   time.Minute,
				pause:  5 * time.Second,
				cli:    dockerOf(oom, "get"),
				checks: []check{{path: "results[0].oom_killed", op: "==", want: "true"}},
			},
			{
				// The agent reads the workloads at each facts report, 5m apart
				// by default.
				name:  "the timeline of the host has the OOM kill",
				wait:  6 * time.Minute,
				pause: 15 * time.Second,
				cli: []string{
					"client", "timeline", "list", "--kind", "agent", "--host", "{host}",
					"--limit", "100", "--json",
				},
				checks: []check{{path: "", op: "contains", want: "container " + oom}},
			},
			{
				name:   "delete the container of the OOM kill",
				cli:    dockerOf(oom, "delete"),
				checks: []check{{path: "results[0].status", op: "==", want: "ok"}},
			},
			{
				name:   "stop the container",
				cli:    docker("stop"),
				checks: []check{{path: "results[0].status", op: "==", want: "ok"}},
			},
			{
				name: "delete the container",
				cli:  docker("delete"),
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].changed", op: "==", want: "true"},
				},
			},
		},
		cleanup: []step{
			{name: "stop the container", cli: docker("stop")},
			{name: "delete the container", cli: docker("delete")},
			{name: "delete the container of the OOM kill", cli: dockerOf(oom, "delete")},
		},
	}
}
