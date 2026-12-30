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

package vaultdsl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// ErrNotFound is a name that no vault type has.
var ErrNotFound = errors.New("no such vault type")

// List is each vault type of the binary: the built-in types and those of
// each extension.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	out := ListOutput{Items: []Summary{}}
	from := extensions.Sources()
	for _, t := range d.Types() {
		out.Items = append(out.Items, Summary{Name: t.Name, Does: t.Doc, Source: from[t.Name]})
	}

	return out, nil
}

// Get is one vault type of the binary, with each key of its config block.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	for _, t := range d.Types() {
		if t.Name != in.Name {
			continue
		}
		out := GetOutput{
			Name: t.Name, Does: t.Doc, Source: extensions.Sources()[t.Name], Keys: []Key{},
		}
		for _, k := range d.Keys(t) {
			out.Keys = append(out.Keys, Key{
				Name: k.Name, Type: k.Type, Required: required(k.Validate),
				Default: k.Default, Validate: k.Validate, Doc: k.Doc,
			})
		}

		return out, nil
	}

	return GetOutput{}, fmt.Errorf(
		"%w: %s; osapi dsl vault list has each one",
		ErrNotFound,
		in.Name,
	)
}

// required is whether the validate rules of a key have required: a block
// without the key is a problem.
func required(
	rules string,
) bool {
	return slices.Contains(strings.Split(rules, ","), "required")
}

// Spec is each part of the vault DSL, by kind.
func Spec(
	_ context.Context,
	d Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: d.Spec().Sections()}, nil
}

// Validate is each problem of each vault type. It fails when one breaks a
// rule.
func Validate(
	_ context.Context,
	d Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	all := d.Types()
	problems := make([]vault.Problem, 0, len(all))
	for _, t := range all {
		problems = append(problems, d.Validate(t)...)
	}
	out := ValidateOutput{Types: len(all), Problems: problems, Valid: len(problems) == 0}
	if out.Valid {
		return out, nil
	}
	out.Fixes = map[string]any{}
	for _, p := range problems {
		out.Fixes[p.Rule] = p.Fix
	}

	return out, command.Fail()
}
