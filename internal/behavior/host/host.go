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

// Package host is what the agent hands a behavior's provider builder: the
// platform it runs on and the shared things a provider reaches the host
// through. It is apart from package behavior so that the SDK, which imports
// behavior, does not pull in what only the agent needs.
package host

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"runtime/debug"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"golang.org/x/net/icmp"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/provider"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrCommandDisabled is the refusal of a command that a caller supplies, such
// as command exec or docker exec, on a host where the enabled list of the
// root broker does not name command: Host.CommandEnabled.
var ErrCommandDisabled = errors.New(
	"command execution is not enabled on this host: run " +
		"osapi agent privileged enable --name command as root to allow it",
)

// Host is one agent's host, as a provider builder sees it.
type Host struct {
	// Platform is the agent's platform as gohai's family.Detect names it, such as
	// debian or fedora.
	Platform behavior.PlatformName
	// Container is true when the agent runs in a container.
	Container bool
	// CommandEnabled reports whether the enabled list of the root broker
	// names command, the one opt-in of a command that a caller supplies. The
	// agent reads the list at each call, so an enable has an effect at the
	// next job. A method that runs such a command, such as docker exec,
	// refuses when it is false: RunsCommands.
	CommandEnabled func() bool
	// Hostname is the agent's hostname now, so that a rename reaches the
	// next job without a restart. A provider reads it for each job, with
	// Name.
	Hostname func() string
	// MachineID is the agent's machine ID, which a rename does not change.
	// It keys the record of each file that osapi deploys. The agent reads
	// it when it starts, after it builds the providers, thus a provider
	// reads it for each job, with ID.
	MachineID func() string
	Logger    *slog.Logger
	// FS is the filesystem a provider reads and writes through.
	FS avfs.VFS
	// Exec runs commands. When Root is set, the host that Builder gives a
	// behavior sends RunPrivilegedCmd and its kin to Root.
	Exec Exec
	// FileState records the files osapi deployed, in the bucket
	// FileStateBucket. It is nil when the agent has no store for it.
	FileState provider.FileState
	// FileStateBucket is the KV bucket of FileState.
	FileStateBucket string
	// Objects reads the objects that osapi stores, such as a file uploaded
	// with osapi client file upload. It is nil when the agent has no object
	// store.
	Objects Objects
	// Builds reads the build keys of the fleet and the signature of each
	// build, which the install checks before it puts a new binary on the
	// host. It is nil when the agent has no store of them.
	Builds Builds
	// Settings is the behavior's decoded settings, as declared with
	// behavior.Config, or its defaults before the config is read.
	Settings any
	// Required are the providers of the behaviors this one requires, by
	// behavior name, built for the same host. Require of the kit reads one.
	Required map[string]any
	// Facts are the agent's facts, typed, for a template that a provider
	// renders with behavior.Render. The agent gives the facts it collected
	// last; a test gives none, or fixed ones. Nil is no facts.
	Facts func() *types.Facts
	// Now is the host's clock. The agent gives time.Now; a test gives a
	// fixed time, so an example that reads the time, such as an uptime from
	// the boot time, has one answer. Time reads it.
	Now func() time.Time
	// After is the host's timer: a channel that gets the time after d. The
	// agent gives none, which is time.After; a test gives one that moves
	// its clock by d at once, so an example that waits takes no time. Wait
	// reads it.
	After func(d time.Duration) <-chan time.Time
	// Resolver resolves names for gohai, such as the canonical FQDN. The
	// agent gives none, which is the system resolver; a test gives one that
	// answers without the network.
	Resolver source.Resolver
	// Escalator runs a privileged step of a behavior as root. Escalate
	// calls it. It is nil in the host of a step, which already runs as root.
	Escalator Escalator
	// Root runs a declared call of a behavior as root: the root broker in
	// the agent. Nil runs RunPrivilegedCmd as the user of the process, as
	// a privileged step, which already runs as root, does.
	Root Root
	// ListenICMP opens an ICMP datagram socket for network, udp4 or udp6,
	// as the user of the agent, such as ListenICMP. A test gives one that
	// answers without the network. Nil is a host with no ICMP socket.
	ListenICMP func(network string) (net.PacketConn, error)
	// BuildInfo reads the build info of a Go binary. A test gives one, because
	// the binaries of its host are text. Nil is debug/buildinfo.Read, as on an
	// agent. ReadBuildInfo reads it.
	BuildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
}

