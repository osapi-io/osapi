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

package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// initsys.SystemdDir is where systemd reads the units of the administrator, and prefix
// starts the name of each unit that osapi deploys. A service that osapi did
// not deploy has no unit file with the prefix, so osapi writes and acts on
// its own services only.
const prefix = "osapi-"

// unitName is the unit of the service name, as systemctl names it:
// osapi-app.service for app, osapi-app.socket for app.socket, and
// osapi-app.timer for app.timer.
func unitName(
	name string,
) string {
	base, kind := split(name)

	return prefix + base + "." + kind
}

// unitPath is the unit file of the service name.
func unitPath(
	name string,
) string {
	return filepath.Join(initsys.SystemdDir, unitName(name))
}

// key is the name of a unit of the host that osapi deployed, as the writes
// take it: app for osapi-app.service, app.socket for osapi-app.socket, and
// app.timer for osapi-app.timer.
func key(
	name string,
	kind string,
) string {
	if kind == kindSocket || kind == kindTimer {
		return name + "." + kind
	}

	return name
}

// Name is the name of this behavior, the behavior of a unit whose record
// has no MetaBehavior.
const Name = "service"

// The kinds of a unit.
const (
	kindService = "service"
	kindSocket  = "socket"
	kindTimer   = "timer"
)

// The states of a unit that does not run. auto-restart is a service whose
// process ended, which systemd starts again after RestartSec=.
const (
	stateDead        = "dead"
	stateFailed      = "failed"
	stateAutoRestart = "auto-restart"
)

// pollEvery is how often a start or a restart reads the state of the
// service while it watches it. systemd shows a service failed when its
// process fails with no Restart=, or when StartLimitBurst stops its
// restarts. With Restart=, systemd shows auto-restart after each exit only
// for RestartSec= (100 ms by default), so a read each 250 ms can miss one
// exit. The units of install have RestartSec=5, which no read misses.
const pollEvery = 250 * time.Millisecond

// The actions on a unit, as systemctl takes them.
const (
	actStart   = "start"
	actStop    = "stop"
	actRestart = "restart"
	actEnable  = "enable"
	actDisable = "disable"
)

// MetaBehavior is the key of a unit's record that names the behavior that
// deployed the unit, such as schedule. A record with no key is service's.
const MetaBehavior = "behavior"

// behaviorOf is the behavior that deployed the unit of rec.
func behaviorOf(
	rec managedfile.Record,
) string {
	if b := rec.Metadata[MetaBehavior]; b != "" {
		return b
	}

	return Name
}

// errNotManaged is a unit that a different behavior deployed through
// service, such as the timer of a schedule.
func errNotManaged(
	name string,
	owner string,
) error {
	return fmt.Errorf("service %q is a unit of %s: %w", name, owner, behavior.ErrNotManaged)
}

// linux reads through gohai, gets each unit file from the object store with
// object, writes it with managedfile, and runs systemctl.
type linux struct {
	*reader
	objects object.Provider
	files   managedfile.Provider
	exec    behavior.Exec
	fs      avfs.VFS
	// owner is the behavior that deploys and acts through this provider,
	// and meta is the metadata that its deploys record. A provider of
	// newLinux is service's, with no meta.
	owner string
	meta  map[string]string
	// settle is how long a start or a restart watches the service, and
	// lines is how many lines of its journal the error of a service that
	// did not stay up has (Settings).
	settle time.Duration
	lines  int
	// after is the timer of the host, which the settle waits on.
	after func(d time.Duration) <-chan time.Time
}

// For is p for the behavior owner, which deploys units through service,
// such as schedule: each unit that it deploys records owner and meta, and
// it writes and acts on the units of owner only. A provider that reads only,
// as in a container, is p.
func For(
	p Provider,
	owner string,
	meta map[string]string,
) Provider {
	d, ok := p.(*linux)
	if !ok {
		return p
	}
	c := *d
	c.owner, c.meta = owner, meta

	return &c
}

