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

package rescue

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/networkmanager"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

const (
	tracer = "osapi-rescue"

	changeFile     = "change.json"
	resultFile     = "result.json"
	announcedFile  = "announced"
	handledFile    = "handled"
	outcomeFile    = "rolled-back.json"
	beforeDir      = "before"
	followersDir   = "followers"
	stateName      = "state"
	confirmSuffix  = ".confirm"
	rescueSuffix   = ".rescue"
	rolledBackName = ".rolled-back"
	reportedSuffix = ".reported"
	checkSuffix    = ".check"
	abortFile      = "abort"
	// checkpointFile is the path of the checkpoint of NetworkManager in the
	// directory of the rescue: "" when the change has none.
	checkpointFile = "checkpoint"
	requestFile    = "request.json"
	// checkOutput is the suffix of the file in CheckDir with the output of a
	// check that failed, and maxOutput is the most of it that the agent gets.
	checkOutput = ".output"
	maxOutput   = 64 << 10
	maxFile     = 1 << 20

	// RescueDir is where the rescue keeps what it writes: the copy of the
	// tried config, and its outcome. Root makes it, and the agent can read it
	// and cannot write in it, so root never writes through a link of the
	// agent. Root owns each directory above it, and no other user can write
	// one, so the agent cannot rename a directory on the path. The agent
	// keeps its own files in Dir.
	RescueDir = "/var/lib/osapi/privileged/rescue"
	// CheckDir is where root builds the tree of a check of a new config.
	CheckDir = "/run/osapi/rescue-check"
)

// abortPoll is how often the rescue unit looks for the abort of its change.
var abortPoll = 200 * time.Millisecond

// abortWait is how long Abort waits for the rescue unit to roll back.
var abortWait = 30 * time.Second

var (
	// ErrNotPending is a job that has no pending change on the host: it was
	// confirmed, or it never made one.
	ErrNotPending = errors.New("no pending change")
	// ErrRolledBack is a job whose change the rescue already rolled back.
	ErrRolledBack = errors.New("the change was already rolled back")
)

// rescuer is how the rescue of a provider applies the restored state: the
// directory of the config that the change tried, which the rescue copies
// before it restores the files, and the command that it then runs with that
// copy. The rescue takes both from here, not from the snapshot, so the
// snapshot cannot name a command.
type rescuer struct {
	configDir string
	command   func(stateDir string) []string
	// check is the command that validates a tree of the config, rooted at
	// root.
	check func(root string) []string
	// extension is the suffix of the config files that a check copies.
	extension string
	// files is the pattern of the names in configDir that osapi writes, and
	// thus the only files that a rescue puts back.
	files string
	// checkpoint is whether the rescue keeps a checkpoint of NetworkManager
	// for the trial, and rolls it back first.
	checkpoint bool
	// load is the command that loads a file that the rescue put back or
	// removed, and up the one that activates a file that it put back when no
	// checkpoint rolled the device back.
	load func(path string) []string
	up   func(path string) []string
	// key is the kernel parameter that a file sets, for a rescue that sets
	// the kernel back too: a conf file that the rescue removes leaves its
	// value in the kernel. The unit keeps the value of each key before the
	// change, and the rescue sets it back with sysctl -w.
	key func(path string) (string, bool)
	// perm is the most of the mode of a file that the rescue puts back, or 0
	// for 0600: a netplan file can hold a secret. sysctl reads its conf
	// files as the agent, so they keep 0644.
	perm fs.FileMode
}

// SysctlFiles is the pattern of the conf files that osapi writes in the
// directory of behaviors.sysctl.dir. The sysctl behavior declares its writes
// with it, and the rescue puts back only the files that match it.
const SysctlFiles = "osapi-*.conf"

// SysctlProc is where the kernel shows its parameters, one file each, the
// dots of a key being the directories of its path. The sysctl behavior reads
// the keys there, and the rescue keeps the value of a key from there.
const SysctlProc = "/proc/sys"

// valueSuffix is the suffix of the file in the copy from before the change
// that keeps the value of the kernel of a key.
const valueSuffix = ".value"

// SysctlKey is a kernel parameter name: letters, digits, dots, underscores
// and hyphens. A slash or a space is refused, so a key cannot leave the
// directory in a file name. The first character is a letter or a digit, so
// sysctl does not read the key as an option, such as -p. Each dot is between
// two parts that are not empty: sysctl -w sets net..ipv4.ip_default_ttl as
// net.ipv4.ip_default_ttl, but the patterns of network and refused do not
// match the first spelling. The sysctl behavior takes only a key that
// matches it, and the rescue sets back only such a key.
const SysctlKey = `^[a-zA-Z0-9][a-zA-Z0-9_-]*(\.[a-zA-Z0-9_-]+)*$`

var sysctlKey = pattern.New(SysctlKey)

// sysctlKeyOf is the key of the conf file path of osapi, such as
// net.ipv4.ip_forward for osapi-net.ipv4.ip_forward.conf.
func sysctlKeyOf(
	path string,
) (string, bool) {
	key := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "osapi-"), ".conf")

	return key, sysctlKey.MatchString(key)
}

// NetplanFiles is the pattern of the netplan files that osapi writes in
// /etc/netplan. The provider of netconfig for the Debian family declares its
// writes with it, and the rescue puts back only the files that match it.
const NetplanFiles = "osapi-*.yaml"

// NetworkManagerFiles is the pattern of the profiles that osapi writes in
// the keyfile directory of NetworkManager. The provider of netconfig for the
// other families writes them, and the rescue puts back only these files.
const NetworkManagerFiles = "osapi-*.nmconnection"

// checkpointMargin is how much later than the rescue the checkpoint of
// NetworkManager rolls back by itself: only when the rescue did not run.
const checkpointMargin = 30 * time.Second

// rescuers is the rescue of each provider of a behavior, by the platform
// that the provider is declared for, as behavior.Platform names it. netplan
// apply --state deletes each virtual interface that the tried config defines
// and the restored one does not, as the revert of netplan try does: a plain
// netplan apply leaves it. osapi itself never deletes an interface.
var rescuers = map[string]map[string]rescuer{
	"netconfig": {
		"debian": {
			configDir: "/etc/netplan",
			command: func(stateDir string) []string {
				return []string{"netplan", "apply", "--state", stateDir}
			},
			extension: ".yaml",
			files:     NetplanFiles,
			check: func(root string) []string {
				return []string{"netplan", "generate", "--root-dir", root}
			},
		},
		// NetworkManager has no command that restores a tree, so the rescue
		// rolls the checkpoint back, puts each file back and loads it, and
		// activates a profile that no checkpoint put back, as after a
		// reboot.
		"linux": {
			configDir:  "/etc/NetworkManager/system-connections",
			extension:  ".nmconnection",
			files:      NetworkManagerFiles,
			checkpoint: true,
			load: func(path string) []string {
				return []string{"nmcli", "connection", "load", path}
			},
			up: func(path string) []string {
				return []string{"nmcli", "connection", "up", "id", profileOf(path)}
			},
		},
	},
	// sysctl has no command that loads a tree of files: the rescue puts the
	// conf file back, or removes it, and sets the key to the value that the
	// unit kept. behaviors.sysctl.dir moves the conf files, and OnConfigDir
	// moves the rescue with them.
	"sysctl": {
		"linux": {
			configDir: "/etc/sysctl.d",
			files:     SysctlFiles,
			key:       sysctlKeyOf,
			perm:      0o644,
		},
	},
}

// profileOf is the profile of NetworkManager in the file path, as osapi
// names it: osapi-eth0 for osapi-eth0.nmconnection.
func profileOf(
	path string,
) string {
	return strings.TrimSuffix(filepath.Base(path), ".nmconnection")
}

// interfaces is the interface of each profile of osapi that c changes. The
// record is the agent's, so a path that confine refuses names none.
func (s *Store) interfaces(
	r rescuer,
	c Change,
) []string {
	var out []string
	for _, f := range c.Files {
		if s.confine(r, f.Path) != nil {
			continue
		}
		name := strings.TrimPrefix(profileOf(f.Path), "osapi-")
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}

	return out
}

