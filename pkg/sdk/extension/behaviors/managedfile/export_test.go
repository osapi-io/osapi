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

package managedfile

import (
	"context"
	"encoding/json"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
)

// SetMarshalJSON overrides the marshal function for testing.
func SetMarshalJSON(
	fn func(any) ([]byte, error),
) {
	marshalJSON = fn
}

// ResetMarshalJSON restores the default marshal function.
func ResetMarshalJSON() {
	marshalJSON = json.Marshal
}

// SetCollectUsers sets the users collector of the write step.
func SetCollectUsers(
	fn func(context.Context, source.Sources) (*users.Info, error),
) {
	collectUsers = fn
}

// ResetCollectUsers puts back what SetCollectUsers replaced.
func ResetCollectUsers() {
	collectUsers = origCollectUsers
}

// SetFreeSpace sets the read of the free disk of a path.
func SetFreeSpace(
	fn func(avfs.VFS, string) (uint64, error),
) {
	freeSpace = fn
}

// ResetFreeSpace puts back what SetFreeSpace replaced.
func ResetFreeSpace() {
	freeSpace = origFreeSpace
}

// FreeSpace is the read of the free disk of a path, as the package has it.
var FreeSpace = freeSpace

// Defaults are the settings of managedfile when nothing sets them.
var Defaults = defaults

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origCollectUsers = collectUsers
	origFreeSpace    = freeSpace
)
