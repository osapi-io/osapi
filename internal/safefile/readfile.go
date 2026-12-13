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

// Package safefile reads a file as root in a directory that a different
// user can write, such as the credentials that NATS makes, with no link
// and no FIFO in the place of the file.
package safefile

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// readAll is the read of ReadFile. Overridable in tests via export_test.go.
var readAll = defaultReadAll

// defaultReadAll reads f, up to one byte more than MaxRead.
var defaultReadAll = func(f *os.File) ([]byte, error) {
	return io.ReadAll(io.LimitReader(f, MaxRead+1))
}

// openRoot opens /, fstat reads the owner and the mode of an open
// directory, and chmod and writeData are the writes of WriteFile.
// Overridable in tests via export_test.go.
var (
	openRoot = func() (int, error) {
		return unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	}
	fstat     = unix.Fstat
	chmod     = (*os.File).Chmod
	writeData = (*os.File).Write
)

// rootUID is the user ID of root, whose links the walk follows.
// Overridable in tests via export_test.go.
var rootUID uint32

// MaxRead is the largest file that ReadFile reads: a key, a certificate or
// credentials are a few KiB.
const MaxRead = 1 << 20

// OpenDir opens the directory dir, which a different user can write, for
// a read or a rename in it. It opens each component of the path from the
// root with O_NOFOLLOW, so a link that a user other than root made in the
// place of a directory does not move the reader to a directory of its
// choice. A link in a directory that only root can write, such as /var on
// a host where it is a link, is root's, and the walk follows it.
func OpenDir(
	_ context.Context,
	dir string,
) (*os.File, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("open %s: the path must be absolute", dir)
	}
	fd, err := openRoot()
	if err != nil {
		return nil, fmt.Errorf("open /: %w", err)
	}
	path := "/"
	for _, name := range strings.Split(filepath.Clean(dir), "/")[1:] {
		next, err := openStep(fd, path, name)
		//nolint:errcheck // a close of a directory that was only opened has nothing to tell
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd, path = next, filepath.Join(path, name)
	}

	return os.NewFile(uintptr(fd), dir), nil
}

// openStep opens the directory name in the directory dfd at path. It
// follows a link only in a directory that root owns and that no other user
// can write.
func openStep(
	dfd int,
	path string,
	name string,
) (int, error) {
	at := filepath.Join(path, name)
	flags := searchOnly | unix.O_DIRECTORY | unix.O_CLOEXEC
	fd, err := unix.Openat(dfd, name, flags|unix.O_NOFOLLOW, 0)
	if err == nil {
		return fd, nil
	}
	var st unix.Stat_t
	if lerr := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); lerr != nil ||
		st.Mode&unix.S_IFMT != unix.S_IFLNK {
		return -1, fmt.Errorf("open %s: it must be a directory: %w", at, err)
	}
	var parent unix.Stat_t
	if err := fstat(dfd, &parent); err != nil {
		return -1, fmt.Errorf("stat %s: %w", path, err)
	}
	if parent.Uid != rootUID || parent.Mode&0o022 != 0 {
		return -1, fmt.Errorf("open %s: it must be a directory, not a link: %w", at, err)
	}
	fd, err = unix.Openat(dfd, name, flags, 0)
	if err != nil {
		return -1, fmt.Errorf("open %s: %w", at, err)
	}

	return fd, nil
}

// ReadFile is the content of the file name in the directory dir, which a
// different user can write: it opens dir as OpenDir does, and name with
// O_NOFOLLOW, so a link in the place of either does not make the reader
// read a file that the writer could not, and it reads only a regular file
// of MaxRead bytes or fewer.
func ReadFile(
	ctx context.Context,
	dir string,
	name string,
) ([]byte, error) {
	path := filepath.Join(dir, name)
	d, err := OpenDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	//nolint:errcheck // a close of a directory that was only read has nothing to tell
	defer func() { _ = d.Close() }()
	// O_NONBLOCK keeps a FIFO in the place of name from holding the open.
	fd, err := unix.Openat(int(d.Fd()), name,
		unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: it must be a file, not a link: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	//nolint:errcheck // a close of a file that was only read has nothing to tell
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

// Rename renames the file from to the file to, both in the directory dir,
// which a different user can write. It opens dir as OpenDir does, so a
// link in its path does not move the files of another directory.
func Rename(
	ctx context.Context,
	dir string,
	from string,
	to string,
) error {
	d, err := OpenDir(ctx, dir)
	if err != nil {
		return err
	}
	//nolint:errcheck // a close of a directory that was only read has nothing to tell
	defer func() { _ = d.Close() }()
	fd := int(d.Fd())
	if err := unix.Renameat(fd, from, fd, to); err != nil {
		return &os.LinkError{
			Op: "rename", Old: filepath.Join(dir, from), New: filepath.Join(dir, to), Err: err,
		}
	}

	return nil
}

// WriteFile writes data to the file name in the directory dir, which a
// different user can write, with mode perm. It opens dir as OpenDir does,
// writes a new temporary file with O_EXCL and O_NOFOLLOW, and renames it
// into place, so a link in the path or in the place of the file does not
// move the write, and a crash leaves the old file or none.
func WriteFile(
	ctx context.Context,
	dir string,
	name string,
	data []byte,
	perm os.FileMode,
) error {
	path := filepath.Join(dir, name)
	d, err := OpenDir(ctx, dir)
	if err != nil {
		return err
	}
	//nolint:errcheck // a close of a directory that was only read has nothing to tell
	defer func() { _ = d.Close() }()
	dfd := int(d.Fd())
	tmp := "." + name + ".tmp"
	//nolint:errcheck // a stale temp file goes if it is there, and its absence is no error
	_ = unix.Unlinkat(dfd, tmp, 0)
	fd, err := unix.Openat(dfd, tmp,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC,
		uint32(perm.Perm()))
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	err = write(f, data, perm)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = unix.Renameat(dfd, tmp, dfd, name)
	}
	if err != nil {
		//nolint:errcheck // best effort: the error of the write is returned
		_ = unix.Unlinkat(dfd, tmp, 0)

		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}

// write gives f the mode perm, which the umask does not change, and
// writes data to it.
func write(
	f *os.File,
	data []byte,
	perm os.FileMode,
) error {
	if err := chmod(f, perm); err != nil {
		return err
	}
	if _, err := writeData(f, data); err != nil {
		return err
	}

	return f.Sync()
}
