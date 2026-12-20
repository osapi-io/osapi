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

package directory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/validation"
)

// MakeInput is the input of the make step: the directory as root makes it.
type MakeInput struct {
	Path string `json:"path"`
	// Mode is the permission bits, with the setgid bit as 02000.
	Mode  behavior.FileMode `json:"mode"`
	Owner string            `json:"owner"`
	Group string            `json:"group"`
}

// RemoveInput is the input of the remove step.
type RemoveInput struct {
	Path      string `json:"path"`
	Recursive bool   `json:"recursive"`
}

// StatInput is the input of the stat step.
type StatInput struct {
	Path string `json:"path"`
}

// StepResult is the output of the make and remove steps.
type StepResult struct {
	// Changed is true when the step changed the directory, its mode or
	// its owner.
	Changed bool `json:"changed"`
}

// pathPattern is an absolute path, as the write step of managedfile takes
// it.
const pathPattern = `/[A-Za-z0-9@%+=:,._/-]{0,1000}`

// namePattern is a user or a group name, or none.
const namePattern = `([a-z_][a-z0-9_.-]{0,31})?`

// modePattern is a mode with no setuid and no sticky bit.
const modePattern = `[02][0-7]{3}`

// writes are the paths that directory writes, as path.Match patterns.
var writes = []string{"*"}

// System are the directories that the remove step refuses: a directory of
// the system, which no removal of osapi's own state is. A directory below
// one of them, such as /etc/app or /var/lib/app, is the state of an
// application, which the remove step removes, unless it is under one of
// SystemTrees. /bin, /lib and /sbin are links to the directories of /usr on a
// host with a merged /usr, so the list has those too.
var System = []string{
	"/", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/opt",
	"/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/usr/bin",
	"/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/sbin", "/var", "/var/lib", "/var/log",
}

// SystemTrees are the directories that the remove step refuses, with each
// directory below them: the programs and the libraries of the system, the
// file systems of the kernel, the databases of the package managers, and the
// configs of systemd and of the network. No application keeps its own state
// there.
var SystemTrees = []string{
	"/bin", "/boot", "/dev", "/lib", "/lib32", "/lib64", "/proc", "/sbin", "/sys", "/usr",
	"/etc/NetworkManager", "/etc/netplan", "/etc/systemd",
	"/var/lib/apt", "/var/lib/dpkg", "/var/lib/rpm", "/var/lib/systemd",
}

// ErrSpecialMode is the error of a mode with a setuid or sticky bit, which
// the make step never sets.
var ErrSpecialMode = errors.New(
	"the mode has a setuid or sticky bit: a directory takes only setgid",
)

// ErrNotDir is the error of a path that is there and is not a directory.
var ErrNotDir = errors.New("is not a directory")

// ErrNoAccount is the error of an owner or a group that the host does not
// have.
var ErrNoAccount = errors.New("the host has no such user or group")

// ErrNotEmpty is the error of a remove of a directory with content, with
// no recursive.
var ErrNotEmpty = errors.New("is not empty: recursive removes what it holds")

// ErrSystem is the error of a remove of a directory of System, or of a
// directory under one of SystemTrees.
var ErrSystem = errors.New("is a directory of the system, which directory does not remove")

// ErrMount is the error of a recursive remove of a tree that has a different
// mount in it, such as a bind mount.
var ErrMount = errors.New("is a different mount: directory does not remove a mounted file system")

// steps are the privileged steps of directory: make, remove and stat. A
// directory at each path is root.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("make", MakeStep).
			Describe("Make a directory, or give it its mode, owner and group").
			Arg("path", pathPattern).
			Arg("mode", modePattern).
			Arg("owner", namePattern).
			Arg("group", namePattern).
			Writes(writes...).
			// CAP_FSETID keeps the setgid bit on a directory whose group
			// root is not in.
			Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_FSETID").
			RootEquivalent(),
		behavior.Privileged("remove", RemoveStep).
			Describe("Remove a directory, and with recursive what it holds").
			Arg("path", pathPattern).
			Arg("recursive", `true|false`).
			Refuses(System...).
			Writes(writes...).
			Needs("CAP_DAC_OVERRIDE", "CAP_FOWNER").
			RootEquivalent(),
		behavior.Privileged("stat", StatStep).
			Describe("Read whether a directory is there, with its mode, owner and group").
			Arg("path", pathPattern).
			Needs("CAP_DAC_READ_SEARCH").
			Read(),
	}
}

