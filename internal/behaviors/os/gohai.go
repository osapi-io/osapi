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

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// reader reads the distribution with gohai's platform collector, through
// the host's sources.
type reader struct {
	src source.Sources
}

func newReader(
	h behavior.Host,
) (Provider, error) {
	return &reader{src: h.Sources()}, nil
}

// Release is the distribution and its version, such as ubuntu 24.04.
// A read of the platform collector that fails is an error.
func (r *reader) Release(
	ctx context.Context,
) (Release, error) {
	return release(platform.Key.Collect(ctx, r.src, nil))
}

// release is the Release of a result of the platform collector: an error
// for a failed read, and for a read with no platform fact.
func release(
	info *platform.Info,
	err error,
) (Release, error) {
	if err != nil {
		return Release{}, fmt.Errorf("read the platform: %w", err)
	}
	if info == nil {
		return Release{}, fmt.Errorf("read the platform: the host has no platform fact")
	}

	return Release{Distribution: info.Name, Version: info.Version}, nil
}