// platformLinux is the platform of the provider of each Linux host whose own
// platform a behavior does not declare, as behavior.PlatformLinux is.
const platformLinux = "linux"

// rescuer is the rescue of the provider of behavior on the platform of the
// store: the one declared for that platform, or else the one for linux, as
// the agent picks a provider. The platform comes from the host, not from
// the snapshot, so a snapshot cannot pick the commands that root runs.
func (s *Store) rescuer(
	behavior string,
) (rescuer, bool) {
	byPlatform, ok := rescuers[behavior]
	if !ok {
		return rescuer{}, false
	}
	r, ok := byPlatform[s.platform]
	if !ok {
		r, ok = byPlatform[platformLinux]
	}
	if dir, moved := s.configDirs[behavior]; ok && moved {
		r.configDir = dir
	}

	return r, ok
}

// Reapply is the command that the rescue of a change of behavior runs on the
// platform of the store, with the copy of the tried config in stateDir, or
// nil when it runs none.
func (s *Store) Reapply(
	behavior string,
	stateDir string,
) []string {
	r, ok := s.rescuer(behavior)
	if !ok || r.command == nil {
		return nil
	}

	return r.command(stateDir)
}

// SetBack is the command that the rescue of a change of behavior runs on the
// platform of the store to set the key of the file path back to value, or
// nil when it sets no key back.
func (s *Store) SetBack(
	behavior string,
	path string,
	value string,
) []string {
	r, ok := s.rescuer(behavior)
	if !ok {
		return nil
	}

	return r.setBack(path, value)
}

// Store keeps the snapshots of the pending changes in a directory, and
// starts and stops their rescue units.
type Store struct {
	fs  avfs.VFS
	run Runner
	dir string
	// rescueRoot is RescueDir, or another directory in tests on a real
	// filesystem.
	rescueRoot string
	now        func() time.Time
	// onStep is a hook of tests: it runs before each component of a read of the
	// snapshot is opened.
	onStep func(string)
	// owner replaces the owner check in tests.
	owner func(uid, rootUID uint32) bool
	// rootCheck replaces rootOnly in tests on a real filesystem, whose
	// temporary directory a user owns.
	rootCheck func(dir string) error
	// platform is the platform of the host, as gohai's family.Detect names
	// it, which picks the rescue of each behavior.
	platform string
	// configDirs is the config directory of the rescue of each behavior
	// whose setting moves its files, such as behaviors.sysctl.dir.
	configDirs map[string]string
	// dial connects to NetworkManager, for a rescue that keeps a checkpoint.
	dial func() (Checkpoints, func() error, error)
	// broker runs the step that destroys the checkpoint of a confirmed
	// change.
	broker Escalator
	// root runs the calls for a change of a behavior, such as the start of
	// its rescue unit, in the agent: the broker takes each as a call of that
	// behavior. When it is nil, run runs them.
	root host.Root
}

// dialNetworkManager connects to NetworkManager on the system bus.
func dialNetworkManager() (Checkpoints, func() error, error) {
	return networkmanager.Dial()
}

// New is the store in Dir.
func New(
	vfs avfs.VFS,
	run Runner,
) *Store {
	return NewAt(vfs, run, Dir, time.Now)
}

// NewAt is the store in dir, with the clock now.
func NewAt(
	vfs avfs.VFS,
	run Runner,
	dir string,
	now func() time.Time,
) *Store {
	return &Store{
		fs: vfs, run: run, dir: dir, rescueRoot: RescueDir, now: now, dial: dialNetworkManager,
	}
}

// OnPlatform sets the platform of the host, as gohai's family.Detect names
// it, such as debian, and returns the store. It picks the rescue of each
// behavior: the one of the provider that the agent builds on that host.
func (s *Store) OnPlatform(
	platform string,
) *Store {
	s.platform = platform

	return s
}

// OnConfigDir sets the config directory of the rescue of behavior to dir,
// the directory that the setting of the agent moves its files to, such as
// behaviors.sysctl.dir, and returns the store. The rescue then accepts only
// a file directly in dir. The directory comes from the config of the host,
// not from the snapshot. A dir that is not absolute keeps the default.
func (s *Store) OnConfigDir(
	behavior string,
	dir string,
) *Store {
	if !filepath.IsAbs(dir) {
		return s
	}
	if s.configDirs == nil {
		s.configDirs = map[string]string{}
	}
	s.configDirs[behavior] = filepath.Clean(dir)

	return s
}

// OnBroker sets the broker that runs the step that destroys the checkpoint
// of a confirmed change, and returns the store.
func (s *Store) OnBroker(
	broker Escalator,
) *Store {
	s.broker = broker

	return s
}

// OnRoot sets the broker that runs the calls for a change of each behavior,
// as calls of that behavior, and returns the store.
func (s *Store) OnRoot(
	root host.Root,
) *Store {
	s.root = root

	return s
}

// runner is the Runner of the calls for a change of behavior. The store
// runs only privileged commands through it, so it needs no Exec.
func (s *Store) runner(
	behavior string,
) Runner {
	if s.root == nil {
		return s.run
	}

	return host.RootExec(nil, s.root, behavior)
}

// Now is the time of the store's clock.
func (s *Store) Now() time.Time {
	return s.now()
}

// TemplateUnit is the systemd template of the rescue of a job, which
// osapi install writes: its instance is the job. The unit
// runs osapi agent rescue --wait --job <job>, so the command that root runs
// is in a file that the agent cannot change.
const TemplateUnit = "osapi-rescue@"

// UnitArg is the argument of a declared call that names the instance of
// template for one job: the lowercase UUID of the job, then .service. A
// behavior whose change can be pending declares the start and the stop of
// the rescue unit with it.
func UnitArg(
	template string,
) behavior.RootArg {
	hex := func(n int) behavior.Segment { return behavior.Class("[0-9a-f]", n) }

	return behavior.Arg(behavior.Lit(template), hex(8), behavior.Lit("-"), hex(4),
		behavior.Lit("-"), hex(4), behavior.Lit("-"), hex(4), behavior.Lit("-"), hex(12),
		behavior.Lit(".service"))
}

// Unit is the instance of the rescue unit for job: it waits until the
// rescue time, then rolls the change back. Stopping it disarms the rescue.
func Unit(
	job string,
) string {
	return TemplateUnit + job + ".service"
}

// Begin writes the snapshot of c and starts the rescue unit of the job, which
// rolls the change back at c.RescueAt. The unit is Type=notify: systemctl
// start returns when the unit loaded and checked the job, and kept its own
// copy of the files that the rescue puts back, so a unit that ends at once
// fails the start. When the unit does not start, the snapshot is removed and
// the change must not be made.
func (s *Store) Begin(
	ctx context.Context,
	c Change,
) (err error) {
	ctx, span := opspan.Start(ctx, tracer, "pending.begin",
		attribute.String("osapi.job.id", c.JobID),
		attribute.String("osapi.pending.behavior", c.Behavior),
		attribute.String("osapi.pending.rescue_at", c.RescueAt.UTC().Format(time.RFC3339)),
	)
	defer func() { err = opspan.End(span, err) }()

	if err := validJob(c.JobID); err != nil {
		return err
	}
	if c.Requester == "" {
		c.Requester = behavior.RequesterOf(ctx)
	}
	p := s.path(c.JobID, "")
	if err := s.fs.MkdirAll(p, 0o700); err != nil {
		return fmt.Errorf("make the snapshot of %s: %w", c.JobID, err)
	}
	if err := s.writeJSON(filepath.Join(p, changeFile), c); err != nil {
		//nolint:errcheck // best effort: the error of the write is returned
		_ = s.fs.RemoveAll(p)

		return err
	}
	out, err := s.runner(c.Behavior).RunPrivilegedCmd(ctx, "systemctl",
		[]string{"start", Unit(c.JobID)})
	if err != nil {
		//nolint:errcheck // best effort: the error of the start is returned
		_ = s.fs.RemoveAll(p)

		return fmt.Errorf("start the rescue unit %s: %w", Unit(c.JobID), withOutput(err, out))
	}
	return nil
}

