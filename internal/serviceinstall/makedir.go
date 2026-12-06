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

package serviceinstall

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The calls that MakeDir, WriteFile and ReadFile make. Overridable in tests
// via export_test.go.
var (
	fchown  = defaultFchown
	fchmod  = defaultFchmod
	write   = defaultWrite
	readAll = defaultReadAll
)

// The calls of the host that fchown, fchmod, write and readAll are.
var (
	defaultFchown  = unix.Fchown
	defaultFchmod  = unix.Fchmod
	defaultWrite   = func(f *os.File, data []byte) error { _, err := f.Write(data); return err }
	defaultReadAll = func(f *os.File) ([]byte, error) { return io.ReadAll(io.LimitReader(f, MaxRead+1)) }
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

// WriteFile writes data to the file name in the directory dir, with its
// owner uid, its group gid and its mode, such as 0o600. dir is a directory
// that a component owns, so it can hold a link or a hard link in the place of
// name: WriteFile opens dir with O_NOFOLLOW, removes what is at name, and
// makes a new file there with O_EXCL. Thus it never writes through a link,
// and never changes a file that was there.
func WriteFile(
	_ context.Context,
	dir string,
	name string,
	data []byte,
	mode uint32,
	uid int,
	gid int,
) error {
	path := filepath.Join(dir, name)
	dfd, err := unix.Open(dir,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s: it must be a directory, not a link: %w", dir, err)
	}
	defer func() { _ = unix.Close(dfd) }()
	if err := unix.Unlinkat(dfd, name, 0); err != nil && err != unix.ENOENT {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	fd, err := unix.Openat(dfd, name,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return fmt.Errorf("make %s: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() { _ = f.Close() }()
	if err := write(f, data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := fchown(fd, uid, gid); err != nil {
		return fmt.Errorf("set the owner of %s: %w", path, err)
	}
	if err := fchmod(fd, mode); err != nil {
		return fmt.Errorf("set the mode of %s: %w", path, err)
	}

	return nil
}

// MaxRead is the largest file that ReadFile reads: a key, a certificate or
// credentials are a few KiB.
const MaxRead = 1 << 20

// ReadFile is the content of the file name in the directory dir, which a
// different user can write: it opens dir and name with O_NOFOLLOW, so a
// link in the place of either does not make the reader read a file that
// the writer could not, and it reads only a regular file of MaxRead bytes
// or fewer.
func ReadFile(
	_ context.Context,
	dir string,
	name string,
) ([]byte, error) {
	path := filepath.Join(dir, name)
	dfd, err := unix.Open(dir,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: it must be a directory, not a link: %w", dir, err)
	}
	defer func() { _ = unix.Close(dfd) }()
	// O_NONBLOCK keeps a FIFO in the place of name from holding the open.
	fd, err := unix.Openat(dfd, name,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: it must be a file, not a link: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("open %s: it must be a regular file", path)
	}
	data, err := readAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > MaxRead {
		return nil, fmt.Errorf("read %s: it is larger than %d bytes", path, MaxRead)
	}

	return data, nil
}
