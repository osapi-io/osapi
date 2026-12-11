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
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/behaviors/object"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/initsys"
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
)

// check refuses a name that a program would read as an option, such as
// --now: systemctl reads a unit of that name as one.
func check(
	name string,
) error {
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid schedule name", name)
	}

	return nil
}

// linux deploys each schedule as two units of service: osapi-<name>.service,
// which runs the command, and osapi-<name>.timer, which starts it at the
// times of the calendar. Both record the behavior schedule, so service does
// not write or act on them, and schedule does not write or act on a unit of
// service.
type linux struct {
	objects  object.Provider
	files    managedfile.Provider
	services service.Provider
	exec     host.Exec
	fs       avfs.VFS
	hostname func() string
	facts    func() map[string]any
}

// newLinux builds the provider of each Linux family: each has systemd.
func newLinux(
	h host.Host,
) (Provider, error) {
	// Each schedule is an object that managedfile records, and units that
	// service deploys, so an agent in a container, or with no object store
	// or no file state, has no schedule.
	objects := host.Require[object.Provider](h, object.Behavior)
	files := host.Require[managedfile.Provider](h, managedfile.Behavior)
	services := host.Require[service.Provider](h, service.Behavior)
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
	if err := check(name); err != nil {
		return Entry{}, err
	}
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
) (bool, error) {
	if err := check(in.Name); err != nil {
		return false, err
	}

	return d.deploy(ctx, in.Name, true, settings{
		object:      in.Object,
		schedule:    in.Schedule,
		user:        or(in.User, "root"),
		contentType: types.ContentType(in.ContentType),
		vars:        in.Vars,
	})
}

// Update deploys a schedule that osapi deployed again, with the fields that
// in gives and the schedule's own for the rest, and restarts its timer when
// a unit changed, so that the timer uses the new calendar.
func (d *linux) Update(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	entry, err := d.Get(ctx, in.Name)
	if err != nil {
		return false, err
	}

	return d.deploy(ctx, in.Name, false, settings{
		object:      or(in.Object, entry.Object),
		schedule:    or(in.Schedule, entry.Schedule),
		user:        or(in.User, entry.User),
		contentType: types.ContentType(in.ContentType),
		vars:        in.Vars,
	})
}

// Delete stops and removes the timer of a schedule that osapi deployed,
// then its service, which can run the command now. A schedule that osapi
// did not deploy is unchanged.
func (d *linux) Delete(
	ctx context.Context,
	name string,
) (bool, error) {
	if err := check(name); err != nil {
		return false, err
	}
	units := service.For(d.services, Behavior.Name, nil)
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
	units := service.For(d.services, Behavior.Name, map[string]string{
		metaObject: s.object, metaSchedule: s.schedule, metaUser: s.user,
	})
	changed := false
	for _, u := range []service.Unit{
		{Name: name, Content: serviceUnit(name, s.user, command)},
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
	if err := checkCommand(line); err != nil {
		return "", err
	}
	line = strings.ReplaceAll(line, "%", "%%")

	return strings.ReplaceAll(line, "$", "$$"), nil
}

// checkCommand refuses a command that ExecStart= would not run as one
// program: more than one line, a first word that is not an absolute path,
// which a prefix of systemd such as - or + is not, a word that is only ;,
// which starts a second command, a \, and a quote with no end, which
// systemd does not load.
func checkCommand(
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
// the timer starts it.
func serviceUnit(
	name string,
	user string,
	command string,
) string {
	return "[Unit]\nDescription=osapi schedule " + name + "\n\n" +
		"[Service]\nType=oneshot\nUser=" + user + "\nExecStart=" + command + "\n"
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
	if err != nil || !st.Deployed || st.Record.Metadata[service.MetaBehavior] != Behavior.Name {
		return Entry{}, false, err
	}
	meta := st.Record.Metadata

	return Entry{
		Name:     name,
		Object:   meta[metaObject],
		Schedule: meta[metaSchedule],
		User:     meta[metaUser],
	}, true, nil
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
