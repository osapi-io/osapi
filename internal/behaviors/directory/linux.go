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

package directory

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// linux makes, reads and removes directories through the steps of the
// behavior: through the root broker when the host has one, else in this
// process, such as on a host that osapi install sets up.
type linux struct {
	h host.Host
}

// newLinux is the provider on each Linux host.
func newLinux(
	h host.Host,
) (Provider, error) {
	return &linux{h: h}, nil
}

// Get is the directory at path.
func (l *linux) Get(
	ctx context.Context,
	path string,
) (Entry, error) {
	if l.h.Escalator == nil {
		return StatStep(ctx, l.h, StatInput{Path: path})
	}

	return host.Escalate[Entry](ctx, l.h, Behavior.Name, "stat", StatInput{Path: path})
}

// Set makes d, or gives the directory there its mode and owner.
func (l *linux) Set(
	ctx context.Context,
	d Dir,
) (bool, error) {
	// The broker refuses it too, by the pattern of the mode; this says why.
	if err := checkMode(d.Mode); err != nil {
		return false, err
	}
	in := MakeInput{Path: d.Path, Mode: behavior.FileMode(d.Mode), Owner: d.Owner, Group: d.Group}
	if l.h.Escalator == nil {
		out, err := MakeStep(ctx, l.h, in)

		return out.Changed, err
	}
	out, err := host.Escalate[StepResult](ctx, l.h, Behavior.Name, "make", in)

	return out.Changed, err
}

// Remove removes the directory at path.
func (l *linux) Remove(
	ctx context.Context,
	path string,
	recursive bool,
) (bool, error) {
	// The broker refuses a directory of System too; this says why.
	if err := checkRemove(path); err != nil {
		return false, err
	}
	in := RemoveInput{Path: path, Recursive: recursive}
	if l.h.Escalator == nil {
		out, err := RemoveStep(ctx, l.h, in)

		return out.Changed, err
	}
	out, err := host.Escalate[StepResult](ctx, l.h, Behavior.Name, "remove", in)

	return out.Changed, err
}
