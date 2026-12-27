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

package behavior

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Host is the host of one agent, as the builder of a provider sees it. The
// agent gives it to each builder that Platform declares, one time, at its
// start. A test gives a Host with a filesystem in memory and an Exec of its
// own.
type Host struct {
	// Platform is the family of the host, as gohai names it, such as debian.
	Platform PlatformName
	// Container is true when the agent runs in a container.
	Container bool
	// Hostname is the hostname of the agent now. Name reads it.
	Hostname func() string
	// MachineID is the machine ID of the agent, which a rename does not
	// change. ID reads it.
	MachineID func() string
	// Logger is the logger of the agent.
	Logger *slog.Logger
	// FS is the filesystem that a provider reads and writes.
	FS avfs.VFS
	// Exec runs the programs of a provider.
	Exec Exec
	// Settings are the settings of the behavior, which Config declares.
	// Settings reads them.
	Settings any
	// Facts are the facts that the agent collected last, typed, or nil
	// before it collects them. Nil is no facts. Each call gives a new deep
	// copy, so a provider can change it and the agent's facts stay the same.
	Facts func() *types.Facts
	// Now is the clock of the host. A test gives a fixed time. Time reads it.
	Now func() time.Time
	// Resolver resolves names for gohai, such as the FQDN of the host. Nil is
	// the resolver of the system.
	Resolver source.Resolver
}

// Exec runs the programs of a provider. A program that runs as root is one
// that the method declares with Root: the root broker of the agent runs
// only a declared shape.
type Exec interface {
	// RunCmd runs name with args as the user of the agent.
	RunCmd(ctx context.Context, name string, args []string) (string, error)
	// RunReadCmd runs name with args as the user of the agent to read the
	// host, as gohai runs a command: the output is the standard output, and
	// the error has the standard error.
	RunReadCmd(ctx context.Context, name string, args []string) ([]byte, error)
	// RunPrivilegedCmd runs name with args as root.
	RunPrivilegedCmd(ctx context.Context, name string, args []string) (string, error)
	// RunPrivilegedCmdWithStdin is RunPrivilegedCmd with stdin on the
	// standard input of the program: how a secret gets to a program, because
	// each user of the host can see its arguments.
	RunPrivilegedCmdWithStdin(
		ctx context.Context,
		name string,
		args []string,
		stdin string,
	) (string, error)
	// RunPrivilegedCmdFull is RunPrivilegedCmd with the standard output, the
	// standard error and the exit code apart. An exit code that is not 0 is
	// not an error.
	RunPrivilegedCmdFull(
		ctx context.Context,
		name string,
		args []string,
		stdin string,
	) (stdout string, stderr string, exitCode int, err error)
	// RunCmdFull runs name with args as the user of the agent, in cwd when it
	// is not empty, for at most timeout seconds. An exit code that is not 0
	// is a result, not an error.
	RunCmdFull(
		ctx context.Context,
		name string,
		args []string,
		cwd string,
		timeout int,
	) (*CmdResult, error)
}

// CmdResult is the result of RunCmdFull.
type CmdResult struct {
	// Stdout is the standard output of the program.
	Stdout string
	// Stderr is the standard error of the program.
	Stderr string
	// ExitCode is the exit code of the program.
	ExitCode int
	// DurationMs is how long the program ran, in milliseconds.
	DurationMs int64
}

// Sources are the sources of gohai on the host: its filesystem, its
// programs and its clock. A provider reads a fact of the host with gohai
// through them, as the agent reads its facts.
func (h Host) Sources() source.Sources {
	return h.internal().Sources()
}

// Time is the time on the host: Now, or the time of the system when the
// host gives no clock.
func (h Host) Time() time.Time {
	return h.internal().Time()
}

// Name is the hostname of the agent now, or "" when the host gives none.
func (h Host) Name() string {
	return h.internal().Name()
}

// ID is the machine ID of the agent, or "" when the host gives none.
func (h Host) ID() string {
	return h.internal().ID()
}

// Settings are the settings of the behavior on h, as T: the struct that
// Config declares. A builder reads them, because it cannot name the
// behavior that it builds for.
func Settings[T any](
	h Host,
) T {
	return host.Settings[T](h.internal())
}

// hostOf is the Host of h.
func hostOf(
	h host.Host,
) Host {
	out := Host{
		Platform:  PlatformName(h.Platform),
		Container: h.Container,
		Hostname:  h.Hostname,
		MachineID: h.MachineID,
		Logger:    h.Logger,
		FS:        h.FS,
		Settings:  h.Settings,
		Facts:     copyFacts(h.Facts),
		Now:       h.Now,
		Resolver:  h.Resolver,
	}
	if h.Exec != nil {
		out.Exec = publicExec{h.Exec}
	}

	return out
}

// copyFacts gives a deep copy of the facts of get at each call, or is nil
// when get is nil. The agent and each method read the facts that get
// gives at the same time, so a provider that writes into them would race.
func copyFacts(
	get func() *types.Facts,
) func() *types.Facts {
	if get == nil {
		return nil
	}

	return func() *types.Facts {
		f := get()
		if f == nil {
			return nil
		}
		out := *f
		out.Interfaces = slices.Clone(f.Interfaces)
		out.Routes = slices.Clone(f.Routes)
		out.Facts = maps.Clone(f.Facts)
		for k, v := range out.Facts {
			out.Facts[k] = copyJSON(v)
		}

		return &out
	}
}

// copyJSON is a deep copy of v, a fact of an extension, which the agent
// decodes from JSON: each map and each list is new.
func copyJSON(
	v any,
) any {
	switch v := v.(type) {
	case map[string]any:
		out := maps.Clone(v)
		for k, x := range out {
			out[k] = copyJSON(x)
		}

		return out
	case []any:
		out := slices.Clone(v)
		for i, x := range out {
			out[i] = copyJSON(x)
		}

		return out
	}

	return v
}

// internal is the internal host of h.
func (h Host) internal() host.Host {
	out := host.Host{
		Platform:  behavior.PlatformName(h.Platform),
		Container: h.Container,
		Hostname:  h.Hostname,
		MachineID: h.MachineID,
		Logger:    h.Logger,
		FS:        h.FS,
		Settings:  h.Settings,
		Facts:     h.Facts,
		Now:       h.Now,
		Resolver:  h.Resolver,
	}
	switch e := h.Exec.(type) {
	case nil:
	case publicExec:
		out.Exec = e.Exec
	default:
		out.Exec = internalExec{e}
	}

	return out
}

// publicExec is the Exec of an internal host.
type publicExec struct {
	host.Exec
}

// RunCmdFull runs name with args, as the Exec of the internal host does.
func (e publicExec) RunCmdFull(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	timeout int,
) (*CmdResult, error) {
	r, err := e.Exec.RunCmdFull(ctx, name, args, cwd, timeout)

	return (*CmdResult)(r), err
}

// internalExec is an Exec as the Exec of an internal host.
type internalExec struct {
	Exec
}

// RunCmdFull runs name with args, as the Exec does.
func (e internalExec) RunCmdFull(
	ctx context.Context,
	name string,
	args []string,
	cwd string,
	timeout int,
) (*exec.CmdResult, error) {
	r, err := e.Exec.RunCmdFull(ctx, name, args, cwd, timeout)

	return (*exec.CmdResult)(r), err
}
