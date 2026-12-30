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

package schedule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// unitPrefix starts the name of each unit that osapi deploys, as service
// names it.
const unitPrefix = "osapi-"

// The keys of the metadata that each unit of a schedule records, with the
// behavior that service.For records.
const (
	metaObject   = "object"
	metaSchedule = "schedule"
	metaUser     = "user"
	metaLimits   = "limits"
)

// linux deploys each schedule as two units of service: osapi-<name>.service,
// which runs the command, and osapi-<name>.timer, which starts it at the
// times of the calendar. Both record the behavior schedule, so service does
// not write or act on them, and schedule does not write or act on a unit of
// service.
type linux struct {
	objects  object.Provider
	files    managedfile.Provider
	services service.Provider
	exec     behavior.Exec
	fs       avfs.VFS
	hostname func() string
	facts    func() *types.Facts
}

// newLinux builds the provider of each Linux family: each has systemd.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	// Each schedule is an object that managedfile records, and units that
	// service deploys, so an agent in a container, or with no object store
	// or no file state, has no schedule.
	objects := behavior.Require[object.Provider](h, object.Behavior)
	files := behavior.Require[managedfile.Provider](h, managedfile.Behavior)
	services := behavior.Require[service.Provider](h, service.Behavior)
	if h.Container || objects == nil || files == nil || services == nil {
		return nil, behavior.ErrUnsupported
	}

	return &linux{
		objects:  objects,
		files:    files,
		services: services,
		exec:     h.Exec,
		fs:       h.FS,
		hostname: h.Name,
		facts:    h.Facts,
	}, nil
}

// List reads each timer unit that a schedule deployed.
func (d *linux) List(
	ctx context.Context,
) ([]Entry, error) {
	out := []Entry{}
	entries, err := d.fs.ReadDir(initsys.SystemdDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}

		return nil, err
	}
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), unitPrefix)
		if !ok || e.IsDir() {
			continue
		}
		name, ok = strings.CutSuffix(name, ".timer")
		if !ok {
			continue
		}
		entry, found, err := d.entry(ctx, name)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, entry)
		}
	}

	return out, nil
}

// Get reads one schedule that osapi deployed. A schedule that osapi did not
// deploy is not found.
func (d *linux) Get(
	ctx context.Context,
	name string,
) (Entry, error) {
	entry, found, err := d.entry(ctx, name)
	if err != nil {
		return Entry{}, err
	}
	if !found {
		return Entry{}, fmt.Errorf("schedule %q: %w", name, behavior.ErrNotFound)
	}

	return entry, nil
}

// Create deploys the units of in, then enables and starts its timer.
func (d *linux) Create(
	ctx context.Context,
	in CreateInput,
) (Result, error) {
	changed, err := d.deploy(ctx, in.Name, true, settings{
		object:      in.Object,
		schedule:    in.Schedule,
		user:        or(in.User, "root"),
		contentType: types.ContentType(in.ContentType),
		vars:        in.Vars,
		limits:      in.Limits,
	})

	return Result{Name: in.Name, Changed: changed, Limits: in.Limits}, err
}

// Update deploys a schedule that osapi deployed again, with the fields that
// in gives and the schedule's own for the rest, and restarts its timer when
// a unit changed, so that the timer uses the new calendar.
func (d *linux) Update(
	ctx context.Context,
	in UpdateInput,
) (Result, error) {
	entry, err := d.Get(ctx, in.Name)
	if err != nil {
		return Result{Name: in.Name}, err
	}
	limits := in.Limits
	if limits == (types.Limits{}) {
		limits = entry.Limits
	}
	changed, err := d.deploy(ctx, in.Name, false, settings{
		object:      or(in.Object, entry.Object),
		schedule:    or(in.Schedule, entry.Schedule),
		user:        or(in.User, entry.User),
		contentType: types.ContentType(in.ContentType),
		vars:        in.Vars,
		limits:      limits,
	})

	return Result{Name: in.Name, Changed: changed, Limits: limits}, err
}

