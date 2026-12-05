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

package os

import (
	"context"
	"fmt"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/platform"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior/host"
)

// reader reads the distribution with gohai's platform collector, on Linux
// and on macOS, through the host's sources.
type reader struct {
	src source.Sources
}

func newReader(
	h host.Host,
) (Provider, error) {
	return &reader{src: h.Sources()}, nil
}

// Release is the distribution and its version: ubuntu 24.04, darwin 15.5.
// A read of the platform collector that fails is an error.
func (r *reader) Release(
	ctx context.Context,
) (Release, error) {
	return release(platform.NewWith(r.src).Collect(ctx, nil))
}

// release is the Release of a result of the platform collector: an error
// for a failed read, and for a result that is not a platform fact.
func release(
	got any,
	err error,
) (Release, error) {
	if err != nil {
		return Release{}, fmt.Errorf("read the platform: %w", err)
	}
	info, ok := got.(*platform.Info)
	if !ok || info == nil {
		return Release{}, fmt.Errorf(
			"read the platform: the result is %T, not a platform fact",
			got,
		)
	}

	return Release{Distribution: info.Name, Version: info.Version}, nil
}