// checkMode refuses a mode with a setuid or sticky bit.
func checkMode(
	mode uint32,
) error {
	if mode&0o5000 != 0 {
		return fmt.Errorf("mode %04o: %w", mode, ErrSpecialMode)
	}

	return nil
}

// checkRemove refuses a path that is not absolute and clean, a directory
// of System, and a directory under one of SystemTrees.
func checkRemove(
	p string,
) error {
	if err := clean(p); err != nil {
		return err
	}
	if !notSystemDir(p) || !notSystemTree(p) {
		return fmt.Errorf("%s %w", p, ErrSystem)
	}

	return nil
}

// notSystemDir reports whether p is no directory of System, and no directory
// above a path of osapi.
func notSystemDir(
	p string,
) bool {
	return !slices.Contains(System, p) && !validation.AboveOsapiPath(p)
}

// notSystemTree reports whether p is none of SystemTrees and in none of them.
func notSystemTree(
	p string,
) bool {
	return !slices.ContainsFunc(SystemTrees, func(tree string) bool {
		return p == tree || strings.HasPrefix(p, tree+"/")
	})
}

// clean refuses a path that is not absolute and clean.
func clean(
	p string,
) error {
	if !path.IsAbs(p) || path.Clean(p) != p {
		return fmt.Errorf("%q is not an absolute, clean path", p)
	}

	return nil
}

// MakeStep makes the directory in.Path, with the parents that are not
// there, or keeps the one there, and gives it its owner, its group and its
// mode, as root. It reports whether it changed one. It never follows a
// link, and never sets a setuid or a sticky bit.
func MakeStep(
	ctx context.Context,
	h host.Host,
	in MakeInput,
) (StepResult, error) {
	if err := errors.Join(checkMode(uint32(in.Mode)), clean(in.Path)); err != nil {
		return StepResult{}, err
	}
	changed := false
	info, err := h.FS.Lstat(in.Path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := h.FS.MkdirAll(path.Dir(in.Path), 0o755); err != nil {
			return StepResult{}, fmt.Errorf("make the parents of %s: %w", in.Path, err)
		}
		// 0700 until the owner and the mode are set: no other user sees
		// it in between.
		if err := h.FS.Mkdir(in.Path, 0o700); err != nil {
			return StepResult{}, fmt.Errorf("make %s: %w", in.Path, err)
		}
		changed = true
		info, err = h.FS.Lstat(in.Path)
	}
	if err != nil {
		return StepResult{}, fmt.Errorf("stat %s: %w", in.Path, err)
	}
	if !info.IsDir() {
		return StepResult{}, fmt.Errorf("%s %w", in.Path, ErrNotDir)
	}
	owned, err := own(ctx, h, in, info)
	if err != nil {
		return StepResult{}, err
	}
	want := fs.FileMode(in.Mode).Perm()
	if in.Mode&0o2000 != 0 {
		want |= fs.ModeSetgid
	}
	// A chown can clear the setgid bit, so the mode is read after it.
	if info, err = h.FS.Lstat(in.Path); err != nil {
		return StepResult{}, fmt.Errorf("stat %s: %w", in.Path, err)
	}
	if info.Mode()&(fs.ModePerm|fs.ModeSetgid) != want {
		if err := atomicfile.Chmod(ctx, h.FS, in.Path, want); err != nil {
			return StepResult{}, fmt.Errorf("set the mode of %s: %w", in.Path, err)
		}
		changed = true
	}

	return StepResult{Changed: changed || owned}, nil
}

