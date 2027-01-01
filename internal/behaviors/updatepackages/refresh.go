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

package updatepackages

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behaviors/packages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// refresh runs program with args as root to get the index again, and
// reports whether it got new data: whether a file of the index that
// pattern names changed. Each package manager prints the same lines when
// nothing changed as when it did, so its output does not tell. A package
// manager that is busy fails at once, as packages.RunManager tells.
func refresh(
	ctx context.Context,
	exec behavior.Exec,
	fs avfs.VFS,
	pattern string,
	program string,
	args ...string,
) (bool, error) {
	before, beforeErr := snapshot(fs, pattern)
	if err := packages.RunManager(ctx, exec, program, args); err != nil {
		return false, fmt.Errorf("refresh the package index: %w", err)
	}

	after, afterErr := snapshot(fs, pattern)

	return after != before, errors.Join(beforeErr, afterErr)
}

// snapshot is each file that pattern names, by name, with its contents,
// and the error of each file that it cannot read.
func snapshot(
	fs avfs.VFS,
	pattern string,
) (string, error) {
	var sb strings.Builder
	names, err := fs.Glob(pattern)
	errs := make([]error, 0, 1+len(names))
	errs = append(errs, err)
	for _, name := range names {
		data, err := fs.ReadFile(name)
		errs = append(errs, err)
		sb.WriteString(name + "\n" + string(data) + "\n")
	}

	return sb.String(), errors.Join(errs...)
}
