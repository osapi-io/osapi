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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/wiring"
)

// Execute runs the command of the arguments of root, and is the exit code
// of the process. main exits with it: Execute does not exit, so the
// deferred work runs. It writes a failure to stderr, as JSON when json
// reports --json. end runs after the command, also after an error: Cobra
// skips PersistentPostRun after an error, so the span of a client command
// ends, and its tracer flushes, there.
func Execute(
	root *cobra.Command,
	stderr io.Writer,
	json func() bool,
	end func(),
) int {
	// A mistake in how the commands are put together, such as a group
	// registered twice, is reported while they register. osapi stops here
	// with each of them.
	if err := wiring.Take(); err != nil {
		_, _ = fmt.Fprintln(stderr, "osapi is built wrong:", err)

		return ExitError
	}

	// An interrupt or a SIGTERM cancels the context of the command.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	GuardGroups(root)

	cmd, err := root.ExecuteContextC(ctx)
	FlushKV()
	end()
	if err == nil {
		// A command that reported its failure through HandleError
		// returned no error.
		return Reported()
	}
	var fatal *FatalError
	switch {
	case errors.As(err, &fatal):
		PrintFatal(fatal)
	case !errors.Is(err, command.FailedError{}):
		// A command whose output says what failed has printed it already.
		PrintError(stderr, cmd, err, json())
	}

	return ExitCode(err)
}

// SkipsConfig reports whether the command that args run under root reads
// no config file: whether it, or a command above it, is in paths, by its
// path. A path, not a name: osapi client agent config is a command of the
// API, which reads the config, and osapi config is not.
//
// It asks Cobra which command the arguments resolve to rather than reading
// args[0] directly. Reading the raw argument missed `help` and `completion`,
// which Cobra adds itself, so both exited 1 on a host with no config file. It
// also misses a flag before the subcommand, and a subcommand of one that is
// skipped, which is why the resolved command's parents are checked too.
func SkipsConfig(
	root *cobra.Command,
	args []string,
	paths map[string]bool,
) bool {
	cmd, _, err := root.Find(args)
	if err != nil || cmd == nil {
		return false
	}

	for c := cmd; c != nil; c = c.Parent() {
		if paths[c.CommandPath()] {
			return true
		}
	}

	return false
}