// Extend adds files to the pending change of job, when one job makes more
// than one change. The timer stays as it is.
func (s *Store) Extend(
	ctx context.Context,
	job string,
	files []File,
) (err error) {
	_, span := opspan.Start(ctx, tracer, "pending.extend", attribute.String("osapi.job.id", job))
	defer func() { err = opspan.End(span, err) }()

	p := s.path(job, "")
	c, err := s.readChange(p)
	if err != nil {
		return err
	}
	c.Files = append(c.Files, files...)

	return s.writeJSON(filepath.Join(p, changeFile), c)
}

// Confirm makes the change of job managed: it stops the rescue unit and
// keeps the snapshot as a confirm that is not finished. It gives the change
// and the result that the job saved. The caller settles the records and
// writes the final result, then calls FinishConfirm: a confirm that fails
// or is interrupted before then is given again, by Confirm or by Confirmed,
// until it finishes. A change that the rescue rolled back is ErrRolledBack,
// and one that is not pending, or whose confirm finished, is ErrNotPending.
func (s *Store) Confirm(
	ctx context.Context,
	job string,
) (c Change, result []byte, err error) {
	ctx, span := opspan.Start(ctx, tracer, "pending.confirm", attribute.String("osapi.job.id", job))
	defer func() { err = opspan.End(span, err) }()

	if err := validJob(job); err != nil {
		return Change{}, nil, err
	}
	p := s.path(job, confirmSuffix)
	// The rename decides between the confirm and the rescue: the one that
	// renames the snapshot first has it. A confirm that began and did not
	// finish has the snapshot already.
	if err := s.fs.Rename(s.path(job, ""), p); err != nil {
		if _, statErr := s.fs.Stat(p); statErr != nil {
			if _, statErr := s.fs.Stat(s.path(job, rolledBackName)); statErr == nil {
				return Change{}, nil, ErrRolledBack
			}
			// Only a snapshot that is not there is ErrNotPending. A rename that
			// the host refuses fails the confirm, so the controller does not
			// take the change as confirmed.
			if !errors.Is(err, fs.ErrNotExist) {
				return Change{}, nil, fmt.Errorf("keep the snapshot of %s: %w", job, err)
			}

			return Change{}, nil, ErrNotPending
		}
	}
	c, result, err = s.confirmed(p)
	// The confirm is a job of the agent, not a method of a behavior: the
	// broker gets the behavior that made the change as the requester.
	ctx = behavior.WithRequester(ctx, c.Requester)
	s.disarm(ctx, s.runner(c.Behavior), job)
	if err == nil {
		// A checkpoint that stays would roll the confirmed change back at its
		// timeout. A destroy that fails leaves the confirm to the next one.
		err = s.destroyCheckpoint(ctx, c, job)
	}

	return c, result, err
}

// destroyCheckpoint has root destroy the checkpoint of NetworkManager of the
// change c of job, through the step of the broker, when its rescue keeps
// one.
func (s *Store) destroyCheckpoint(
	ctx context.Context,
	c Change,
	job string,
) error {
	if r, ok := s.rescuer(c.Behavior); !ok || !r.checkpoint {
		return nil
	}
	if s.broker == nil {
		return fmt.Errorf("destroy the checkpoint of %s: the agent has no broker", job)
	}
	if _, err := s.broker.Escalate(ctx, c.Behavior, CheckpointStep,
		CheckpointInput{Job: job}); err != nil {
		return fmt.Errorf("destroy the checkpoint of %s: %w", job, err)
	}

	return nil
}

// CheckpointStep is the privileged step that destroys the checkpoint of a
// confirmed change, which netconfig declares.
const CheckpointStep = "checkpoint-destroy"

// DestroyCheckpoint destroys the checkpoint of NetworkManager that the
// rescue unit of job made, as root: the step of the broker runs it at the
// confirm. It reads the checkpoint from the directory of the rescue, which
// root owns, not from the agent. A job with no checkpoint, or whose
// checkpoint NetworkManager does not have, is done.
func (s *Store) DestroyCheckpoint(
	ctx context.Context,
	job string,
) (destroyed bool, err error) {
	if err := validJob(job); err != nil {
		return false, err
	}
	ctx, span := opspan.Start(ctx, tracer, "pending.checkpoint_destroy",
		attribute.String("osapi.job.id", job))
	defer func() { err = opspan.End(span, err) }()
	cp, err := s.checkpointOf(job)
	if err != nil || cp == "" {
		return false, err
	}
	span.SetAttributes(attribute.String("osapi.pending.checkpoint", cp))
	cps, closeFn, err := s.dial()
	if err != nil {
		return false, err
	}
	//nolint:errcheck // a close of the connection to NetworkManager that fails changes nothing
	defer func() { _ = closeFn() }()
	if err := cps.Destroy(ctx, cp); err != nil {
		return false, err
	}

	return true, nil
}

// checkpointOf is the checkpoint that the rescue unit of job made: "" when
// it made none, or keeps no file of it.
func (s *Store) checkpointOf(
	job string,
) (string, error) {
	// The directory of the rescue is root's, as for the copies that restore
	// reads: the read does not walk from the snapshot of the agent, which
	// the step of the confirm cannot open.
	p := filepath.Join(s.rescueDir(job), checkpointFile)
	info, err := s.fs.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("read the checkpoint of %s: not a regular file", job)
	}
	data, err := s.fs.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("read the checkpoint of %s: %w", job, err)
	}
	var cp string
	if err := json.Unmarshal(data, &cp); err != nil {
		return "", fmt.Errorf("read the checkpoint of %s: %w", job, err)
	}

	return cp, nil
}

// keepCheckpoint makes the checkpoint of NetworkManager for the trial of
// the change c of job, and keeps its path in the directory of the rescue,
// before the change runs. A unit that starts again uses the checkpoint of
// its first start, and never makes a second one: NetworkManager refuses a
// second checkpoint of a device, and the change can have run.
func (s *Store) keepCheckpoint(
	ctx context.Context,
	r rescuer,
	job string,
	c Change,
) (err error) {
	p := filepath.Join(s.rescueDir(job), checkpointFile)
	if _, err := s.fs.Lstat(p); err == nil {
		return nil
	}
	ctx, span := opspan.Start(ctx, tracer, "pending.checkpoint_create",
		attribute.String("osapi.job.id", job))
	defer func() { err = opspan.End(span, err) }()
	cps, closeFn, err := s.dial()
	if err != nil {
		return err
	}
	//nolint:errcheck // a close of the connection to NetworkManager that fails changes nothing
	defer func() { _ = closeFn() }()
	timeout := max(c.RescueAt.Sub(s.now()), 0) + checkpointMargin
	cp, err := cps.Create(ctx, s.interfaces(r, c), timeout)
	if err != nil {
		return err
	}
	span.SetAttributes(attribute.String("osapi.pending.checkpoint", cp))

	return s.writeRoot(ctx, p, cp)
}

// rollbackCheckpoint rolls back the checkpoint that the rescue unit of job
// kept, and reports whether NetworkManager rolled the
// devices back. A checkpoint that NetworkManager lost, at a reboot or a
// restart, did not roll back, and is no error.
func (s *Store) rollbackCheckpoint(
	ctx context.Context,
	job string,
) (rolled bool, err error) {
	cp, err := s.checkpointOf(job)
	if err != nil || cp == "" {
		return false, err
	}
	ctx, span := opspan.Start(ctx, tracer, "pending.checkpoint_rollback",
		attribute.String("osapi.job.id", job),
		attribute.String("osapi.pending.checkpoint", cp))
	defer func() { err = opspan.End(span, err) }()
	cps, closeFn, err := s.dial()
	if err != nil {
		return false, err
	}
	//nolint:errcheck // a close of the connection to NetworkManager that fails changes nothing
	defer func() { _ = closeFn() }()
	err = cps.Rollback(ctx, cp)
	if errors.Is(err, networkmanager.ErrNoCheckpoint) {
		return false, nil
	}

	return err == nil, err
}

