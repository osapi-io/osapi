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
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"

	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/passwordhash"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "user"

// The forms of the fields of the steps, as root checks them. An empty
// value keeps what useradd or the user has.
const (
	// stepID is a user or a group ID: empty, for one that the system
	// assigns, or a number that is not 0.
	stepID = `([1-9][0-9]{0,9})?`
	// stepHome is a home directory in /home, the directory that the steps
	// write.
	stepHome = `(/home/[a-z_][a-z0-9_.-]{0,31})?`
	// stepShell is a login shell: an absolute path.
	stepShell = `(/[A-Za-z0-9_./+-]{1,127})?`
	// stepLock is the lock of the change step.
	stepLock = `(locked|unlocked)?`
	// maxHash is the longest password hash that a step takes, in bytes.
	maxHash = 512
)

// ErrRootUser is the error of a user that is root: the user root, or a user
// whose ID is 0.
var ErrRootUser = errors.New("the privileged step refuses a user whose ID is 0")

// AddInput is the input of the add step. PasswordHash is a secret: the
// record of the step has only its length.
type AddInput struct {
	Name         string   `json:"name"`
	UID          string   `json:"uid"`
	GID          string   `json:"gid"`
	Home         string   `json:"home"`
	Shell        string   `json:"shell"`
	Groups       []string `json:"groups"`
	System       bool     `json:"system"`
	NoHome       bool     `json:"no_home"`
	PasswordHash string   `json:"password_hash"`
}

// ChangeInput is the input of the change step: each field that is not
// empty is a change.
type ChangeInput struct {
	Name   string   `json:"name"`
	Shell  string   `json:"shell"`
	Home   string   `json:"home"`
	Groups []string `json:"groups"`
	Lock   string   `json:"lock"`
}

// RemoveInput is the input of the remove step.
type RemoveInput struct {
	Name string `json:"name"`
}

// PasswordInput is the input of the password step, which the password
// behavior runs too. PasswordHash is a secret.
type PasswordInput struct {
	Name         string `json:"name"`
	PasswordHash string `json:"password_hash"`
}

// LockedInput is the input of the locked step, which has none.
type LockedInput struct{}

// LockedResult is the output of the locked step: whether each user is
// locked. It has no password and no hash.
type LockedResult struct {
	Users []LockedUser `json:"users"`
}

// LockedUser is whether one user is locked.
type LockedUser struct {
	Name   string `json:"name"`
	Locked bool   `json:"locked"`
}

// steps are the privileged steps of user: add, change, remove and
// password, which run the account tools as root, and locked, which reads
// /etc/shadow as root. Each write refuses the user root, a user whose ID is
// 0, and a group that gives root to its members. To change the users of the
// host is root equivalent.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("add", addStep).
			Describe("Add a user with useradd, and set its password with chpasswd -e").
			Arg("name", group.AccountName).
			Arg("uid", stepID).
			Arg("gid", stepID).
			Arg("home", stepHome).
			Arg("shell", stepShell).
			Arg("groups", group.AccountName).
			Arg("system", `true|false`).
			Arg("no_home", `true|false`).
			Data("password_hash", maxHash).Secret().
			Refuses(group.RootGroups...).
			Writes(homeFiles...).
			Runs("useradd", "chpasswd", "userdel").
			// The shadow tools write the audit log.
			Needs(append(behavior.AccountCaps(), "CAP_AUDIT_WRITE")...).
			RootEquivalent(),
		behavior.Privileged("change", changeStep).
			Describe("Change a user with usermod").
			Arg("name", group.AccountName).
			Arg("shell", stepShell).
			Arg("home", stepHome).
			Arg("groups", group.AccountName).
			Arg("lock", stepLock).
			Refuses(group.RootGroups...).
			Writes(homeFiles...).
			Runs("usermod").
			// The shadow tools write the audit log.
			Needs(append(behavior.AccountCaps(), "CAP_AUDIT_WRITE")...).
			RootEquivalent(),
		behavior.Privileged("remove", removeStep).
			Describe("Remove a user and its home with userdel -r").
			Arg("name", group.AccountName).
			Refuses(group.RootGroups...).
			Writes(homeFiles...).
			Runs("userdel").
			// The shadow tools write the audit log.
			Needs(append(behavior.AccountCaps(), "CAP_AUDIT_WRITE")...).
			RootEquivalent(),
		behavior.Privileged("password", passwordStep).
			Describe("Set the password of a user with chpasswd -e, from its hash on "+
				"standard input").
			Arg("name", group.AccountName).
			Data("password_hash", maxHash).Secret().
			Refuses(group.RootGroups...).
			Writes(behavior.AccountFiles()...).
			Runs("chpasswd").
			// The shadow tools write the audit log.
			Needs(append(behavior.AccountCaps(), "CAP_AUDIT_WRITE")...).
			RootEquivalent(),
		behavior.Privileged("locked", lockedStep).
			Describe("Read from /etc/shadow whether each user is locked").
			// /etc/shadow is 0640 root:shadow, or 0000 on RHEL.
			Needs("CAP_DAC_READ_SEARCH").
			// The users collector of gohai names the current user with id.
			Runs("id").
			Read(),
	}
}

