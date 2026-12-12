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

package command

import (
	"context"
	"fmt"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/privileged"
)

// The checks of the input of the step run. A program is a name or a path,
// with no space; a directory is an absolute path, or empty for /; a timeout
// is 0 to 300 seconds. The arguments are data: any text, also a secret.
const (
	stepProgram = `\S+`
	stepCwd     = `(/[^\n\x00]*)?`
	stepTimeout = `0|[1-9][0-9]?|[12][0-9]{2}|300`
	// maxArgs is the most bytes of one argument. The input of a step is at
	// most privileged.MaxStepInput bytes of JSON, and the API refuses the
	// JSON of the arguments past 55 KiB.
	maxArgs = 56 << 10
)

// steps are the privileged steps of command: run, which runs the program
// that a caller names as root. No check makes it safe, so the enabled list
// of the broker must name command, and its unit keeps each capability and
// turns off each setting of the sandbox that a behavior can turn off.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("run", runStep).
			Describe("Run the program that the caller names, as root").
			Arg("program", stepProgram).
			Data("args", maxArgs).
			Arg("cwd", stepCwd).
			Arg("timeout", stepTimeout).
			Runs(behavior.AnyProgram).
			Needs(privileged.Capabilities()...).
			Relaxes(
				behavior.ProtectSystem, behavior.ProtectHome, behavior.ProtectKernelTunables,
				behavior.ProtectKernelModules, behavior.ProtectClock, behavior.PrivateDevices,
				behavior.NoNewPrivileges,
			).
			// The timeout of the command, at most 300 seconds, stops it first.
			MaxRuntime(310 * time.Second).
			RootEquivalent(),
	}
}

// runStep runs the program of in as root, in the directory and with the
// timeout of in. A program that exits with a code other than 0 is a result,
// not an error. The result keeps each stream short enough that its JSON
// fits in the output of the unit.
func runStep(
	ctx context.Context,
	h host.Host,
	in RunStepInput,
) (RunStepResult, error) {
	cwd := in.Cwd
	if cwd == "" {
		cwd = "/"
	}
	r, err := h.Exec.RunCmdFull(ctx, in.Program, in.Args, cwd, in.Timeout)
	if err != nil {
		return RunStepResult{}, fmt.Errorf("run %s: %w", in.Program, err)
	}
	stdout, stderr := privileged.Fit(r.Stdout, r.Stderr)

	return RunStepResult{
		Stdout:     stdout,
		Stderr:     stderr,
		ExitCode:   r.ExitCode,
		DurationMs: r.DurationMs,
	}, nil
}
