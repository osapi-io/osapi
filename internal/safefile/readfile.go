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

	"golang.org/x/sys/unix"
)

// readAll is the read of ReadFile. Overridable in tests via export_test.go.
var readAll = defaultReadAll

// defaultReadAll reads f, up to one byte more than MaxRead.
var defaultReadAll = func(f *os.File) ([]byte, error) {
	return io.ReadAll(io.LimitReader(f, MaxRead+1))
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
