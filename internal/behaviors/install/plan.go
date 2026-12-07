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
	"bytes"
	"context"
	"errors"
	"path/filepath"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
)

// Plan reads each item of the install of in, and reports each step that
// the install would change. It changes nothing.
func (l *linux) Plan(
	ctx context.Context,
	in GetInput,
) (Result, error) {
	r := &run{l: l, result: Result{Steps: []Step{}}, changed: map[string]bool{}}
	sum, err := l.binarySum(in.Binary)
	if err != nil {
		return r.result, err
	}
	r.planFile(fileItem{path: BinarySum, body: sumsBody(l.sums(), in.Components, sum)})
	for _, c := range []Component{NATS, Controller, Agent} {
		if !has(in.Components, c) {
			continue
		}
		var err error
		switch c {
		case NATS:
			err = r.planComponent(ctx, []string{initsys.NATSUser}, natsDirs(), natsUnit,
				natsConfig(in.URL), natsUnits(in.Binary))
		case Controller:
			_, statErr := l.fs.Stat(natsTLS)
			err = r.planComponent(ctx, []string{initsys.ControllerUser, Admin},
				controllerDirs(), controllerUnit, controllerConfig(false, in.URL),
				controllerUnits(in.Binary, statErr == nil))
		case Agent:
			err = r.planAgent(ctx, in)
		}
		if err != nil {
			return r.result, err
		}
	}

	return r.result, nil
}

// planAgent is the plan of the agent: its component, and the range of ping.
func (r *run) planAgent(
	ctx context.Context,
	in GetInput,
) error {
	names := []string{}
	if data, err := r.l.fs.ReadFile(privileged.EnabledPath); err == nil {
		names = privileged.ParseEnabled(data)
	}
	err := r.planComponent(ctx, []string{initsys.AgentUser, Admin}, agentDirs(), agentUnit,
		agentConfig("", nil), agentUnits(in.Binary, behavior.GroupsOf(names)))
	if err != nil {
		return err
	}
	value, err := r.pingRange(ctx)
	if errors.Is(err, behavior.ErrNotFound) {
		// With no group of the agent yet, the range is new too.
		r.step("sysctl", "create", pingRange, true)

		return r.planSELinux()
	}
	if err != nil {
		return err
	}
	r.step("sysctl", "create", pingRange, value != "")

	return r.planSELinux()
}

// planComponent is the plan of the accounts, the directories, the config
// and the units of a component, and of its start. The first account is the
// user of the component, with its group; the others are groups.
func (r *run) planComponent(
	ctx context.Context,
	accounts []string,
	dirs []dir,
	name string,
	cfg fileItem,
	units []unit,
) error {
	for i, a := range accounts {
		_, err := behavior.Call(ctx, group.Behavior, group.Get, r.l.groups, group.GetInput{Name: a})
		if err != nil && !errors.Is(err, behavior.ErrNotFound) {
			return err
		}
		r.step("group", "create", a, err != nil)
		if i > 0 {
			continue
		}
		_, err = behavior.Call(ctx, user.Behavior, user.Get, r.l.users, user.GetInput{Name: a})
		if err != nil && !errors.Is(err, behavior.ErrNotFound) {
			return err
		}
		r.step("user", "create", a, err != nil)
	}
	for _, d := range dirs {
		e, err := behavior.Call(ctx, directory.Behavior, directory.Get, r.l.dirs,
			directory.GetInput{Path: d.path})
		if err != nil {
			return err
		}
		r.step("directory", "update", d.path, !e.Exists || e.Mode != d.mode ||
			e.Owner != d.owner || e.Group != d.group)
	}
	r.planFile(cfg)
	for _, u := range units {
		r.planFile(fileItem{path: initsys.SystemdPath("osapi-" + u.name), body: u.body})
	}
	s, err := behavior.Call(ctx, service.Behavior, service.Get, r.l.units,
		service.GetInput{Name: name})
	if err != nil && !errors.Is(err, behavior.ErrNotFound) {
		return err
	}
	running := err == nil && s.State != "dead" && s.State != "failed"
	r.step("service", "enable", name, err != nil || !s.Enabled)
	r.step("service", "start", name, !running)

	return nil
}

