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

package catalog

import (
	"reflect"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Runs are the runs of the examples of a behavior, with the calls that each
// made: behaviortest.Chains.
type Runs func(b *behavior.Behavior) []behaviortest.ChainRun

// Behaviors is each behavior that the API serves, and each internal behavior,
// in the order of all.
func Behaviors(
	all []*behavior.Behavior,
	runs Runs,
) []Behavior {
	out := []Behavior{}
	sources := extensions.Sources()
	for _, b := range all {
		if !b.API && !b.Internal {
			continue
		}
		cb := Behavior{
			Source:    sources[b.Name],
			Name:      b.Name,
			Title:     b.Title,
			Area:      string(b.Area),
			Doc:       b.Doc,
			Internal:  b.Internal,
			Platforms: []string{},
			Uses:      names(b.Requires),
			UsedBy:    names(behavior.RequiredBy(b)),
			Chain:     behavior.Tree(b),
			Methods:   []Method{},
		}
		if b.Parent != nil {
			cb.Parent = b.Parent.Name
		}
		for _, pp := range b.Platforms {
			cb.Platforms = append(cb.Platforms, string(pp.Name))
		}
		calls := map[string][]Call{}
		for _, r := range runs(b) {
			calls[r.Method] = merge(calls[r.Method], r.Root.Steps)
		}
		for _, m := range b.Methods {
			cb.Methods = append(cb.Methods, method(b, m, calls[m.Name]))
		}
		out = append(out, cb)
	}

	return out
}

// otherLinux is a Linux platform that has no family, such as NixOS.
const otherLinux behavior.PlatformName = "*"

// runsOn are the host platforms that m of b runs on.
func runsOn(
	b *behavior.Behavior,
	m *behavior.Method,
) []string {
	out := []string{}
	for _, f := range behavior.HostFamilies {
		if b.RunsOnHost(m, f) {
			out = append(out, string(f))
		}
	}
	if b.RunsOnHost(m, otherLinux) {
		out = append(out, string(otherLinux))
	}

	return out
}

// method is m of b, as the UI shows and runs it.
func method(
	b *behavior.Behavior,
	m *behavior.Method,
	calls []Call,
) Method {
	cm := Method{
		Name:       m.Name,
		Kind:       kindOf(m),
		Doc:        m.Doc,
		Long:       m.Long,
		Platforms:  []string{},
		Input:      behavior.FieldShape(m.In, true),
		Output:     behavior.FieldShape(m.Out, false),
		Fields:     fields(m),
		Columns:    columns(m.Out),
		Calls:      calls,
		Examples:   []Example{},
		Disruptive: m.Disruptive,
		Disruption: m.Disruption,
	}
	if cm.Calls == nil {
		cm.Calls = []Call{}
	}
	if b.API {
		cm.HTTPMethod = m.HTTPMethod()
		cm.Path = b.Path(m)
		cm.Permission = b.Permission(m.PermissionVerb())
	}
	cm.RunsOn = runsOn(b, m)
	for _, pp := range b.Platforms {
		if b.Serves(m, pp.Name) {
			cm.Platforms = append(cm.Platforms, string(pp.Name))
		}
	}
	for _, ex := range m.Examples {
		cm.Examples = append(cm.Examples, Example{
			Doc:    ex.Doc,
			Input:  behavior.Redact(ex.Input),
			Output: ex.Output,
		})
	}

	return cm
}

// kindOf is what m does to a host, by the verb of its permission: a read
// changes nothing, a write changes what the host is configured to be, and
// an action makes something happen, such as a restart or a reboot.
func kindOf(
	m *behavior.Method,
) types.MethodKind {
	switch m.PermissionVerb() {
	case types.VerbRead:
		return types.KindRead
	case types.VerbWrite:
		return types.KindWrite
	default:
		return types.KindAction
	}
}

// merge adds the calls of steps to calls: a call that is there already
// gains the calls under it, and a new one goes at the end, so each call
// that any example made shows once, in the order that they first ran.
func merge(
	calls []Call,
	steps []*behavior.Step,
) []Call {
	for _, s := range steps {
		i := -1
		for j, c := range calls {
			if c.Behavior == s.Behavior && c.Method == s.Method {
				i = j

				break
			}
		}
		if i < 0 {
			calls = append(calls, Call{Behavior: s.Behavior, Method: s.Method})
			i = len(calls) - 1
		}
		calls[i].Calls = merge(calls[i].Calls, s.Steps)
	}

	return calls
}

// names are the names of bs, in order, never nil.
func names(
	bs []*behavior.Behavior,
) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Name)
	}

	return out
}

