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

package group

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "group"

// AccountName is the form of a user or a group name, as the steps check it
// as root: the form of the account_name rule, at most 32 characters.
const AccountName = `[a-z_][a-z0-9_-]{0,31}\$?`

// stepGID is a group ID of the add step: empty, for one that the system
// assigns, or a number that is not 0.
const stepGID = `([1-9][0-9]{0,9})?`

// RootGroups are the groups whose members can get root, as
// behavior.RootGroups names them. The steps of group and user refuse each
// of them, as a name to add, change or remove, and as a group that a user
// joins.
var RootGroups = behavior.RootGroups()

// ErrRootGroup is the error of a group that gives root to its members.
var ErrRootGroup = errors.New("the privileged step refuses a group that gives root to its members")

// AddInput is the input of the add step.
type AddInput struct {
	Name   string `json:"name"`
	GID    string `json:"gid"`
	System bool   `json:"system"`
}

// MembersInput is the input of the members step.
type MembersInput struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// RemoveInput is the input of the remove step.
type RemoveInput struct {
	Name string `json:"name"`
}

// steps are the privileged steps of group: add, members and remove. Each
// runs its account tool as root, and refuses a group that gives root to
// its members. To change the groups of the host is root equivalent.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("add", addStep).
			Describe("Add a group with groupadd").
			Arg("name", AccountName).
			Arg("gid", stepGID).
			Arg("system", `true|false`).
			Refuses(RootGroups...).
			Writes(behavior.AccountFiles...).
			Runs("groupadd").
			Needs(behavior.AccountCaps...).
			RootEquivalent(),
		behavior.Privileged("members", membersStep).
			Describe("Set the members of a group with gpasswd -M").
			Arg("name", AccountName).
			Arg("members", AccountName).
			Refuses(RootGroups...).
			Writes(behavior.AccountFiles...).
			Runs("gpasswd").
			Needs(behavior.AccountCaps...).
			RootEquivalent(),
		behavior.Privileged("remove", removeStep).
			Describe("Remove a group with groupdel").
			Arg("name", AccountName).
			Refuses(RootGroups...).
			Writes(behavior.AccountFiles...).
			Runs("groupdel").
			Needs(behavior.AccountCaps...).
			RootEquivalent(),
	}
}

// ErrNoAccounts is the error of a host whose groups a step cannot read.
var ErrNoAccounts = errors.New("read the accounts of the host: no group")

// Accounts reads the users and the groups of the host through gohai, as
// root in a step. gohai skips a file that it cannot read, so a host with no
// group is an error: each host has the group root, and a check of a group
// that reads none would refuse nothing.
func Accounts(
	ctx context.Context,
	h host.Host,
) (*users.Info, error) {
	out, err := users.NewWith(h.Sources()).Collect(ctx, nil)
	info, ok := out.(*users.Info)
	if err != nil || !ok || len(info.Group) == 0 {
		return nil, errors.Join(ErrNoAccounts, err)
	}

	return info, nil
}

// CheckGroup refuses the group name when it gives root to its members: a
// group of RootGroups, or a group whose ID is 0.
func CheckGroup(
	info *users.Info,
	name string,
) error {
	g, ok := info.Group[name]
	if behavior.RootGroup(name) || (ok && g.GID == 0) {
		return fmt.Errorf("group %s: %w", name, ErrRootGroup)
	}

	return nil
}

// CheckGID refuses the group ID when it is 0, or the ID of a group that
// CheckGroup refuses.
func CheckGID(
	info *users.Info,
	gid int,
) error {
	if gid == 0 {
		return fmt.Errorf("group ID 0: %w", ErrRootGroup)
	}
	for name, g := range info.Group {
		if g.GID == gid {
			if err := CheckGroup(info, name); err != nil {
				return err
			}
		}
	}

	return nil
}

// addStep adds the group, as root.
func addStep(
	ctx context.Context,
	h host.Host,
	in AddInput,
) (struct{}, error) {
	info, err := Accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := CheckGroup(info, in.Name); err != nil {
		return struct{}{}, err
	}
	var args []string
	if in.GID != "" {
		// The pattern of gid permits only digits, at most 10, so Atoi
		// cannot fail.
		//nolint:errcheck // see above
		gid, _ := strconv.Atoi(in.GID)
		if err := CheckGID(info, gid); err != nil {
			return struct{}{}, err
		}
		args = append(args, "-g", in.GID)
	}
	if in.System {
		args = append(args, "-r")
	}
	_, err = h.Exec.RunCmd(ctx, "groupadd", append(args, "--", in.Name))

	return struct{}{}, err
}

// membersStep sets the members of the group, as root.
func membersStep(
	ctx context.Context,
	h host.Host,
	in MembersInput,
) (struct{}, error) {
	info, err := Accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := CheckGroup(info, in.Name); err != nil {
		return struct{}{}, err
	}
	_, err = h.Exec.RunCmd(
		ctx,
		"gpasswd",
		[]string{"-M", strings.Join(in.Members, ","), "--", in.Name},
	)

	return struct{}{}, err
}

// removeStep removes the group, as root.
func removeStep(
	ctx context.Context,
	h host.Host,
	in RemoveInput,
) (struct{}, error) {
	info, err := Accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := CheckGroup(info, in.Name); err != nil {
		return struct{}{}, err
	}
	_, err = h.Exec.RunCmd(ctx, "groupdel", []string{"--", in.Name})

	return struct{}{}, err
}