// Delete stops and removes the timer of a schedule that osapi deployed,
// then its service, which can run the command now. A schedule that osapi
// did not deploy is unchanged.
func (d *linux) Delete(
	ctx context.Context,
	name string,
) (bool, error) {
	units := service.For(d.services, Behavior.Name(), nil)
	changed := false
	for _, unit := range []string{name + ".timer", name} {
		result, err := behavior.Call(ctx, service.Behavior, service.Delete, units,
			service.DeleteInput{Name: unit})
		if err != nil {
			return changed, err
		}
		changed = changed || result.Changed
	}

	return changed, nil
}

// settings are what a schedule's units are made from.
type settings struct {
	object      string
	schedule    string
	user        string
	contentType types.ContentType
	vars        map[string]string
	limits      types.Limits
}

// deploy renders the command of s, checks the calendar, and writes the
// service unit, then the timer unit, through service. A create enables and
// starts the timer. An update restarts the timer when a unit changed.
func (d *linux) deploy(
	ctx context.Context,
	name string,
	create bool,
	s settings,
) (bool, error) {
	if err := d.calendar(ctx, s.schedule); err != nil {
		return false, err
	}
	command, err := d.command(ctx, s)
	if err != nil {
		return false, err
	}
	meta := map[string]string{metaObject: s.object, metaSchedule: s.schedule, metaUser: s.user}
	if s.limits != (types.Limits{}) {
		//nolint:errcheck,errchkjson // a struct of strings and ints always marshals
		b, _ := json.Marshal(s.limits)
		meta[metaLimits] = string(b)
	}
	units := service.For(d.services, Behavior.Name(), meta)
	changed := false
	for _, u := range []service.Unit{
		{Name: name, Content: serviceUnit(name, s.user, command, s.limits)},
		{Name: name + ".timer", Content: timerUnit(name, s.schedule)},
	} {
		var result service.Result
		if create {
			result, err = behavior.Call(ctx, service.Behavior, service.Create, units,
				service.CreateInput(u))
		} else {
			result, err = behavior.Call(ctx, service.Behavior, service.Update, units,
				service.UpdateInput(u))
		}
		if err != nil {
			return changed, err
		}
		changed = changed || result.Changed
	}
	timer := service.Target{Name: name + ".timer"}
	if !create {
		if !changed {
			return false, nil
		}
		_, err := behavior.Call(ctx, service.Behavior, service.Restart, units,
			service.RestartInput(timer))

		return true, err
	}
	enabled, err := behavior.Call(ctx, service.Behavior, service.Enable, units,
		service.EnableInput(timer))
	if err != nil {
		return changed, err
	}
	started, err := behavior.Call(ctx, service.Behavior, service.Start, units,
		service.StartInput(timer))

	return changed || enabled.Changed || started.Changed, err
}

// calendar refuses a calendar that systemd refuses. The input's rule
// calendar refuses a first -, and the calendar comes after -- too, so that
// systemd-analyze does not read it as an option.
func (d *linux) calendar(
	ctx context.Context,
	calendar string,
) error {
	result, err := d.exec.RunCmdFull(ctx, "systemd-analyze",
		[]string{"calendar", "--", calendar}, "", 0)
	if err != nil {
		return fmt.Errorf("systemd-analyze calendar: %w", err)
	}
	if result.ExitCode != 0 {
		// Only systemd on the host knows each calendar that it takes.
		return fmt.Errorf(
			"calendar %q: systemd does not take it: %w",
			calendar,
			behavior.ErrInvalid,
		)
	}

	return nil
}

