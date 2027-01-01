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

package netconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

// netplanProgram is the program that applies the files of the Debian
// family.
const netplanProgram = "netplan"

// applying holds one network change at a time on the host. dns, route and
// interface each write their own part, through this behavior, from jobs that
// can run at once, and the program reads each file: two at once would apply
// one's file half written, or roll back the other's.
var applying sync.Mutex

// files writes the network files of osapi through managedfile, which keeps
// each one's record, and runs the program of the family on them: netplan on
// the Debian family, NetworkManager on the others.
type files struct {
	logger *slog.Logger
	files  managedfile.Provider
	exec   behavior.Exec
	h      behavior.Host
	src    source.Sources
	p      program
}

// program is how a family loads and applies the files of osapi.
type program struct {
	// dir and ext are where the files of osapi are: dir/osapi-*ext.
	dir, ext string
	// kind names the files in an error, such as netplan.
	kind string
	// load reads a file that a write changed, and refuses one that is not
	// valid.
	load step
	// apply applies the config of a file that load took.
	apply step
	// drop applies the removal of a file.
	drop step
	// pending are the steps after the write of a pending change.
	pending []step
	// check validates the content of a pending change on a copy, before the
	// change writes it, when the program can.
	check func(ctx context.Context, j *rescue.Job, path string, content []byte) error
}

// step is one command of a program on a file of osapi, and its name for an
// error. run returns the output of the command.
type step struct {
	name string
	run  func(ctx context.Context, path string) (string, error)
}

// netplan checks the files with netplan generate and applies them with
// netplan apply, which reads the whole directory. A pending change checks
// its file on a copy first, in the check unit.
func netplan(
	e behavior.Exec,
) program {
	apply := step{"netplan apply", func(ctx context.Context, _ string) (string, error) {
		return e.RunPrivilegedCmd(ctx, netplanProgram, []string{"apply"})
	}}

	return program{
		dir: NetplanDir, ext: ".yaml", kind: netplanProgram,
		load: step{"netplan generate", func(ctx context.Context, _ string) (string, error) {
			return e.RunPrivilegedCmd(ctx, netplanProgram, []string{"generate"})
		}},
		apply:   apply,
		drop:    apply,
		pending: []step{apply},
		check: func(ctx context.Context, j *rescue.Job, path string, content []byte) error {
			// The name of the behavior: Behavior itself needs this program.
			if err := j.Store.Check(ctx, j.ID, "netconfig", path, content); err != nil {
				return fmt.Errorf("netplan generate refused %s: %w", path, err)
			}

			return nil
		},
	}
}

// newFiles writes the netplan files of osapi.
func newFiles(
	h behavior.Host,
) (*files, error) {
	return filesOf(h, netplan)
}

// filesOf writes each file through the managedfile behavior that netconfig
// requires, so it declines a host where managedfile has no provider, such as
// an agent with no file state store, and runs the program p on it.
func filesOf(
	h behavior.Host,
	p func(behavior.Exec) program,
) (*files, error) {
	mf := behavior.Require[managedfile.Provider](h, managedfile.Behavior)
	if mf == nil {
		return nil, behavior.ErrUnsupported
	}

	return &files{
		logger: h.Logger.With(slog.String("subsystem", "provider.netconfig")),
		files:  managedfile.Through(mf, h, "netconfig"),
		exec:   h.Exec,
		h:      h,
		src:    h.Sources(),
		p:      p(h.Exec),
	}, nil
}

