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

package sysctl

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

// holding keeps the check of a pending change on a conf file and the write
// or the delete that follows it together. Jobs can run at once: two that
// each find no pending change would each make one pending on the same file,
// and the rescue of the second would put back the change of the first.
var holding sync.Mutex

// ConfDir is the directory of the drop-ins of sysctl: where the behavior
// declares that it writes, and the value of behaviors.sysctl.dir in the
// settings of the behavior.
const ConfDir = "/etc/sysctl.d"

// validKey matches sysctl parameter names: letters, digits, dots,
// underscores, and hyphens. Dots separate namespace components (e.g.
// net.ipv4.ip_forward). Slashes, spaces, and other characters are
// rejected so the key cannot be used for path traversal when building
// the conf file path. The first character must be a letter or digit so
// the key cannot be mistaken for a `sysctl` command-line option (e.g.
// -p) when passed as an argument.
var validKey = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// Compile-time check.
var _ Provider = (*Linux)(nil)

// Linux implements the Provider interface on each Linux family.
// It writes sysctl conf files directly to its directory, /etc/sysctl.d/ by
// default, and tracks state in the file-state KV for idempotency. Unlike the
// cron meta-provider, sysctl generates trivial content inline rather than
// fetching from the NATS Object Store.
type Linux struct {
	logger      *slog.Logger
	fs          avfs.VFS
	execManager behavior.Exec
	// files writes the conf files and keeps their records: the managedfile
	// behavior, which sysctl requires.
	files managedfile.Provider
	// dir is where the conf files are written: behaviors.sysctl.dir.
	dir string
	// h is the host whose Escalator runs the privileged steps of sysctl.
	h behavior.Host
}

// NewLinuxProvider makes a new Linux provider, which writes the conf files
// through files. The sysctl behavior passes the one that the agent built for
// the managedfile behavior that it requires.
func NewLinuxProvider(
	logger *slog.Logger,
	fs avfs.VFS,
	files managedfile.Provider,
	execManager behavior.Exec,
) *Linux {
	return &Linux{
		logger:      logger.With(slog.String("subsystem", "provider.sysctl")),
		fs:          fs,
		execManager: execManager,
		files:       files,
	}
}

// WithHost sets the host whose Escalator runs the privileged steps.
func (d *Linux) WithHost(
	h behavior.Host,
) *Linux {
	d.h = h

	return d
}

// WithDir sets the directory the conf files are written to, from
// behaviors.sysctl.dir, which its rule makes an absolute path.
func (d *Linux) WithDir(
	dir string,
) *Linux {
	d.dir = dir

	return d
}

// Create deploys a new sysctl conf file and applies it. Idempotent on content
// rather than on existence: a drop-in already holding what was asked for
// reports Changed: false, and one that has been edited, deleted, or holds a
// different value is rewritten, because the operation's job is to make the
// setting true.
func (d *Linux) Create(
	ctx context.Context,
	entry Entry,
) (*CreateResult, error) {
	if entry.Key == "" {
		return nil, fmt.Errorf("sysctl create: key must not be empty")
	}

	if err := validateKey(entry.Key); err != nil {
		return nil, fmt.Errorf("sysctl create: %w", err)
	}

	if entry.Value == "" {
		return nil, fmt.Errorf("sysctl create: value must not be empty")
	}

	if err := validateValue(entry.Value); err != nil {
		return nil, fmt.Errorf("sysctl create: %w", err)
	}

	// Whether the file is recorded as managed does not decide anything. The
	// record says what osapi last wrote, which is exactly what drift makes
	// untrue, so deploy compares against the file on disk instead.
	return d.deploy(ctx, entry, "create")
}

// Update sets a parameter and manages it, whether or not osapi managed it
// before, as Create does. Idempotent: if the content hasn't changed, Changed
// is false. A parameter that Get does not find is not found: an update does
// not make one.
func (d *Linux) Update(
	ctx context.Context,
	entry Entry,
) (*UpdateResult, error) {
	if entry.Key == "" {
		return nil, fmt.Errorf("sysctl update: key must not be empty")
	}

	if err := validateKey(entry.Key); err != nil {
		return nil, fmt.Errorf("sysctl update: %w", err)
	}

	if entry.Value == "" {
		return nil, fmt.Errorf("sysctl update: value must not be empty")
	}

	if err := validateValue(entry.Value); err != nil {
		return nil, fmt.Errorf("sysctl update: %w", err)
	}

	if _, err := d.Get(ctx, entry.Key); err != nil {
		return nil, fmt.Errorf("sysctl update: %w", err)
	}

	result, deployErr := d.deploy(ctx, entry, "update")
	if deployErr != nil {
		return nil, deployErr
	}

	return (*UpdateResult)(result), nil
}

