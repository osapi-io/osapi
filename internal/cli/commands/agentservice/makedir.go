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
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The calls that MakeDir makes. Overridable in tests via export_test.go.
var (
	fchown = defaultFchown
	fchmod = defaultFchmod
)

// The calls of the host that fchown and fchmod are.
var (
	defaultFchown = unix.Fchown
	defaultFchmod = unix.Fchmod
)

// MakeDir makes the directory dir, or keeps it when it is there, and sets
// its owner uid, its group gid and its mode, such as 0o2750. It works through descriptors, with
// O_NOFOLLOW, because a parent of dir can be a directory that the agent
// writes: it refuses dir when it is a link, and never sets the owner or
// the mode of the target of a link. The parent of dir must exist.
func MakeDir(
	_ context.Context,
	dir string,
	mode uint32,
	uid int,
	gid int,
) error {
	parent, err := unix.Open(filepath.Dir(dir),
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", filepath.Dir(dir), err)
	}
	defer func() { _ = unix.Close(parent) }()
	name := filepath.Base(dir)
	if err := unix.Mkdirat(parent, name, 0o700); err != nil && err != unix.EEXIST {
		return fmt.Errorf("make %s: %w", dir, err)
	}
	// O_NOFOLLOW refuses a link, and O_DIRECTORY each other file that is
	// not a directory.
	fd, err := unix.Openat(parent, name,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s: it must be a directory, not a link: %w", dir, err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err := fchown(fd, uid, gid); err != nil {
		return fmt.Errorf("set the owner of %s: %w", dir, err)
	}
	if err := fchmod(fd, mode); err != nil {
		return fmt.Errorf("set the mode of %s: %w", dir, err)
	}

	return nil
}