// Apply writes the file and, when it changed, loads and applies it. A file
// that the program refuses does not stay to reach a later apply: the content
// it had is put back, or a new file is removed. A file that netplan accepts and does not apply stays, with its
// record marked, so a retry with the same input applies it.
func (d *files) Apply(
	ctx context.Context,
	in file,
) (bool, error) {
	if err := d.p.own(in.Path); err != nil {
		return false, err
	}
	applying.Lock()
	defer applying.Unlock()
	previous, mode, readErr := ReadFile(ctx, d.h, in.Path)
	j := rescue.FromContext(ctx)
	differs := readErr != nil || string(previous) != in.Content || mode != 0o600
	if j != nil {
		c, held, err := j.PendingFor(in.Path)
		if err != nil {
			return false, err
		}
		if held {
			return heldByPending(j, c, in.Path, !differs)
		}
	}
	if j != nil && differs {
		return d.applyPending(ctx, j, in, readErr == nil)
	}
	result, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Update,
		d.files,
		managedfile.UpdateInput{
			Path:     in.Path,
			Content:  in.Content,
			Mode:     "0600",
			Metadata: in.Metadata,
		},
	)
	if err != nil || !result.Changed {
		return false, err
	}
	if out, err := d.p.load.run(ctx, in.Path); err != nil {
		// The program tells in its output what it refused.
		if msg := strings.TrimSpace(out); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
		if readErr == nil {
			if _, putErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
				managedfile.UpdateInput{
					Path: in.Path, Content: string(previous), Mode: "0600", Metadata: in.Metadata,
				}); putErr != nil {
				return false, fmt.Errorf("%s refused %s, and its content was not put back: %w",
					d.p.load.name, in.Path, errors.Join(err, putErr))
			}

			return false, fmt.Errorf(
				"%s refused %s, so its content was put back: %w", d.p.load.name, in.Path, err)
		}
		if _, delErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
			managedfile.DeleteInput{Path: in.Path}); delErr != nil {
			return false, fmt.Errorf("%s refused %s, and it was not removed: %w",
				d.p.load.name, in.Path, errors.Join(err, delErr))
		}

		return false, fmt.Errorf(
			"%s refused %s, so it was removed: %w",
			d.p.load.name,
			in.Path,
			err,
		)
	}
	if _, err := d.p.apply.run(ctx, in.Path); err != nil {
		// The file stays as it was asked, and its record is marked: a retry
		// with the same input then changes and applies again.
		if _, markErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
			managedfile.MarkUnapplied(managedfile.UpdateInput{
				Path: in.Path, Content: in.Content, Mode: "0600", Metadata: in.Metadata,
			})); markErr != nil {
			return false, fmt.Errorf("%s: %w, and its record was not marked, so a retry "+
				"with the same input does not apply it again: %w", d.p.apply.name, err, markErr)
		}

		return false, fmt.Errorf("%s: %w", d.p.apply.name, err)
	}

	return true, nil
}

// Remove removes the file and, when it was there, applies what is left. When
// netplan apply fails, the file is put back with its record marked, so a
// retry removes it and applies again.
func (d *files) Remove(
	ctx context.Context,
	path string,
) (bool, error) {
	if err := d.p.own(path); err != nil {
		return false, err
	}
	applying.Lock()
	defer applying.Unlock()
	previous, _, readErr := ReadFile(ctx, d.h, path)
	j := rescue.FromContext(ctx)
	if j != nil {
		c, held, err := j.PendingFor(path)
		if err != nil {
			return false, err
		}
		if held {
			// The file is gone when a pending change removed it: a repeat.
			return heldByPending(j, c, path, readErr != nil)
		}
	}
	if j != nil && readErr == nil && d.managed(ctx, path) {
		return d.removePending(ctx, j, path)
	}
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: path})
	if err != nil || !result.Changed {
		return false, err
	}
	if _, err := d.p.drop.run(ctx, path); err != nil {
		// The record of a file that osapi stopped managing keeps its
		// metadata, which the file gets back.
		rec, recErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Get, d.files,
			managedfile.GetInput{Path: path})
		if readErr == nil && recErr == nil {
			if _, putErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
				managedfile.MarkUnapplied(managedfile.UpdateInput{
					Path: path, Content: string(previous), Mode: "0600", Metadata: rec.Metadata,
				})); putErr != nil {
				return false, fmt.Errorf("%s: %w, and %s was not put back: %w",
					d.p.drop.name, err, path, putErr)
			}

			return false, fmt.Errorf("%s: %w, so %s was put back", d.p.drop.name, err, path)
		}

		return false, fmt.Errorf("%s: %w", d.p.drop.name, err)
	}

	return true, nil
}

