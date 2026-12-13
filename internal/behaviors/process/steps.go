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

package process

import (
	"context"
	"errors"
	"fmt"
	"math"
	"syscall"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Name is the name of the behavior, which its privileged step names.
const Name = "process"

// ErrRefused is the error of a process that the signal step does not
// signal: a PID below 2, a kernel thread, or a process of osapi.
var ErrRefused = errors.New("the signal step refuses this process")

// sigTerm is the name of SIGTERM, the signal that asks a process to stop.
const sigTerm = "TERM"

// signals are the signals that the step sends, by name without SIG.
var signals = map[string]syscall.Signal{
	sigTerm: syscall.SIGTERM, "KILL": syscall.SIGKILL, "HUP": syscall.SIGHUP,
	"INT": syscall.SIGINT, "USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
}

// StepInput is the input of the signal step.
type StepInput struct {
	PID    int    `json:"pid"`
	Signal string `json:"signal"`
}

// send sends sig to the process pid, with the checks of the platform. The
// tests of the behavior replace it, so an example signals no real process.
var send = sendSignal

// step is the privileged step signal.
func step() *behavior.PrivilegedStep {
	return behavior.Privileged("signal", signalStep).
		Describe("Send a signal to one process, which is not a kernel thread or a "+
			"process of osapi, and whose PID is 2 or more. It can stop each other "+
			"process of the host, such as sshd, journald or dbus").
		Arg("pid", `[0-9]{1,10}`).
		Arg("signal", `TERM|KILL|HUP|INT|USR1|USR2`).
		Needs("CAP_KILL")
}

// signalStep sends the signal as root. It refuses each PID below 2 on each
// platform: kill(2) reads 0 as the group of the caller, a negative PID as
// a group or as each process, and 1 is init. It refuses a PID above the
// largest pid_t too, which the kernel would cut to a different process.
func signalStep(
	_ context.Context,
	_ host.Host,
	in StepInput,
) (struct{}, error) {
	// The Arg of signal holds the name to a key of signals.
	sig := signals[in.Signal]
	if in.PID < 2 || in.PID > math.MaxInt32 {
		return struct{}{}, fmt.Errorf("process %d: %w", in.PID, ErrRefused)
	}

	return struct{}{}, send(in.PID, sig)
}
