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

package managedfile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Name is the name of the behavior, the owner of its own steps.
const Name = "managedfile"

// MaxContent is the longest file that the write step takes, in bytes.
const MaxContent = 48 << 10

// namePattern is a user or a group name, or none. A machine account ends in
// $, as the account_name tag allows.
const namePattern = `([a-z_][a-z0-9_.-]{0,31}\$?)?`

// pathPattern is an absolute path. The write guard of the step holds it to
// the paths of Writes.
const pathPattern = `/[A-Za-z0-9@%+=:,._/-]{0,1000}`

// WriteInput is the input of the write step: the file as root writes it.
type WriteInput struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
	// Mode is the permission bits of the file. Its record is octal, such
	// as 0644.
	Mode  behavior.FileMode `json:"mode"`
	Owner string            `json:"owner"`
	Group string            `json:"group"`
}

// CopyInput is the input of the copy step: a staged file of the agent, by
// its name, to copy to Path as root. The step reads the staging directory
// of the settings, never a directory of the input.
type CopyInput struct {
	Path string `json:"path"`
	// Name is the name of the staged file: 32 hex characters.
	Name string `json:"name"`
	// Size is the length of the staged file, and SHA256 is its SHA-256 in
	// hex. The step copies only a file that has them.
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Mode is the permission bits of the file. Its record is octal, such
	// as 0644.
	Mode  behavior.FileMode `json:"mode"`
	Owner string            `json:"owner"`
	Group string            `json:"group"`
	// FreeDisk is the free disk, in bytes, that the copy keeps on the
	// filesystem of Path: free_disk of the settings of the agent.
	FreeDisk int64 `json:"free_disk"`
}

// RemoveInput is the input of the remove step.
type RemoveInput struct {
	Path string `json:"path"`
}

// StepResult is the output of the write and remove steps.
type StepResult struct {
	// Changed is true when the step changed the file, its mode or its
	// owner.
	Changed bool `json:"changed"`
}

// Steps are the privileged steps write and remove of a behavior that
// writes files through managedfile, held to the paths of writes. The agent
// keeps the record of each file; root only changes the file. A behavior
// whose paths are root equivalent, such as each path, marks the steps with
// rootEquivalent.
func Steps(
	rootEquivalent bool,
	writes ...string,
) []behavior.Option {
	return StepsChecked(rootEquivalent, nil, writes...)
}

// StepsChecked is Steps, with check run as root on the input of each write
// before the step writes, such as a check of the content.
func StepsChecked(
	rootEquivalent bool,
	check func(WriteInput) error,
	writes ...string,
) []behavior.Option {
	fn := WriteStep
	if check != nil {
		fn = func(ctx context.Context, h behavior.Host, in WriteInput) (StepResult, error) {
			if err := check(in); err != nil {
				return StepResult{}, err
			}

			return WriteStep(ctx, h, in)
		}
	}
	write := behavior.Privileged("write", fn).
		Describe("Write a file that osapi manages, with its mode, owner and group").
		Arg("path", pathPattern).
		Data("content", MaxContent).
		Arg("mode", `[0-7]{4}`).
		Arg("owner", namePattern).
		Arg("group", namePattern).
		Writes(writes...).
		// The bounding set of the unit is only these: root needs
		// CAP_DAC_OVERRIDE to write a file or a directory that it does not
		// own, or that has no write bit for it.
		Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER")
	remove := behavior.Privileged("remove", RemoveStep).
		Describe("Remove a file that osapi manages").
		Arg("path", pathPattern).
		Writes(writes...).
		Needs("CAP_DAC_OVERRIDE")
	if rootEquivalent {
		write.RootEquivalent()
		remove.RootEquivalent()
	}

	return []behavior.Option{write, remove}
}

// Copy is the privileged step copy of a behavior that writes a file larger
// than MaxContent through managedfile, held to the paths of writes: it
// copies a staged file of the agent as root. Its input has the name, the
// size and the SHA-256 of the file, never its content (ADR 0067 of specs).
func Copy(
	rootEquivalent bool,
	writes ...string,
) behavior.Option {
	step := behavior.Privileged("copy", CopyStep).
		Describe("Copy a file that the agent staged to a file that osapi manages, "+
			"with its mode, owner and group").
		Arg("path", pathPattern).
		Arg("name", stagedPattern).
		Arg("size", `[0-9]{1,19}`).
		Arg("sha256", `[0-9a-f]{64}`).
		Arg("mode", `[0-7]{4}`).
		Arg("owner", namePattern).
		Arg("group", namePattern).
		Arg("free_disk", `[0-9]{1,19}`).
		Writes(writes...).
		// CAP_DAC_OVERRIDE also reads the staged file in the state
		// directory of the agent. The step sets no MaxRuntime, so its unit
		// runs for agent.broker.runtime, which the install gives the broker.
		Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER")
	if rootEquivalent {
		step.RootEquivalent()
	}

	return step
}