// self is the behavior of d: owner, or service.
func (d *linux) self() string {
	if d.owner != "" {
		return d.owner
	}

	return Name
}

// newLinux is the writer, and on an agent in a container, where osapi does
// not manage the services of the host, the reader.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	if h.Container {
		return newReader(h)
	}
	// An agent with no file state cannot record a unit, so it reads the
	// services and refuses each write, as in a container.
	files := behavior.Require[managedfile.Provider](h, managedfile.Behavior)
	if files == nil {
		return newReader(h)
	}
	cfg := behavior.Settings[Settings](h)
	// A host with no settings, as a test build, waits for nothing.
	var settle time.Duration
	if cfg.Settle != "" {
		var err error
		if settle, err = time.ParseDuration(cfg.Settle); err != nil {
			return nil, fmt.Errorf("the settle of the settings: %w", err)
		}
	}

	return &linux{
		reader:  &reader{src: h.Sources()},
		objects: behavior.Require[object.Provider](h, object.Behavior),
		files:   managedfile.Through(files, h, Name),
		exec:    h.Exec,
		fs:      h.FS,
		settle:  settle,
		lines:   cfg.JournalLines,
		after:   h.Wait,
	}, nil
}

// Services is each service of the host. A unit that osapi deployed reads by
// the name it was deployed with, as its writes and actions take it, not by
// the unit's name: app, not osapi-app. Its Managed is true.
func (d *linux) Services(
	ctx context.Context,
) ([]Entry, error) {
	list, err := d.reader.Services(ctx)
	for i, s := range list {
		name, ok := strings.CutPrefix(s.Name, prefix)
		if !ok {
			continue
		}
		rec, deployed, oerr := d.record(ctx, unitPath(key(name, s.Kind)))
		if oerr != nil {
			return nil, oerr
		}
		if deployed {
			list[i].Name, list[i].Behavior = name, behaviorOf(rec)
			list[i].Managed = list[i].Behavior == d.self()
			list[i].Limits = d.limits(unitPath(key(name, s.Kind)))
		}
	}

	return list, err
}

// Service is one service, by the name that its writes take. A service that
// osapi deployed is found by that name, or by the unit's name with the
// prefix, and it wins over a unit of the host with the same name, as the
// writes act on it. Any other name is the unit's own.
func (d *linux) Service(
	ctx context.Context,
	name string,
) (Entry, error) {
	base, kind := split(name)
	bare := key(strings.TrimPrefix(base, prefix), kind)
	rec, deployed, err := d.record(ctx, unitPath(bare))
	if err != nil {
		return Entry{}, err
	}
	if !deployed {
		return d.reader.Service(ctx, name)
	}
	s, err := d.reader.Service(ctx, prefix+bare)
	if err != nil {
		return Entry{}, err
	}
	s.Name, s.Behavior = strings.TrimPrefix(base, prefix), behaviorOf(rec)
	s.Managed = s.Behavior == d.self()
	s.Limits = d.limits(unitPath(bare))

	return s, nil
}

// limits are the resource limits that the unit file at path gives. A file
// that the agent cannot read gives none: the read of the service does not
// fail for its limits.
func (d *linux) limits(
	path string,
) types.Limits {
	data, err := d.fs.ReadFile(path)
	if err != nil {
		return types.Limits{}
	}

	return types.SystemdLimits(string(data))
}