// Confirmed is the confirm of job that began and did not finish, with the
// change and the result that the job saved, or ErrNotPending.
func (s *Store) Confirmed(
	job string,
) (Change, []byte, error) {
	if err := validJob(job); err != nil {
		return Change{}, nil, err
	}

	return s.confirmed(s.path(job, confirmSuffix))
}

func (s *Store) confirmed(
	p string,
) (Change, []byte, error) {
	if _, err := s.fs.Stat(p); err != nil {
		return Change{}, nil, ErrNotPending
	}
	c, err := s.readChange(p)
	// A change with no result has none yet. A result that is there and does
	// not read is lost, so the confirm says so.
	result, rerr := s.fs.ReadFile(filepath.Join(p, resultFile))
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		err = errors.Join(err, fmt.Errorf("read the result: %w", rerr))
	}

	return c, result, err
}

// ConfirmFollowers is each job that repeated the change of job while it was
// pending, for the confirm of job that did not finish.
func (s *Store) ConfirmFollowers(
	job string,
) []Follower {
	if validJob(job) != nil {
		return nil
	}

	return s.followers(s.path(job, confirmSuffix))
}

// Follow records that follower repeated the change that job has pending, so
// the confirm or the rescue of job gives follower its final result. It adds
// the result of the repeat when called again. A job whose confirm or rescue is
// finished and reported is ErrNotPending: the repeat then fails, and the
// caller sends it again.
func (s *Store) Follow(
	job string,
	follower string,
	result []byte,
) error {
	if err := validJob(job); err != nil {
		return err
	}
	if err := validJob(follower); err != nil {
		return err
	}
	// A change whose confirm or rescue is not reported yet still takes the
	// follower, which the agent finishes in the same step as the change.
	p := ""
	for _, suffix := range []string{"", confirmSuffix, rescueSuffix, rolledBackName} {
		if suffix == rolledBackName && s.Reported(job) {
			continue
		}
		if _, err := s.fs.Stat(s.path(job, suffix)); err == nil {
			p = s.path(job, suffix)

			break
		}
	}
	if p == "" {
		return ErrNotPending
	}
	if err := s.fs.MkdirAll(filepath.Join(p, followersDir), 0o700); err != nil {
		return fmt.Errorf("follow %s: %w", job, err)
	}
	if err := s.fs.WriteFile(filepath.Join(p, followersDir, follower), result, 0o600); err != nil {
		return fmt.Errorf("follow %s: %w", job, err)
	}

	return nil
}

// followers is each follower that the snapshot in p has.
func (s *Store) followers(
	p string,
) []Follower {
	entries, err := s.fs.ReadDir(filepath.Join(p, followersDir))
	if err != nil {
		return nil
	}
	var out []Follower
	for _, e := range entries {
		if !e.Type().IsRegular() || validJob(e.Name()) != nil {
			continue
		}
		//nolint:errcheck // a result that does not read gives the follower no result: its job completes, as the change did
		data, _ := s.fs.ReadFile(filepath.Join(p, followersDir, e.Name()))
		out = append(out, Follower{Job: e.Name(), Result: data})
	}

	return out
}

// Confirming is each job whose confirm began and did not finish, such as one
// that an agent restart or a failed write stopped. The agent finishes each.
func (s *Store) Confirming() ([]string, error) {
	entries, err := s.fs.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	var jobs []string
	for _, e := range entries {
		if job, ok := strings.CutSuffix(e.Name(), confirmSuffix); ok {
			jobs = append(jobs, job)
		}
	}

	return jobs, nil
}

// FinishConfirm removes the snapshot of the confirm of job, after the
// records are settled and the final result is written.
func (s *Store) FinishConfirm(
	job string,
) error {
	if err := validJob(job); err != nil {
		return err
	}
	if err := s.fs.RemoveAll(s.path(job, confirmSuffix)); err != nil {
		return fmt.Errorf("remove the snapshot of %s: %w", job, err)
	}

	return nil
}

// Rescue rolls the change of job back, as root: it copies the config that the
// change tried, puts back each file, and runs the command of the behavior
// with the copy. It keeps what it did for the agent, which reports it and
// calls Forget. A job with no pending change is ErrNotPending. A rescue that
// an earlier run left half done is finished first.
func (s *Store) Rescue(
	ctx context.Context,
	job string,
	reason string,
) (Outcome, error) {
	if err := validJob(job); err != nil {
		return Outcome{}, err
	}
	p := s.path(job, rescueSuffix)
	if _, err := s.fs.Lstat(p); err != nil {
		if err := s.fs.Rename(s.path(job, ""), p); err != nil {
			return Outcome{}, ErrNotPending
		}
	}
	s.disarm(ctx, s.run, job)

	return s.finish(ctx, job, p, reason)
}

// RescueWhenDue waits until the rescue time of the change of job, then rolls
// it back, as the rescue unit of the job does. ready is called when the job
// is loaded and checked, and the unit kept its own copy of the files that a
// rescue puts back, which is when the unit tells systemd that it runs: the
// agent changes the files only after that.
// It does not stop the unit, which is the process that runs it. A change
// that Abort asked to roll back at once is rolled back at once. A rescue that
// an earlier run left half done is finished first, with no wait. It gives
// whether it rolled the change back: a job whose change is confirmed first
// is ErrNotPending, and a ctx that ends first, as it does when a confirm stops
// the unit, is not an error.
func (s *Store) RescueWhenDue(
	ctx context.Context,
	job string,
	ready func(),
) (bool, error) {
	if err := validJob(job); err != nil {
		return false, err
	}
	p := s.path(job, rescueSuffix)
	if _, err := s.fs.Lstat(p); err == nil {
		ready()
		_, err := s.finish(ctx, job, p, "")

		return err == nil, err
	}
	c, err := s.Get(job)
	if err != nil {
		return false, err
	}
	r, ok := s.rescuer(c.Behavior)
	if !ok {
		return false, fmt.Errorf("behavior %q has no rescue on %q", c.Behavior, s.platform)
	}
	if err := s.keepBefore(r, c); err != nil {
		return false, err
	}
	if r.checkpoint {
		if err := s.keepCheckpoint(ctx, r, job, c); err != nil {
			return false, err
		}
	}
	ready()
	reason := ""
	for s.now().Before(c.RescueAt) {
		if r, aborted := s.aborted(job); aborted {
			reason = r

			break
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(min(abortPoll, c.RescueAt.Sub(s.now()))):
		}
	}
	if err := s.fs.Rename(s.path(job, ""), p); err != nil {
		return false, ErrNotPending
	}
	_, err = s.finish(ctx, job, p, reason)

	return err == nil, err
}

// aborted is whether Abort asked the unit of job to roll the change back at
// once, with its reason.
func (s *Store) aborted(
	job string,
) (string, bool) {
	data, err := s.readRegular(filepath.Join(s.path(job, ""), abortFile))
	if err != nil {
		return "", false
	}

	return string(data), true
}

// RescueAll rolls back each pending change, as the boot does: after a
// reboot the controller cannot confirm a change from before it. It also
// finishes a rescue that a reboot or a kill stopped. It leaves a confirm that
// a reboot stopped: the change is confirmed, and the agent finishes it. It
// gives each job that it rolled back.
func (s *Store) RescueAll(
	ctx context.Context,
	reason string,
) ([]string, error) {
	entries, err := s.fs.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	var jobs []string
	var errs []error
	for _, e := range entries {
		name := e.Name()
		job, suffix, _ := strings.Cut(name, ".")
		switch "." + suffix {
		case ".", rescueSuffix:
			if _, err := s.Rescue(ctx, job, reason); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", job, err))

				continue
			}
			jobs = append(jobs, job)
		}
	}

	return jobs, errors.Join(errs...)
}

