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
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// ErrNotRoot is enable or disable run by a user that is not root.
var ErrNotRoot = errors.New("run this as root: only root writes the enabled list")

// Enable adds the behaviors to the enabled list.
func Enable(
	ctx context.Context,
	d Deps,
	in NamesInput,
) (ListOutput, error) {
	return change(ctx, d, "enable", func(names []string) ([]string, error) {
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
	return change(ctx, d, "disable", func(names []string) ([]string, error) {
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
// the groups of the enabled behaviors. It makes the root span
// agent.privileged.<what> with the behaviors that it adds or removes. When
// it changes the list, it writes the audit entry
// agent.privileged.<what>, as agent rescue does, and a journal entry with
// the identifier osapi-privileged, as the broker does, which an agent host
// with no connection to the audit log keeps. The enable of command is the
// only opt-in of a root command.
func change(
	ctx context.Context,
	d Deps,
	what string,
	fn func(names []string) ([]string, error),
) (out ListOutput, err error) {
	if d.EUID() != 0 {
		return ListOutput{}, ErrNotRoot
	}
	if stop, err := d.Tracer(ctx, "osapi-agent"); err != nil {
		d.Logger.Warn("the change sends no span: the tracer did not start",
			slog.String("error", err.Error()))
	} else {
		// This runs after the span ends, so the tracer sends it.
		//nolint:errcheck // the change is done: a flush that fails loses only its span
		defer func() { _ = stop(ctx) }()
	}
	ctx, span := opspan.Root(ctx, "osapi-agent", "agent.privileged."+what)
	var changed []string
	written := false
	defer func() {
		span.SetAttributes(attribute.StringSlice("osapi.privileged.behaviors", changed))
		if len(changed) > 0 {
			result := "ok"
			if err != nil {
				result = "error: " + err.Error()
			}
			if written {
				audit.RecordLocal(ctx, d.Audit, "agent.privileged."+what,
					strings.Join(changed, ","), result)
			}
			d.Record(privileged.Entry{
				Behavior:    strings.Join(changed, ","),
				What:        what,
				Result:      result,
				RequestedBy: d.SudoUser(),
				TraceID:     span.SpanContext().TraceID().String(),
			})
		}
		err = opspan.End(span, err)
	}()
	before, err := read(d)
	if err != nil {
		return ListOutput{}, err
	}
	names, err := fn(slices.Clone(before))
	if err != nil {
		return ListOutput{}, err
	}
	changed = difference(before, names)
	if err := d.FS.MkdirAll(filepath.Dir(d.Enabled), 0o755); err != nil {
		return ListOutput{}, fmt.Errorf("make the directory of %s: %w", d.Enabled, err)
	}
	// The broker reads the list at each request: a write that stops part
	// way leaves the list that was there, not a part of the new one.
	if err := atomicfile.Write(ctx, d.FS, d.Enabled, privileged.FormatEnabled(names),
		0o644); err != nil {
		return ListOutput{}, fmt.Errorf("write %s: %w", d.Enabled, err)
	}
	written = true
	out = output(privileged.ParseEnabled(privileged.FormatEnabled(names)))
	restarted, err := d.Groups(ctx, behavior.GroupsOf(names))
	if err != nil {
		return out, fmt.Errorf("apply the groups to the agent's unit: %w", err)
	}
	if restarted {
		out.Next = "the groups of the agent changed, so the agent restarted"
	}

	return out, nil
}

// difference is each name that one of before and after has and the other
// does not, sorted: the behaviors that a change adds or removes.
func difference(
	before []string,
	after []string,
) []string {
	var out []string
	for _, n := range append(slices.Clone(before), after...) {
		if slices.Contains(before, n) != slices.Contains(after, n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)

	return out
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

// output is an item for each name of the enabled list and each behavior that
// it grants, sorted by name.
func output(
	names []string,
) ListOutput {
	granted := behavior.Granted(names)
	all := slices.Concat(names, slices.Collect(maps.Keys(granted)))
	slices.Sort(all)
	out := ListOutput{Items: []Item{}}
	for _, n := range slices.Compact(all) {
		out.Items = append(out.Items, Item{
			Name: n, Enabled: slices.Contains(names, n), Granted: granted[n],
		})
	}

	return out
}
