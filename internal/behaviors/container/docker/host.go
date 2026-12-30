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

package docker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	gohaidocker "github.com/osapi-io/gohai/pkg/gohai/collectors/docker"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// stateRunning is the state of a container that runs, as docker ps gives it.
const stateRunning = "running"

// cli reads the containers through gohai's docker collector, and changes
// them with the docker CLI. It is the same on each platform: docker answers
// the same way on each.
type cli struct {
	h   behavior.Host
	src source.Sources
	// enabled reports whether the enabled list of the root broker names
	// command: a create with a command or a bind mount, and an exec, need it.
	enabled func() bool
}

// newCLI is the provider on each platform.
func newCLI(
	h behavior.Host,
) (Provider, error) {
	return &cli{h: h, src: h.Sources(), enabled: h.RunsCommands}, nil
}

// containers are the containers of the host. The agent is in no group that
// reaches docker's socket, so it reads them as root through the read step
// containers. A host with no escalator, such as osapi agent start as a
// person's user, reads them through gohai itself. A host whose docker does not
// answer has no containers to read, which is skipped, not failed. A read in
// part, such as a docker inspect that fails, keeps the containers that docker
// ps gave: the error is behavior.Partial.
func (c *cli) containers(
	ctx context.Context,
) ([]Entry, error) {
	if c.h.Escalator == nil {
		info, err := collect(ctx, c.src)
		if info == nil {
			return nil, notAnswering(err)
		}

		return entries(info), behavior.Partial(err)
	}
	r, err := behavior.Escalate[ContainersResult](ctx, c.h, Name, "containers", ReadInput{})
	if err != nil {
		return nil, err
	}
	if !r.Answered {
		return nil, notAnswering(reason(r.Reason))
	}

	return r.Containers, behavior.Partial(reason(r.Reason))
}

// collect is what gohai reads of docker on src. A fact that gohai reads in
// part, with an error, is kept; nil is a docker that does not answer, with
// its error.
func collect(
	ctx context.Context,
	src source.Sources,
) (*gohaidocker.Info, error) {
	return gohaidocker.Key.Collect(ctx, src, nil)
}

// entries are the containers of info, as the reads show them.
func entries(
	info *gohaidocker.Info,
) []Entry {
	out := make([]Entry, 0, len(info.Containers))
	for _, g := range info.Containers {
		out = append(out, entry(g))
	}

	return out
}

// notAnswering is the error of a docker that does not answer: skipped.
func notAnswering(
	err error,
) error {
	return fmt.Errorf("docker does not answer on this host: %w",
		errors.Join(behavior.ErrUnsupported, err))
}

// reason is the error that the read step gave as text, or nil for none.
func reason(
	text string,
) error {
	if text == "" {
		return nil
	}

	return errors.New(text)
}

// List reads the containers, of state: running, stopped, or all when empty.
// A read in part lists the containers that it read, with its error, which
// is behavior.Partial: the agent compares no OOM kill on it.
func (c *cli) List(
	ctx context.Context,
	state types.ContainerState,
) ([]Entry, error) {
	all, err := c.containers(ctx)
	if _, failed := behavior.Split(err); failed != nil {
		return nil, failed
	}
	list := []Entry{}
	for _, g := range all {
		running := g.State == stateRunning
		if (state == stateRunning && !running) || (state == "stopped" && running) {
			continue
		}
		list = append(list, g)
	}
	slices.SortFunc(list, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })

	return list, err
}

// Get reads one container, by its name, its ID, or the start of its ID. A
// read in part has each name, ID and state that docker ps gave.
func (c *cli) Get(
	ctx context.Context,
	name string,
) (Entry, error) {
	all, err := c.containers(ctx)
	if _, err = behavior.Split(err); err != nil {
		return Entry{}, err
	}
	// An exact name or ID wins over the start of an ID: a container named
	// abc is abc, also when another container's ID starts with abc.
	for _, g := range all {
		if g.Name == name || g.ID == name {
			return g, nil
		}
	}
	var found []Entry
	for _, g := range all {
		if strings.HasPrefix(g.ID, name) {
			found = append(found, g)
		}
	}
	switch len(found) {
	case 0:
		return Entry{}, fmt.Errorf("container %q: %w", name, behavior.ErrNotFound)
	case 1:
		return found[0], nil
	default:
		return Entry{}, fmt.Errorf("container %q is the start of the ID of %d containers: "+
			"give more of the ID, or the name", name, len(found))
	}
}

