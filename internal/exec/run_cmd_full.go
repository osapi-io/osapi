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

package exec

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
)

// RunCmdFull executes the provided command with separate stdout and stderr
// capture, an optional working directory, and a timeout in seconds.
// A timeout of 0 is the timeout of e, agent.exec.timeout. Each stream keeps at most
// MaxCommandOutput bytes.
func (e *Exec) RunCmdFull(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	timeout int,
) (*CmdResult, error) {
	return e.runFull(ctx, name, args, cwd, timeout, "")
}

// runFull is RunCmdFull with stdin written to the command's standard input
// when it is not empty. It never logs stdin, which can hold a secret.
func (e *Exec) runFull(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	timeout int,
	stdin string,
) (*CmdResult, error) {
	limit := e.timeout
	if timeout > 0 {
		limit = time.Duration(timeout) * time.Second
	}

	ctx, span := otel.Tracer(tracerName).Start(ctx, "exec "+name, spanAttrs(name))
	defer span.End()

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	cmd := newCommand(ctx, name, args)
	if cwd != "" {
		cmd.Dir = cwd
	}

	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}

	stdout := &output{max: MaxCommandOutput}
	stderr := &output{max: MaxCommandOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	err := cmd.Run()
	duration := time.Since(start)

	result := &CmdResult{
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		DurationMs: duration.Milliseconds(),
	}
	err = fullResult(ctx, result, err, int(limit/time.Second))
	endSpan(span, cmd, err)

	e.logger.Debug(
		"exec full",
		slog.String("command", strings.Join(cmd.Args, " ")),
		slog.String("cwd", cwd),
		slog.Int("exit_code", result.ExitCode),
		slog.Int64("duration_ms", result.DurationMs),
		slog.Any("error", err),
	)

	return result, err
}

// fullResult sets the exit code of result from the error of Run, and gives
// the error of the run: a timeout, a cancel, a program that did not start,
// or nil for a command that ran, with any exit code.
func fullResult(
	ctx context.Context,
	result *CmdResult,
	err error,
	timeout int,
) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		result.ExitCode = -1

		return fmt.Errorf("command timed out after %ds", timeout)
	}
	// The command was killed because its caller stopped, not because it
	// failed, so its exit code says nothing.
	if ctxErr := ctx.Err(); ctxErr != nil {
		result.ExitCode = -1

		return fmt.Errorf("command stopped: %w", ctxErr)
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()

		return nil
	}

	return fmt.Errorf("failed to execute command: %w", err)
}
