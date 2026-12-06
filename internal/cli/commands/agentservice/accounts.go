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

package agentservice

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// The UIDs and GIDs that macOS keeps for a daemon's account: install gives
// the accounts of the agent the first free one.
const (
	firstDaemonID = 200
	lastDaemonID  = 400
)

// accounts makes the user of the agent, its group and the group of the
// admin, when they are not there, and gives the GID of the agent's group.
// A second run changes nothing.
func accounts(
	ctx context.Context,
	d Deps,
	p platform,
) (int, error) {
	if !p.darwin {
		return 0, linuxAccounts(ctx, d, p)
	}

	return darwinAccounts(ctx, d, p)
}

// linuxAccounts makes the system group and user osapi, with no home and
// no shell, and the system group osapi-admin.
func linuxAccounts(
	ctx context.Context,
	d Deps,
	p platform,
) error {
	steps := []struct {
		check []string
		make  []string
	}{
		{
			[]string{"getent", "group", p.user},
			[]string{"groupadd", "--system", p.user},
		},
		{
			[]string{"getent", "passwd", p.user},
			[]string{
				"useradd", "--system", "--gid", p.user, "--home-dir", "/var/lib/osapi/agent",
				"--no-create-home", "--shell", "/usr/sbin/nologin", p.user,
			},
		},
		{
			[]string{"getent", "group", p.admin},
			[]string{"groupadd", "--system", p.admin},
		},
	}
	for _, s := range steps {
		if d.Run(ctx, s.check[0], s.check[1:]...) == nil {
			continue
		}
		if err := d.Run(ctx, s.make[0], s.make[1:]...); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(s.make, " "), err)
		}
	}

	return nil
}

// darwinAccounts makes the group and the user _osapi with dscl, with a
// fixed ID that no other account or group has, a hidden account with no
// shell and no home, and the group _osapi-admin. It gives the GID of
// _osapi.
func darwinAccounts(
	ctx context.Context,
	d Deps,
	p platform,
) (int, error) {
	gid, err := darwinGroup(ctx, d, p.user)
	if err != nil {
		return 0, err
	}
	if _, err := darwinGroup(ctx, d, p.admin); err != nil {
		return 0, err
	}
	if d.Run(ctx, "dscl", ".", "-read", "/Users/"+p.user) == nil {
		return gid, nil
	}
	id := strconv.Itoa(gid)
	if taken, err := idTaken(ctx, d, "/Users", "UniqueID", id); err != nil || taken {
		if id, err = freeID(ctx, d); err != nil {
			return 0, err
		}
	}
	rec := "/Users/" + p.user
	for _, kv := range [][]string{
		{"UniqueID", id},
		{"PrimaryGroupID", strconv.Itoa(gid)},
		{"UserShell", "/usr/bin/false"},
		{"NFSHomeDirectory", "/var/empty"},
		{"RealName", "osapi agent"},
		{"IsHidden", "1"},
	} {
		if err := d.Run(ctx, "dscl", ".", "-create", rec, kv[0], kv[1]); err != nil {
			return 0, fmt.Errorf("dscl . -create %s %s: %w", rec, kv[0], err)
		}
	}

	return gid, nil
}

// darwinGroup makes the group name with a free GID when it is not there,
// and gives its GID.
func darwinGroup(
	ctx context.Context,
	d Deps,
	name string,
) (int, error) {
	rec := "/Groups/" + name
	if out, err := d.Output(ctx, "dscl", ".", "-read", rec, "PrimaryGroupID"); err == nil {
		_, v, _ := strings.Cut(strings.TrimSpace(out), ":")

		return strconv.Atoi(strings.TrimSpace(v))
	}
	id, err := freeID(ctx, d)
	if err != nil {
		return 0, err
	}
	for _, kv := range [][]string{{"PrimaryGroupID", id}, {"RealName", name}} {
		if err := d.Run(ctx, "dscl", ".", "-create", rec, kv[0], kv[1]); err != nil {
			return 0, fmt.Errorf("dscl . -create %s %s: %w", rec, kv[0], err)
		}
	}

	return strconv.Atoi(id)
}

// freeID is the first ID of a daemon that no user and no group has.
func freeID(
	ctx context.Context,
	d Deps,
) (string, error) {
	for n := firstDaemonID; n <= lastDaemonID; n++ {
		id := strconv.Itoa(n)
		user, err := idTaken(ctx, d, "/Users", "UniqueID", id)
		if err != nil {
			return "", err
		}
		group, err := idTaken(ctx, d, "/Groups", "PrimaryGroupID", id)
		if err != nil {
			return "", err
		}
		if !user && !group {
			return id, nil
		}
	}

	return "", fmt.Errorf("no ID from %d to %d is free for the accounts of osapi",
		firstDaemonID, lastDaemonID)
}

// idTaken reports whether a record of dir has the key with the value id.
func idTaken(
	ctx context.Context,
	d Deps,
	dir string,
	key string,
	id string,
) (bool, error) {
	out, err := d.Output(ctx, "dscl", ".", "-search", dir, key, id)
	if err != nil {
		return false, fmt.Errorf("dscl . -search %s %s %s: %w", dir, key, id, err)
	}

	return strings.TrimSpace(out) != "", nil
}