// Abort rolls the change of job back at once, for a change whose own step
// failed, such as netplan apply, and removes what the rescue kept: the job
// reports the failure itself. The rescue unit of the job does the roll back,
// because it runs as root and the agent may not: Abort asks it with a file in
// the snapshot, and waits for it.
func (s *Store) Abort(
	ctx context.Context,
	job string,
	reason string,
) error {
	if err := validJob(job); err != nil {
		return err
	}
	if _, err := s.fs.Stat(s.path(job, "")); err != nil {
		return ErrNotPending
	}
	if err := s.fs.WriteFile(
		filepath.Join(s.path(job, ""), abortFile),
		[]byte(reason),
		0o600,
	); err != nil {
		return fmt.Errorf("ask the rescue of %s to roll back: %w", job, err)
	}
	deadline := time.Now().Add(abortWait)
	for {
		if _, err := s.fs.Stat(s.path(job, rolledBackName)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the rescue unit of %s did not roll the change back: "+
				"it does at the rescue time", job)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(abortPoll / 4):
		}
	}
	o := s.outcome(job)
	//nolint:errcheck // the agent reports a record that stays, and removes it, at its next pass
	_ = s.Forget(job)
	if len(o.Errors) > 0 {
		return fmt.Errorf("roll back: %s", strings.Join(o.Errors, "; "))
	}

	return nil
}

// List is each pending change, the first rescue first.
func (s *Store) List() ([]Change, error) {
	entries, err := s.fs.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Change{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	changes := []Change{}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".") {
			continue
		}
		c, err := s.readChange(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		changes = append(changes, c)
	}
	sort.Slice(
		changes,
		func(i, j int) bool { return changes[i].RescueAt.Before(changes[j].RescueAt) },
	)

	return changes, nil
}

// Get is the pending change of job, or ErrNotPending.
func (s *Store) Get(
	job string,
) (Change, error) {
	if err := validJob(job); err != nil {
		return Change{}, err
	}
	c, err := s.readChange(s.path(job, ""))
	if errors.Is(err, fs.ErrNotExist) {
		return Change{}, ErrNotPending
	}

	return c, err
}

// SaveResult keeps the result of job, which the confirm writes as its final
// result.
func (s *Store) SaveResult(
	job string,
	result []byte,
) error {
	if err := s.fs.WriteFile(
		filepath.Join(s.path(job, ""), resultFile),
		result,
		0o600,
	); err != nil {
		return fmt.Errorf("save the result of %s: %w", job, err)
	}

	return nil
}

// Result is the result that job saved.
func (s *Store) Result(
	job string,
) ([]byte, error) {
	return s.fs.ReadFile(filepath.Join(s.path(job, ""), resultFile))
}

// Announced is whether the controller has the pending result of job.
func (s *Store) Announced(
	job string,
) bool {
	_, err := s.fs.Stat(filepath.Join(s.path(job, ""), announcedFile))

	return err == nil
}

// MarkAnnounced records that the controller has the pending result of job.
func (s *Store) MarkAnnounced(
	job string,
) error {
	return s.fs.WriteFile(filepath.Join(s.path(job, ""), announcedFile), nil, 0o600)
}

// Handled is whether the job of the change tried to write its pending
// result. Until then, the job runs, and the reporter writes nothing.
func (s *Store) Handled(
	job string,
) bool {
	_, err := s.fs.Stat(filepath.Join(s.path(job, ""), handledFile))

	return err == nil
}

// MarkHandled records that the job of the change tried to write its pending
// result.
func (s *Store) MarkHandled(
	job string,
) error {
	return s.fs.WriteFile(filepath.Join(s.path(job, ""), handledFile), nil, 0o600)
}

// RolledBack is each change that the rescue rolled back and that the agent
// has not reported.
func (s *Store) RolledBack() ([]RolledBack, error) {
	entries, err := s.fs.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	var out []RolledBack
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), rolledBackName) {
			continue
		}
		p := filepath.Join(s.dir, e.Name())
		c, err := s.readChange(p)
		if err != nil {
			c = Change{JobID: strings.TrimSuffix(e.Name(), rolledBackName)}
		}
		out = append(out, RolledBack{
			Change:    c,
			Outcome:   s.outcome(strings.TrimSuffix(e.Name(), rolledBackName)),
			Followers: s.followers(p),
		})
	}

	return out, nil
}

// Forget removes what the rescue kept of job, after the agent reported it,
// and the mark that it reported it.
func (s *Store) Forget(
	job string,
) error {
	if err := s.fs.RemoveAll(s.path(job, rolledBackName)); err != nil {
		return fmt.Errorf("remove the rescue of %s: %w", job, err)
	}
	//nolint:errcheck // a job that was not reported has no mark, and a mark that stays names a job that does not come again
	_ = s.fs.Remove(s.path(job, reportedSuffix))

	return nil
}

// Reported is whether the agent wrote the final result of the rescue of
// job. The mark is a file in the store directory, which the agent owns, so
// it can write it also when it cannot remove what the rescue kept.
func (s *Store) Reported(
	job string,
) bool {
	_, err := s.fs.Stat(s.path(job, reportedSuffix))

	return err == nil
}

// MarkReported records that the agent wrote the final result of the rescue
// of job, so the agent does not write it again.
func (s *Store) MarkReported(
	job string,
) error {
	if err := validJob(job); err != nil {
		return err
	}

	return s.fs.WriteFile(s.path(job, reportedSuffix), nil, 0o600)
}

// outcome is what the rescue of job did, from the directory of the rescue.
func (s *Store) outcome(
	job string,
) Outcome {
	var o Outcome
	if data, err := s.fs.ReadFile(filepath.Join(s.rescueDir(job), outcomeFile)); err == nil {
		// An outcome that does not parse does not show a clean roll back.
		if err := json.Unmarshal(data, &o); err != nil {
			o.Errors = append(o.Errors, fmt.Sprintf("read the outcome of the rescue: %v", err))
		}
	}

	return o
}

func (s *Store) rescueDir(
	job string,
) string {
	return filepath.Join(s.rescueRoot, job)
}

// finish runs the rescue of the change in p, the snapshot that Rescue renamed
// to <job>.rescue. It can run again on the same p: a rescue that was killed
// resumes, and each step does its work the same way a second time. What it
// writes goes in the directory of the rescue, which root made; it opens what
// it reads from the snapshot, which the agent owns, without following a link.
func (s *Store) finish(
	ctx context.Context,
	job string,
	p string,
	reason string,
) (o Outcome, err error) {
	ctx, span := opspan.Start(ctx, tracer, "pending.rescue",
		attribute.String("osapi.job.id", job),
		attribute.String("osapi.pending.reason", reason),
	)
	defer func() { err = opspan.End(span, err) }()

	root := s.rescueDir(job)
	if err := s.makeRescueRoot(); err != nil {
		return Outcome{}, err
	}
	s.prune()
	if err := s.makeDir(root); err != nil {
		return Outcome{}, err
	}
	o = Outcome{At: s.now().UTC(), Reason: reason}
	err = s.requireDir(p)
	var c Change
	if err == nil {
		c, err = s.readChange(p)
	}
	if err != nil {
		o.Errors = append(o.Errors, err.Error())
	} else {
		o.Errors = append(o.Errors, s.rollBack(ctx, root, c)...)
	}
	if err := s.writeRoot(ctx, filepath.Join(root, outcomeFile), o); err != nil {
		return o, err
	}
	kept := s.path(job, rolledBackName)
	if err := s.fs.Rename(p, kept); err != nil {
		return o, fmt.Errorf("keep the rescue of %s: %w", job, err)
	}

	return o, nil
}

