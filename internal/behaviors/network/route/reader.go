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

package route

import (
	"context"
	"fmt"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior"
)

// reader reads the routes through gohai, with ip route.
type reader struct {
	src source.Sources
}

// Routes is the routes of one interface. An interface the host does not
// have is not found; one with no routes has none.
func (r *reader) Routes(
	ctx context.Context,
	name string,
) ([]Entry, error) {
	info, readErr, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := find(info, name); err != nil {
		return nil, err
	}
	out := entries(info, func(rt network.Route) bool { return rt.Interface == name })
	// A read in part gives each route the parts that failed; with no
	// route to give them to, it fails.
	if len(out) == 0 && readErr != nil {
		return nil, fmt.Errorf("read the routes: %w", readErr)
	}
	for i := range out {
		out[i].Warnings = behavior.Warnings(readErr)
	}

	return out, nil
}

// read is gohai's network facts, and the error of a read in part. A read
// with no facts is the error.
func (r *reader) read(
	ctx context.Context,
) (*network.Info, error, error) {
	out, err := network.NewWith(r.src).Collect(ctx, nil)
	info, ok := out.(*network.Info)
	if !ok || info == nil {
		return nil, nil, fmt.Errorf("read the routes: %w", err)
	}

	return info, err, nil
}

// find is the interface of the host, or not found.
func find(
	info *network.Info,
	name string,
) (network.Interface, error) {
	for _, i := range info.Interfaces {
		if i.Name == name {
			return i, nil
		}
	}

	return network.Interface{}, fmt.Errorf("interface %q: %w", name, behavior.ErrNotFound)
}

// entries is the routes of info that keep accepts.
func entries(
	info *network.Info,
	keep func(network.Route) bool,
) []Entry {
	out := []Entry{}
	for _, rt := range info.Routes {
		if !keep(rt) {
			continue
		}
		out = append(out, Entry{
			Destination: rt.Destination,
			Gateway:     rt.Gateway,
			Interface:   rt.Interface,
			Family:      rt.Family,
			Metric:      rt.Metric,
			Proto:       rt.Proto,
			Scope:       rt.Scope,
		})
	}

	return out
}
