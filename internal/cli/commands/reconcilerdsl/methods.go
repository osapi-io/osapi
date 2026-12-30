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

package reconcilerdsl

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// ErrNotFound is a name that no reconciler has.
var ErrNotFound = errors.New("no such reconciler")

// List is each reconciler of the binary.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	out := ListOutput{Items: []Summary{}}
	from := extensions.Sources()
	for _, r := range d.Reconcilers() {
		out.Items = append(out.Items, Summary{
			Name: r.Name, Kind: r.Kind, Process: string(r.Process), Mode: string(r.Mode),
			Sources: sources(r), Source: from[r.Name],
		})
	}

	return out, nil
}

// Get is one reconciler of the binary.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	for _, r := range d.Reconcilers() {
		if r.Name != in.Name {
			continue
		}
		out := GetOutput{
			Name: r.Name, Does: r.Does, Kind: r.Kind, Process: string(r.Process),
			Mode: string(r.Mode), Workers: keyOf(r.Process, "workers"),
			Resync:  keyOf(r.Process, "resync"),
			NoPause: r.NoPause, Sources: sources(r),
			Allows: []string{}, Audits: append([]string{}, r.Audits...), NoAudit: r.NoAudit,
			Principal: r.Principal(),
		}
		if r.Workers > 0 {
			out.Workers = strconv.Itoa(r.Workers)
		}
		if r.OwnResync {
			out.Resync = r.Resync.String()
		}
		if r.Deadline > 0 {
			out.Deadline = r.Deadline.String()
		}
		for _, p := range r.Allows {
			out.Allows = append(out.Allows, string(p))
		}

		return out, nil
	}

	return GetOutput{}, fmt.Errorf(
		"%w: %s; osapi dsl reconciler list has each one",
		ErrNotFound,
		in.Name,
	)
}

// keyOf is the key of process p that gives a reconciler with no value of
// its own the setting name, such as controller.reconcilers.resync.
func keyOf(
	p reconciler.Process,
	name string,
) string {
	section := map[reconciler.Process]string{
		reconciler.ProcessController: "controller",
		reconciler.ProcessAgent:      "agent",
		reconciler.ProcessNATS:       "nats.server",
	}[p]

	return section + ".reconcilers." + name
}

// Create writes a new reconciler into the checkout of d.Dir.
func Create(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	files, err := reconciler.Scaffold(ctx, d.Dir, in.Name, in.Description)
	if err != nil {
		return CreateOutput{}, err
	}
	out := CreateOutput{Name: in.Name}
	for _, f := range files {
		out.Files = append(out.Files, File{Path: f})
	}
	for _, step := range []string{
		"go test ./internal/reconcilers/" + in.Name + "/... ./internal/reconcilers/all/",
		"go run . dsl reconciler validate",
	} {
		out.Next = append(out.Next, Step{Command: step})
	}

	return out, nil
}

// Spec is each part of the reconciler DSL, by kind.
func Spec(
	_ context.Context,
	d Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: d.Spec().Sections()}, nil
}

// Validate is each problem of each reconciler. It fails when one breaks a
// rule.
func Validate(
	_ context.Context,
	d Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	all := d.Reconcilers()
	problems := make([]reconciler.Problem, 0, len(all))
	for _, r := range all {
		problems = append(problems, d.Validate(r)...)
	}
	out := ValidateOutput{Reconcilers: len(all), Problems: problems, Valid: len(problems) == 0}
	if out.Valid {
		return out, nil
	}
	out.Fixes = map[string]any{}
	for _, p := range problems {
		out.Fixes[p.Rule] = p.Fix
	}

	return out, command.Fail()
}

// sources are the sources of r as text: bucket pattern, with mapped for a
// watch that maps each key to other keys, every interval, or once.
func sources(
	r *reconciler.Definition,
) []string {
	out := make([]string, 0, len(r.Sources))
	for _, src := range r.Sources {
		if src.Bucket != "" {
			text := "watch " + string(src.Bucket) + " " + src.Pattern
			if src.Mapped {
				text += " mapped"
			}
			out = append(out, text)

			continue
		}
		if src.Once {
			out = append(out, "once at the start")

			continue
		}
		out = append(out, "every "+src.Every.String())
	}

	return out
}