// own gives in.Path the owner and the group of in when it does not have
// them, and reports whether it had to.
func own(
	ctx context.Context,
	h host.Host,
	in MakeInput,
	info fs.FileInfo,
) (bool, error) {
	if in.Owner == "" && in.Group == "" {
		return false, nil
	}
	acc, err := accounts(ctx, h)
	if err != nil {
		return false, err
	}
	have := h.FS.ToSysStat(info)
	uid, gid := have.Uid(), have.Gid()
	if in.Owner != "" {
		id, ok := acc.uids[in.Owner]
		if !ok {
			return false, fmt.Errorf("owner %s: %w", in.Owner, ErrNoAccount)
		}
		uid = id
	}
	if in.Group != "" {
		id, ok := acc.gids[in.Group]
		if !ok {
			return false, fmt.Errorf("group %s: %w", in.Group, ErrNoAccount)
		}
		gid = id
	}
	if uid == have.Uid() && gid == have.Gid() {
		return false, nil
	}
	if err := atomicfile.Chown(ctx, h.FS, in.Path, uid, gid); err != nil {
		return false, fmt.Errorf("set the owner of %s: %w", in.Path, err)
	}

	return true, nil
}

// RemoveStep removes the directory in.Path as root, and with in.Recursive
// what it holds, and reports whether it was there. It removes each entry
// by its own path, so it never follows a link: a link in the tree is
// removed, not the file that it names. It refuses a directory that is a
// mount point, and a tree with a different mount in it, such as a bind
// mount, before it removes anything, so it never removes the files of a
// mounted file system.
func RemoveStep(
	ctx context.Context,
	h host.Host,
	in RemoveInput,
) (StepResult, error) {
	if err := checkRemove(in.Path); err != nil {
		return StepResult{}, err
	}
	info, err := h.FS.Lstat(in.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return StepResult{}, nil
	}
	if err != nil {
		return StepResult{}, fmt.Errorf("stat %s: %w", in.Path, err)
	}
	if !info.IsDir() {
		return StepResult{}, fmt.Errorf("%s %w", in.Path, ErrNotDir)
	}
	top, err := mountOf(h.FS, in.Path)
	if err != nil {
		return StepResult{}, fmt.Errorf("read the mount of %s: %w", in.Path, err)
	}
	parent, err := mountOf(h.FS, path.Dir(in.Path))
	if err != nil {
		return StepResult{}, fmt.Errorf("read the mount of %s: %w", path.Dir(in.Path), err)
	}
	// A directory that is itself a mount point holds a mounted file system.
	if top != parent {
		return StepResult{}, fmt.Errorf("%s %w", in.Path, ErrMount)
	}
	if !in.Recursive {
		entries, err := h.FS.ReadDir(in.Path)
		if err != nil {
			return StepResult{}, fmt.Errorf("read %s: %w", in.Path, err)
		}
		if len(entries) > 0 {
			return StepResult{}, fmt.Errorf("%s %w", in.Path, ErrNotEmpty)
		}
	}
	if in.Recursive {
		if err := checkMounts(h.FS, in.Path, top); err != nil {
			return StepResult{}, err
		}
	}
	if err := removeTree(ctx, h.FS, in.Path); err != nil {
		return StepResult{}, err
	}

	return StepResult{Changed: true}, nil
}