// Deploy writes the object of u, or its content, as the unit file, and
// reloads systemd when the file changed. When the reload fails, the unit
// file stays with its record marked, so a retry with the same input
// reloads. An update of a service that osapi did not deploy is not found.
func (d *linux) Deploy(
	ctx context.Context,
	u Unit,
	create bool,
) (bool, error) {
	path := unitPath(u.Name)
	owned, err := d.owned(ctx, u.Name, path)
	if err != nil {
		return false, err
	}
	if !owned && !create {
		return false, fmt.Errorf("service %q: %w", u.Name, behavior.ErrNotFound)
	}
	if _, statErr := d.fs.Stat(path); statErr == nil && !owned {
		return false, fmt.Errorf("%s is on the host and osapi did not deploy it", path)
	}
	in := managedfile.UpdateInput{Path: path, Content: u.Content, Mode: "0644"}
	if d.owner != "" {
		in.Metadata = map[string]string{MetaBehavior: d.owner}
		for k, v := range d.meta {
			in.Metadata[k] = v
		}
	}
	// Content in the input reads no object, so a host with no object store,
	// such as one that osapi install sets up, deploys it.
	if u.Content == "" {
		if d.objects == nil {
			return false, errNoObjects
		}
		obj, err := behavior.Call(ctx, object.Behavior, object.Get, d.objects,
			object.GetInput{Name: u.Object})
		if err != nil {
			return false, err
		}
		// The rule no_osapi_slice checks the content of a request; an object
		// comes from the store, so the agent checks it here.
		if slice := initsys.OsapiSlice(obj.Content); slice != "" {
			return false, fmt.Errorf("the object %s names Slice=%s: a unit that osapi deploys "+
				"runs outside the slices of osapi (no_osapi_slice): %w",
				u.Object, slice, behavior.ErrInvalid)
		}
		in.Content, in.ObjectSHA256, in.Object = obj.Content, obj.SHA256, u.Object
		if in.Metadata == nil {
			in.Metadata = map[string]string{}
		}
		in.Metadata["object"] = u.Object
	}
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files, in)
	if err != nil || !result.Changed {
		return false, err
	}
	if err := d.run(ctx, initsys.SystemdReload()); err != nil {
		// The unit file stays as it was asked, and its record is marked: a
		// retry with the same input then changes and reloads again.
		if _, markErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
			managedfile.MarkUnapplied(in)); markErr != nil {
			return false, errors.Join(err, markErr)
		}

		return false, err
	}

	return true, nil
}

// Remove stops and disables the service, drops its unit file and reloads
// systemd. A service with no unit file is unchanged, and a record of a unit
// file that is not on the host is dropped. When the reload fails,
// the unit file is put back with its record marked, so a retry removes it
// and reloads again.
func (d *linux) Remove(
	ctx context.Context,
	name string,
) (bool, error) {
	path := unitPath(name)
	rec, owned, err := d.record(ctx, path)
	if err != nil || !owned {
		return false, err
	}
	if b := behaviorOf(rec); b != d.self() {
		return false, errNotManaged(name, b)
	}
	if _, err := d.fs.Stat(path); errors.Is(err, fs.ErrNotExist) {
		// A record of a unit file that is not on the host, such as the
		// record that a VM built again with the same name keeps, is
		// dropped. systemctl fails on a unit file that is not there.
		_, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
			managedfile.DeleteInput{Path: path})

		return false, err
	}
	if err := d.stop(ctx, unitName(name)); err != nil {
		return false, err
	}
	previous, readErr := d.fs.ReadFile(path)
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: path}); err != nil {
		return false, err
	}
	if err := d.run(ctx, initsys.SystemdReload()); err != nil {
		if readErr != nil {
			return false, err
		}
		// The unit file is put back with its record marked, so a retry
		// removes it and reloads again.
		if _, markErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
			managedfile.MarkUnapplied(managedfile.UpdateInput{
				Path:         path,
				Content:      string(previous),
				Mode:         "0644",
				Metadata:     rec.Metadata,
				Object:       rec.Metadata["object"],
				ObjectSHA256: rec.ObjectSHA256,
			})); markErr != nil {
			return false, errors.Join(err, markErr)
		}

		return false, fmt.Errorf("%w, so %s was put back", err, path)
	}

	return true, nil
}

