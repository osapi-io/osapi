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

package agentprivileged

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
)

// ErrNotRoot is enable or disable run by a user that is not root.
var ErrNotRoot = errors.New("run this as root: only root writes the enabled list")

// Enable adds the behaviors to the enabled list.
func Enable(
	ctx context.Context,
	d Deps,
	in NamesInput,
) (ListOutput, error) {
	return change(ctx, d, in, func(names []string) ([]string, error) {
		for _, n := range in.Names {
			if behavior.Lookup(n) == nil {
				return nil, fmt.Errorf("no behavior %s: osapi dsl behavior list has the "+
					"names", n)
			}
		}

		return append(names, in.Names...), nil
	})
}

// Disable removes the behaviors from the enabled list.
func Disable(
	ctx context.Context,
	d Deps,
	in NamesInput,
) (ListOutput, error) {
	return change(ctx, d, in, func(names []string) ([]string, error) {
		return slices.DeleteFunc(names, func(n string) bool {
			return slices.Contains(in.Names, n)
		}), nil
	})
}

// List is the enabled list.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	names, err := read(d)
	if err != nil {
		return ListOutput{}, err
	}

	return output(names), nil
}

// change writes the enabled list that fn makes of the list, then applies
// the groups of the enabled behaviors.
func change(
	ctx context.Context,
	d Deps,
	_ NamesInput,
	fn func(names []string) ([]string, error),
) (ListOutput, error) {
	if d.EUID() != 0 {
		return ListOutput{}, ErrNotRoot
	}
	names, err := read(d)
	if err != nil {
		return ListOutput{}, err
	}
	names, err = fn(names)
	if err != nil {
		return ListOutput{}, err
	}
	if err := d.FS.MkdirAll(filepath.Dir(d.Enabled), 0o755); err != nil {
		return ListOutput{}, fmt.Errorf("make the directory of %s: %w", d.Enabled, err)
	}
	if err := d.FS.WriteFile(d.Enabled, privileged.FormatEnabled(names), 0o644); err != nil {
		return ListOutput{}, fmt.Errorf("write %s: %w", d.Enabled, err)
	}
	out := output(privileged.ParseEnabled(privileged.FormatEnabled(names)))
	changed, err := d.Groups(ctx, behavior.GroupsOf(names))
	if err != nil {
		return out, fmt.Errorf("apply the groups to the agent's unit: %w", err)
	}
	if changed {
		out.Next = "the groups of the agent changed, so the agent restarted"
	}

	return out, nil
}

// read is the enabled list, or none when it is not there.
func read(
	d Deps,
) ([]string, error) {
	data, err := d.FS.ReadFile(d.Enabled)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Enabled, err)
	}

	return privileged.ParseEnabled(data), nil
}

// output is the enabled list of names, sorted, and what it grants.
func output(
	names []string,
) ListOutput {
	out := ListOutput{Enabled: slices.Clone(names), Granted: []string{}}
	slices.Sort(out.Enabled)
	out.Enabled = slices.Compact(out.Enabled)
	if out.Enabled == nil {
		out.Enabled = []string{}
	}
	for n := range behavior.Granted(names) {
		out.Granted = append(out.Granted, n)
	}
	slices.Sort(out.Granted)

	return out
}