// planFile is the step of f: a config changes only when the host does not
// have it, and another file when its content differs.
func (r *run) planFile(
	f fileItem,
) {
	data, err := r.l.fs.ReadFile(f.path)
	changed := err != nil || (!f.config && !bytes.Equal(data, f.body))
	r.step("file", "update", f.path, changed)
}

// Uninstall stops and removes the units of each component of in, and the
// range of ping of the agent. With Purge it also removes the config files
// and the state directories. It keeps the users and the groups: a file
// that a user owns can stay on the host, and a new user with its ID would
// get it.
func (l *linux) Uninstall(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	r := &run{l: l, result: Result{Steps: []Step{}}, changed: map[string]bool{}}
	// The agent first, then the controller, then NATS: the reverse of the
	// install.
	for _, c := range []Component{Agent, Controller, NATS} {
		if !has(in.Components, c) {
			continue
		}
		if err := r.remove(ctx, c, in.Purge); err != nil {
			return r.result, err
		}
	}
	// With each component gone, the purge removes the sum of the binary and
	// then the rest of the state, the local state of each file included.
	// The host is then new to osapi.
	if in.Purge && len(in.Components) == len(Component("").Values()) {
		if err := r.removeFile(ctx, BinarySum); err != nil {
			return r.result, err
		}
		if err := r.removeDir(ctx, StateDir); err != nil {
			return r.result, err
		}
	}

	return r.result, nil
}

// remove takes a component away.
func (r *run) remove(
	ctx context.Context,
	c Component,
	purge bool,
) error {
	var units []unit
	var files, states []string
	switch c {
	case NATS:
		units, files, states = natsUnits(""), []string{NATSConfig}, []string{NATSStoreDir}
	case Controller:
		units, files = controllerUnits("", false), []string{ControllerConfig}
		states = []string{ControllerDir}
	case Agent:
		units = agentUnits("", nil)
		files = []string{AgentConfig, privileged.EnabledPath}
		states = []string{
			AgentDir, filepath.Dir(rescue.RescueDir), filepath.Dir(privileged.EnabledPath),
		}
	}
	// The service first: a unit that it needs stays until it stops.
	for i := len(units) - 1; i >= 0; i-- {
		res, err := behavior.Call(ctx, service.Behavior, service.Delete, r.l.units,
			service.DeleteInput{Name: units[i].name})
		if err != nil && !errors.Is(err, behavior.ErrNotFound) {
			return err
		}
		r.step("service", "delete", units[i].name, err == nil && res.Changed)
	}
	if c == Agent {
		if err := r.unping(ctx); err != nil {
			return err
		}
		if err := r.unselinux(ctx); err != nil {
			return err
		}
	}
	if !purge {
		return nil
	}
	for _, f := range files {
		if err := r.removeFile(ctx, f); err != nil {
			return err
		}
	}
	if c == Controller {
		for _, name := range credentials {
			if err := r.removeFile(ctx, filepath.Join(controllerAuth, name)); err != nil {
				return err
			}
		}
	}
	for _, d := range states {
		if err := r.removeDir(ctx, d); err != nil {
			return err
		}
	}

	return nil
}

// removeDir removes the directory at path and each file in it.
func (r *run) removeDir(
	ctx context.Context,
	path string,
) error {
	res, err := behavior.Call(ctx, directory.Behavior, directory.Delete, r.l.dirs,
		directory.DeleteInput{Path: path, Recursive: true})
	if err != nil {
		return err
	}
	r.step("directory", "delete", path, res.Changed)

	return nil
}

// removeFile removes the file at path, which the install wrote.
func (r *run) removeFile(
	ctx context.Context,
	path string,
) error {
	res, err := behavior.Call(ctx, file.Behavior, file.Delete, r.l.files,
		file.DeleteInput{Path: path})
	if err != nil {
		return err
	}
	r.step("file", "delete", path, res.Changed)

	return nil
}

// unping removes the range of ping that the install wrote. The sysctl
// behavior removes its file and loads the files of the host again.
func (r *run) unping(
	ctx context.Context,
) error {
	res, err := behavior.Call(ctx, sysctl.Behavior, sysctl.Delete, r.l.sysctls,
		sysctl.DeleteInput{Key: pingRange})
	if err != nil {
		return err
	}
	r.step("sysctl", "delete", pingRange, res.Changed)

	return nil
}
