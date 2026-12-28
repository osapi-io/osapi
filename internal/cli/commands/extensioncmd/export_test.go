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

package extensioncmd

import (
	"io/fs"
	"runtime"
)

// SetTemplates replaces the files of a new module.
func SetTemplates(
	fsys fs.FS,
) {
	templates = fsys
}

// ResetTemplates puts the embedded files of a new module back.
func ResetTemplates() {
	templates = embedded
}

// SetGoVersion replaces the version of the Go that built osapi.
func SetGoVersion(
	v string,
) {
	goVersion = func() string { return v }
}

// ResetGoVersion puts runtime.Version back.
func ResetGoVersion() {
	goVersion = runtime.Version
}
