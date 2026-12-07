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

package memory

import (
	"context"
	"fmt"

	gohai "github.com/osapi-io/gohai/pkg/gohai/collectors/memory"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior/host"
)

// reader reads the memory with gohai's memory collector, through the host's
// sources.
type reader struct {
	src source.Sources
}

func newReader(
	h host.Host,
) (Provider, error) {
	return &reader{src: h.Sources()}, nil
}

// Memory is the total, the free and the used memory, in bytes. Used is the
// total less what is available.
func (r *reader) Memory(
	ctx context.Context,
) (Usage, error) {
	return usage(gohai.NewWith(r.src).Collect(ctx, nil))
}

// usage is the Usage of a result of the memory collector: an error for a
// failed read, and for a result that is not a memory fact.
func usage(
	got any,
	err error,
) (Usage, error) {
	if err != nil {
		return Usage{}, fmt.Errorf("read memory: %w", err)
	}
	m, ok := got.(*gohai.Info)
	if !ok || m == nil {
		return Usage{}, fmt.Errorf("read memory: the result is %T, not a memory fact", got)
	}

	return Usage{Total: int(m.Total), Free: int(m.Free), Used: int(m.Used)}, nil
}