// stagedPattern is the name of a staged file.
const stagedPattern = `[0-9a-f]{32}`

// stagedName matches the whole name of a staged file.
var stagedName = pattern.New("^" + stagedPattern + "$")

// ErrSpecialMode is the error of a mode with a setuid, setgid or sticky
// bit, which the write step never sets.
var ErrSpecialMode = errors.New("the mode has a setuid, setgid or sticky bit")

// ErrNoAccount is the error of an owner or a group that the host does not
// have, as a read of its accounts that worked tells.
var ErrNoAccount = errors.New("the host has no such user or group")

// WriteStep makes in.Path hold in.Content with its mode, owner and group,
// as root, and reports whether it changed one. It never sets a setuid,
// setgid or sticky bit.
func WriteStep(
	ctx context.Context,
	h behavior.Host,
	in WriteInput,
) (StepResult, error) {
	if in.Mode&0o7000 != 0 {
		return StepResult{}, fmt.Errorf("mode %o: %w", in.Mode, ErrSpecialMode)
	}
	mode := fs.FileMode(in.Mode).Perm()
	changed := false
	if onDisk, err := h.FS.ReadFile(in.Path); err != nil || !bytes.Equal(onDisk, in.Content) {
		if err := h.FS.MkdirAll(filepath.Dir(in.Path), 0o755); err != nil {
			return StepResult{}, fmt.Errorf("create directory: %w", err)
		}
		// Atomically: a reader of the directory never sees half a file.
		if err := atomicfile.Write(ctx, h.FS, in.Path, in.Content, mode); err != nil {
			return StepResult{}, fmt.Errorf("write file: %w", err)
		}
		changed = true
	}

	return settle(ctx, h, in, changed)
}

// settle gives in.Path the mode, the owner and the group of in, after a
// write or a copy that changed the file when changed, and reports whether
// either changed it.
func settle(
	ctx context.Context,
	h behavior.Host,
	in WriteInput,
	changed bool,
) (StepResult, error) {
	mode := fs.FileMode(in.Mode).Perm()
	info, err := h.FS.Lstat(in.Path)
	if err != nil {
		return StepResult{}, fmt.Errorf("stat file: %w", err)
	}
	if info.Mode().Perm() != mode {
		if err := atomicfile.Chmod(ctx, h.FS, in.Path, mode); err != nil {
			return StepResult{}, fmt.Errorf("set mode: %w", err)
		}
		changed = true
	}
	owned, err := own(ctx, h, in, info)
	if err != nil {
		return StepResult{}, err
	}

	return StepResult{Changed: changed || owned}, nil
}

// ErrStaged is the error of a staged file that the copy step does not copy:
// it is not a regular file with one link that the owner of the staging
// directory owns, or it does not have the size and the SHA-256 of the
// input.
var ErrStaged = errors.New("the staged file is not the file of the copy")

// CopyStep makes in.Path a copy of the staged file in.Name, as root, with
// its mode, owner and group, and reports whether it changed one. It copies
// exactly in.Size bytes to a temporary file next to in.Path, requires the
// end of the staged file after them, and renames the temporary file only
// when the SHA-256 is in.SHA256. A file that already has the SHA-256 is not
// written again. It never renames the staged file, and the agent removes
// it.
func CopyStep(
	ctx context.Context,
	h behavior.Host,
	in CopyInput,
) (StepResult, error) {
	w := WriteInput{Path: in.Path, Mode: in.Mode, Owner: in.Owner, Group: in.Group}
	if in.Mode&0o7000 != 0 {
		return StepResult{}, fmt.Errorf("mode %o: %w", in.Mode, ErrSpecialMode)
	}
	if !stagedName.MatchString(in.Name) {
		return StepResult{}, fmt.Errorf("%q: %w", in.Name, ErrStaged)
	}
	cfg := settings()
	src, err := openStaged(h.FS, filepath.Join(cfg.Staging, in.Name))
	if err != nil {
		return StepResult{}, err
	}
	// The step only read the staged file.
	defer func() { _ = src.Close() }()
	if sum, err := SumFile(h.FS, in.Path); err == nil && sum == in.SHA256 {
		return settle(ctx, h, w, false)
	}
	if err := h.FS.MkdirAll(filepath.Dir(in.Path), 0o755); err != nil {
		return StepResult{}, fmt.Errorf("create directory: %w", err)
	}
	if err := keepsFree(h.FS, filepath.Dir(in.Path), in.Size, in.FreeDisk); err != nil {
		return StepResult{}, err
	}
	mode := fs.FileMode(in.Mode).Perm()
	fill := func(dst io.Writer) error { return copyExact(ctx, dst, src, in.Size, in.SHA256) }
	if err := atomicfile.Stream(ctx, h.FS, in.Path, in.Size, mode, fill); err != nil {
		return StepResult{}, fmt.Errorf("copy file: %w", err)
	}

	return settle(ctx, h, w, true)
}

