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

// Package checkout tells whether a directory is an osapi checkout, the only
// place that the create commands of the DSLs write a scaffold into.
package checkout

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"
)

// Module is the module of osapi.
const Module = "github.com/osapi-io/osapi"

// Marker is the first line of the go.mod of an osapi checkout.
const Marker = "module " + Module

// Check returns an error when root is not an osapi checkout: a directory
// with a go.mod whose first line is Marker.
func Check(
	fs avfs.VFS,
	root string,
) error {
	mod, err := avfs.ReadFile(fs, filepath.Join(root, "go.mod"))
	if err != nil || !strings.HasPrefix(string(mod), Marker+"\n") {
		return fmt.Errorf(
			"%s is not an osapi checkout: the first line of its go.mod must be %q",
			root,
			Marker,
		)
	}

	return nil
}
