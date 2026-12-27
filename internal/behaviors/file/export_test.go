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

package file

import (
	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// NewLinux is the provider on the providers of the behaviors that it
// requires, for the provider's tests, with facts when reg is not nil.
func NewLinux(
	objects object.Provider,
	files managedfile.Provider,
	fs avfs.VFS,
	hostname func() string,
	reg *types.Facts,
) Provider {
	l := &linux{objects: objects, files: files, h: behavior.Host{FS: fs, Hostname: hostname}}
	if reg != nil {
		l.facts = func() *types.Facts { return reg }
	}

	return l
}

// SetWrites sets the paths that file writes and that its sum step reads.
func SetWrites(
	paths []string,
) {
	writes = paths
}

// ResetWrites puts back what SetWrites replaced.
func ResetWrites() {
	writes = origWrites
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origWrites = writes
)