// ListenICMP opens an ICMP datagram socket for network, udp4 or udp6, with
// no root: Linux gives one to each group in net.ipv4.ping_group_range.
func ListenICMP(
	network string,
) (net.PacketConn, error) {
	address := "0.0.0.0"
	if network == "udp6" {
		address = "::"
	}

	return icmp.ListenPacket(network, address)
}

// Root runs one declared call of a behavior as root.
type Root interface {
	RunRoot(
		ctx context.Context,
		behavior string,
		program string,
		args []string,
		stdin string,
	) (stdout string, stderr string, exitCode int, err error)
}

// Escalator runs the privileged step of a behavior as root, with in as its
// input, and gives the JSON of its output.
type Escalator interface {
	Escalate(
		ctx context.Context,
		behavior string,
		step string,
		in any,
	) ([]byte, error)
}

// ErrNoEscalator is the error of Escalate on a host with no Escalator, such
// as the host of a step.
var ErrNoEscalator = errors.New("the host runs no privileged step")

// Escalate runs the privileged step of the behavior, declared with
// behavior.Privileged, as root with in as its input, and decodes its
// output. The root broker of the agent runs the step in a transient unit,
// with the input on its standard input.
func Escalate[Out any](
	ctx context.Context,
	h Host,
	behaviorName string,
	step string,
	in any,
) (Out, error) {
	var out Out
	if h.Escalator == nil {
		return out, ErrNoEscalator
	}
	data, err := h.Escalator.Escalate(ctx, behaviorName, step, in)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("decode the output of %s %s: %w", behaviorName, step, err)
	}

	return out, nil
}

// RunsCommands reports whether the host runs a command that a caller
// supplies: CommandEnabled, and false when the host has none.
func (h Host) RunsCommands() bool {
	return h.CommandEnabled != nil && h.CommandEnabled()
}

// Sources are the sources a gohai collector reads this host through: its
// filesystem, its commands, its clock, its platform as the family, and its
// resolver. A nil field is the real host's.
func (h Host) Sources() source.Sources {
	src := source.Sources{FS: h.FS, Now: h.Now, Family: string(h.Platform), Resolver: h.Resolver}
	if h.Exec != nil {
		src.Exec = runner{exec: h.Exec}
	}

	return src
}

// runner is the host's commands as gohai's source.Runner: each runs as the
// agent's own user, with RunReadCmd, which runs it as gohai's own runner
// does.
type runner struct {
	exec Exec
}

// Execute runs name with args, and is its output. The context says that
// gohai runs it, which FromGohai reads.
func (r runner) Execute(
	ctx context.Context,
	name string,
	args ...string,
) ([]byte, error) {
	return r.exec.RunReadCmd(context.WithValue(ctx, gohaiKey{}, true), name, args)
}

// gohaiKey marks the context of a command that gohai runs.
type gohaiKey struct{}

// FromGohai reports whether gohai runs the command of ctx, through Sources.
// The tests of a behavior read it: a read of a host fact goes through gohai.
func FromGohai(
	ctx context.Context,
) bool {
	v, _ := ctx.Value(gohaiKey{}).(bool)

	return v
}

// Time is the time on the host: h.Now, or time.Now when the host gives none.
func (h Host) Time() time.Time {
	if h.Now == nil {
		return time.Now()
	}

	return h.Now()
}

