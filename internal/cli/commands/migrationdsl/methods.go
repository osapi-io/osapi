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

package migrationdsl

import (
	"context"
	"errors"
	"fmt"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// ErrNotFound is a name that no migration of the build has.
var ErrNotFound = errors.New("no such migration")

// List is each migration of the build, in the order that the install runs
// them.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	out := ListOutput{Items: []Summary{}}
	for _, m := range d.Migrations() {
		out.Items = append(out.Items, Summary{
			Number: m.Number, Name: m.Name, Module: m.Module(), Since: m.Since, Does: m.Doc,
		})
	}

	return out, nil
}

// Get is one migration of the build, with what it declares.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	for _, m := range d.Migrations() {
		if m.Name != in.Name {
			continue
		}

		return GetOutput{
			Number: m.Number, Name: m.Name, Module: m.Module(), Since: m.Since, Does: m.Doc,
			Source: d.Sources()[m.Name], Stops: m.Stops, Reads: m.Reads, Writes: m.Writes,
		}, nil
	}

	return GetOutput{}, fmt.Errorf(
		"%w: %s; osapi dsl migration list has each one",
		ErrNotFound,
		in.Name,
	)
}

// Spec is each part of the migration DSL, by kind.
func Spec(
	_ context.Context,
	d Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: d.Spec().Sections()}, nil
}

// Validate is each problem of each migration of the build. It fails when
// one breaks a rule.
func Validate(
	_ context.Context,
	d Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	ms, retired := d.Migrations(), d.Retired()
	problems := migration.Problems(ms, retired)
	out := ValidateOutput{
		Migrations: len(ms), Retired: len(retired), Problems: problems, Valid: len(problems) == 0,
	}
	if out.Valid {
		return out, nil
	}
	out.Fixes = map[string]any{}
	for _, p := range problems {
		out.Fixes[p.Rule] = p.Fix
	}

	return out, command.Fail()
}