// command is the object of s, rendered when it is a template, as the line
// of ExecStart=: one line, whose first word is an absolute path, with each %
// and $ written twice, so that systemd runs the characters and not a
// specifier or a variable.
func (d *linux) command(
	ctx context.Context,
	s settings,
) (string, error) {
	obj, err := behavior.Call(ctx, object.Behavior, object.Get, d.objects,
		object.GetInput{Name: s.object})
	if err != nil {
		return "", err
	}
	content := obj.Content
	if or(or(s.contentType, obj.ContentType), types.ContentRaw) == types.ContentTemplate {
		data := behavior.TemplateData{Vars: s.vars, Hostname: d.hostname()}
		if d.facts != nil {
			data.Facts = d.facts()
		}
		if content, err = behavior.Render(content, data); err != nil {
			return "", err
		}
	}
	line := strings.TrimSpace(content)
	if err := CheckCommand(line); err != nil {
		return "", err
	}
	line = strings.ReplaceAll(line, "%", "%%")

	return strings.ReplaceAll(line, "$", "$$"), nil
}

// CheckCommand refuses a command that ExecStart= would not run as one
// program: more than one line, a first word that is not an absolute path,
// which a prefix of systemd such as - or + is not, a word that is only ;,
// which starts a second command, a \, and a quote with no end, which
// systemd does not load. The controller checks a raw object with it before
// the job. The host checks each one again, after it renders a template with
// its facts, which only the host has.
func CheckCommand(
	line string,
) error {
	invalid := func(why string) error {
		return fmt.Errorf("the command of a schedule %s: %w", why, behavior.ErrInvalid)
	}
	switch {
	case line == "" || strings.ContainsAny(line, "\r\n"):
		return invalid("is one command line")
	case !strings.HasPrefix(line, "/"):
		return invalid("starts with an absolute path")
	case strings.Contains(line, `\`):
		return invalid(`has no \`)
	case slices.Contains(strings.Fields(line), ";"):
		return invalid("is one command, with no ; word")
	case !balanced(line):
		return invalid("has an end to each quote")
	}

	return nil
}

// balanced reports whether each ' and " of line has its end. A quote of the
// other kind inside a quote is a character.
func balanced(
	line string,
) bool {
	var open rune
	for _, r := range line {
		switch {
		case open == 0 && (r == '\'' || r == '"'):
			open = r
		case r == open:
			open = 0
		}
	}

	return open == 0
}

// serviceUnit is the unit that runs command as user, one time each time
// the timer starts it, with the resource directives of limits. The unit
// names no Slice=, so systemd runs it in system.slice, outside the slices
// of osapi (ADR 0051).
func serviceUnit(
	name string,
	user string,
	command string,
	limits types.Limits,
) string {
	unit := "[Unit]\nDescription=osapi schedule " + name + "\n\n" +
		"[Service]\nType=oneshot\nUser=" + user + "\nExecStart=" + command + "\n"
	for _, line := range limits.Systemd() {
		unit += line + "\n"
	}

	return unit
}

// timerUnit is the unit that starts the service of name at the times of
// calendar, and at the next start of the host for a time that it missed.
func timerUnit(
	name string,
	calendar string,
) string {
	return "[Unit]\nDescription=osapi schedule " + name + "\n\n" +
		"[Timer]\nOnCalendar=" + calendar + "\nPersistent=true\n\n" +
		"[Install]\nWantedBy=timers.target\n"
}

// entry is the schedule name, from the record of its timer unit, and
// whether a schedule deployed it.
func (d *linux) entry(
	ctx context.Context,
	name string,
) (Entry, bool, error) {
	path := initsys.SystemdDir + "/" + unitPrefix + name + ".timer"
	st, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Status, d.files,
		managedfile.GetInput{Path: path})
	if err != nil || !st.Deployed || st.Record.Metadata[service.MetaBehavior] != Behavior.Name() {
		return Entry{}, false, err
	}
	meta := st.Record.Metadata
	entry := Entry{
		Name:     name,
		Object:   meta[metaObject],
		Schedule: meta[metaSchedule],
		User:     meta[metaUser],
	}
	if l := meta[metaLimits]; l != "" {
		if err := json.Unmarshal([]byte(l), &entry.Limits); err != nil {
			return Entry{}, false, fmt.Errorf("the limits of schedule %q: %w", name, err)
		}
	}

	return entry, true, nil
}

// or is a, or b when a is empty.
func or[T ~string](
	a T,
	b T,
) T {
	if a != "" {
		return a
	}

	return b
}