// Wait is a channel that gets the time after d: from h.After, or from
// time.After when the host gives none.
func (h Host) Wait(
	d time.Duration,
) <-chan time.Time {
	if h.After == nil {
		return time.After(d)
	}

	return h.After(d)
}

// ReadBuildInfo is the build info of the Go binary r: from h.BuildInfo, or from
// debug/buildinfo when the host gives none.
func (h Host) ReadBuildInfo(
	r io.ReaderAt,
) (*debug.BuildInfo, error) {
	if h.BuildInfo == nil {
		return buildinfo.Read(r)
	}

	return h.BuildInfo(r)
}

// Name is the host's name now: h.Hostname, or "" when the host gives none.
func (h Host) Name() string {
	if h.Hostname == nil {
		return ""
	}

	return h.Hostname()
}

// ID is the host's machine ID: h.MachineID, or "" when the host gives none.
func (h Host) ID() string {
	if h.MachineID == nil {
		return ""
	}

	return h.MachineID()
}

// Exec is what a provider needs of the agent's command runner. It is
// declared here, where providers use it, rather than taken from the agent's
// own package, so a behavior names no type it cannot import and a test can
// fake it.
type Exec interface {
	// RunCmd runs name with args as the agent's own user.
	RunCmd(
		ctx context.Context,
		name string,
		args []string,
	) (string, error)
	// RunReadCmd runs name with args as the agent's own user to read the
	// host, as gohai runs a command: stdout is the data and stderr is in the
	// error, with LC_ALL=C, a timeout and a limit on the output. gohai's
	// runner of the host is this.
	RunReadCmd(
		ctx context.Context,
		name string,
		args []string,
	) ([]byte, error)
	// RunPrivilegedCmd runs name with args as root, through the root broker
	// in the agent. A behavior declares each program it runs this way with
	// behavior.Root, and the broker runs only a declared shape.
	RunPrivilegedCmd(
		ctx context.Context,
		name string,
		args []string,
	) (string, error)
	// RunPrivilegedCmdWithStdin is RunPrivilegedCmd with stdin written to
	// the program's standard input: how a secret reaches a program, since
	// one in its arguments is visible to every user on the host.
	RunPrivilegedCmdWithStdin(
		ctx context.Context,
		name string,
		args []string,
		stdin string,
	) (string, error)
	// RunPrivilegedCmdFull is RunPrivilegedCmd with the standard output,
	// the standard error and the exit code apart, for a command whose
	// caller gets all three, such as docker exec. A command that exits
	// with a code other than 0 is not an error: err is a failure to run it.
	// stdin, when it is not empty, goes to the program's standard input, as
	// RunPrivilegedCmdWithStdin gives it.
	RunPrivilegedCmdFull(
		ctx context.Context,
		name string,
		args []string,
		stdin string,
	) (stdout string, stderr string, exitCode int, err error)
	// RunCmdFull runs name with args as the agent's own user, in cwd when it
	// is not empty, for at most timeout seconds, and returns its standard
	// output, standard error, exit code and duration apart. A program that
	// exits non-zero is a result, not an error.
	RunCmdFull(
		ctx context.Context,
		name string,
		args []string,
		cwd string,
		timeout int,
	) (*exec.CmdResult, error)
}

// Settings is h's settings as T, the struct the behavior passed to
// behavior.Config. Inside a provider builder the behavior's own variable
// cannot be named, so this is how a builder reads them.
func Settings[T any](
	h Host,
) T {
	v, _ := h.Settings.(T)

	return v
}

// Build builds b's provider for h's platform, with b's settings in the host
// its builder gets, after building the provider of each behavior b requires
// for the same host. It returns nil and no error when b declares no provider
// for the platform. The provider tests build theirs with it on a fake host.
// It is one build: the agent, which builds every behavior, uses a Builder,
// so that a behavior that several others require is built once.
func Build(
	b *behavior.Behavior,
	h Host,
) (any, error) {
	return NewBuilder(h).Build(b)
}

