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

// Package serviceinstall is what osapi agent service install, osapi nats
// service install and osapi controller service install do on a host as
// root, besides the unit of the service: the system user and the group of
// the component, the directories of its state, and the files that it owns
// there. Each directory and each file is made through descriptors, because
// a component can write the directory above it.
package serviceinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/avfs/avfs"
)

// Admin is the group of the admin of the host, which can read the public
// files of the components.
const Admin = "osapi-admin"

// ErrNotRoot is install or uninstall run by a user that is not root.
var ErrNotRoot = errors.New("run this as root: the service and its config are root's")

// ErrPlatform is a platform with no service manager that osapi knows.
var ErrPlatform = errors.New("osapi installs a service on Linux (systemd) only")

// ErrExists is a config file that exists, which install does not replace
// without --force.
var ErrExists = errors.New("the config file exists: --force replaces it")

// Run runs a command.
type Run func(ctx context.Context, name string, args ...string) error

// Output runs a command and gives what it printed.
type Output func(ctx context.Context, name string, args ...string) (string, error)

// Check is ErrNotRoot when euid is not root, and ErrPlatform when goos is
// not Linux.
func Check(
	euid int,
	goos string,
) error {
	if euid != 0 {
		return ErrNotRoot
	}
	if goos != "linux" {
		return fmt.Errorf("%s: %w", goos, ErrPlatform)
	}

	return nil
}

// Accounts makes the system group and the system user user, with home as
// its home, which it does not make, and no shell, and the system group
// Admin, when they are not there. A second run changes nothing.
func Accounts(
	ctx context.Context,
	run Run,
	user string,
	home string,
) error {
	steps := []struct {
		check []string
		make  []string
	}{
		{
			[]string{"getent", "group", user},
			[]string{"groupadd", "--system", user},
		},
		{
			[]string{"getent", "passwd", user},
			[]string{
				"useradd", "--system", "--gid", user, "--home-dir", home,
				"--no-create-home", "--shell", "/usr/sbin/nologin", user,
			},
		},
		{
			[]string{"getent", "group", Admin},
			[]string{"groupadd", "--system", Admin},
		},
	}
	for _, s := range steps {
		if run(ctx, s.check[0], s.check[1:]...) == nil {
			continue
		}
		if err := run(ctx, s.make[0], s.make[1:]...); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(s.make, " "), err)
		}
	}

	return nil
}

// IDs are the UID and the GID of user.
func IDs(
	ctx context.Context,
	output Output,
	user string,
) (int, int, error) {
	uid, err := number(ctx, output, "id", "-u", user)
	if err != nil {
		return 0, 0, err
	}
	gid, err := number(ctx, output, "id", "-g", user)
	if err != nil {
		return 0, 0, err
	}

	return uid, gid, nil
}

// GID is the GID of the group of user.
func GID(
	ctx context.Context,
	output Output,
	user string,
) (int, error) {
	return number(ctx, output, "id", "-g", user)
}

// GroupID is the GID of group.
func GroupID(
	ctx context.Context,
	output Output,
	group string,
) (int, error) {
	out, err := output(ctx, "getent", "group", group)
	if err != nil {
		return 0, fmt.Errorf("getent group %s: %w", group, err)
	}
	fields := strings.Split(strings.TrimSpace(out), ":")
	if len(fields) < 3 {
		return 0, fmt.Errorf("getent group %s printed %q", group, strings.TrimSpace(out))
	}
	gid, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, fmt.Errorf("getent group %s printed %q", group, strings.TrimSpace(out))
	}

	return gid, nil
}

// number is the number that the command prints, such as id -u osapi.
func number(
	ctx context.Context,
	output Output,
	name string,
	args ...string,
) (int, error) {
	c := strings.Join(append([]string{name}, args...), " ")
	out, err := output(ctx, name, args...)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", c, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("%s printed %q, not a number", c, strings.TrimSpace(out))
	}

	return n, nil
}

// Write writes data to file with perm, and makes its directory, such as a
// unit or a config file in a directory of root.
func Write(
	fs avfs.VFS,
	file string,
	data []byte,
	perm os.FileMode,
) error {
	if err := fs.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("make the directory of %s: %w", file, err)
	}
	if err := fs.WriteFile(file, data, perm); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}

	return nil
}
