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
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// reader reads the users through gohai's users collector, which reads
// /etc/passwd, /etc/group and /etc/shadow on Linux, and the directory
// service on macOS. It changes nothing. The agent cannot read /etc/shadow,
// so on Linux it reads whether each user is locked in the read step locked,
// as root.
type reader struct {
	h host.Host
}

// newReader is the provider on each platform but the Debian family.
func newReader(
	h host.Host,
) (Provider, error) {
	return &reader{h: h}, nil
}

// List reads every user of the host, by name.
func (r *reader) List(
	ctx context.Context,
) ([]Account, error) {
	// A read in part keeps each user that it read, with the parts that
	// failed as warnings. A read with no user fails.
	c := users.NewWith(r.h.Sources())
	out, err := c.Collect(ctx, nil)
	warnings := behavior.Warnings(err)
	list := []Account{}
	if info, ok := out.(*users.Info); ok {
		// A host whose broker does not answer still lists its users: each
		// one that the read could not tell is locked or not has a warning.
		if lockErr := r.locked(ctx, info); lockErr != nil {
			warnings = append(slices.Clone(warnings), lockErr.Error())
		}
		for name, u := range info.Passwd {
			w := warnings
			// The agent does not run as root, and neither gohai nor the read
			// step locked could tell whether this user is locked.
			if r.h.Escalator != nil && u.Locked == nil {
				w = append(slices.Clone(warnings), behavior.PrivilegeWarning(c.Privilege())...)
			}
			list = append(list, Account{
				Name:   name,
				UID:    u.UID,
				GID:    u.GID,
				Home:   u.Dir,
				Shell:  u.Shell,
				Groups: memberOf(info.Group, name),
				Locked: u.Locked != nil && *u.Locked,

				Warnings: w,
			})
		}
	}
	if len(list) == 0 && err != nil {
		return list, err
	}
	slices.SortFunc(list, func(a, b Account) int { return strings.Compare(a.Name, b.Name) })

	return list, nil
}

// locked sets whether each user is locked from the read step locked, when
// gohai could not read it: the agent cannot read /etc/shadow, and root can.
// A host with no broker, such as one where the agent runs as root, reads it
// through gohai.
func (r *reader) locked(
	ctx context.Context,
	info *users.Info,
) error {
	if r.h.Escalator == nil || !slices.ContainsFunc(slices.Collect(maps.Values(info.Passwd)),
		func(u users.PasswdEntry) bool { return u.Locked == nil }) {
		return nil
	}
	out, err := host.Escalate[LockedResult](ctx, r.h, Name, "locked", LockedInput{})
	if err != nil {
		return fmt.Errorf("read whether each user is locked: %w", err)
	}
	for _, l := range out.Users {
		if u, ok := info.Passwd[l.Name]; ok {
			u.Locked = &l.Locked
			info.Passwd[l.Name] = u
		}
	}

	return nil
}

// memberOf is the groups that list name as a member, by name.
func memberOf(
	groups map[string]users.GroupEntry,
	name string,
) []string {
	var out []string
	for g, entry := range groups {
		if slices.Contains(entry.Members, name) {
			out = append(out, g)
		}
	}
	slices.Sort(out)

	return out
}

// Get reads one user.
func (r *reader) Get(
	ctx context.Context,
	name string,
) (Account, error) {
	list, err := r.List(ctx)
	for _, u := range list {
		if u.Name == name {
			return u, nil
		}
	}
	if err == nil {
		err = fmt.Errorf("user %q: %w", name, behavior.ErrNotFound)
	}

	return Account{}, err
}

// Create is not supported off the Debian family.
func (r *reader) Create(
	context.Context,
	CreateInput,
) (bool, error) {
	return false, behavior.ErrUnsupported
}

// Update is not supported off the Debian family.
func (r *reader) Update(
	context.Context,
	UpdateInput,
) (bool, error) {
	return false, behavior.ErrUnsupported
}

// Delete is not supported off the Debian family.
func (r *reader) Delete(
	context.Context,
	string,
) (bool, error) {
	return false, behavior.ErrUnsupported
}