// deploy is the shared implementation for Create and Update.
func (d *Linux) deploy(
	ctx context.Context,
	entry Entry,
	opName string,
) (*CreateResult, error) {
	holding.Lock()
	defer holding.Unlock()
	confPath := d.confPath(entry.Key)
	content := d.before(confPath, entry.Key) + entry.Key + " = " + entry.Value + "\n"
	held, err := d.held(ctx, confPath, content)
	if err != nil {
		return nil, fmt.Errorf("sysctl %s: %w", opName, err)
	}
	if held {
		return &CreateResult{Key: entry.Key}, nil
	}
	if j := rescue.FromContext(ctx); j != nil && !networkSafe(entry.Key) {
		cur, readErr := d.fs.ReadFile(confPath)
		if readErr != nil || string(cur) != content || d.differs(entry) {
			return d.deployPending(ctx, j, entry, confPath, content, readErr == nil, opName)
		}
	}

	// The file on disk, not the record, decides whether anything changes, so
	// a drop-in edited by hand is rewritten rather than reported unchanged.
	result, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Update,
		d.files,
		confInput(confPath, entry, content),
	)
	if err != nil {
		return nil, fmt.Errorf("sysctl %s: %w", opName, err)
	}
	// An unchanged file is applied again when the kernel holds another value,
	// so a run whose apply failed is finished by the next run rather than
	// reported unchanged.
	if !result.Changed && !d.differs(entry) {
		d.logger.Debug(
			"sysctl entry unchanged, skipping deploy",
			slog.String("key", entry.Key),
			slog.String("path", confPath),
		)

		return &CreateResult{
			Key:     entry.Key,
			Changed: false,
		}, nil
	}

	// A file the kernel did not take is a failure: the value is not set. A
	// parameter the kernel does not have right now, such as one whose module
	// is not loaded, is not: -e skips it. The file sets it only when
	// sysctl --system or systemd-sysctl runs with the module loaded, and
	// systemd sets a key of a network interface when the interface appears.
	// List and Get report it as managed, with the value of the file.
	if _, execErr := behavior.Escalate[struct{}](ctx, d.h, Name, "apply",
		ApplyInput{Key: entry.Key, Value: entry.Value}); execErr != nil {
		return nil, fmt.Errorf("sysctl %s: apply %s: %w", opName, confPath, execErr)
	}

	d.logger.Info(
		"sysctl entry deployed",
		slog.String("key", entry.Key),
		slog.String("path", confPath),
		slog.Bool("changed", true),
	)

	return &CreateResult{
		Key:     entry.Key,
		Changed: true,
	}, nil
}

// deployPending writes a network parameter that can cut the host off from
// osapi as a pending change, as netconfig writes a netplan file: it keeps a
// snapshot and starts the rescue unit, which keeps the value of the kernel,
// then writes the file and sets the value. The controller confirms the
// change, or the rescue puts back the file and the value. A write or an
// apply that fails rolls the change back at once.
func (d *Linux) deployPending(
	ctx context.Context,
	j *rescue.Job,
	entry Entry,
	confPath string,
	content string,
	existed bool,
	opName string,
) (*CreateResult, error) {
	if err := j.Begin(ctx, Name, opName+" "+confPath,
		[]rescue.File{{Path: confPath, Existed: existed}}); err != nil {
		return nil, fmt.Errorf("sysctl %s: make the change pending: %w", opName, err)
	}
	if _, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
		confInput(confPath, entry, content)); err != nil {
		return nil, abort(ctx, j, fmt.Errorf("sysctl %s: %w", opName, err))
	}
	if _, err := behavior.Escalate[struct{}](ctx, d.h, Name, "apply",
		ApplyInput{Key: entry.Key, Value: entry.Value}); err != nil {
		return nil, abort(ctx, j, fmt.Errorf("sysctl %s: apply %s: %w", opName, confPath, err))
	}
	d.logger.Info(
		"sysctl entry pending",
		slog.String("key", entry.Key),
		slog.String("path", confPath),
		slog.Time("rescue_at", j.RescueAt()),
	)

	return &CreateResult{Key: entry.Key, Changed: true}, nil
}