// stop disables unit and stops it before a remove takes its file. A unit
// that is enabled or that runs keeps its file and its links when this
// fails. A unit with no link that does not run has nothing to disable or
// stop, so no disable runs: on a unit that systemd cannot load, such as one
// with a bad line, systemctl disable fails.
//
// A template, such as osapi-app@.service, runs only as its instances.
// systemctl disable --now of a template fails on the stop of the template
// up to systemd 253 (systemd#15620), and stops no instance. So a template
// with a link is disabled with no stop, and each instance that runs is
// stopped by its name. A read of the instances that fails is the error.
func (d *linux) stop(
	ctx context.Context,
	unit string,
) error {
	base, kind := split(unit)
	if !strings.HasSuffix(base, "@") {
		if !d.enabled(unit) && !d.running(ctx, unit) {
			return nil
		}

		return d.run(ctx, initsys.SystemdDisable(unit)[0])
	}
	if d.enabled(unit) {
		if err := d.run(ctx, initsys.SystemdAct(actDisable, unit)); err != nil {
			return err
		}
	}
	list, err := d.reader.Services(ctx)
	if err != nil && len(list) == 0 {
		return err
	}
	for _, s := range list {
		if s.Kind == kind && strings.HasPrefix(s.Name, base) && s.Name != base &&
			s.State != stateDead && s.State != stateFailed {
			if err := d.run(ctx, initsys.SystemdAct(actStop, s.Name+"."+kind)); err != nil {
				return err
			}
		}
	}

	return nil
}

// Act runs action on the service, unless the service is already where the
// action puts it. It reports changed when systemd says the service moved: an
// enable of a unit with no [Install] section, which systemd calls static,
// runs and changes nothing. restart always changes. A start or a restart of
// a service, not of a socket or a timer, watches it for the settle time:
// a service that fails in that time fails the action.
func (d *linux) Act(
	ctx context.Context,
	action string,
	name string,
) (bool, error) {
	if owned, err := d.owned(ctx, name, unitPath(name)); err != nil || !owned {
		if err == nil {
			err = fmt.Errorf("service %q: %w", name, behavior.ErrNotFound)
		}

		return false, err
	}
	unit := unitName(name)
	if done(action, d.state(ctx, unit)) {
		return false, nil
	}
	if err := d.run(ctx, initsys.SystemdAct(action, unit)); err != nil {
		return false, err
	}
	if _, kind := split(name); kind == kindService && (action == actStart || action == actRestart) {
		if err := d.settled(ctx, unit); err != nil {
			return false, err
		}
	}

	return action == actRestart || done(action, d.state(ctx, unit)), nil
}

// settled watches unit for the settle time after a start or a restart. A
// service whose process failed, which systemd shows as failed or as
// auto-restart, is an error with its state and the newest lines of its
// journal. A service whose process ended with success, such as a oneshot
// service, is dead, and passes.
func (d *linux) settled(
	ctx context.Context,
	unit string,
) error {
	for waited := time.Duration(0); waited < d.settle; waited += pollEvery {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.after(min(pollEvery, d.settle-waited)):
		}
		if s := d.state(ctx, unit); s.State == stateFailed || s.State == stateAutoRestart {
			return d.died(ctx, unit, s.State)
		}
	}

	return nil
}

// died is the error of unit, which did not stay up: its state, and the
// newest lines of its journal, the oldest of them first. A component of
// osapi logs into the namespace of osapi, so the read has that namespace
// for a unit of osapi. A journal that cannot be read, and a namespace that
// cannot be read, are in the error too.
func (d *linux) died(
	ctx context.Context,
	unit string,
	state string,
) error {
	err := fmt.Errorf("%s did not stay up: it is %s", unit, state)
	var args []string
	var nsErr error
	if strings.HasPrefix(unit, prefix) {
		args, nsErr = initsys.JournalNamespace(ctx, d.src)
	}
	out, logErr := d.exec.RunCmd(ctx, "journalctl",
		append(args, "--unit="+unit, "--output=cat", "-n", strconv.Itoa(d.lines)))
	if logErr != nil {
		return errors.Join(fmt.Errorf("%w, and its journal: %w", err, logErr), nsErr)
	}

	return errors.Join(
		fmt.Errorf("%w; the newest lines of its journal:\n%s", err, strings.TrimSpace(out)),
		nsErr,
	)
}

