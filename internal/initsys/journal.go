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

package initsys

import (
	"context"
	"fmt"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/osapi-io/gohai/pkg/gohai/source"
)

// JournalNamespace is the argument of journalctl that reads the namespace
// of osapi with the default one, or none, and the error of the read of the
// host. A component of osapi logs into that namespace on systemd
// NamespaceSystemd or later, whose version gohai reads through src. A
// version that does not read gives none.
func JournalNamespace(
	ctx context.Context,
	src source.Sources,
) ([]string, error) {
	// gohai keeps the version with the error of a later read, such as of
	// pressure, so the version decides, and the error goes to the caller.
	cg, err := cgroup.Key.Collect(ctx, src, nil)
	if err != nil {
		err = fmt.Errorf("read the systemd version: %w", err)
	}
	if cg == nil || cg.SystemdVersion < NamespaceSystemd {
		return nil, err
	}

	return []string{"--namespace=+" + Namespace}, err
}