// confInput is the write of the conf file of entry, with its content.
func confInput(
	confPath string,
	entry Entry,
	content string,
) managedfile.UpdateInput {
	return managedfile.UpdateInput{
		Path:     confPath,
		Content:  content,
		Metadata: map[string]string{"key": entry.Key, "value": entry.Value},
	}
}

// abort rolls the pending change of j back after err, and says so in the
// error.
func abort(
	ctx context.Context,
	j *rescue.Job,
	err error,
) error {
	if abortErr := j.Abort(ctx, err.Error()); abortErr != nil {
		return fmt.Errorf("%w, and the roll back failed: %w", err, abortErr)
	}

	return fmt.Errorf("%w, so the change was rolled back", err)
}

// Delete removes a managed sysctl conf file and reloads defaults.
func (d *Linux) Delete(
	ctx context.Context,
	key string,
) (*DeleteResult, error) {
	if key == "" {
		return nil, fmt.Errorf("sysctl delete: key must not be empty")
	}

	if err := validateKey(key); err != nil {
		return nil, fmt.Errorf("sysctl delete: %w", err)
	}

	holding.Lock()
	defer holding.Unlock()
	confPath := d.confPath(key)
	if _, err := d.held(ctx, confPath, ""); err != nil {
		return nil, fmt.Errorf("sysctl delete: %w", err)
	}
	// The file names the value from before osapi set the key. The delete
	// puts it back before the file goes, so that a restore that fails
	// leaves the file for the next delete to try again.
	// No file has no value from before. Another error of the read stops the
	// delete: the restore would skip the value and lose it.
	conf, err := d.fs.ReadFile(confPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("sysctl delete: read %s: %w", confPath, err)
	}
	if err := d.restore(ctx, key, confPath, parseBefore(conf)); err != nil {
		return nil, fmt.Errorf("sysctl delete: %w", err)
	}

	// Only a file osapi recorded is removed; anything else is left alone.
	result, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Delete,
		d.files,
		managedfile.DeleteInput{Path: confPath},
	)
	if err != nil {
		return nil, fmt.Errorf("sysctl delete: %w", err)
	}
	changed := result.Changed

	// Reload sysctl defaults.
	if changed {
		if _, execErr := behavior.Escalate[struct{}](ctx, d.h, Name, "reload",
			ReloadInput{}); execErr != nil {
			return nil, fmt.Errorf("sysctl delete: reload: %w", execErr)
		}
	}

	d.logger.Info(
		"sysctl entry removed",
		slog.String("key", key),
		slog.String("path", confPath),
		slog.Bool("changed", changed),
	)

	return &DeleteResult{
		Key:     key,
		Changed: changed,
	}, nil
}

// List returns every kernel parameter the host has, with its current value
// from rescue.SysctlProc, marking the ones osapi manages. A managed
// parameter the kernel does not have right now, such as one whose module is
// not loaded, is listed with the value osapi wrote. A parameter whose file cannot be read,
// such as one only root may read, is left out, as sysctl -a leaves it out.
func (d *Linux) List(
	ctx context.Context,
) ([]Entry, error) {
	managed, err := d.managed(ctx)
	if err != nil {
		return nil, err
	}

	byKey := map[string]Entry{}
	err = d.fs.WalkDir(rescue.SysctlProc, func(path string, e fs.DirEntry, walkErr error) error {
		// What cannot be read, /proc/sys itself included on a host without
		// it, is left out rather than failing the list, as sysctl -a does.
		if walkErr != nil || e.IsDir() {
			return nil
		}
		key := strings.ReplaceAll(strings.TrimPrefix(path, rescue.SysctlProc+"/"), "/", ".")
		data, readErr := d.fs.ReadFile(path)
		if readErr != nil {
			return nil
		}
		_, isManaged := managed[key]
		byKey[key] = Entry{Key: key, Value: value(data), Managed: isManaged}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sysctl list: %w", err)
	}

	for key, v := range managed {
		if _, ok := byKey[key]; !ok {
			byKey[key] = Entry{Key: key, Value: v, Managed: true}
		}
	}

	result := make([]Entry, 0, len(byKey))
	for _, e := range byKey {
		result = append(result, e)
	}
	slices.SortFunc(result, func(a, b Entry) int { return strings.Compare(a.Key, b.Key) })

	return result, nil
}

// Get returns one kernel parameter's current value, and whether osapi manages
// it. It is not found only when the kernel has no such parameter and osapi
// does not manage it.
func (d *Linux) Get(
	ctx context.Context,
	key string,
) (*Entry, error) {
	if key == "" {
		return nil, fmt.Errorf("sysctl get: key must not be empty")
	}

	if err := validateKey(key); err != nil {
		return nil, fmt.Errorf("sysctl get: %w", err)
	}

	st, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Status,
		d.files,
		managedfile.GetInput{Path: d.confPath(key)},
	)
	if err != nil {
		return nil, fmt.Errorf("sysctl entry %q: %w", key, err)
	}

	data, readErr := d.fs.ReadFile(rescue.SysctlProc + "/" + strings.ReplaceAll(key, ".", "/"))
	switch {
	case readErr == nil:
		return &Entry{Key: key, Value: value(data), Managed: st.Deployed}, nil
	case st.Deployed:
		return &Entry{Key: key, Value: st.Record.Metadata["value"], Managed: true}, nil
	case errors.Is(readErr, fs.ErrNotExist):
		return nil, fmt.Errorf("sysctl entry %q: %w", key, behavior.ErrNotFound)
	default:
		return nil, fmt.Errorf("sysctl entry %q: %w", key, readErr)
	}
}

