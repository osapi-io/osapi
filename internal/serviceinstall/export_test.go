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

import "os"

// SetDirCalls overrides the fchown and fchmod calls of MakeDir and
// WriteFile for testing.
func SetDirCalls(
	chown func(fd int, uid int, gid int) error,
	chmod func(fd int, mode uint32) error,
) {
	fchown, fchmod = chown, chmod
}

// SetIOCalls overrides the write of WriteFile and the read of ReadFile for
// testing.
func SetIOCalls(
	w func(f *os.File, data []byte) error,
	r func(f *os.File) ([]byte, error),
) {
	write, readAll = w, r
}

// ResetDirCalls restores the calls of MakeDir and WriteFile.
func ResetDirCalls() {
	fchown, fchmod = defaultFchown, defaultFchmod
	write, readAll = defaultWrite, defaultReadAll
}