// done reports whether the service s is where action puts it. restart is
// never done.
func done(
	action string,
	s Entry,
) bool {
	active := s.State != stateDead && s.State != stateFailed

	return map[string]bool{
		actStart:   active,
		actStop:    !active,
		actEnable:  s.Enabled,
		actDisable: !s.Enabled,
	}[action]
}

// owned reports whether osapi deployed the unit file path: managedfile has a
// record of it, and has not dropped it. A unit file with the prefix that
// osapi did not write, such as the agent's own osapi-agent.service, is not
// osapi's to change.
//
// A unit that a different behavior deployed, such as the timer of a
// schedule for service, is refused with ErrNotManaged.
func (d *linux) owned(
	ctx context.Context,
	name string,
	path string,
) (bool, error) {
	rec, owned, err := d.record(ctx, path)
	if err == nil && owned {
		if b := behaviorOf(rec); b != d.self() {
			return false, errNotManaged(name, b)
		}
	}

	return owned, err
}

// record is the record of the unit file path, and whether osapi deployed it,
// as owned says.
func (d *linux) record(
	ctx context.Context,
	path string,
) (managedfile.Record, bool, error) {
	st, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Status, d.files,
		managedfile.GetInput{Path: path})
	if err != nil {
		return managedfile.Record{}, false, err
	}

	return st.Record, st.Deployed, nil
}

// enabled is whether unit has a link that systemctl enable makes: a link
// in a .wants, .requires or .upholds directory of the units of the
// administrator, by its name or, for an instance of a template, by its
// target, or an Alias= link beside its file. A directory or a link that
// cannot be read counts as a link, so that a remove does not take the file
// of an enabled unit.
func (d *linux) enabled(
	unit string,
) bool {
	entries, err := d.fs.ReadDir(initsys.SystemdDir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		n := e.Name()
		if e.Type()&fs.ModeSymlink != 0 {
			if d.linksTo(d.fs.Join(initsys.SystemdDir, n), unit) {
				return true
			}

			continue
		}
		if !e.IsDir() || !strings.HasSuffix(n, ".wants") &&
			!strings.HasSuffix(n, ".requires") && !strings.HasSuffix(n, ".upholds") {
			continue
		}
		links, err := d.fs.ReadDir(d.fs.Join(initsys.SystemdDir, n))
		if err != nil {
			return true
		}
		for _, l := range links {
			if l.Name() == unit || l.Type()&fs.ModeSymlink != 0 &&
				d.linksTo(d.fs.Join(initsys.SystemdDir, n, l.Name()), unit) {
				return true
			}
		}
	}

	return false
}

// linksTo is whether the link at path points to the file of unit, or
// cannot be read.
func (d *linux) linksTo(
	path string,
	unit string,
) bool {
	to, err := d.fs.Readlink(path)

	return err != nil || filepath.Base(to) == unit
}

// running is whether systemd reports unit as active. A unit that systemd
// does not list, such as one that it cannot load, does not run. A read that
// fails counts as running, so that a remove does not take the file of a
// unit that may still run.
func (d *linux) running(
	ctx context.Context,
	unit string,
) bool {
	s, err := d.reader.Service(ctx, unit)
	if errors.Is(err, behavior.ErrNotFound) {
		return false
	}
	if err != nil && s.Name == "" {
		return true
	}

	return s.State != stateDead && s.State != stateFailed
}

// run runs argv, a command of initsys, as root.
func (d *linux) run(
	ctx context.Context,
	argv []string,
) error {
	if _, err := d.exec.RunPrivilegedCmd(ctx, argv[0], argv[1:]); err != nil {
		return fmt.Errorf("%s %s: %w", argv[0], argv[1], err)
	}

	return nil
}

// errNoObjects is a deploy of an object on an agent with no object store.
var errNoObjects = fmt.Errorf("the agent has no object store: %w", behavior.ErrUnsupported)
