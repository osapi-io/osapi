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

package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/memory"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of the install.
const tracerName = "osapi-install"

// sliceFile is the unit file of the slice name, with the lines of its
// [Slice] section.
func sliceFile(
	name string,
	description string,
	lines []string,
) fileItem {
	return fileItem{
		path: filepath.Join(initsys.SystemdDir, name), mode: "0644",
		body:  initsys.SystemdSlice(description, header, lines),
		owner: superuser, group: superuser,
	}
}

// componentSlice is osapi.slice, where each component runs. It has no limit:
// each component has the limits of its own unit.
var componentSlice = sliceFile(initsys.Slice, "osapi components", nil)

// workSlice is osapi-work.slice, where the root broker and each call and
// step that it runs are, with the limits of d, agent.broker.resources.systemd.
func workSlice(
	d initsys.Directives,
) fileItem {
	return sliceFile(initsys.WorkSlice, "osapi calls and steps of the root broker", d.Lines())
}

// limitFiles are the files where the install writes the limits of the unit of
// each component as it read them back, which the heartbeat of the component
// reads.
var limitFiles = map[Part]string{
	NATS: initsys.NATSLimits, Controller: initsys.ControllerLimits, Agent: initsys.AgentLimits,
}

// resourceKeys are the keys of the map of resources of each component.
var resourceKeys = map[Part]string{
	NATS: "nats.resources.systemd", Controller: "controller.resources.systemd",
	Agent: "agent.resources.systemd",
}

// brokerKey is the key of the map of osapi-work.slice.
const brokerKey = "agent.broker.resources.systemd"

// limitFacts are the facts of the host that a limit needs: the bytes of its
// memory, for a percent of it, and its cgroup version and controllers.
type limitFacts struct {
	memory      uint64
	version     string
	controllers []string
	// systemd is the version of systemd, which tells whether the units log
	// into the namespace of osapi.
	systemd int
}

// hostFacts reads the facts of a limit with gohai, through src. A test
// replaces it.
var hostFacts = func(
	ctx context.Context,
	src source.Sources,
) (limitFacts, error) {
	m, err := memory.Key.Collect(ctx, src, nil)
	if err != nil || m == nil {
		return limitFacts{}, errors.Join(errors.New("read the memory of the host"), err)
	}
	cg, err := cgroup.Key.Collect(ctx, src, nil)
	if err != nil || cg == nil {
		return limitFacts{}, errors.Join(errors.New("read the cgroups of the host"), err)
	}

	return limitFacts{
		memory: m.Total, version: cg.Version, controllers: cg.Controllers,
		systemd: cg.SystemdVersion,
	}, nil
}

// facts are the facts of a limit, read one time in a run.
func (r *run) facts(
	ctx context.Context,
) (limitFacts, error) {
	if r.hostFacts == nil {
		f, err := hostFacts(ctx, r.l.src)
		r.hostFacts = &factsRead{facts: f, err: err}
	}

	return r.hostFacts.facts, r.hostFacts.err
}

// factsRead is the read of the facts of a limit in a run, and its error.
type factsRead struct {
	facts limitFacts
	err   error
}

// limitSet are the limits of the unit of a component in a run: the resources
// of its config, the map of osapi-work.slice for the agent, the lines of its
// unit, and the slices that the install writes with it.
type limitSet struct {
	// conf is the config that the component runs with.
	conf   config.Config
	res    config.Resources
	broker initsys.Directives
	lines  []string
	slices []fileItem
}

// limitsOf are the limits of component c, from cfg, the config that it runs
// with, and the namespace of the journal of osapi. A map that breaks a rule
// fails the install, as a start refuses it: the host keeps its units.
// GOMEMLIMIT is gomemlimit_percent of MemoryHigh in bytes, when the map sets
// MemoryHigh; a percent of the memory needs the memory of the host.
func (r *run) limitsOf(
	ctx context.Context,
	c Part,
	cfg fileItem,
) (limitSet, error) {
	conf, err := config.Decode(r.l.running(cfg))
	if err != nil {
		return limitSet{}, fmt.Errorf("parse %s: %w", cfg.path, err)
	}
	ls := limitSet{conf: conf, res: map[Part]config.Resources{
		NATS: conf.NATS.Resources, Controller: conf.Controller.Resources, Agent: conf.Agent.Resources,
	}[c], slices: []fileItem{componentSlice}}
	if p := ls.res.Systemd.Problem(); p != "" {
		return limitSet{}, fmt.Errorf("%s of %s: %s", resourceKeys[c], cfg.path, p)
	}
	ls.lines = append([]string{initsys.SliceLine}, ls.res.Systemd.Lines()...)
	if c == Agent {
		ls.broker = conf.Agent.Broker.Resources.Systemd
		if p := ls.broker.Problem(); p != "" {
			return limitSet{}, fmt.Errorf("%s of %s: %s", brokerKey, cfg.path, p)
		}
		ls.slices = append(ls.slices, workSlice(ls.broker))
	}
	// The component logs into the namespace of osapi on a systemd that has
	// it. A host whose facts do not read gets no namespace.
	f, err := r.facts(ctx)
	if err == nil && f.systemd >= initsys.NamespaceSystemd {
		ls.lines = append(ls.lines, initsys.NamespaceLine)
	}
	if _, ok := ls.res.Systemd.MemoryHigh(0); !ok || ls.res.GOMEMLimitPercent == 0 {
		return ls, nil
	}
	high, _ := ls.res.Systemd.MemoryHigh(f.memory)
	if high == 0 && err != nil {
		return limitSet{}, fmt.Errorf("GOMEMLIMIT of %s: %w", Unit(c), err)
	}
	if high > 0 {
		pct := uint64(ls.res.GOMEMLimitPercent)
		// The percent of each 100 bytes, then of the rest: no overflow.
		ls.lines = append(ls.lines, fmt.Sprintf("Environment=GOMEMLIMIT=%d",
			high/100*pct+high%100*pct/100))
	}

	return ls, nil
}