// before is the "# Before:" line of the conf file of key: the value that
// the kernel held before osapi first set it. A file that names one keeps
// it. A new file names the value of the kernel now. An empty string is no
// line: a file of osapi without one, whose value the kernel holds now, or
// a value that the kernel does not give.
func (d *Linux) before(
	confPath string,
	key string,
) string {
	var v string
	conf, err := d.fs.ReadFile(confPath)
	switch {
	case err == nil:
		v = parseBefore(conf)
	case errors.Is(err, fs.ErrNotExist):
		if data, readErr := d.fs.ReadFile(
			rescue.SysctlProc + "/" + strings.ReplaceAll(key, ".", "/"),
		); readErr == nil {
			v = value(data)
		}
	}
	if v == "" || !confValue.MatchString(v) {
		return ""
	}

	return BeforePrefix + v + "\n"
}

// held answers a change of confPath while the change of another job is
// pending on it, as netconfig does. The same content again follows that
// change: it writes nothing, and the confirm or the rescue ends it. Other
// content is refused, because the rescue of its change would put back the
// file of the first one. A delete gives no content, and is refused.
func (d *Linux) held(
	ctx context.Context,
	confPath string,
	content string,
) (bool, error) {
	j := rescue.FromContext(ctx)
	if j == nil {
		return false, nil
	}
	c, held, err := j.PendingFor(confPath)
	if err != nil || !held {
		return false, err
	}
	if cur, err := d.fs.ReadFile(confPath); content != "" && err == nil && string(cur) == content {
		j.Follow(c)

		return true, nil
	}

	return true, fmt.Errorf(
		"%s has a pending change from job %s, which the rescue rolls back at %s "+
			"unless the controller confirms it: change it after that",
		confPath, c.JobID, c.RescueAt.UTC().Format(time.RFC3339),
	)
}

// restore sets key to before, ahead of the delete of the file of osapi at
// confPath. It does nothing when a file other than osapi's sets the key:
// the reload of the delete sets that file's value, which wins. It does
// nothing either for a file that osapi does not record as deployed.
func (d *Linux) restore(
	ctx context.Context,
	key string,
	confPath string,
	before string,
) error {
	if before == "" || d.setElsewhere(key, confPath) {
		return nil
	}
	// Only a file that osapi records as deployed is its own: the delete
	// leaves any other file, so it puts back nothing for it.
	st, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Status,
		d.files,
		managedfile.GetInput{Path: confPath},
	)
	if err != nil {
		return fmt.Errorf("restore %s: %w", key, err)
	}
	if !st.Deployed {
		return nil
	}
	if _, err := behavior.Escalate[struct{}](ctx, d.h, Name, "apply",
		ApplyInput{Key: key, Value: before}); err != nil {
		return fmt.Errorf("restore %s to %s: %w", key, before, err)
	}
	d.logger.Info(
		"sysctl entry restored",
		slog.String("key", key),
		slog.String("value", before),
	)

	return nil
}