// checkMounts refuses a directory in the tree p that is not on the mount
// top. It does not go into a link, as removeTree does not.
func checkMounts(
	vfs avfs.VFS,
	p string,
	top uint64,
) error {
	entries, err := vfs.ReadDir(p)
	if err != nil {
		return fmt.Errorf("read %s: %w", p, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		child := path.Join(p, e.Name())
		id, err := mountOf(vfs, child)
		if err != nil {
			return fmt.Errorf("read the mount of %s: %w", child, err)
		}
		if id != top {
			return fmt.Errorf("%s %w", child, ErrMount)
		}
		if err := checkMounts(vfs, child, top); err != nil {
			return err
		}
	}

	return nil
}

// mountOf is the ID of the mount that p is on. An emulated file system has
// one mount. A test replaces it.
var mountOf = func(
	vfs avfs.VFS,
	p string,
) (uint64, error) {
	if !vfs.HasFeature(avfs.FeatRealFS) {
		return 0, nil
	}

	return mountID(p)
}

// removeTree removes the directory p and each entry in it, the entries
// first.
func removeTree(
	ctx context.Context,
	vfs avfs.VFS,
	p string,
) error {
	entries, err := vfs.ReadDir(p)
	if err != nil {
		return fmt.Errorf("read %s: %w", p, err)
	}
	for _, e := range entries {
		child := path.Join(p, e.Name())
		if e.IsDir() {
			if err := removeTree(ctx, vfs, child); err != nil {
				return err
			}

			continue
		}
		if err := atomicfile.Remove(ctx, vfs, child); err != nil {
			return fmt.Errorf("remove %s: %w", child, err)
		}
	}
	if err := atomicfile.Remove(ctx, vfs, p); err != nil {
		return fmt.Errorf("remove %s: %w", p, err)
	}

	return nil
}

// StatStep reads the directory at in.Path as root.
func StatStep(
	ctx context.Context,
	h host.Host,
	in StatInput,
) (Entry, error) {
	if err := clean(in.Path); err != nil {
		return Entry{}, err
	}
	info, err := h.FS.Lstat(in.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return Entry{Path: in.Path}, nil
	}
	if err != nil {
		return Entry{}, fmt.Errorf("stat %s: %w", in.Path, err)
	}
	if !info.IsDir() {
		return Entry{}, fmt.Errorf("%s %w", in.Path, ErrNotDir)
	}
	st := h.FS.ToSysStat(info)
	// An account that the read does not find is shown by its ID.
	//nolint:errcheck // see above
	acc, _ := accounts(ctx, h)

	return Entry{
		Path:   in.Path,
		Exists: true,
		Mode:   behavior.OctalMode(info.Mode()),
		Owner:  acc.user(st.Uid()),
		Group:  acc.group(st.Gid()),
	}, nil
}

// accountIDs are the users and the groups of the host, by name and by ID.
type accountIDs struct {
	uids  map[string]int
	gids  map[string]int
	users map[int]string
	grps  map[int]string
}

// user is the name of the user uid, or its ID.
func (a accountIDs) user(
	uid int,
) string {
	if n, ok := a.users[uid]; ok {
		return n
	}

	return strconv.Itoa(uid)
}

// group is the name of the group gid, or its ID.
func (a accountIDs) group(
	gid int,
) string {
	if n, ok := a.grps[gid]; ok {
		return n
	}

	return strconv.Itoa(gid)
}

// accounts reads the users and the groups of the host through gohai, from
// /etc/passwd and /etc/group, as root in a step.
func accounts(
	ctx context.Context,
	h host.Host,
) (accountIDs, error) {
	acc := accountIDs{
		uids: map[string]int{}, gids: map[string]int{},
		users: map[int]string{}, grps: map[int]string{},
	}
	src := h.Sources()
	// /etc/passwd and /etc/group hold each account, so gohai runs no
	// command.
	src.Exec = noCommands{}
	out, err := collectUsers(ctx, src)
	info, _ := out.(*users.Info)
	if info == nil {
		return acc, fmt.Errorf("read the accounts: %w", errors.Join(err, ErrNoAccount))
	}
	for name, u := range info.Passwd {
		acc.uids[name] = u.UID
		if _, ok := acc.users[u.UID]; !ok || name < acc.users[u.UID] {
			acc.users[u.UID] = name
		}
	}
	for name, g := range info.Group {
		acc.gids[name] = g.GID
		if _, ok := acc.grps[g.GID]; !ok || name < acc.grps[g.GID] {
			acc.grps[g.GID] = name
		}
	}

	return acc, nil
}

// errNoCommands is the error of each command of noCommands.
var errNoCommands = errors.New("the step runs no command for gohai on Linux")

// noCommands is a source.Runner that runs no command: on Linux, gohai then
// reads only /etc/passwd and /etc/group.
type noCommands struct{}

// Execute runs nothing, and fails.
func (noCommands) Execute(
	context.Context,
	string,
	...string,
) ([]byte, error) {
	return nil, errNoCommands
}

// collectUsers runs gohai's users collector. A test replaces it.
var collectUsers = func(
	ctx context.Context,
	src source.Sources,
) (any, error) {
	return users.NewWith(src).Collect(ctx, nil)
}