// running is the config that the component of f runs with: the file of the
// host for a config that the install keeps, or the body of f.
func (l *linux) running(
	f fileItem,
) []byte {
	if f.config {
		if data, err := l.fs.ReadFile(f.path); err == nil {
			return data
		}
	}

	return f.body
}

// verify runs systemd-analyze verify on each unit of units, the templates
// too, and each slice of ls, in a temporary directory, before the install
// writes them. A unit that systemd refuses fails the install, and the host
// keeps the units that it has. A socket needs the template of its service:
// without it, systemd refuses the socket on a host that has no template yet.
func (r *run) verify(
	ctx context.Context,
	units []unit,
	ls limitSet,
) (err error) {
	files := slices.Clone(ls.slices)
	for _, u := range units {
		files = append(files, fileItem{path: initsys.SystemdPath("osapi-" + u.name), body: u.body})
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, filepath.Base(f.path))
	}
	ctx, span := opspan.Start(ctx, tracerName, "install.verify",
		attribute.StringSlice("osapi.install.units", names))
	defer func() { err = opspan.End(span, err) }()
	// The guard of a step makes no temp directory, so each unit is in the
	// state of osapi, which systemd does not read, until the verify ends.
	args := []string{"verify"}
	for _, f := range files {
		path := filepath.Join(StateDir, filepath.Base(f.path))
		if err := atomicfile.Write(ctx, r.l.fs, path, f.body, 0o600); err != nil {
			return fmt.Errorf("verify the units: %w", err)
		}
		//nolint:errcheck // a copy that stays is no error of the install
		defer func() { _ = atomicfile.Remove(ctx, r.l.fs, path) }()
		args = append(args, path)
	}
	if out, err := r.l.exec.RunCmd(ctx, "systemd-analyze", args); err != nil {
		return fmt.Errorf("systemd-analyze verify refuses the units %s: %w: %s",
			strings.Join(names, ", "), err, strings.TrimSpace(out))
	}

	return nil
}

// readback reads each directive of the units of the run back with systemctl
// show, after the restart, and writes the limits of each component in
// limitFiles, where its heartbeat reads them. A directive that systemd does
// not apply as set has why in Differs: a value that systemctl show reads
// differently, or no controller for it on the host.
func (r *run) readback(
	ctx context.Context,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "install.readback")
	differ := 0
	for _, c := range []Part{NATS, Controller, Agent} {
		ls, ok := r.limits[c]
		if !ok {
			continue
		}
		read := r.show(ctx, Unit(c), ls.res.Systemd)
		if c == Agent {
			read = append(read, r.show(ctx, initsys.WorkSlice, ls.broker)...)
		}
		//nolint:errcheck // a list of texts marshals with no error
		data, _ := json.Marshal(read)
		if err := atomicfile.Write(ctx, r.l.fs, limitFiles[c], data, 0o644); err != nil {
			return opspan.End(span, fmt.Errorf("write %s: %w", limitFiles[c], err))
		}
		for _, l := range read {
			if l.Differs != "" {
				differ++
			}
		}
		r.result.Limits = append(r.result.Limits, read...)
	}
	span.SetAttributes(attribute.Int("osapi.install.limits", len(r.result.Limits)),
		attribute.Int("osapi.install.limits_differ", differ))

	return opspan.End(span, nil)
}

// show reads each directive of d back on unit with systemctl show.
func (r *run) show(
	ctx context.Context,
	unit string,
	d initsys.Directives,
) []Limit {
	backs := d.Readbacks()
	if len(backs) == 0 {
		return []Limit{}
	}
	props := make([]string, 0, len(backs))
	for _, b := range backs {
		props = append(props, b.Property)
	}
	out, showErr := r.l.exec.RunReadCmd(ctx, "systemctl",
		[]string{"show", unit, "--property=" + strings.Join(props, ",")})
	got := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			got[k] = v
		}
	}
	f, factsErr := r.facts(ctx)
	limits := make([]Limit, 0, len(backs))
	for _, b := range backs {
		l := Limit{Unit: unit, Directive: b.Directive, Set: b.Set, Read: got[b.Property]}
		ctrl := initsys.Controller(b.Controller, f.version)
		switch {
		case showErr != nil:
			l.Differs = "systemctl show failed: " + showErr.Error()
		case factsErr == nil && ctrl != "" && !slices.Contains(f.controllers, ctrl):
			l.Differs = "the host has no " + ctrl + " controller"
		default:
			l.Differs = b.Differs(l.Read, f.memory)
		}
		limits = append(limits, l)
	}

	return limits
}