// byName is the container of the name, and only of the name: create makes a
// container of its name, so another container's ID that starts with it is
// not that container.
func (c *cli) byName(
	ctx context.Context,
	name string,
) (Entry, error) {
	all, err := c.containers(ctx)
	if _, err = behavior.Split(err); err != nil {
		return Entry{}, err
	}
	for _, g := range all {
		if g.Name == name {
			return g, nil
		}
	}

	return Entry{}, fmt.Errorf("container %q: %w", name, behavior.ErrNotFound)
}

// Create makes the container, and starts it when in says so. A container of
// the name that the host has already is not made again.
func (c *cli) Create(
	ctx context.Context,
	in CreateInput,
) (Result, error) {
	// A command or a bind mount makes the container a way to run a command
	// on the host, so it is refused where commands are.
	if !c.enabled() && (len(in.Command) > 0 || len(in.Volumes) > 0) {
		return Result{}, behavior.ErrCommandDisabled
	}
	existing, err := c.byName(ctx, in.Name)
	switch {
	case err == nil:
		started := false
		if in.AutoStart && existing.State != stateRunning {
			if started, err = c.Start(ctx, in.Name); err != nil {
				return Result{}, err
			}
		}

		return Result{Name: in.Name, ID: existing.ID, Changed: started}, nil
	case !errors.Is(err, behavior.ErrNotFound):
		return Result{}, err
	}

	// The values of the environment go on docker's standard input, not in
	// its arguments, which each user of the host can read.
	file, err := envFile(in.Env)
	if err != nil {
		return Result{}, err
	}
	step := CreateStepInput{
		Name: in.Name, Image: in.Image, HostName: in.HostName, DNS: in.DNS,
		Ports: in.Ports, Volumes: in.Volumes, Command: in.Command, Env: file,
	}
	dockerLimits(&step, in.Limits)
	made, err := behavior.Escalate[CreateStepResult](ctx, c.h, Name, "create", step)
	if err != nil {
		return Result{}, err
	}
	if in.AutoStart {
		if _, err := c.h.Exec.RunPrivilegedCmd(
			ctx,
			"docker",
			[]string{"start", in.Name},
		); err != nil {
			return Result{}, fmt.Errorf("docker start %s: %w", in.Name, err)
		}
	}

	return Result{Name: in.Name, ID: made.ID, Changed: true, Limits: in.Limits}, nil
}

// dockerLimits sets the values of the flags of docker create in step that
// set l: --memory, --memory-reservation, --cpus, --cpu-shares, --pids-limit
// and --blkio-weight. docker takes a weight of the CPU as CPU shares and of
// the disks as a blkio weight, of cgroup v1, so each weight converts as
// systemd converts it there: 100 is 1024 shares, and 500 of blkio, from 10
// to 1000.
func dockerLimits(
	step *CreateStepInput,
	l types.Limits,
) {
	count := func(n int) string {
		if n <= 0 {
			return ""
		}

		return strconv.Itoa(n)
	}
	step.Memory = l.Memory
	step.MemoryReservation = l.MemoryReservation
	step.CPUs = l.CPUs
	if l.CPUWeight > 0 {
		step.CPUShares = count(max(2, l.CPUWeight*1024/100))
	}
	step.PidsLimit = count(l.Tasks)
	if l.IOWeight > 0 {
		step.BlkioWeight = count(min(1000, max(10, l.IOWeight*5)))
	}
}

// limits are the limits of a container that gohai read from its HostConfig,
// in the units that a create takes: the inverse of dockerLimits.
func limits(
	r *gohaidocker.Resources,
) types.Limits {
	if r == nil {
		return types.Limits{}
	}
	l := types.Limits{
		Memory:            size(r.Memory),
		MemoryReservation: size(r.MemoryReservation),
		Tasks:             int(r.PidsLimit),
		IOWeight:          (r.BlkioWeight + 2) / 5,
	}
	if r.NanoCPUs > 0 {
		l.CPUs = strconv.FormatFloat(float64(r.NanoCPUs)/1e9, 'f', -1, 64)
	}
	if r.CPUShares > 0 {
		l.CPUWeight = int((r.CPUShares*100 + 512) / 1024)
	}

	return l
}

// size is n bytes as a size of a limit, with the largest of K, M, G and T
// that divides it, such as 512M, or "" for 0.
func size(
	n int64,
) string {
	if n <= 0 {
		return ""
	}
	unit := ""
	for _, u := range []string{"K", "M", "G", "T"} {
		if n%1024 != 0 {
			break
		}
		n /= 1024
		unit = u
	}

	return strconv.FormatInt(n, 10) + unit
}