// Builder builds the providers of one host, each behavior once. A behavior
// that several others require, such as managedfile, gives each of them, and
// the agent, the same provider. Thus a lock or a cache that the provider
// keeps is shared by every job that reaches it. A Builder is not safe for
// concurrent use: the agent builds its providers at startup, one at a time.
type Builder struct {
	host  Host
	built map[string]built
}

// built is the result of one behavior's build.
type built struct {
	provider any
	err      error
}

// NewBuilder is a Builder for h.
func NewBuilder(
	h Host,
) *Builder {
	return &Builder{host: h, built: map[string]built{}}
}

// Build is Build of b on the Builder's host. A behavior that was built
// already gives the provider, or the error, of that build.
func (bd *Builder) Build(
	b *behavior.Behavior,
) (any, error) {
	if r, ok := bd.built[b.Name]; ok {
		return r.provider, r.err
	}

	required := make(map[string]any, len(b.Requires))
	for _, r := range b.Requires {
		p, err := bd.Build(r)
		if err != nil && !errors.Is(err, behavior.ErrUnsupported) {
			return nil, fmt.Errorf("%s requires %s: %w", b.Name, r.Name, err)
		}
		if p != nil {
			required[r.Name] = p
		}
	}

	h := bd.host
	h.Settings = b.CurrentSettings()
	h.Required = required
	if h.Root != nil {
		h.Exec = rootExec{Exec: h.Exec, root: h.Root, behavior: b.Name}
	}

	p, err := b.Provider(h.Platform, h)
	bd.built[b.Name] = built{provider: p, err: err}

	return p, err
}

// Objects reads the objects of the object store of the fleet.
type Objects interface {
	// Object is the content of the object name, and the content type that
	// its uploader gave it: raw, or template. An object that is not there
	// is an error that wraps behavior.ErrNotFound.
	Object(
		ctx context.Context,
		name string,
	) (content []byte, contentType types.ContentType, err error)
	// Open streams the content of the object name, with its size and its
	// content type. The reader fails at the end, in place of io.EOF, when
	// the content does not have the digest of the object. The caller
	// closes it. An object that is not there is an error that wraps
	// behavior.ErrNotFound.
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

// RootExec is exec with each command that runs as root sent to root,
// named with the behavior b, as the Exec of b in a host with Root has it.
// The rescue store of the agent runs the calls of netplan through it.
func RootExec(
	exec Exec,
	root Root,
	b string,
) Exec {
	return rootExec{Exec: exec, root: root, behavior: b}
}

// rootExec is the Exec of a behavior in a host with Root: it sends each
// command that runs as root to Root, named with the behavior, and runs each
// other command with Exec.
type rootExec struct {
	Exec
	root     Root
	behavior string
}

// RunPrivilegedCmd runs name with args through Root. Its output is the
// standard output and the standard error, and an exit code other than 0 is
// an error that holds them.
func (e rootExec) RunPrivilegedCmd(
	ctx context.Context,
	name string,
	args []string,
) (string, error) {
	return e.RunPrivilegedCmdWithStdin(ctx, name, args, "")
}

// RunPrivilegedCmdWithStdin is RunPrivilegedCmd with stdin.
func (e rootExec) RunPrivilegedCmdWithStdin(
	ctx context.Context,
	name string,
	args []string,
	stdin string,
) (string, error) {
	stdout, stderr, code, err := e.root.RunRoot(ctx, e.behavior, name, args, stdin)
	out := stdout + stderr
	if err != nil {
		return out, err
	}
	if code != 0 {
		return out, fmt.Errorf("command %s failed with exit code %d: %s", name, code,
			strings.TrimSpace(out))
	}

	return out, nil
}

// RunPrivilegedCmdFull runs name with args through Root.
func (e rootExec) RunPrivilegedCmdFull(
	ctx context.Context,
	name string,
	args []string,
	stdin string,
) (string, string, int, error) {
	return e.root.RunRoot(ctx, e.behavior, name, args, stdin)
}