// openStaged opens the staged file at p to read. It refuses a link, a file
// that is not regular or that has more than one link, and a file that the
// owner of its directory does not own. The guard of a step opens it by a
// walk with O_NOFOLLOW and O_NONBLOCK; in the agent, the open has them.
func openStaged(
	vfs avfs.VFS,
	p string,
) (avfs.File, error) {
	dir, err := vfs.Lstat(filepath.Dir(p))
	if err != nil {
		return nil, fmt.Errorf("stat the staging directory: %w", err)
	}
	if !dir.IsDir() {
		return nil, fmt.Errorf("%s: not a directory: %w", filepath.Dir(p), ErrStaged)
	}
	var f avfs.File
	if s, ok := vfs.(streamer); ok {
		f, err = s.OpenStream(p)
	} else if info, lerr := vfs.Lstat(p); lerr != nil || !info.Mode().IsRegular() {
		err = errors.Join(lerr, fmt.Errorf("%s: not a regular file: %w", p, ErrStaged))
	} else if vfs.HasFeature(avfs.FeatRealFS) {
		f, err = vfs.OpenFile(p, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	} else {
		// An emulated file system has no link to swap, and does not know
		// the flags.
		f, err = vfs.Open(p)
	}
	if err != nil {
		return nil, fmt.Errorf("open the staged file: %w", err)
	}
	info, err := f.Stat()
	if err == nil {
		err = stagedFile(vfs, p, info, dir)
	}
	if err != nil {
		// The step only read the staged file, and gives the error of the check.
		_ = f.Close()

		return nil, err
	}

	return f, nil
}

// stagedFile refuses the open file info at p when it is not a regular file
// with one link that the owner of its directory dir owns.
func stagedFile(
	vfs avfs.VFS,
	p string,
	info fs.FileInfo,
	dir fs.FileInfo,
) error {
	sys := vfs.ToSysStat(info)
	switch {
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s: not a regular file: %w", p, ErrStaged)
	case sys.Nlink() != 1:
		return fmt.Errorf("%s has %d links: %w", p, sys.Nlink(), ErrStaged)
	case sys.Uid() != vfs.ToSysStat(dir).Uid():
		return fmt.Errorf("%s: the agent does not own it: %w", p, ErrStaged)
	}

	return nil
}

// copyExact copies exactly size bytes of src to dst, requires the end of
// src after them, and refuses bytes whose SHA-256 is not want. It stops
// with the error of ctx when ctx ends: systemd stops the unit of the step
// with SIGTERM, which cancels the context of the command, and the error
// makes atomicfile remove the temporary file.
func copyExact(
	ctx context.Context,
	dst io.Writer,
	src io.Reader,
	size int64,
	want string,
) error {
	sum := sha256.New()
	src = stopReader{ctx: ctx, r: src}
	if _, err := io.CopyN(io.MultiWriter(dst, sum), src, size); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the copy stopped: %w", err)
		}

		return fmt.Errorf("it is shorter than %d bytes: %w: %w", size, ErrStaged, err)
	}
	var one [1]byte
	if _, err := io.ReadFull(src, one[:]); !errors.Is(err, io.EOF) {
		return errors.Join(fmt.Errorf("it is longer than %d bytes: %w", size, ErrStaged), err)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		return fmt.Errorf("its SHA-256 is %s, not %s: %w", got, want, ErrStaged)
	}

	return nil
}

// stopReader is r, with the error of ctx in place of each read after ctx
// ends.
type stopReader struct {
	ctx context.Context
	r   io.Reader
}

// Read reads r, or gives the error of ctx when ctx ended.
func (s stopReader) Read(
	p []byte,
) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}

	return s.r.Read(p)
}

// streamer is the filesystem of a root step, which opens a file to read
// with no limit on its size.
type streamer interface {
	OpenStream(name string) (avfs.File, error)
}