// rollBack puts back each file of c and applies the result, and gives each
// step that failed.
func (s *Store) rollBack(
	ctx context.Context,
	root string,
	c Change,
) []string {
	var errs []string
	r, known := s.rescuer(c.Behavior)
	if !known {
		return []string{fmt.Sprintf("behavior %q has no rescue on %q", c.Behavior, s.platform)}
	}
	stateDir := filepath.Join(root, stateName)
	rolled := false
	if r.checkpoint {
		var err error
		if rolled, err = s.rollbackCheckpoint(ctx, c.JobID); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if err := s.keepTried(r, root); err != nil {
		errs = append(errs, err.Error())
	}
	var seen, paths []string
	for _, f := range c.Files {
		if slices.Contains(seen, f.Path) {
			continue
		}
		seen = append(seen, f.Path)
		if err := s.restore(ctx, r, root, f.Path); err != nil {
			errs = append(errs, err.Error())
		}
		// Root loads and activates only a path that confine takes: the
		// record is the agent's.
		if s.confine(r, f.Path) == nil {
			paths = append(paths, f.Path)
		}
	}
	var cmds [][]string
	if r.command != nil {
		cmds = append(cmds, r.command(stateDir))
	}
	for _, path := range paths {
		if argv := s.keptBack(r, root, path); argv != nil {
			cmds = append(cmds, argv)
		}
		if r.load != nil {
			cmds = append(cmds, r.load(path))
		}
		if _, err := s.fs.Lstat(path); err == nil && r.up != nil && !rolled {
			cmds = append(cmds, r.up(path))
		}
	}
	for _, argv := range cmds {
		if out, err := s.run.RunPrivilegedCmd(ctx, argv[0], argv[1:]); err != nil {
			errs = append(errs, strings.Join(argv, " ")+": "+withOutput(err, out).Error())
		}
	}

	return errs
}

// makeDir makes dir, as a directory that is not a link, when it is not there.
// makeRescueRoot makes the directory of the rescue, and the directory of
// root above it, which the install makes too. It refuses a path that a user
// other than root can change.
func (s *Store) makeRescueRoot() error {
	parent := filepath.Dir(s.rescueRoot)
	if err := s.rootOnly(filepath.Dir(parent)); err != nil {
		return err
	}
	if err := s.fs.Mkdir(parent, 0o711); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("make %s: %w", parent, err)
	}
	if err := s.rootOnly(parent); err != nil {
		return err
	}

	return s.makeDir(s.rescueRoot)
}

// rootOnly refuses dir when it, or a directory above it, is a link, is not
// a directory, is not owned by root, or other users or a group other than
// root's can write it. Then only root can change the path to dir. The group
// of root can write / on some hosts, such as a Fedora on btrfs.
func (s *Store) rootOnly(
	dir string,
) error {
	if s.rootCheck != nil {
		return s.rootCheck(dir)
	}
	for d := dir; ; d = filepath.Dir(d) {
		info, err := s.fs.Lstat(d)
		if err != nil {
			return fmt.Errorf("refuse %s: %w", d, err)
		}
		st, perm := s.fs.ToSysStat(info), info.Mode().Perm()
		if !info.IsDir() || perm&0o002 != 0 || (perm&0o020 != 0 && st.Gid() != 0) ||
			!s.trustedOwner(uint32(st.Uid()), 0) {
			return fmt.Errorf("refuse %s: it must be a directory of root that only root writes", d)
		}
		if d == filepath.Dir(d) {
			return nil
		}
	}
}

func (s *Store) makeDir(
	dir string,
) error {
	if _, err := s.fs.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := s.fs.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("make %s: %w", dir, err)
		}
	}

	return s.requireDir(dir)
}

// requireDir refuses a path that is not a directory, or is a link.
func (s *Store) requireDir(
	dir string,
) error {
	if info, err := s.fs.Lstat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("refuse %s: not a directory", dir)
	}

	return nil
}

// prune removes the directory of each rescue that the agent has forgotten: the
// agent keeps <job> while the change is pending or confirming, and
// <job>.rescue or <job>.rolled-back until it reported the rescue.
func (s *Store) prune() {
	entries, err := s.fs.ReadDir(s.rescueRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		job := e.Name()
		if validJob(job) != nil {
			continue
		}
		kept := false
		for _, suffix := range []string{"", confirmSuffix, rescueSuffix, rolledBackName} {
			if _, err := s.fs.Lstat(s.path(job, suffix)); err == nil {
				kept = true
			}
		}
		if !kept {
			//nolint:errcheck // the next prune tries again
			_ = s.fs.RemoveAll(filepath.Join(s.rescueRoot, job))
		}
	}
}

// writeRoot writes a file of the rescue in a directory that root made, with
// a temp file that it renames, and gives the agent read access.
func (s *Store) writeRoot(
	ctx context.Context,
	name string,
	v any,
) error {
	// A Change and an Outcome always marshal.
	//nolint:errcheck // see above
	data, _ := json.MarshalIndent(v, "", "  ")
	if err := atomicfile.Write(ctx, s.fs, name, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

// readRegular reads a file of the snapshot, which the agent owns: it does not
// follow a link, it checks the opened file and not its name, and it reads at
// most maxFile bytes. On the file system of the host it walks each directory
// with openat, and not by path.
func (s *Store) readRegular(
	name string,
) ([]byte, error) {
	if s.fs.HasFeature(avfs.FeatRealFS) {
		return s.readNoFollow(name)
	}
	if info, err := s.fs.Lstat(name); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("refuse %s: a link", name)
	}
	// An emulated file system has no links to swap and does not know the flag.
	f, err := s.fs.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	//nolint:errcheck // a close of a file that was only read has nothing to tell
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, fmt.Errorf("refuse %s: not a regular file of a size that a snapshot has", name)
	}

	return io.ReadAll(io.LimitReader(f, maxFile))
}

// restore puts back path from the copy that the rescue unit kept in root
// before the change: its content and mode, or no file when the copy has none.
// The snapshot of the agent gives only which files the change touched, and
// confine keeps those to the files that osapi writes.
func (s *Store) restore(
	ctx context.Context,
	r rescuer,
	root string,
	path string,
) error {
	if err := s.confine(r, path); err != nil {
		return err
	}
	before := filepath.Join(root, beforeDir)
	if err := s.requireDir(before); err != nil {
		return fmt.Errorf("put back %s: no copy from before the change: %w", path, err)
	}
	kept := filepath.Join(before, filepath.Base(path))
	info, err := s.fs.Lstat(kept)
	if errors.Is(err, fs.ErrNotExist) {
		if err := atomicfile.Remove(
			ctx,
			s.fs,
			path,
		); err != nil &&
			!errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}

		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("put back %s: the copy is not a regular file", path)
	}
	content, err := s.fs.ReadFile(kept)
	if err != nil {
		return fmt.Errorf("put back %s: %w", path, err)
	}
	if err := atomicfile.Write(ctx, s.fs, path, content, info.Mode().Perm()); err != nil {
		return fmt.Errorf("put back %s: %w", path, err)
	}

	return nil
}

// keepBefore copies each file of r that osapi writes, as it is before the
// change c, in the directory of the rescue, which root owns: the rescue puts
// back from this copy only. With the files it keeps the value of the kernel
// of each key of c, for a rescue that sets the kernel back. It copies once:
// a unit that starts again keeps the first copy. A config directory that is
// a link, or a file that osapi writes that is a link or not a regular file,
// refuses the change. No config directory is a copy with no file.
func (s *Store) keepBefore(
	r rescuer,
	c Change,
) error {
	root := s.rescueDir(c.JobID)
	if err := s.makeRescueRoot(); err != nil {
		return err
	}
	if err := s.makeDir(root); err != nil {
		return err
	}
	final := filepath.Join(root, beforeDir)
	if _, err := s.fs.Lstat(final); err == nil {
		return s.requireDir(final)
	}
	var entries []fs.DirEntry
	if _, err := s.fs.Lstat(r.configDir); !errors.Is(err, fs.ErrNotExist) {
		if err := s.requireDir(r.configDir); err != nil {
			return err
		}
		if entries, err = s.fs.ReadDir(r.configDir); err != nil {
			return fmt.Errorf("keep the config before the change: %w", err)
		}
	}
	tmp := final + ".partial"
	if err := s.fs.RemoveAll(tmp); err != nil {
		return fmt.Errorf("keep the config before the change: %w", err)
	}
	if err := s.fs.MkdirAll(tmp, 0o700); err != nil {
		return fmt.Errorf("keep the config before the change: %w", err)
	}
	for _, e := range entries {
		//nolint:errcheck // r.files is a constant pattern, which parses
		if ok, _ := filepath.Match(r.files, e.Name()); !ok {
			continue
		}
		if err := s.keepFile(r, e.Name(), tmp); err != nil {
			return err
		}
	}
	if err := s.keepValues(r, c, tmp); err != nil {
		return err
	}
	if err := s.fs.Rename(tmp, final); err != nil {
		return fmt.Errorf("keep the config before the change: %w", err)
	}

	return nil
}