// heldByPending answers a change to path while the change c of another job is
// pending on it. The same change as c's, a repeat, runs nothing and changes no
// record: the job follows c, and is pending with it, so the confirm completes
// it and a rescue fails it. A different one is refused, because its snapshot
// would hold the file that c wrote, and a rescue of it would put that back.
func heldByPending(
	j *rescue.Job,
	c rescue.Change,
	path string,
	same bool,
) (bool, error) {
	if same {
		j.Follow(c)

		return false, nil
	}

	return false, fmt.Errorf(
		"%s has a pending change from job %s, which the rescue rolls back at %s "+
			"unless the controller confirms it: change it after that",
		path, c.JobID, c.RescueAt.UTC().Format(time.RFC3339),
	)
}

// managed is whether osapi manages path, so a delete removes it.
func (d *files) managed(
	ctx context.Context,
	path string,
) bool {
	st, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Status, d.files,
		managedfile.GetInput{Path: path})

	return err == nil && st.Deployed
}

// applyPending writes the file as a pending change: it validates the config
// on a copy when the program can, keeps a snapshot and starts the rescue
// unit, then writes the file and runs the pending steps of the program. A
// change that the program refuses is rolled back at once.
func (d *files) applyPending(
	ctx context.Context,
	j *rescue.Job,
	in file,
	existed bool,
) (bool, error) {
	if d.p.check != nil {
		if err := d.p.check(ctx, j, in.Path, []byte(in.Content)); err != nil {
			return false, err
		}
	}
	file := rescue.File{Path: in.Path, Existed: existed}
	if err := j.Begin(ctx, Behavior.Name(), "update "+in.Path, []rescue.File{file}); err != nil {
		return false, fmt.Errorf("make the change pending: %w", err)
	}
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
		managedfile.UpdateInput{
			Path: in.Path, Content: in.Content, Mode: "0600", Metadata: in.Metadata,
		}); err != nil {
		return false, d.abort(ctx, j, err)
	}
	for _, st := range d.p.pending {
		if err := d.settle(ctx, j, st, in.Path); err != nil {
			return false, err
		}
	}

	return true, nil
}

// removePending removes the file as a pending change, as applyPending writes
// one.
func (d *files) removePending(
	ctx context.Context,
	j *rescue.Job,
	path string,
) (bool, error) {
	file := rescue.File{Path: path, Existed: true}
	if err := j.Begin(ctx, Behavior.Name(), "delete "+path, []rescue.File{file}); err != nil {
		return false, fmt.Errorf("make the change pending: %w", err)
	}
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: path}); err != nil {
		return false, d.abort(ctx, j, err)
	}
	if err := d.settle(ctx, j, d.p.drop, path); err != nil {
		return false, err
	}

	return true, nil
}

// settle runs st on path for a pending change, and rolls the change back at
// once when it fails.
func (d *files) settle(
	ctx context.Context,
	j *rescue.Job,
	st step,
	path string,
) error {
	if out, err := st.run(ctx, path); err != nil {
		if msg := strings.TrimSpace(out); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}

		return d.abort(ctx, j, fmt.Errorf("%s: %w", st.name, err))
	}

	return nil
}

// abort rolls the change of j back after err, and says so in the error.
func (d *files) abort(
	ctx context.Context,
	j *rescue.Job,
	err error,
) error {
	if abortErr := j.Abort(ctx, err.Error()); abortErr != nil {
		return fmt.Errorf("%w, and the roll back failed: %w", err, abortErr)
	}

	return fmt.Errorf("%w, so the change was rolled back", err)
}

