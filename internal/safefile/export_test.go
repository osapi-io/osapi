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
package safefile

import (
	"os"

	"golang.org/x/sys/unix"
)

// SetReadAll overrides the read of ReadFile for testing, and returns a
// function that puts it back.
func SetReadAll(
	r func(f *os.File) ([]byte, error),
) func() {
	readAll = r

	return func() { readAll = defaultReadAll }
}

// SetOpenRoot sets the open of /, and returns a func that puts it back.
func SetOpenRoot(
	f func() (int, error),
) func() {
	old := openRoot
	openRoot = f

	return func() { openRoot = old }
}

// SetFstat sets the read of an open directory, and returns a func that
// puts it back.
func SetFstat(
	f func(fd int, st *unix.Stat_t) error,
) func() {
	old := fstat
	fstat = f

	return func() { fstat = old }
}

// SetRootUID sets the user whose links the walk follows, and returns a
// func that puts it back.
func SetRootUID(
	uid uint32,
) func() {
	old := rootUID
	rootUID = uid

	return func() { rootUID = old }
}

// SetWrites sets the chmod and the write of WriteFile; a nil func keeps the
// real one. It returns a func that puts them back.
func SetWrites(
	c func(*os.File, os.FileMode) error,
	w func(*os.File, []byte) (int, error),
) func() {
	oldC, oldW := chmod, writeData
	if c != nil {
		chmod = c
	}
	if w != nil {
		writeData = w
	}

	return func() { chmod, writeData = oldC, oldW }
}