// keepValues keeps in dir the value that the kernel has now of the key of
// each file of c, when r sets the kernel back. Root reads the value, so the
// rescue does not trust a value of the agent. A path that confine refuses,
// or a key that the kernel does not give, keeps no value: the rescue then
// only puts the file back.
func (s *Store) keepValues(
	r rescuer,
	c Change,
	dir string,
) error {
	if r.key == nil {
		return nil
	}
	for _, f := range c.Files {
		key, ok := r.key(f.Path)
		if !ok || s.confine(r, f.Path) != nil {
			continue
		}
		data, err := s.fs.ReadFile(SysctlProc + "/" + strings.ReplaceAll(key, ".", "/"))
		v := strings.Join(strings.Fields(string(data)), " ")
		if err != nil || v == "" {
			continue
		}
		if err := s.fs.WriteFile(filepath.Join(dir, filepath.Base(f.Path)+valueSuffix),
			[]byte(v), 0o600); err != nil {
			return fmt.Errorf("keep the value of %s: %w", key, err)
		}
	}

	return nil
}

// keptBack is the command that sets the key of path back to the value that
// the unit kept in root before the change, or nil when it kept none.
func (s *Store) keptBack(
	r rescuer,
	root string,
	path string,
) []string {
	if r.key == nil {
		return nil
	}
	v, err := s.fs.ReadFile(filepath.Join(root, beforeDir, filepath.Base(path)+valueSuffix))
	if err != nil || len(v) == 0 {
		return nil
	}

	return r.setBack(path, string(v))
}

// setBack is the command that sets the key of path back to value, or nil
// when r sets no key back.
func (r rescuer) setBack(
	path string,
	value string,
) []string {
	if r.key == nil {
		return nil
	}
	key, ok := r.key(path)
	if !ok {
		return nil
	}

	return []string{"sysctl", "-e", "-w", key + "=" + value}
}

// keepFile copies the file name of the config directory of r into dir, with
// its mode cut to the perm of r, or 0600 when it has no bit left.
func (s *Store) keepFile(
	r rescuer,
	name string,
	dir string,
) error {
	path := filepath.Join(r.configDir, name)
	info, err := s.fs.Lstat(path)
	if err != nil {
		return fmt.Errorf("keep %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refuse %s: not a regular file", path)
	}
	content, err := s.fs.ReadFile(path)
	if err != nil {
		return fmt.Errorf("keep %s: %w", path, err)
	}
	mode := info.Mode().Perm() & cmp.Or(r.perm, 0o600)
	if mode == 0 {
		mode = 0o600
	}
	if err := s.fs.WriteFile(filepath.Join(dir, name), content, mode); err != nil {
		return fmt.Errorf("keep %s: %w", path, err)
	}

	return nil
}

// confine refuses a path that the rescue, which runs as root, must not
// write for a behavior: the snapshot belongs to the agent, which is the less
// trusted user, so the path in it is not trusted. The path must be clean,
// directly in the config directory of r, with a name that matches the files
// that osapi writes; the directory must not be a link, and the file must be
// a regular file or not exist. Nothing here follows a link.
func (s *Store) confine(
	r rescuer,
	path string,
) error {
	base := filepath.Base(path)
	if path != filepath.Clean(path) || filepath.Dir(path) != r.configDir ||
		base == "." || base == ".." {
		return fmt.Errorf("refuse %s: not a file directly in %s", path, r.configDir)
	}
	//nolint:errcheck // r.files is a constant pattern, which parses
	if ok, _ := filepath.Match(r.files, base); !ok {
		return fmt.Errorf("refuse %s: not a file that osapi writes (%s)", path, r.files)
	}
	dir, err := s.fs.Lstat(r.configDir)
	if err != nil || !dir.IsDir() {
		return fmt.Errorf("refuse %s: %s is not a directory", path, r.configDir)
	}
	info, err := s.fs.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("refuse %s: not a regular file", path)
	}

	return nil
}

