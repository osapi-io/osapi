// Copyright (c) 2024 John Dewey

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

// Package exec provides command execution utilities.
package exec

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
)

const maxLogOutputLen = 200

// defaultExecutor implements CommandExecutor by running real OS commands
// via os/exec.
type defaultExecutor struct {
	logger  *slog.Logger
	timeout time.Duration
}

// Execute runs the command and returns its combined output.
func (d *defaultExecutor) Execute(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
) (string, error) {
	return d.run(ctx, name, args, cwd, nil)
}

// ExecuteWithStdin runs the command with stdin written to its standard input
// and returns its combined output. Stdin is not logged.
func (d *defaultExecutor) ExecuteWithStdin(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	stdin string,
) (string, error) {
	return d.run(ctx, name, args, cwd, strings.NewReader(stdin))
}

// run executes the command, logging its arguments and output but never stdin.
func (d *defaultExecutor) run(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	stdin io.Reader,
) (string, error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "exec "+name, spanAttrs(name))
	defer span.End()

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	cmd := newCommand(ctx, name, args)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Stdin = stdin
	combined := &output{max: MaxCommandOutput}
	cmd.Stdout = combined
	cmd.Stderr = combined
	err := cmd.Run()
	out := combined.String()

	logOutput := out
	if len(logOutput) > maxLogOutputLen {
		// The cut can fall inside a character, which ToValidUTF8 drops.
		logOutput = strings.ToValidUTF8(logOutput[:maxLogOutputLen], "") +
			fmt.Sprintf("... (%d bytes total)", len(out))
	}

	d.logger.Debug(
		"exec",
		slog.String("command", strings.Join(cmd.Args, " ")),
		slog.String("cwd", cwd),
		slog.String("output", logOutput),
		slog.Any("error", err),
	)
	endSpan(span, cmd, err)
	if err != nil {
		// The command was killed rather than having failed on its own terms,
		// so the reason it stopped is not in its output.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return out, fmt.Errorf(
				"command %s: %w",
				name,
				ctxErr,
			)
		}

		return out, err
	}

	return out, nil
}

// New factory to create a new Exec instance. timeout bounds a command whose
// caller gave no deadline of its own: agent.exec.timeout. It is a backstop
// rather than a budget: long enough for a package installation over a slow
// mirror, short enough that a command that waits on a prompt nobody answers
// does not outlive the agent. A deadline of the caller that falls earlier
// still wins, because the deadline comes from the context that it passed.
func New(
	logger *slog.Logger,
	timeout time.Duration,
) *Exec {
	l := logger.With(slog.String("subsystem", "agent.exec"))

	return &Exec{
		logger:   l,
		executor: &defaultExecutor{logger: l, timeout: timeout},
		timeout:  timeout,
	}
}

// RunCmdImpl executes the provided command with the specified arguments and
// an optional working directory. It delegates to the CommandExecutor.
func (e *Exec) RunCmdImpl(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
) (string, error) {
	return e.executor.Execute(ctx, name, args, cwd)
}
