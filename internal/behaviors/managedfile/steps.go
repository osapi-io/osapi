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
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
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
		fn = func(ctx context.Context, h host.Host, in WriteInput) (StepResult, error) {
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
	h host.Host,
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

// own gives in.Path the owner and group of in when it does not have them,
// and reports whether it had to. It runs as root, so it can give the file
// each owner. The filesystem of the step changes the owner on a descriptor
// of the file, which it opens with no link.
func own(
	ctx context.Context,
	h host.Host,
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
	h host.Host,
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
	out, readErr := collectUsers(ctx, src)
	info, _ := out.(*users.Info)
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
) (any, error) {
	return users.NewWith(src).Collect(ctx, nil)
}

// RemoveStep removes in.Path, as root, and reports whether it was there.
func RemoveStep(
	ctx context.Context,
	h host.Host,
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
	h host.Host,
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
		}

		return out.Changed, err
	}
	out, err := host.Escalate[StepResult](ctx, d.h, d.owner, name, in)

	return out.Changed, err
}