// keepTried copies the config that the change tried, from the config
// directory of r, under root/state at the same path, as netplan apply
// --state reads it. It copies once: a rescue that resumes finds the copy
// done, and the config is partly restored by then.
func (s *Store) keepTried(
	r rescuer,
	root string,
) error {
	final := filepath.Join(root, stateName)
	if _, err := s.fs.Lstat(final); err == nil {
		return nil
	}
	tmp := final + ".partial"
	if err := s.fs.RemoveAll(tmp); err != nil {
		return fmt.Errorf("keep the tried config: %w", err)
	}
	dst := filepath.Join(tmp, r.configDir)
	if err := s.fs.MkdirAll(dst, 0o700); err != nil {
		return fmt.Errorf("keep the tried config: %w", err)
	}
	entries, err := s.fs.ReadDir(r.configDir)
	if err != nil {
		return fmt.Errorf("keep the tried config: %w", err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		data, err := s.fs.ReadFile(filepath.Join(r.configDir, e.Name()))
		if err != nil {
			return fmt.Errorf("keep the tried config: %w", err)
		}
		if err := s.fs.WriteFile(filepath.Join(dst, e.Name()), data, 0o600); err != nil {
			return fmt.Errorf("keep the tried config: %w", err)
		}
	}
	if err := s.fs.Rename(tmp, final); err != nil {
		return fmt.Errorf("keep the tried config: %w", err)
	}

	return nil
}

// disarm stops the rescue unit of job with run. A unit that already ran, or
// that systemd does not know, has nothing to stop.
func (s *Store) disarm(
	ctx context.Context,
	run Runner,
	job string,
) {
	//nolint:errcheck // see above
	_, _ = run.RunPrivilegedCmd(ctx, "systemctl", []string{"stop", Unit(job)})
}

func (s *Store) writeJSON(
	name string,
	v any,
) error {
	// A Change and an Outcome always marshal.
	//nolint:errcheck // see above
	data, _ := json.MarshalIndent(v, "", "  ")
	if err := s.fs.WriteFile(name, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func (s *Store) readChange(
	p string,
) (Change, error) {
	data, err := s.readRegular(filepath.Join(p, changeFile))
	if err != nil {
		return Change{}, fmt.Errorf("read the change: %w", err)
	}
	var c Change
	if err := json.Unmarshal(data, &c); err != nil {
		return Change{}, fmt.Errorf("read the change: %w", err)
	}

	return c, nil
}

func (s *Store) path(
	job string,
	suffix string,
) string {
	return filepath.Join(s.dir, job+suffix)
}

// validJob refuses a job ID that is not a UUID. The ID names a directory of
// the store and the instance of a systemd unit, which root starts, so it has
// no path character, no ".", and no "@".
func validJob(
	job string,
) error {
	// The broker call of the unit matches this form and no other: a
	// lowercase UUID.
	if id, err := uuid.Parse(job); err != nil || id.String() != job {
		return fmt.Errorf("job %q: not a job ID", job)
	}

	return nil
}

// withOutput adds the output of a command to its error, which tells why it
// failed.
func withOutput(
	err error,
	out string,
) error {
	if msg := strings.TrimSpace(out); msg != "" {
		return fmt.Errorf("%w: %s", err, msg)
	}

	return err
}

// CheckTemplate is the systemd template of the check of a new config, which
// osapi install writes: its instance is the job. The unit runs
// osapi agent rescue --check --job %i as root, because the config files are
// root's and the agent cannot read them or make a tree in /run.
const CheckTemplate = "osapi-netplan-check@"

// CheckUnit is the instance of the check unit for job.
func CheckUnit(
	job string,
) string {
	return CheckTemplate + job + ".service"
}

// checkRequest is what the agent asks the check for.
type checkRequest struct {
	Behavior string `json:"behavior"`
	Path     string `json:"path"`
	// Content is the new content of Path. A nil Content is the config
	// without Path.
	Content []byte `json:"content"`
}

// Check validates the config of behavior with content at path, without
// changing the host: it starts the check unit, which runs as root and builds
// a tree of its own, and which fails with the output of the command when
// the config is refused. A nil content is the config without path. The
// request is a file in the directory of the job, which the unit reads
// without following a link.
func (s *Store) Check(
	ctx context.Context,
	job string,
	behavior string,
	path string,
	content []byte,
) (err error) {
	ctx, span := opspan.Start(ctx, tracer, "pending.check", attribute.String("osapi.job.id", job))
	defer func() { err = opspan.End(span, err) }()

	if err := validJob(job); err != nil {
		return err
	}
	if r, ok := s.rescuer(behavior); !ok || r.check == nil {
		return fmt.Errorf("behavior %q has no check on %q", behavior, s.platform)
	}
	p := s.path(job, checkSuffix)
	if err := s.fs.MkdirAll(p, 0o700); err != nil {
		return fmt.Errorf("make the check of %s: %w", job, err)
	}
	//nolint:errcheck // the next check of the job writes over a check that stays
	defer func() { _ = s.fs.RemoveAll(p) }()
	if err := s.writeJSON(filepath.Join(p, requestFile),
		checkRequest{Behavior: behavior, Path: path, Content: content}); err != nil {
		return err
	}
	out, runErr := s.runner(behavior).RunPrivilegedCmd(ctx, "systemctl",
		[]string{"start", CheckUnit(job)})
	if runErr == nil {
		return nil
	}
	// The unit wrote the output of the command in CheckDir, a directory of
	// root, where the agent can read it and cannot write.
	if data, err := s.fs.ReadFile(filepath.Join(CheckDir, job+checkOutput)); err == nil {
		out = string(data)
	}

	return withOutput(runErr, out)
}

// RunCheck is the check unit: as root, it reads the request of job without
// following a link, confines the path to the config directory of the behavior
// as a rescue does, builds a tree under CheckDir with the config directory
// and the new content, and runs the check command on it. A link among the
// config files fails the check: a skipped link would check another config
// than the one that netplan reads. The output of a command that failed goes,
// cut to 64 KiB, in a file of CheckDir, which root owns, and the error of the
// command is given.
func (s *Store) RunCheck(
	ctx context.Context,
	job string,
) (err error) {
	ctx, span := opspan.Start(
		ctx,
		tracer,
		"pending.run_check",
		attribute.String("osapi.job.id", job),
	)
	defer func() { err = opspan.End(span, err) }()

	if err := validJob(job); err != nil {
		return err
	}
	// An output of an earlier check of job goes first: a check that fails
	// before its command runs writes no output, and the agent would read
	// the old one as the output of this check.
	output := filepath.Join(CheckDir, job+checkOutput)
	if err := s.fs.Remove(output); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the old check output: %w", err)
	}
	p := s.path(job, checkSuffix)
	if _, err := s.fs.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no pending check for job %s", job)
	}
	if err := s.requireDir(p); err != nil {
		return err
	}
	data, err := s.readRegular(filepath.Join(p, requestFile))
	if err != nil {
		return fmt.Errorf("read the check request: %w", err)
	}
	var req checkRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return fmt.Errorf("read the check request: %w", err)
	}
	r, ok := s.rescuer(req.Behavior)
	if !ok || r.check == nil {
		return fmt.Errorf("behavior %q has no check on %q", req.Behavior, s.platform)
	}
	if err := s.confine(r, req.Path); err != nil {
		return err
	}
	tree := filepath.Join(CheckDir, job)
	if err := s.makeDir(CheckDir); err != nil {
		return err
	}
	s.pruneChecks()
	if err := s.fs.RemoveAll(tree); err != nil {
		return fmt.Errorf("make the check tree: %w", err)
	}
	//nolint:errcheck // the next run removes a tree that stays, above
	defer func() { _ = s.fs.RemoveAll(tree) }()
	dst := filepath.Join(tree, r.configDir)
	if err := s.fs.MkdirAll(dst, 0o700); err != nil {
		return fmt.Errorf("make the check tree: %w", err)
	}
	entries, err := s.fs.ReadDir(r.configDir)
	if err != nil {
		return fmt.Errorf("copy %s: %w", r.configDir, err)
	}
	for _, e := range entries {
		name := filepath.Join(r.configDir, e.Name())
		if name == req.Path || !strings.HasSuffix(e.Name(), r.extension) {
			continue
		}
		// A link is not skipped: the check would pass a config that is not
		// the one that netplan reads.
		if e.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("refuse %s: a link", name)
		}
		if !e.Type().IsRegular() {
			continue
		}
		content, err := s.fs.ReadFile(name)
		if err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
		if err := s.fs.WriteFile(filepath.Join(dst, e.Name()), content, 0o600); err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	if req.Content != nil {
		if err := s.fs.WriteFile(filepath.Join(tree, req.Path), req.Content, 0o600); err != nil {
			return fmt.Errorf("copy %s: %w", req.Path, err)
		}
	}
	argv := r.check(tree)
	out, runErr := s.run.RunPrivilegedCmd(ctx, argv[0], argv[1:])
	if runErr == nil {
		return nil
	}
	// The agent gets the lines of the output of a check that failed that
	// name a file that osapi writes, in at most maxOutput bytes, in a file
	// that it can read and cannot write. The other lines can quote the files
	// of the host, which the agent cannot read.
	out = checkLines(r, out)
	if len(out) > maxOutput {
		out = out[:maxOutput] + "\n[output cut]"
	}
	if err := atomicfile.Write(ctx, s.fs, filepath.Join(CheckDir, job+checkOutput),
		[]byte(out), 0o644); err != nil {
		return fmt.Errorf("write the check output: %w", err)
	}

	return fmt.Errorf("%s: %w", strings.Join(argv, " "), withOutput(runErr, out))
}

// noCheckLines is the output that the agent gets for a check that failed
// when no line of the output names a file that osapi writes.
const noCheckLines = "netplan refused the config; its output names no file that osapi writes"

// checkLines keeps the lines of out that name a file of r that osapi
// writes, such as .../etc/netplan/osapi-dns.yaml:3:5: Error ..., or gives
// noCheckLines.
func checkLines(
	r rescuer,
	out string,
) string {
	var kept []string
	for line := range strings.SplitSeq(out, "\n") {
		if namesFile(r, line) {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		return noCheckLines
	}

	return strings.Join(kept, "\n")
}

// namesFile is whether line starts with the path of a file of r that osapi
// writes, as netplan starts each error, such as
// <tree>/etc/netplan/osapi-dns.yaml:3:5: Error .... The path can be in the
// tree of the check.
func namesFile(
	r rescuer,
	line string,
) bool {
	head, _, found := strings.Cut(line, ":")
	if !found || !strings.HasPrefix(head, "/") || strings.ContainsAny(head, " \t") {
		return false
	}
	dir := filepath.Dir(head)
	if dir != r.configDir && !strings.HasSuffix(dir, r.configDir) {
		return false
	}
	//nolint:errcheck // r.files is a constant pattern, which parses
	ok, _ := filepath.Match(r.files, filepath.Base(head))

	return ok
}

// pruneChecks removes the output of each check that the agent has read: the
// agent keeps <job>.check until it read the answer.
func (s *Store) pruneChecks() {
	entries, err := s.fs.ReadDir(CheckDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		job, ok := strings.CutSuffix(e.Name(), checkOutput)
		if !ok || validJob(job) != nil {
			continue
		}
		if _, err := s.fs.Lstat(s.path(job, checkSuffix)); err != nil {
			//nolint:errcheck // the next prune tries again
			_ = s.fs.RemoveAll(filepath.Join(CheckDir, e.Name()))
		}
	}
}

// Held is each change that holds its files: the pending changes, and the ones
// whose confirm or rescue did not finish. A new change to a file of one
// waits for it.
func (s *Store) Held() ([]Change, error) {
	entries, err := s.fs.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dir, err)
	}
	var changes []Change
	for _, e := range entries {
		name := e.Name()
		if strings.Contains(name, ".") &&
			!strings.HasSuffix(name, confirmSuffix) && !strings.HasSuffix(name, rescueSuffix) {
			continue
		}
		if c, err := s.readChange(filepath.Join(s.dir, name)); err == nil {
			changes = append(changes, c)
		}
	}

	return changes, nil
}
