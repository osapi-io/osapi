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

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Name is the name of the behavior.
const Name = "command"

// runner sends each command to the root broker, which runs it as root with
// the step run, in a transient unit. It runs nothing as the agent: the agent
// reads its key and its NATS credentials, so a command as the agent could
// act as the agent.
type runner struct {
	h behavior.Host
}

// newRunner is the provider on each platform.
func newRunner(
	h behavior.Host,
) (Provider, error) {
	return &runner{h: h}, nil
}

// Exec runs in.Command with in.Args, with no shell.
func (r *runner) Exec(
	ctx context.Context,
	in ExecInput,
) (Result, error) {
	return r.run(
		ctx,
		RunStepInput{Program: in.Command, Args: in.Args, Cwd: in.Cwd, Timeout: in.Timeout},
	)
}

// Shell runs in.Command through /bin/sh -c.
func (r *runner) Shell(
	ctx context.Context,
	in ShellInput,
) (Result, error) {
	return r.run(ctx, RunStepInput{
		Program: shell, Args: []string{"-c", in.Command}, Cwd: in.Cwd, Timeout: in.Timeout,
	})
}

// shell is the program that runs a command line.
const shell = "/bin/sh"

// run sends in to the step run, on a host whose enabled list names command.
// A command that exits non-zero is a result; only a command that cannot
// start, or a refusal of the broker, is an error.
func (r *runner) run(
	ctx context.Context,
	in RunStepInput,
) (Result, error) {
	if !r.h.RunsCommands() {
		return Result{}, behavior.ErrCommandDisabled
	}
	out, err := behavior.Escalate[RunStepResult](ctx, r.h, Name, "run", in)
	if err != nil {
		return Result{}, fmt.Errorf("run %s: %w", in.Program, err)
	}

	return Result{
		Stdout:     out.Stdout,
		Stderr:     out.Stderr,
		ExitCode:   out.ExitCode,
		DurationMs: out.DurationMs,
		Changed:    true,
	}, nil
}
