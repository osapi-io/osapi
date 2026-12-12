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
	"path"
	"slices"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/pattern"
)

// The modes that sshd's StrictModes accepts.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

// linux is the provider on each Linux family: it reads as the reader
// does, and root writes ~/.ssh/authorized_keys of the user through the
// privileged steps of sshkey.
type linux struct {
	*reader
	h host.Host
}

// newLinux is the provider on each Linux family. The Debian family, SUSE
// and the RHEL family keep the keys of a user in ~/.ssh/authorized_keys,
// the default AuthorizedKeysFile of sshd.
func newLinux(
	h host.Host,
) (Provider, error) {
	return &linux{reader: newReader(h), h: h}, nil
}

// homeUser is the name of a user whose keys the step keys reads.
var homeUser = pattern.New(`^` + userPattern + `$`)

// Keys is the keys of the user. Root reads the file of a user in /home, in
// the privileged step keys, so a file that only the user can read has its
// keys here. The agent reads the file of each other user, such as root,
// through gohai.
func (l *linux) Keys(
	ctx context.Context,
	name string,
) ([]Key, error) {
	u, err := l.user(ctx, name)
	if err != nil {
		return nil, err
	}
	if !homeUser.MatchString(name) || u.Home != "/home/"+name || u.UID == 0 {
		return keysOf(ctx, l.src, name, l.warnings)
	}
	res, err := host.Escalate[KeysResult](ctx, l.h, Name, "keys", KeysInput{User: name})
	if res.Keys == nil {
		res.Keys = []Key{}
	}

	return res.Keys, err
}

// Add appends the line, after the user's other keys, as root in the
// privileged step add. The directory and the file belong to the user, so
// that sshd reads them.
func (l *linux) Add(
	ctx context.Context,
	name string,
	line string,
) (string, bool, error) {
	fp, err := fingerprint(line)
	if err != nil {
		return "", false, err
	}
	u, err := l.user(ctx, name)
	if err != nil {
		return fp, false, err
	}
	res, err := host.Escalate[StepResult](ctx, l.h, Name, "add", StepInput{
		Path: path.Join(u.Home, ".ssh", "authorized_keys"), UID: u.UID, GID: u.GID,
		Line: line,
	})

	return fp, res.Changed, err
}

// Remove drops each line of the key with the fingerprint, as root in the
// privileged step remove, and keeps the others as they are. A user that the
// host does not have has no key to remove: the user list answers it, where
// a get of the user fails and leaves a failed call in the chain of the job.
func (l *linux) Remove(
	ctx context.Context,
	name string,
	fp string,
) (bool, error) {
	users, err := behavior.Call(ctx, user.Behavior, user.List, l.users, user.ListInput{})
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(users, func(u user.Account) bool { return u.Name == name })
	if i < 0 {
		return false, nil
	}
	u := users[i]
	if !homeUser.MatchString(name) || u.Home != "/home/"+name || u.UID == 0 {
		// The step changes only the file of a user in /home. A user outside
		// it, such as a system user, with no such key has none to remove.
		return false, l.outsideHome(ctx, name, fp)
	}
	res, err := host.Escalate[StepResult](ctx, l.h, Name, "remove", StepInput{
		Path: path.Join(u.Home, ".ssh", "authorized_keys"), UID: u.UID, GID: u.GID,
		Fingerprint: fp,
	})

	return res.Changed, err
}

// errOutsideHome is the error of a change to the keys of a user that the
// steps of sshkey do not write: a user whose home is not in /home, or root.
var errOutsideHome = errors.New("osapi changes only the authorized_keys of a user in /home")

// outsideHome is nil when the user, outside /home, has no key with the
// fingerprint fp, and errOutsideHome when it has one.
func (l *linux) outsideHome(
	ctx context.Context,
	name string,
	fp string,
) error {
	keys, err := keysOf(ctx, l.src, name, l.warnings)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.Fingerprint == fp {
			return fmt.Errorf("%s: %w", name, errOutsideHome)
		}
	}

	return nil
}