// Interface reads netplan status, for the definition that matches the
// interface, and the type that netplan gives it. netplan lists only the
// interfaces it manages, and an older netplan has no status. For an interface
// that status does not list, the type is the interface's kind as gohai reads
// it, under its own name, and an interface of no kind is an ethernet, the
// section most interfaces are in. Whether the host has the interface is
// gohai's to read: the callers check it.
func (d *files) Interface(
	ctx context.Context,
	name string,
) definition {
	out, err := d.exec.RunCmd(ctx, "netplan", []string{"status", "--format", "json"})
	var status map[string]struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if err == nil {
		err = json.Unmarshal([]byte(out), &status)
	}
	// A netplan with no status, or a status that does not decode, lists no
	// interface.
	if err != nil {
		status = nil
	}
	s := status[name]
	// A definition that matches several interfaces, such as cloud-init's
	// all for en*, is the one netplan applies: a second definition under
	// the interface's name is ignored, so a write goes under the ID.
	id := s.ID
	if id == "" {
		t := s.Type
		if t == "" {
			t = d.kind(ctx, name)
		}

		return definition{
			Name: name, Type: t, Section: section(t), ID: name, Matches: []string{name},
		}
	}
	matches := []string{}
	for other, o := range status {
		if o.ID == id {
			matches = append(matches, other)
		}
	}
	sort.Strings(matches)

	return definition{
		Name:    name,
		Type:    s.Type,
		Section: section(s.Type),
		ID:      id,
		Matches: matches,
	}
}

// netplanType is the netplan type of each kind that gohai reads, where the two
// differ in name or netplan has a section for it. netplan defines a WireGuard
// link as a tunnel. Other kinds, such as a NIC, a veth or a loopback, are an
// ethernet.
var netplanType = map[string]string{
	kindBridge:  kindBridge,
	kindBond:    kindBond,
	kindWifi:    kindWifi,
	kindVLAN:    kindVLAN,
	kindVXLAN:   kindVXLAN,
	"wireguard": "tunnel",
}

// kind is the netplan type of the interface name from its kind as gohai reads
// it, or "" when gohai cannot read the interfaces, does not know the
// interface, or its kind has no section of its own. A read that fails is
// logged at Debug, and the interface goes in ethernets.
func (d *files) kind(
	ctx context.Context,
	name string,
) string {
	// A read in part has each interface: a read that fails after the
	// interfaces keeps them.
	info, err := network.Key.Collect(ctx, d.src, nil)
	if info == nil {
		d.logger.Debug(
			"interfaces not read, interface goes in ethernets",
			slog.String("name", name),
			slog.Any("error", err),
		)

		return ""
	}
	k := ""
	for _, iface := range info.Interfaces {
		if iface.Name == name {
			k = iface.Kind

			break
		}
	}

	return netplanType[k]
}

// section is the netplan section of an interface of type t.
func section(
	t string,
) string {
	switch t {
	case kindWifi:
		return "wifis"
	case kindBridge:
		return "bridges"
	case kindBond:
		return "bonds"
	case kindVLAN:
		return "vlans"
	case "tunnel", kindVXLAN:
		return "tunnels"
	case "dummy-device":
		return "dummy-devices"
	default:
		return "ethernets"
	}
}

// own refuses a path that is not one of osapi's files of the program: a
// file directly in its directory, named osapi-<something> with its
// extension. A caller's name cannot reach another directory, or a file that
// another tool owns.
func (p program) own(
	path string,
) error {
	name := filepath.Base(path)
	if filepath.Clean(path) != path || filepath.Dir(path) != p.dir ||
		!strings.HasPrefix(name, "osapi-") || !strings.HasSuffix(name, p.ext) {
		return fmt.Errorf("path %q is not one of osapi's %s files, %s/osapi-*%s",
			path, p.kind, p.dir, p.ext)
	}

	return nil
}

// own refuses a path that is not one of osapi's files of a program: the
// read step reads them on each family.
func own(
	path string,
) error {
	if filepath.Dir(path) == NetworkManagerDir {
		return networkManager(nil).own(path)
	}

	return netplan(nil).own(path)
}