// accounts reads the users and the groups of the host as root. A host with
// no user is an error, as a host with no group is: each host has root.
func accounts(
	ctx context.Context,
	h behavior.Host,
) (*users.Info, error) {
	info, err := group.Accounts(ctx, h)
	if err != nil {
		return nil, err
	}
	if len(info.Passwd) == 0 {
		return nil, errors.New("read the accounts of the host: no user")
	}

	return info, nil
}

// rootUser is the name of the user root.
const rootUser = "root"

// checkUser refuses the user root and each user whose ID is 0.
func checkUser(
	info *users.Info,
	name string,
) error {
	if u, ok := info.Passwd[name]; name == rootUser || (ok && u.UID == 0) {
		return fmt.Errorf("user %s: %w", name, ErrRootUser)
	}

	return nil
}

// checkGroups refuses each group that gives root to its members.
func checkGroups(
	info *users.Info,
	names []string,
) error {
	for _, g := range names {
		if err := group.CheckGroup(info, g); err != nil {
			return err
		}
	}

	return nil
}

// addStep adds the user with its home, as root, and sets its password when
// in has its hash. When chpasswd fails, the user goes again, and its home
// with it only when useradd made it.
func addStep(
	ctx context.Context,
	h behavior.Host,
	in AddInput,
) (struct{}, error) {
	info, err := accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := checkUser(info, in.Name); err != nil {
		return struct{}{}, err
	}
	if err := checkGroups(info, in.Groups); err != nil {
		return struct{}{}, err
	}
	if in.PasswordHash != "" {
		if err := passwordhash.Check(in.PasswordHash); err != nil {
			return struct{}{}, err
		}
	}
	args := []string{"--create-home"}
	if in.NoHome {
		args = []string{"--no-create-home"}
	}
	if in.UID != "" {
		args = append(args, "-u", in.UID)
	}
	if in.GID != "" {
		// The pattern of gid permits only digits, at most 10, so Atoi
		// cannot fail.
		//nolint:errcheck // see above
		gid, _ := strconv.Atoi(in.GID)
		if err := group.CheckGID(info, gid); err != nil {
			return struct{}{}, err
		}
		args = append(args, "-g", in.GID)
	}
	if in.Home != "" {
		args = append(args, "-d", in.Home)
	}
	if in.Shell != "" {
		args = append(args, "-s", in.Shell)
	}
	if len(in.Groups) > 0 {
		args = append(args, "-G", strings.Join(in.Groups, ","))
	}
	if in.System {
		args = append(args, "-r")
	}
	// useradd keeps a home directory that is there already, so the clean-up
	// below removes the home only when it was not there. A stat that fails
	// for another reason keeps the home: the clean-up must not remove data.
	home := in.Home
	if home == "" {
		home = defaultHome + "/" + in.Name
	}
	undo := []string{"--", in.Name}
	if _, err := h.FS.Stat(home); !in.NoHome && errors.Is(err, fs.ErrNotExist) {
		undo = []string{"-r", "--", in.Name}
	}
	if _, err := h.Exec.RunCmd(ctx, "useradd", append(args, "--", in.Name)); err != nil {
		return struct{}{}, fmt.Errorf("add user %s: %w", in.Name, err)
	}
	if in.PasswordHash == "" {
		return struct{}{}, nil
	}
	if err := chpasswd(ctx, h, in.Name, in.PasswordHash); err != nil {
		// A user with no password would stay: a second run finds it and
		// reports changed: false, and nothing sets the password. Thus the
		// user goes, and a second run adds it again.
		if _, delErr := h.Exec.RunCmd(ctx, "userdel", undo); delErr != nil {
			return struct{}{}, errors.Join(
				err, fmt.Errorf("remove user %s after it: %w", in.Name, delErr),
			)
		}

		return struct{}{}, err
	}

	return struct{}{}, nil
}

