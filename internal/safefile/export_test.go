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

// SetReadAll overrides the read of ReadFile for testing.
func SetReadAll(
	r func(f *os.File) ([]byte, error),
) {
	readAll = r
}

// ResetReadAll puts back what SetReadAll replaced.
func ResetReadAll() {
	readAll = defaultReadAll
}

// SetOpenRoot sets the open of /.
func SetOpenRoot(
	f func() (int, error),
) {
	openRoot = f
}

// ResetOpenRoot puts back what SetOpenRoot replaced.
func ResetOpenRoot() {
	openRoot = origOpenRoot
}

// SetFstat sets the read of an open directory.
func SetFstat(
	f func(fd int, st *unix.Stat_t) error,
) {
	fstat = f
}

// ResetFstat puts back what SetFstat replaced.
func ResetFstat() {
	fstat = origFstat
}

// SetRootUID sets the user whose links the walk follows.
func SetRootUID(
	uid uint32,
) {
	rootUID = uid
}

// ResetRootUID puts back what SetRootUID replaced.
func ResetRootUID() {
	rootUID = origRootUID
}

// SetWrites sets the chmod and the write of WriteFile; a nil func keeps the
// real one.
func SetWrites(
	c func(*os.File, os.FileMode) error,
	w func(*os.File, []byte) (int, error),
) {
	if c != nil {
		chmod = c
	}
	if w != nil {
		writeData = w
	}
}

// ResetWrites puts back what SetWrites replaced.
func ResetWrites() {
	chmod, writeData = origChmod, origWriteData
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origOpenRoot  = openRoot
	origFstat     = fstat
	origRootUID   = rootUID
	origChmod     = chmod
	origWriteData = writeData
)