// SumFile is the SHA-256 of the file at path, in hex. It streams the file,
// through the guard of a step when vfs is one, so a file of each size has a
// digest.
func SumFile(
	vfs avfs.VFS,
	path string,
) (string, error) {
	var f avfs.File
	var err error
	if s, ok := vfs.(streamer); ok {
		f, err = s.OpenStream(path)
	} else {
		f, err = vfs.Open(path)
	}
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}

	return hex.EncodeToString(sum.Sum(nil)), nil
}

// own gives in.Path the owner and group of in when it does not have them,
// and reports whether it had to. It runs as root, so it can give the file
// each owner. The filesystem of the step changes the owner on a descriptor
// of the file, which it opens with no link.
func own(
	ctx context.Context,
	h behavior.Host,
	in WriteInput,
	info fs.FileInfo,
) (bool, error) {
	if in.Owner == "" && in.Group == "" {
		return false, nil
	}
	have := h.FS.ToSysStat(info)
	uid, gid, err := IDs(ctx, h, in.Owner, in.Group)
	if err != nil {
		return false, err
	}
	if uid < 0 {
		uid = have.Uid()
	}
	if gid < 0 {
		gid = have.Gid()
	}
	if uid == have.Uid() && gid == have.Gid() {
		return false, nil
	}
	if err := atomicfile.Chown(ctx, h.FS, in.Path, uid, gid); err != nil {
		return false, fmt.Errorf("set ownership: %w", err)
	}

	return true, nil
}

// IDs are the uid of owner and the gid of group, as gohai reads the
// accounts of the host, or -1 for an empty name. The write step gives a file
// its owner with them, and a reader of a file compares its owner with them.
func IDs(
	ctx context.Context,
	h behavior.Host,
	owner string,
	group string,
) (int, int, error) {
	src := h.Sources()
	// /etc/passwd and /etc/group hold each account, so gohai runs no
	// command.
	src.Exec = noCommands{}
	// A read that fails in part keeps what the others read: a name that
	// it found is good, and a name that it did not find fails with the
	// error of the read, not ErrNoAccount, as the host can have it.
	info, readErr := collectUsers(ctx, src)
	if info == nil {
		info = &users.Info{}
	}
	missing := func(kind string, name string) error {
		if readErr != nil {
			return fmt.Errorf("%s %s: read the accounts: %w", kind, name, readErr)
		}

		return fmt.Errorf("%s %s: %w", kind, name, ErrNoAccount)
	}
	uid, gid := -1, -1
	if owner != "" {
		u, ok := info.Passwd[owner]
		if !ok {
			return -1, -1, missing("owner", owner)
		}
		uid = u.UID
	}
	if group != "" {
		g, ok := info.Group[group]
		if !ok {
			return -1, -1, missing("group", group)
		}
		gid = g.GID
	}

	return uid, gid, nil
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

// collectUsers runs gohai's users collector. A test replaces it to fail:
// the collector has no error of its own.
var collectUsers = func(
	ctx context.Context,
	src source.Sources,
) (*users.Info, error) {
	return users.Key.Collect(ctx, src, nil)
}

// RemoveStep removes in.Path, as root, and reports whether it was there.
func RemoveStep(
	ctx context.Context,
	h behavior.Host,
	in RemoveInput,
) (StepResult, error) {
	if _, err := h.FS.Stat(in.Path); err != nil {
		return StepResult{}, nil
	}
	if err := atomicfile.Remove(ctx, h.FS, in.Path); err != nil {
		return StepResult{}, fmt.Errorf("remove file: %w", err)
	}

	return StepResult{Changed: true}, nil
}

// Through is p, which changes each file through the privileged steps of the
// behavior named owner, declared with Steps, on h. A behavior that requires
// managedfile calls it, so root holds the write to the paths of that
// behavior.
func Through(
	p Provider,
	h behavior.Host,
	owner string,
) Provider {
	d, ok := p.(*debian)
	if !ok {
		return p
	}
	c := *d
	c.h, c.owner = h, owner

	return &c
}

// step runs the step of d.owner named name with in: through the Escalator
// of the host, or in the agent when the host has none.
func (d *debian) step(
	ctx context.Context,
	name string,
	in any,
) (bool, error) {
	if d.h.Escalator == nil {
		h := d.h
		h.FS, h.Exec = d.fs, d.exec
		var (
			out StepResult
			err error
		)
		switch v := in.(type) {
		case WriteInput:
			out, err = WriteStep(ctx, h, v)
		case RemoveInput:
			out, err = RemoveStep(ctx, h, v)
		case CopyInput:
			out, err = CopyStep(ctx, h, v)
		}

		return out.Changed, err
	}
	out, err := behavior.Escalate[StepResult](ctx, d.h, d.owner, name, in)

	return out.Changed, err
}
