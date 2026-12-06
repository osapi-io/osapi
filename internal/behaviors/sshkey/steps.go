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

package sshkey

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "sshkey"

// userPattern is the name of a user whose keys the steps read and write.
const userPattern = `[a-z_][a-z0-9_.-]{0,31}`

// keysPattern is the authorized_keys of a user in /home, the paths that the
// steps write.
const keysPattern = `/home/` + userPattern + `/\.ssh/authorized_keys`

// idPattern is a uid or a gid that the steps take. It is never 0: a key of
// root, or of a user in the group of root, is a login as root.
const idPattern = `[1-9][0-9]{0,9}`

// MaxLine is the longest key line that the add step takes, in bytes.
const MaxLine = 16 << 10

// StepInput is the input of the add and remove steps: the file, the owner
// of the user, and the key line to add or the fingerprint to remove.
type StepInput struct {
	Path        string `json:"path"`
	UID         int    `json:"uid"`
	GID         int    `json:"gid"`
	Line        string `json:"line"`
	Fingerprint string `json:"fingerprint"`
}

// StepResult is the output of the add and remove steps.
type StepResult struct {
	Changed bool `json:"changed"`
}

// KeysInput is the input of the keys step: the user whose keys it reads.
type KeysInput struct {
	User string `json:"user"`
}

// KeysResult is the output of the keys step: the public keys of the user,
// with no other line of the file.
type KeysResult struct {
	Keys []Key `json:"keys"`
}

// ErrNotUser is a path, a uid or a gid that does not agree with the entry
// of the user in /etc/passwd, or a user that the steps do not change.
var ErrNotUser = errors.New("does not agree with /etc/passwd")

// keysWrites are the paths that add and remove change: the .ssh of a user
// in /home, which add makes and gives to the user, and its authorized_keys.
var keysWrites = []string{"/home/*/.ssh", "/home/*/.ssh/authorized_keys"}

// steps are the privileged steps add, remove and keys. Root reads the file
// of the user, which the agent cannot read, and add and remove write it. A
// key in the file of a user is a login as that user, so add and remove are
// root equivalent. Each step refuses root, a user with uid 0, and a user
// whose entry in /etc/passwd does not agree with the path, the uid and the
// gid.
func steps() []behavior.Option {
	add := behavior.Privileged("add", addStep).
		Describe("Add a key line to the authorized_keys of a user in /home").
		Arg("path", keysPattern).
		Arg("uid", idPattern).
		Arg("gid", idPattern).
		Data("line", MaxLine).
		Arg("fingerprint", `(SHA256:[A-Za-z0-9+/]{43})?`).
		Writes(keysWrites...).
		Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER").
		RootEquivalent()
	remove := behavior.Privileged("remove", removeStep).
		Describe("Remove each line of a key from the authorized_keys of a user in /home").
		Arg("path", keysPattern).
		Arg("uid", idPattern).
		Arg("gid", idPattern).
		Data("line", 0).
		Arg("fingerprint", `SHA256:[A-Za-z0-9+/]{43}`).
		Writes(keysWrites...).
		Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER").
		RootEquivalent()
	keys := behavior.Privileged("keys", keysStep).
		Describe("Read the public keys of the authorized_keys of a user in /home").
		Arg("user", userPattern).
		// A home is often 0700 and the file 0600, owned by the user.
		Needs("CAP_DAC_READ_SEARCH").
		Read()

	return []behavior.Option{add, remove, keys}
}

// account is the entry of /etc/passwd for the user name, as gohai reads
// it. It refuses a user that /etc/passwd does not have, root and a user
// with uid 0, and a user whose home is not /home/<name>.
func account(
	ctx context.Context,
	h host.Host,
	name string,
) (users.PasswdEntry, error) {
	src := h.Sources()
	src.Exec = noCommands{}
	out, err := collectUsers(ctx, src)
	if err != nil {
		return users.PasswdEntry{}, err
	}
	var entry users.PasswdEntry
	ok := false
	if info, isInfo := out.(*users.Info); isInfo {
		entry, ok = info.Passwd[name]
	}
	switch {
	case !ok:
		return entry, fmt.Errorf("user %s is not in /etc/passwd: %w", name, ErrNotUser)
	case name == "root" || entry.UID == 0:
		return entry, fmt.Errorf(
			"user %s has uid 0, and the steps do not change the keys of root: %w",
			name, ErrNotUser)
	case path.Clean(entry.Dir) != "/home/"+name:
		return entry, fmt.Errorf("the home of user %s is %s, not /home/%s: %w",
			name, entry.Dir, name, ErrNotUser)
	}

	return entry, nil
}

// owned refuses an input whose uid or gid is not the uid and the gid of
// the user of its path in /etc/passwd.
func owned(
	ctx context.Context,
	h host.Host,
	in StepInput,
) error {
	// The check of the path makes it /home/<user>/.ssh/authorized_keys.
	entry, err := account(ctx, h, strings.Split(in.Path, "/")[2])
	if err != nil {
		return err
	}
	if in.UID != entry.UID || in.GID != entry.GID {
		return fmt.Errorf("owner %s of %s is not %d:%d: %w",
			owner(in), in.Path, entry.UID, entry.GID, ErrNotUser)
	}

	return nil
}

