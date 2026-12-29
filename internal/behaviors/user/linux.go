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

package user

import (
	"context"
	"errors"
	"strconv"

	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/passwordhash"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// defaultHome is the directory under which useradd makes the home of a user
// that names none, HOME of /etc/default/useradd as each supported Linux
// ships it.
//
//hiddendefault:allow HOME of useradd on the host, a fact of the host that osapi does not set
const defaultHome = "/home"

// linux changes the users in the privileged steps of user, which run
// useradd, usermod, userdel and chpasswd as root, and reads them as reader
// does. Each write reads first, so a second run reports changed: false.
type linux struct {
	*reader
	h behavior.Host
}

// newLinux is the provider on each Linux family. useradd, usermod, userdel
// and chpasswd take the same flags on the Debian family, SUSE and the RHEL
// family.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	return &linux{reader: &reader{h: h}, h: h}, nil
}

// Create adds the user, with its home directory, and sets its password when
// in has its hash. A user that the host has already does not change. When
// the step fails, the user is there or not as the step left it, and changed
// says which.
func (l *linux) Create(
	ctx context.Context,
	in CreateInput,
) (bool, error) {
	if _, err := l.Get(ctx, in.Name); err == nil || !errors.Is(err, behavior.ErrNotFound) {
		return false, err
	}
	if in.PasswordHash != "" {
		if err := passwordhash.Check(in.PasswordHash); err != nil {
			return false, err
		}
	}
	add := AddInput{
		Name:         in.Name,
		Home:         in.Home,
		Shell:        in.Shell,
		Groups:       in.Groups,
		System:       in.System,
		NoHome:       in.NoHome,
		PasswordHash: in.PasswordHash,
	}
	if in.UID != 0 {
		add.UID = strconv.Itoa(in.UID)
	}
	if in.GID != 0 {
		add.GID = strconv.Itoa(in.GID)
	}
	if _, err := behavior.Escalate[struct{}](ctx, l.h, Name, "add", add); err != nil {
		_, getErr := l.Get(ctx, in.Name)

		return getErr == nil, err
	}

	return true, nil
}

// Update changes what in gives and the user does not have already: its
// shell, its home, its groups and whether it is locked.
func (l *linux) Update(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	u, err := l.Get(ctx, in.Name)
	if err != nil {
		return false, err
	}
	change := ChangeInput{Name: in.Name}
	if in.Shell != "" && in.Shell != u.Shell {
		change.Shell = in.Shell
	}
	if in.Home != "" && in.Home != u.Home {
		change.Home = in.Home
	}
	if len(in.Groups) > 0 && !group.SameMembers(u.Groups, in.Groups) {
		change.Groups = in.Groups
	}
	switch {
	case in.Lock == lockLocked && !u.Locked:
		change.Lock = lockLocked
	case in.Lock == lockUnlocked && u.Locked:
		change.Lock = lockUnlocked
	}
	if change.Shell == "" && change.Home == "" && change.Groups == nil && change.Lock == "" {
		return false, nil
	}
	if _, err := behavior.Escalate[struct{}](ctx, l.h, Name, "change", change); err != nil {
		return false, err
	}

	return true, nil
}

// The values of UpdateInput.Lock.
const (
	lockLocked   = "locked"
	lockUnlocked = "unlocked"
)

// Delete removes the user and its home directory. A user that the host does
// not have does not change it.
func (l *linux) Delete(
	ctx context.Context,
	name string,
) (bool, error) {
	if _, err := l.Get(ctx, name); err != nil {
		return false, behavior.IgnoreNotFound(err)
	}
	if _, err := behavior.Escalate[struct{}](ctx, l.h, Name, "remove",
		RemoveInput{Name: name}); err != nil {
		return false, err
	}

	return true, nil
}