// systemDirs are the directories that sysctl --system reads, besides the
// directory of osapi, with /etc/sysctl.conf last.
var systemDirs = []string{
	"/etc/sysctl.d", "/run/sysctl.d", "/usr/local/lib/sysctl.d",
	"/usr/lib/sysctl.d", "/lib/sysctl.d",
}

// setElsewhere reports whether a file that sysctl --system reads, other
// than osapi's at confPath, sets key. A key in a file can have slashes for
// dots, and a leading - that tells sysctl to ignore an error.
func (d *Linux) setElsewhere(
	key string,
	confPath string,
) bool {
	files := []string{"/etc/sysctl.conf"}
	for _, dir := range append([]string{d.dir}, systemDirs...) {
		entries, err := d.fs.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				files = append(files, dir+"/"+e.Name())
			}
		}
	}
	for _, f := range files {
		if f == confPath {
			continue
		}
		data, err := d.fs.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			k, _, ok := strings.Cut(line, "=")
			k = strings.TrimPrefix(strings.TrimSpace(k), "-")
			if ok && strings.ReplaceAll(k, "/", ".") == key {
				return true
			}
		}
	}

	return false
}

// differs reports whether the kernel holds a value other than entry's. A
// parameter the kernel does not have, or cannot be read, does not differ:
// applying it again would fail the same way.
func (d *Linux) differs(
	entry Entry,
) bool {
	data, err := d.fs.ReadFile(rescue.SysctlProc + "/" + strings.ReplaceAll(entry.Key, ".", "/"))
	if err != nil {
		return false
	}

	return value(data) != strings.Join(strings.Fields(entry.Value), " ")
}

// managed is every parameter osapi manages, with the value it wrote: one
// osapi-<key>.conf file each in the directory, whose record is deployed.
func (d *Linux) managed(
	ctx context.Context,
) (map[string]string, error) {
	managed := map[string]string{}
	dirEntries, err := d.fs.ReadDir(d.dir)
	if errors.Is(err, fs.ErrNotExist) {
		// No directory yet means osapi has written nothing.
		return managed, nil
	}
	if err != nil {
		return nil, fmt.Errorf("sysctl list: %w", err)
	}

	for _, dirEntry := range dirEntries {
		if dirEntry.IsDir() || !strings.HasPrefix(dirEntry.Name(), "osapi-") {
			continue
		}
		entry, err := d.buildEntryFromState(ctx, d.dir+"/"+dirEntry.Name())
		if err != nil {
			return nil, fmt.Errorf("sysctl list: %w", err)
		}
		if entry != nil {
			managed[entry.Key] = entry.Value
		}
	}

	return managed, nil
}

// value is a parameter's file content as one line: a value of several fields,
// which the kernel separates with tabs, is joined with single spaces, the way
// it is written in a conf file.
func value(
	data []byte,
) string {
	return strings.Join(strings.Fields(string(data)), " ")
}

// buildEntryFromState creates an Entry from file-state KV metadata.
// Returns nil if the entry is not managed or has been undeployed, and the
// error of a record or a store that cannot be read.
func (d *Linux) buildEntryFromState(
	ctx context.Context,
	path string,
) (*Entry, error) {
	st, err := behavior.Call(
		ctx,
		managedfile.Behavior,
		managedfile.Status,
		d.files,
		managedfile.GetInput{Path: path},
	)
	if err != nil {
		return nil, err
	}
	key, ok := st.Record.Metadata["key"]
	if !st.Deployed || !ok {
		return nil, nil
	}

	return &Entry{
		Key:   key,
		Value: st.Record.Metadata["value"],
	}, nil
}

// confPath returns the conf file path for a sysctl key, such as
// /etc/sysctl.d/osapi-net.ipv4.ip_forward.conf.
func (d *Linux) confPath(
	key string,
) string {
	return d.dir + "/osapi-" + key + ".conf"
}

// validateKey checks that a sysctl key is safe for use in a file path.
func validateKey(
	key string,
) error {
	if !validKey.MatchString(key) {
		return fmt.Errorf(
			"invalid sysctl key %q: must match %s",
			key,
			validKey.String(),
		)
	}

	return nil
}

// validateValue checks that a sysctl value contains no line breaks, which
// would let it inject additional lines into the conf file. The value
// itself is not included in the error since it may be long.
func validateValue(
	value string,
) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("value must not contain line breaks")
	}

	return nil
}