// keysStep reads the authorized_keys of the user as root, and gives only
// its public keys, as gohai parses them: a comment line, or a line that is
// not a key, is not in the output. It refuses a .ssh or a file that is a
// link, as add and remove do.
func keysStep(
	ctx context.Context,
	h host.Host,
	in KeysInput,
) (KeysResult, error) {
	entry, err := account(ctx, h, in.User)
	if err != nil {
		return KeysResult{}, err
	}
	content, err := read(h, "/home/"+in.User+"/.ssh/authorized_keys")
	if err != nil {
		return KeysResult{}, err
	}
	keys, err := parseKeys(ctx, in.User, entry, content)

	return KeysResult{Keys: keys}, err
}

// parseKeys is the keys of content, the authorized_keys of the user name,
// as gohai's ssh collector parses them. gohai reads a view that holds only
// /etc/passwd with the user and this file, so it reads no other file of the
// host, and runs no command.
func parseKeys(
	ctx context.Context,
	name string,
	entry users.PasswdEntry,
	content string,
) ([]Key, error) {
	view := memfs.New()
	home := "/home/" + name
	passwd := fmt.Sprintf("%s:x:%d:%d::%s:/bin/sh\n", name, entry.UID, entry.GID, home)
	err := errors.Join(
		view.MkdirAll("/etc", dirMode),
		view.MkdirAll(home+"/.ssh", dirMode),
		view.WriteFile("/etc/passwd", []byte(passwd), fileMode),
		view.WriteFile(home+"/.ssh/authorized_keys", []byte(content), fileMode),
	)
	keys, keysErr := keysOf(ctx, source.Sources{
		FS:     view,
		Exec:   noCommands{},
		Family: string(behavior.PlatformDebian),
	}, name, nil)

	return keys, errors.Join(err, keysErr)
}

// collectUsers runs gohai's users collector. A test replaces it to fail:
// the collector has no error of its own.
var collectUsers = func(
	ctx context.Context,
	src source.Sources,
) (any, error) {
	return users.NewWith(src).Collect(ctx, nil)
}

// errNoCommands is the error of each command of noCommands.
var errNoCommands = errors.New("the step runs no command for gohai")

// noCommands is a source.Runner that runs no command: gohai then reads
// /etc/passwd and the default AuthorizedKeysFile of sshd, from the view
// that the step gives it.
type noCommands struct{}

// Execute runs nothing, and fails.
func (noCommands) Execute(
	context.Context,
	string,
	...string,
) ([]byte, error) {
	return nil, errNoCommands
}

// read is the content of the file, as root. The filesystem of the step
// opens it with O_NOFOLLOW by a walk from /, so it refuses a .ssh or a
// file that is a link: the user chooses where a link points. A file that
// is not there is empty.
func read(
	h host.Host,
	p string,
) (string, error) {
	f, err := h.FS.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(f)

	return string(b), errors.Join(err, f.Close())
}

// addStep appends the line when the file has no key with its fingerprint,
// and makes the directory and the file of the user.
func addStep(
	ctx context.Context,
	h host.Host,
	in StepInput,
) (StepResult, error) {
	fp, err := fingerprint(in.Line)
	if err != nil {
		return StepResult{}, err
	}
	if err := owned(ctx, h, in); err != nil {
		return StepResult{}, err
	}
	content, err := read(h, in.Path)
	if err != nil {
		return StepResult{}, err
	}
	for _, l := range strings.Split(content, "\n") {
		if have, err := fingerprint(l); err == nil && have == fp {
			return StepResult{}, nil
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	dir := path.Dir(in.Path)
	if err := h.FS.MkdirAll(dir, dirMode); err != nil {
		return StepResult{}, err
	}
	if err := atomicfile.Write(ctx, h.FS, in.Path,
		[]byte(content+strings.TrimSpace(in.Line)+"\n"), fileMode); err != nil {
		return StepResult{}, err
	}
	// The filesystem of the step changes the owner on a descriptor that it
	// opens with no link.
	if err := errors.Join(atomicfile.Chown(ctx, h.FS, dir, in.UID, in.GID),
		atomicfile.Chown(ctx, h.FS, in.Path, in.UID, in.GID)); err != nil {
		return StepResult{}, err
	}

	return StepResult{Changed: true}, nil
}

// removeStep drops each line of the key with the fingerprint, and keeps the
// others as they are. The file that it writes is new, so it gives the file to
// the user again: sshd refuses a file that the user does not own.
func removeStep(
	ctx context.Context,
	h host.Host,
	in StepInput,
) (StepResult, error) {
	if err := owned(ctx, h, in); err != nil {
		return StepResult{}, err
	}
	content, err := read(h, in.Path)
	if err != nil || content == "" {
		return StepResult{}, err
	}
	var keep []string
	for _, l := range strings.Split(content, "\n") {
		if have, err := fingerprint(l); err == nil && have == in.Fingerprint {
			continue
		}
		keep = append(keep, l)
	}
	out := strings.Join(keep, "\n")
	if out == content {
		return StepResult{}, nil
	}
	if err := atomicfile.Write(ctx, h.FS, in.Path, []byte(out), fileMode); err != nil {
		return StepResult{}, err
	}
	if err := atomicfile.Chown(ctx, h.FS, in.Path, in.UID, in.GID); err != nil {
		return StepResult{Changed: true}, err
	}

	return StepResult{Changed: true}, nil
}

// owner is the uid:gid of the user of in.
func owner(
	in StepInput,
) string {
	return strconv.Itoa(in.UID) + ":" + strconv.Itoa(in.GID)
}
