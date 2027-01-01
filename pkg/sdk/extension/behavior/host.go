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
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"runtime/debug"
	"slices"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"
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
	// After is the timer of the host: a channel that gets the time after d.
	// Nil is time.After. A test gives one that moves its clock by d at once,
	// so an example that waits takes no time. Wait reads it.
	After func(d time.Duration) <-chan time.Time
	// Resolver resolves names for gohai, such as the FQDN of the host. Nil is
	// the resolver of the system.
	Resolver source.Resolver
	// Required are the providers of the behaviors that Requires declares, by
	// the name of the behavior, built for the same host. Require reads one.
	Required map[string]any
	// Escalator runs a privileged step of a behavior as root. Escalate
	// calls it. It is nil in the host of a step, which runs as root.
	Escalator Escalator
	// Root runs a call that Root declares as root: the root broker of the
	// agent. Nil runs it as the user of the process, as a privileged step
	// does, which runs as root.
	Root RootRunner
	// Objects reads the objects that osapi stores, such as a file that
	// osapi client file upload stored. It is nil when the agent has no
	// object store.
	Objects Objects
	// Builds reads the build keys of the fleet and the signature of each
	// build, which the install checks before it puts a new binary on the
	// host. It is nil when the agent has no store of them.
	Builds Builds
	// FileState keeps the record of each file that osapi deployed, in the
	// KV bucket FileStateBucket. It is nil when the agent has no store.
	FileState FileState
	// FileStateBucket is the KV bucket of FileState.
	FileStateBucket string
	// CommandEnabled reports whether the root broker enables command, the
	// one program that a caller names. RunsCommands reads it.
	CommandEnabled func() bool
	// ListenICMP opens an ICMP datagram socket for network, udp4 or udp6, as
	// the user of the agent. Nil is a host with no ICMP socket.
	ListenICMP func(network string) (net.PacketConn, error)
	// BuildInfo reads the build info of a Go binary. Nil is
	// debug/buildinfo.Read. ReadBuildInfo reads it.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
}

// Escalator runs the privileged step step of the behavior behavior as
// root, with in as its input, and gives the JSON of its output.
type Escalator interface {
	Escalate(
		ctx context.Context,
		behavior string,
		step string,
		in any,
	) ([]byte, error)
}

// RootRunner runs one call of a behavior as root, that Root declares.
type RootRunner interface {
	RunRoot(
		ctx context.Context,
		behavior string,
		program string,
		args []string,
		stdin string,
	) (stdout string, stderr string, exitCode int, err error)
}

// Objects reads the objects of the object store of the fleet.
type Objects interface {
	// Object is the content of the object name, and the content type that
	// its uploader gave it. An object that is not there is an error that
	// wraps ErrNotFound.
	Object(
		ctx context.Context,
		name string,
	) (content []byte, contentType types.ContentType, err error)
	// Open streams the content of the object name, with its size and its
	// content type. The reader fails at the end, in place of io.EOF, when
	// the content does not have the digest of the object. The caller
	// closes it. An object that is not there is an error that wraps
	// ErrNotFound.
	Open(
		ctx context.Context,
		name string,
	) (content io.ReadCloser, size int64, contentType types.ContentType, err error)
}

// Builds reads the build keys of the fleet and the signature of each build,
// which only the controller writes.
type Builds interface {
	// BuildKeys are the build keys of the fleet.
	BuildKeys(ctx context.Context) ([]types.BuildKey, error)
	// BuildSignature is the signature of the build with the SHA-256
	// sha256. A build with no signature is an error.
	BuildSignature(ctx context.Context, sha256 string) (types.BuildSignature, error)
}

// FileState reads and writes the record of a file that osapi deployed, in
// a KV bucket of NATS.
type FileState interface {
	// KVGet is the entry of key in bucket.
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	// KVPut writes value at key in bucket, and gives its revision.
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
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

// Wait is a channel that gets the time after d, on the timer of the host:
// After, or time.After when the host gives none.
func (h Host) Wait(
	d time.Duration,
) <-chan time.Time {
	return h.internal().Wait(d)
}

// Name is the hostname of the agent now, or "" when the host gives none.
func (h Host) Name() string {
	return h.internal().Name()
}

// ID is the machine ID of the agent, or "" when the host gives none.
func (h Host) ID() string {
	return h.internal().ID()
}

// RunsCommands reports whether the host runs a command that a caller
// names: CommandEnabled is set and true. A method that runs such a command
// returns ErrCommandDisabled when it is false.
func (h Host) RunsCommands() bool {
	return h.internal().RunsCommands()
}

// ReadBuildInfo reads the build info of the Go binary r, with BuildInfo.
func (h Host) ReadBuildInfo(
	r io.ReaderAt,
) (*debug.BuildInfo, error) {
	return h.internal().ReadBuildInfo(r)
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
		After:     h.After,
		Resolver:  h.Resolver,
		Required:  h.Required,
		Escalator: h.Escalator,
		Root:      h.Root,
		Objects:   h.Objects,
		Builds:    h.Builds,
		FileState: h.FileState,

		FileStateBucket: h.FileStateBucket,
		CommandEnabled:  h.CommandEnabled,
		ListenICMP:      h.ListenICMP,
		BuildInfo:       h.BuildInfo,
	}
	if h.Exec != nil {
		out.Exec = publicExec{h.Exec}
	}

	return out
}

// hostFrom is the Host of h: the internal host that the agent gives a
// builder or a step, or a Host that a test gives.
func hostFrom(
	h any,
) (Host, error) {
	switch v := h.(type) {
	case host.Host:
		return hostOf(v), nil
	case Host:
		return v, nil
	}

	return Host{}, fmt.Errorf("the builder takes a Host, not a %T", h)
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
		After:     h.After,
		Resolver:  h.Resolver,
		Required:  h.Required,
		Escalator: h.Escalator,
		Root:      h.Root,
		Objects:   h.Objects,
		Builds:    h.Builds,
		FileState: h.FileState,

		FileStateBucket: h.FileStateBucket,
		CommandEnabled:  h.CommandEnabled,
		ListenICMP:      h.ListenICMP,
		BuildInfo:       h.BuildInfo,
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
