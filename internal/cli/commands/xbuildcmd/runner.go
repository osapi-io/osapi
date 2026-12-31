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

package xbuildcmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// Run runs the command name with args, with the environment of this
// process and env, and returns its standard output. It is
// xbuild.Toolchain of gohai with env: a build has no timeout but ctx, and
// runs with GOWORK=off and an empty GOFLAGS, so that a go.work or a GOFLAGS
// of the user does not change the build of the new module. On a failure the
// error has the standard error, which tells what the go command could not
// do.
func Run(
	ctx context.Context,
	env []string,
	name string,
	args ...string,
) ([]byte, error) {
	return RunBare(ctx, append(append(os.Environ(), "GOWORK=off", "GOFLAGS="), env...),
		name, args...)
}

// RunBare runs the command name with args with only the variables of env,
// and returns its standard output, as Run does. xbuild runs the binary that
// it built with it: the binary has the code of each extension, which no
// admin approved yet, and no variable of this process, such as a token of
// the CLI, reaches that code.
func RunBare(
	ctx context.Context,
	env []string,
	name string,
	args ...string,
) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	// Never nil: a nil Env is the environment of this process.
	cmd.Env = append([]string{}, env...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.Bytes(), fmt.Errorf("exec %s: %w: %s", name, err, msg)
		}

		return stdout.Bytes(), fmt.Errorf("exec %s: %w", name, err)
	}

	return stdout.Bytes(), nil
}

// runner is the source.Runner that the builder of gohai runs the go command
// with. It adds the flags of a release: env to each run, and ldflags to go
// build. Each run is a span xbuild.go with its subcommand.
type runner struct {
	run     func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	env     []string
	ldflags string
}

// Execute runs name with args through r.run.
func (r runner) Execute(
	ctx context.Context,
	name string,
	args ...string,
) (out []byte, err error) {
	// The builder runs go -C <dir> <subcommand> ...: the directory can have
	// the name of a subcommand, so the words after it are the subcommand.
	at := 0
	if len(args) >= 2 && args[0] == "-C" {
		at = 2
	}
	words := args[at:]
	sub := strings.Join(words[:min(len(words), 1)], " ")
	if sub == "mod" && len(words) > 1 {
		sub += " " + words[1]
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "xbuild.go",
		trace.WithAttributes(
			attribute.String("osapi.subcommand", sub),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	if sub == "build" {
		// No -trimpath: with it, go keeps no -ldflags in the build
		// information, and a signature reads main.with and main.parts there.
		args = slices.Insert(slices.Clone(args), at+1, "-ldflags="+r.ldflags)
	}

	return r.run(ctx, r.env, name, args...)
}
