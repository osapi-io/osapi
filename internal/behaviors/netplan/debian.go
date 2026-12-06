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

package netplan

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/rescue"
)

// debian writes netplan files through managedfile, which keeps each one's
// record, and runs netplan.
// applying holds one netplan change at a time on the host. dns, route and
// interface each write their own file, through this behavior, from jobs that
// can run at once, and netplan generate and apply read each file: two at
// once would apply one's file half written, or roll back the other's.
var applying sync.Mutex

type debian struct {
	logger *slog.Logger
	files  managedfile.Provider
	exec   host.Exec
	fs     avfs.VFS
	src    source.Sources
}

func newDebian(
	h host.Host,
) (Provider, error) {
	return &debian{
		logger: h.Logger.With(slog.String("subsystem", "provider.netplan")),
		files: managedfile.Through(
			host.Require[managedfile.Provider](h, managedfile.Behavior),
			h,
			"netplan",
		),
		exec: h.Exec,
		fs:   h.FS,
		src:  h.Sources(),
	}, nil
}

// Apply writes the file and, when it changed, validates and applies it.
// netplan reads the whole directory, so a file it refuses does not stay to
// reach a later apply: the content it had is put back, or a new file is
// removed. A file that netplan accepts and does not apply stays, with its
// record marked, so a retry with the same input applies it.
func (d *debian) Apply(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	if err := own(in.Path); err != nil {
		return false, err
	}
	applying.Lock()
	defer applying.Unlock()
	previous, readErr := d.fs.ReadFile(in.Path)
	j := rescue.FromContext(ctx)
	differs := d.differs(in.Path, previous, readErr, in.Content)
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
		return d.applyPending(ctx, j, in, previous, readErr == nil)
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
	if out, err := d.exec.RunPrivilegedCmd(ctx, "netplan", []string{"generate"}); err != nil {
		// netplan generate tells in its output which key it refused.
		if msg := strings.TrimSpace(out); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
		if readErr == nil {
			_, _ = behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
				managedfile.UpdateInput{
					Path: in.Path, Content: string(previous), Mode: "0600", Metadata: in.Metadata,
				})

			return false, fmt.Errorf(
				"netplan generate refused %s, so its content was put back: %w", in.Path, err)
		}
		_, _ = behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
			managedfile.DeleteInput{Path: in.Path})

		return false, fmt.Errorf("netplan generate refused %s, so it was removed: %w", in.Path, err)
	}
	if _, err := d.exec.RunPrivilegedCmd(ctx, "netplan", []string{"apply"}); err != nil {
		// The file stays as it was asked, and its record is marked: a retry
		// with the same input then changes and applies again.
		_, _ = behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
			managedfile.MarkUnapplied(managedfile.UpdateInput{
				Path: in.Path, Content: in.Content, Mode: "0600", Metadata: in.Metadata,
			}))

		return false, fmt.Errorf("netplan apply: %w", err)
	}

	return true, nil
}

// Remove removes the file and, when it was there, applies what is left. When
// netplan apply fails, the file is put back with its record marked, so a
// retry removes it and applies again.
func (d *debian) Remove(
	ctx context.Context,
	path string,
) (bool, error) {
	if err := own(path); err != nil {
		return false, err
	}
	applying.Lock()
	defer applying.Unlock()
	previous, readErr := d.fs.ReadFile(path)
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
		return d.removePending(ctx, j, path, previous)
	}
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: path})
	if err != nil || !result.Changed {
		return false, err
	}
	if _, err := d.exec.RunPrivilegedCmd(ctx, "netplan", []string{"apply"}); err != nil {
		// The record of a file that osapi stopped managing keeps its
		// metadata, which the file gets back.
		rec, recErr := behavior.Call(ctx, managedfile.Behavior, managedfile.Get, d.files,
			managedfile.GetInput{Path: path})
		if readErr == nil && recErr == nil {
			_, _ = behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
				managedfile.MarkUnapplied(managedfile.UpdateInput{
					Path: path, Content: string(previous), Mode: "0600", Metadata: rec.Metadata,
				}))

			return false, fmt.Errorf("netplan apply: %w, so %s was put back", err, path)
		}

		return false, fmt.Errorf("netplan apply: %w", err)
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

// differs is whether a write of content to path changes the file on disk:
// its content, or its mode, which osapi keeps at 0600.
func (d *debian) differs(
	path string,
	previous []byte,
	readErr error,
	content string,
) bool {
	if readErr != nil || string(previous) != content {
		return true
	}
	info, err := d.fs.Stat(path)

	return err != nil || info.Mode().Perm() != 0o600
}

// managed is whether osapi manages path, so a delete removes it.
func (d *debian) managed(
	ctx context.Context,
	path string,
) bool {
	rec, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Get, d.files,
		managedfile.GetInput{Path: path})

	return err == nil && !rec.Undeployed
}