// Delete removes the container, also one that runs, as docker rm -f does.
// One that the host does not have does not change it.
func (c *cli) Delete(
	ctx context.Context,
	name string,
) (bool, error) {
	if _, err := c.Get(ctx, name); errors.Is(err, behavior.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if out, err := c.h.Exec.RunPrivilegedCmd(
		ctx,
		"docker",
		[]string{"rm", "-f", name},
	); err != nil {
		return false, fmt.Errorf("docker rm %s: %w: %s", name, err, strings.TrimSpace(out))
	}

	return true, nil
}

// Start starts the container. One that runs already does not change.
func (c *cli) Start(
	ctx context.Context,
	name string,
) (bool, error) {
	e, err := c.Get(ctx, name)
	if err != nil {
		return false, err
	}
	if e.State == stateRunning {
		return false, nil
	}
	if out, err := c.h.Exec.RunPrivilegedCmd(ctx, "docker", []string{"start", name}); err != nil {
		return false, fmt.Errorf("docker start %s: %w: %s", name, err, strings.TrimSpace(out))
	}

	return true, nil
}

// Stop stops the container, waiting timeout seconds before docker kills
// it, or docker's default when 0. One that does not run does not change.
func (c *cli) Stop(
	ctx context.Context,
	name string,
	timeout int,
) (bool, error) {
	e, err := c.Get(ctx, name)
	if err != nil {
		return false, err
	}
	if e.State != stateRunning {
		return false, nil
	}
	args := []string{"stop"}
	if timeout > 0 {
		args = append(args, "-t", strconv.Itoa(timeout))
	}
	if out, err := c.h.Exec.RunPrivilegedCmd(ctx, "docker", append(args, name)); err != nil {
		return false, fmt.Errorf("docker stop %s: %w: %s", name, err, strings.TrimSpace(out))
	}

	return true, nil
}

// Exec runs the command in the container, and gives what it wrote and its
// exit code. A command that fails is an answer, not an error.
func (c *cli) Exec(
	ctx context.Context,
	in ExecInput,
) (ExecResult, error) {
	if !c.enabled() {
		return ExecResult{}, behavior.ErrCommandDisabled
	}
	// The values of the environment go on docker's standard input, not in
	// its arguments, which each user of the host can read.
	file, err := envFile(in.Env)
	if err != nil {
		return ExecResult{}, err
	}
	ran, err := behavior.Escalate[ExecStepResult](ctx, c.h, Name, "exec", ExecStepInput{
		Name: in.Name, WorkingDir: in.WorkingDir, Command: in.Command, Env: file,
	})
	if err != nil {
		return ExecResult{}, err
	}

	return ExecResult{
		Stdout:   ran.Stdout,
		Stderr:   ran.Stderr,
		ExitCode: ran.ExitCode,
		Changed:  true,
	}, nil
}

// envFile is env as docker's --env-file reads it: one KEY=value a line,
// by name.
func envFile(
	env map[string]secret.Value,
) (string, error) {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(env)) {
		// docker reads one KEY=value on each line: a key with = or a line
		// end, or a value with a line end, would make lines of its own.
		if !envKey.MatchString(k) {
			return "", fmt.Errorf("environment variable %q: a name is letters, digits "+
				"and _, and does not start with a digit", k)
		}
		v := env[k].Reveal()
		if strings.ContainsAny(v, "\r\n") {
			return "", fmt.Errorf("environment variable %q: a value has no line end", k)
		}
		b.WriteString(k + "=" + v + "\n")
	}

	return b.String(), nil
}

// envKey is the name of an environment variable that docker's env file
// takes as one.
var envKey = pattern.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

// entry is a container as list and get answer it.
func entry(
	g gohaidocker.Container,
) Entry {
	e := Entry{
		ID: g.ID, Name: g.Name, Image: g.Image, State: g.State, Summary: g.Status,
		Created: g.Created, Health: g.Health, EnvNames: g.EnvNames,
		Limits: limits(g.Resources), OOMKilled: g.OOMKilled,
	}
	for _, p := range g.Ports {
		if p.HostPort == "" {
			e.Ports = append(e.Ports, p.ContainerPort)

			continue
		}
		e.Ports = append(e.Ports, p.HostIP+":"+p.HostPort+"->"+p.ContainerPort)
	}
	for _, m := range g.Mounts {
		s := m.Source + ":" + m.Destination
		if m.ReadOnly {
			s += ":ro"
		}
		e.Mounts = append(e.Mounts, s)
	}
	for _, n := range g.Networks {
		e.Networks = append(e.Networks, n.Name+" "+n.IPAddress+" via "+n.Gateway)
	}

	return e
}