// fields is the form of m's input: a path field, a query field of a read,
// or a body field of a write.
func fields(
	m *behavior.Method,
) []Field {
	out := []Field{}
	t := m.In
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return out
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name := jsontag.Name(f)
		if !f.IsExported() || name == "" || behavior.SetByBefore(f) {
			continue
		}
		in := types.FieldInBody
		switch {
		case m.InPath(name):
			in = types.FieldInPath
		case m.Verb == types.VerbRead:
			in = types.FieldInQuery
		}
		out = append(out, field(f, name, in))
	}
	// The form of a list asks for its match and its limit, which its
	// request has beside the input.
	if m.List() {
		if m.MatchKey() != "" {
			out = append(out, Field{
				Name: behavior.FieldMatch, In: types.FieldInQuery, Kind: types.FieldString,
				Doc: m.MatchDoc(),
			})
		}
		out = append(out, Field{
			Name: behavior.FieldLimit, In: types.FieldInQuery, Kind: types.FieldNumber,
			Doc: behavior.LimitDoc,
		})
	}

	return out
}

// field is the field f of an input, named name, in the place in of the
// request.
func field(
	f reflect.StructField,
	name string,
	in types.FieldIn,
) Field {
	rules := f.Tag.Get("validate")

	return Field{
		Name:     name,
		In:       in,
		Kind:     kind(f),
		Required: strings.Contains(","+rules+",", ",required,"),
		Doc:      f.Tag.Get("doc"),
		Secret:   behavior.Secret(f),
		Options:  rule.Options(rules, f.Type),
	}
}

// kind is how the form takes a value of f: a string, text of several
// lines for a string tagged form:"text", a number, a flag, or a list of
// strings.
func kind(
	f reflect.StructField,
) types.FieldKind {
	if f.Tag.Get("form") == "text" {
		return types.FieldText
	}
	switch f.Type.Kind() {
	case reflect.Bool:
		return types.FieldBool
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return types.FieldNumber
	case reflect.Slice:
		return types.FieldList
	case reflect.Map, reflect.Struct:
		return types.FieldObject
	default:
		return types.FieldString
	}
}

// columns is the fields of the rows of out, the element of a list or out,
// as the CLI's output reads them: clicommand.Columns, with its labels,
// render tags, none texts and prefixes, and the decimals of a float. A
// struct field, or a list of structs, has its own columns.
func columns(
	t reflect.Type,
) []Column {
	e := t
	for e.Kind() == reflect.Pointer || e.Kind() == reflect.Slice {
		e = e.Elem()
	}
	docs := map[string]string{}
	if e.Kind() == reflect.Struct {
		for f := range e.Fields() {
			docs[jsontag.Name(f)] = f.Tag.Get("doc")
		}
	}

	cols := clicommand.Columns(t)
	out := make([]Column, 0, len(cols))
	for _, c := range cols {
		col := Column{
			Name:   c.JSON,
			Label:  c.Label,
			Doc:    docs[c.JSON],
			Render: c.Render,
			None:   c.None,
			Prefix: c.Prefix,
			Kind:   "value",
		}
		inner := c.Type
		for inner.Kind() == reflect.Pointer {
			inner = inner.Elem()
		}
		switch {
		// A time with no render tag prints as a time, as the CLI prints it.
		case inner == reflect.TypeFor[time.Time]() && col.Render == "":
			col.Render = clicommand.RenderTime
		// A time is one value, as the CLI prints it, not an object.
		case inner.Kind() == reflect.Struct && inner != reflect.TypeFor[time.Time]():
			col.Kind, col.Columns = "object", columns(inner)
		case inner.Kind() == reflect.Slice && elem(inner).Kind() == reflect.Struct:
			col.Kind, col.Columns = "list", columns(inner)
		case inner.Kind() == reflect.Slice:
			col.Kind = "values"
		case inner.Kind() == reflect.Float32 || inner.Kind() == reflect.Float64:
			col.Decimals = clicommand.Decimals
		}
		out = append(out, col)
	}

	return out
}

// elem is the element of a list, without its pointers.
func elem(
	t reflect.Type,
) reflect.Type {
	t = t.Elem()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t
}