// applyPending writes the file as a pending change: it validates the config
// on a copy, keeps a snapshot and starts the rescue unit, then writes the
// file and applies it. A change that netplan apply refuses is rolled back at
// once.
func (d *debian) applyPending(
	ctx context.Context,
	j *rescue.Job,
	in UpdateInput,
	previous []byte,
	existed bool,
) (bool, error) {
	if err := j.Store.Check(ctx, j.ID, Behavior.Name, in.Path, []byte(in.Content)); err != nil {
		return false, fmt.Errorf("netplan generate refused %s: %w", in.Path, err)
	}
	file := rescue.File{Path: in.Path, Existed: existed}
	old := map[string][]byte{}
	if existed {
		old[in.Path] = previous
		if info, err := d.fs.Stat(in.Path); err == nil {
			file.Mode = uint32(info.Mode().Perm())
		}
	}
	if err := j.Begin(ctx, Behavior.Name, "update "+in.Path, []rescue.File{file}, old); err != nil {
		return false, fmt.Errorf("make the change pending: %w", err)
	}
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
		managedfile.UpdateInput{
			Path: in.Path, Content: in.Content, Mode: "0600", Metadata: in.Metadata,
		}); err != nil {
		return false, d.abort(ctx, j, err)
	}

	if err := d.apply(ctx, j); err != nil {
		return false, err
	}

	return true, nil
}

// removePending removes the file as a pending change, as applyPending writes
// one.
func (d *debian) removePending(
	ctx context.Context,
	j *rescue.Job,
	path string,
	previous []byte,
) (bool, error) {
	file := rescue.File{Path: path, Existed: true}
	if info, err := d.fs.Stat(path); err == nil {
		file.Mode = uint32(info.Mode().Perm())
	}
	if err := j.Begin(ctx, Behavior.Name, "delete "+path, []rescue.File{file},
		map[string][]byte{path: previous}); err != nil {
		return false, fmt.Errorf("make the change pending: %w", err)
	}
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: path}); err != nil {
		return false, d.abort(ctx, j, err)
	}

	if err := d.apply(ctx, j); err != nil {
		return false, err
	}

	return true, nil
}

// apply runs netplan apply for a pending change, and rolls the change back
// at once when it fails.
func (d *debian) apply(
	ctx context.Context,
	j *rescue.Job,
) error {
	if out, err := d.exec.RunPrivilegedCmd(ctx, "netplan", []string{"apply"}); err != nil {
		if msg := strings.TrimSpace(out); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}

		return d.abort(ctx, j, fmt.Errorf("netplan apply: %w", err))
	}

	return nil
}

// abort rolls the change of j back after err, and says so in the error.
func (d *debian) abort(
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
func (d *debian) Interface(
	ctx context.Context,
	name string,
) (Interface, error) {
	out, _ := d.exec.RunCmd(ctx, "netplan", []string{"status", "--format", "json"})
	var status map[string]struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	_ = json.Unmarshal([]byte(out), &status)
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

		return Interface{
			Name: name, Type: t, Section: Section(t), ID: name, Matches: []string{name},
		}, nil
	}
	matches := []string{}
	for other, o := range status {
		if o.ID == id {
			matches = append(matches, other)
		}
	}
	sort.Strings(matches)

	return Interface{
		Name:    name,
		Type:    s.Type,
		Section: Section(s.Type),
		ID:      id,
		Matches: matches,
	}, nil
}

// netplanType is the netplan type of each kind that gohai reads, where the two
// differ in name or netplan has a section for it. netplan defines a WireGuard
// link as a tunnel. Other kinds, such as a NIC, a veth or a loopback, are an
// ethernet.
var netplanType = map[string]string{
	"bridge":    "bridge",
	"bond":      "bond",
	"wifi":      "wifi",
	"vlan":      "vlan",
	"vxlan":     "vxlan",
	"wireguard": "tunnel",
}

// kind is the netplan type of the interface name from its kind as gohai reads
// it, or "" when gohai cannot read the interfaces, does not know the
// interface, or its kind has no section of its own. A read that fails is
// logged at Debug, and the interface goes in ethernets.
func (d *debian) kind(
	ctx context.Context,
	name string,
) string {
	// A read in part has each interface: a read that fails after the
	// interfaces keeps them.
	out, err := network.NewWith(d.src).Collect(ctx, nil)
	info, ok := out.(*network.Info)
	if !ok || info == nil {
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

// Section is the netplan section of an interface of type t.
func Section(
	t string,
) string {
	switch t {
	case "wifi":
		return "wifis"
	case "bridge":
		return "bridges"
	case "bond":
		return "bonds"
	case "vlan":
		return "vlans"
	case "tunnel", "vxlan":
		return "tunnels"
	case "dummy-device":
		return "dummy-devices"
	default:
		return "ethernets"
	}
}

// own refuses a path that is not one of osapi's netplan files: a file
// directly in Dir, named osapi-<something>.yaml. A caller's name cannot
// reach another directory, or a file that another tool owns.
func own(
	path string,
) error {
	name := filepath.Base(path)
	if filepath.Clean(path) != path || filepath.Dir(path) != Dir ||
		!strings.HasPrefix(name, "osapi-") || !strings.HasSuffix(name, ".yaml") {
		return fmt.Errorf("path %q is not one of osapi's netplan files, %s/osapi-*.yaml", path, Dir)
	}

	return nil
}