// changeStep changes the user with usermod, as root.
func changeStep(
	ctx context.Context,
	h behavior.Host,
	in ChangeInput,
) (struct{}, error) {
	info, err := accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := checkUser(info, in.Name); err != nil {
		return struct{}{}, err
	}
	if err := checkGroups(info, in.Groups); err != nil {
		return struct{}{}, err
	}
	var args []string
	if in.Shell != "" {
		args = append(args, "-s", in.Shell)
	}
	if in.Home != "" {
		args = append(args, "-d", in.Home, "-m")
	}
	if len(in.Groups) > 0 {
		args = append(args, "-G", strings.Join(in.Groups, ","))
	}
	switch in.Lock {
	case lockLocked:
		args = append(args, "-L")
	case lockUnlocked:
		args = append(args, "-U")
	}
	if len(args) == 0 {
		return struct{}{}, nil
	}
	if _, err := h.Exec.RunCmd(ctx, "usermod", append(args, "--", in.Name)); err != nil {
		return struct{}{}, fmt.Errorf("change user %s: %w", in.Name, err)
	}

	return struct{}{}, nil
}

// removeStep removes the user and its home with userdel -r, as root.
func removeStep(
	ctx context.Context,
	h behavior.Host,
	in RemoveInput,
) (struct{}, error) {
	info, err := accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := checkUser(info, in.Name); err != nil {
		return struct{}{}, err
	}
	if _, err := h.Exec.RunCmd(ctx, "userdel", []string{"-r", "--", in.Name}); err != nil {
		return struct{}{}, fmt.Errorf("remove user %s: %w", in.Name, err)
	}

	return struct{}{}, nil
}

// passwordStep sets the password of the user from its hash, as root.
func passwordStep(
	ctx context.Context,
	h behavior.Host,
	in PasswordInput,
) (struct{}, error) {
	info, err := accounts(ctx, h)
	if err != nil {
		return struct{}{}, err
	}
	if err := checkUser(info, in.Name); err != nil {
		return struct{}{}, err
	}
	if err := passwordhash.Check(in.PasswordHash); err != nil {
		return struct{}{}, err
	}

	return struct{}{}, chpasswd(ctx, h, in.Name, in.PasswordHash)
}

// chpasswd sets the password of name from hash, on standard input, so the
// hash is in no argument list. The step runs as root, so the program runs
// with no broker.
func chpasswd(
	ctx context.Context,
	h behavior.Host,
	name string,
	hash string,
) error {
	if _, err := h.Exec.RunPrivilegedCmdWithStdin(
		ctx, "chpasswd", []string{"-e"}, name+":"+hash+"\n",
	); err != nil {
		return fmt.Errorf("set the password of user %s: %w", name, err)
	}

	return nil
}

// lockedStep reads whether each user is locked through gohai, as root,
// which can read /etc/shadow. It returns no password and no hash.
func lockedStep(
	ctx context.Context,
	h behavior.Host,
	_ LockedInput,
) (LockedResult, error) {
	info, err := accounts(ctx, h)
	if err != nil {
		return LockedResult{}, err
	}
	out := LockedResult{Users: []LockedUser{}}
	for name, u := range info.Passwd {
		if u.Locked != nil {
			out.Users = append(out.Users, LockedUser{Name: name, Locked: *u.Locked})
		}
	}

	return out, nil
}
