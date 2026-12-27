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

// Package process is the process behavior: the processes of the host. It
// reads them through gohai's process collector, from /proc, and sends a
// signal to one through a pidfd.
package process

import (
	"slices"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The Linux host of the examples booted 1000 seconds before the fake
// host's time. Process 1234, sleep 300 of alice, started 500 seconds after
// the boot and used 25 seconds of CPU, 5 percent, and 20 MiB of the
// host's 2000 MiB, 1 percent.
var linux = []behavior.ExampleOption{
	behavior.Exists("/proc/stat", "cpu  1 2 3 4\nbtime 1767322045\n"),
	behavior.Exists("/proc/meminfo", "MemTotal:        2048000 kB\n"),
	behavior.Exists(
		"/etc/passwd",
		"root:x:0:0::/root:/bin/sh\nalice:x:1000:1000::/home/alice:/bin/bash\n",
	),
	behavior.Exists("/proc/1234/stat",
		"1234 (sleep) S 1 1234 1234 0 -1 4194304 100 0 0 0 1500 1000 0 0 20 0 1 0 50000 0 0\n"),
	behavior.Exists(
		"/proc/1234/status",
		"Name:\tsleep\nUid:\t1000\t1000\t1000\t1000\nVmRSS:\t   20480 kB\n",
	),
	behavior.Exists("/proc/1234/cmdline", "sleep\x00300\x00"),
	behavior.OnPlatform(behavior.PlatformLinux),
}

var sleeping = Entry{
	PID: 1234, Name: "sleep", User: "alice", State: "sleep",
	CPUPercent: 5, MemPercent: 1, MemRSS: 20971520,
	Command: "sleep 300", StartTime: "2026-01-02T02:55:45Z",
}

// running is the host of the signal examples: process 1234.
var running = []behavior.ExampleOption{
	behavior.Exists("/proc/1234/stat",
		"1234 (sleep) S 1 1234 1234 0 -1 4194304 100 0 0 0 1500 1000 0 0 20 0 1 0 50000 0 0\n"),
}

// Behavior is the process behavior: the processes of the host. The
// integration test cannot give a live host a process to signal, since no
// method of this behavior starts one, so the signal example runs on the
// fake host only. The lab tests it by hand: start sleep 300 over ssh, then
// signal it.
var Behavior = behavior.Register(behavior.Define(
	Name, "The processes of the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNode),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newGohai),
	behavior.Read("list", List).
		Describe("List the processes of the host").
		Explain("Lists each process with its user, state, CPU and memory, its command line "+
			"and when it started, through gohai, from /proc. "+
			"A process that stops while the list is read is not in it.").
		Example("A host that runs sleep", ListInput{}, []Entry{sleeping}, linux...),
	behavior.Read("get", Get).Key("pid").
		Describe("Get one process").
		Explain("Reads one process by its ID, without the others. A process that the host "+
			"does not have is not found.").
		Example("A process of the host", GetInput{PID: 1234}, sleeping,
			append(slices.Clone(linux), behavior.Live("pid", behavior.FactPID))...).
		Fails("A process that the host does not have", GetInput{PID: 99999}, "not found").
		Fails("A process ID below 1", GetInput{PID: -1}, "min").
		Fails("A process ID above the largest of Linux", GetInput{PID: 4194305}, "max"),
	// Root sends the signal, through this step, which refuses a PID below
	// 2, a kernel thread and a process of osapi.
	step(),
	behavior.Action("signal", Signal).AdminOnly().Key("pid").
		Always().
		Describe("Send a signal to a process").
		Explain("Sends TERM, KILL, HUP, INT, USR1 or USR2 to one process, as root, in the "+
			"privileged step signal, and reports changed: true. A process that the host does "+
			"not have is not found. Root refuses a process ID below 2, because kill sends to "+
			"a group of processes for 0 and for a negative ID, and 1 is init. It also refuses "+
			"a kernel thread and a process of osapi. The step signals through a "+
			"pidfd, so a PID that goes to a new process gets no signal. To signal each other process of the host "+
			"is the power of the operation, thus it is not safe: when process is "+
			"enabled, a caller can stop each process that the osapi user does not own, "+
			"such as sshd, journald or dbus.").
		Example("Stop a process", SignalInput{PID: 1234, Signal: sigTerm},
			Result{PID: 1234, Signal: sigTerm, Changed: true},
			append(running,
				behavior.Ran("osapi", "agent", "privileged", "run", "process", "signal"),
				behavior.NotLive("no method of process starts a process for the signal to stop"),
			)...,
		).
		Fails("A process that the host does not have",
			SignalInput{PID: 99999, Signal: sigTerm}, "not found").
		Fails("A process ID below 1", SignalInput{PID: -1, Signal: sigTerm}, "min").
		Fails("The init process", SignalInput{PID: 1, Signal: sigTerm}, "min").
		Fails("A process ID above the largest of Linux",
			SignalInput{PID: 4194305, Signal: sigTerm}, "max").
		Fails("A signal that osapi does not send", SignalInput{PID: 1234, Signal: "STOP"}, "enum"),
))
