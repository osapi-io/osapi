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

package hostname

import (
	"context"
	"fmt"

	gohai "github.com/osapi-io/gohai/pkg/gohai/collectors/hostname"
	"github.com/osapi-io/gohai/pkg/gohai/source"
)

// machineName is the host's name as `hostname` prints it, from gohai's
// hostname collector.
func machineName(
	ctx context.Context,
	src source.Sources,
) (string, error) {
	return machine(gohai.NewWith(src).Collect(ctx, nil))
}

// machine is the machine name of a result of the hostname collector: an error
// for a failed read, and for a result that is not a hostname fact.
func machine(
	got any,
	err error,
) (string, error) {
	if err != nil {
		return "", fmt.Errorf("read the hostname: %w", err)
	}
	info, ok := got.(*gohai.Info)
	if !ok || info == nil {
		return "", fmt.Errorf("read the hostname: the result is %T, not a hostname fact", got)
	}

	return info.MachineName, nil
}
