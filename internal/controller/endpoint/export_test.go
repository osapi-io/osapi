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
package endpoint

import (
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/dave/jennifer/jen"
)

// groupScaffoldGo is the scaffold's real sources, put back after a test
// swaps them.
var groupScaffoldGo = scaffoldSources

// BreakScaffold makes the scaffold build one file whose code is not Go, for
// testing.
func BreakScaffold() {
	scaffoldSources = func(groupScaffold) []scaffoldSource {
		f := jen.NewFile("broken")
		f.Op("func {")

		return []scaffoldSource{{"broken.go", f}}
	}
}

// ResetScaffold puts the scaffold's real sources back.
func ResetScaffold() {
	scaffoldSources = groupScaffoldGo
}

// SetNowFn replaces the clock of the scaffold, for testing.
func SetNowFn(
	fn func() time.Time,
) {
	now = fn
}

// ResetNowFn puts the real clock of the scaffold back.
func ResetNowFn() {
	now = time.Now
}

// SetHostFS replaces the filesystem of the generator.
func SetHostFS(
	fs avfs.VFS,
) {
	hostFS = fs
}

// ResetHostFS puts back the filesystem of the host.
func ResetHostFS() {
	hostFS = osfs.NewWithNoIdm()
}
