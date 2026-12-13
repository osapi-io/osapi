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

package cluster

import (
	"context"
	"errors"
	"log/slog"

	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/sshexec"
)

// local is the shell of this computer, where osapi of an external host of
// the controller runs. A test replaces it.
var local Shell = defaultLocal

// defaultLocal is the shell of this computer, through internal/exec.
var defaultLocal = localShell{exec: exec.New(slog.Default())}

// errLocalStdin is standard input for the shell of this computer, which no
// command of an external host takes.
var errLocalStdin = errors.New("the shell of this computer takes no standard input")

// localShell runs a command line on this computer with sh, through
// internal/exec, as a Shell runs it on a host over SSH.
type localShell struct {
	exec exec.Manager
}

// Run runs cmd with sh -c, with the timeout of internal/exec, and gives its
// output and its exit code. It takes no stdin: a command of an external
// host has none.
func (l localShell) Run(
	ctx context.Context,
	cmd string,
	stdin []byte,
) (sshexec.Result, error) {
	if stdin != nil {
		return sshexec.Result{}, errLocalStdin
	}
	r, err := l.exec.RunCmdFull(ctx, "sh", []string{"-c", cmd}, "", 0)

	return sshexec.Result{
		Stdout: []byte(r.Stdout), Stderr: []byte(r.Stderr), Code: r.ExitCode,
	}, err
}

// Close ends nothing: the shell of this computer has no connection.
func (localShell) Close() error {
	return nil
}
