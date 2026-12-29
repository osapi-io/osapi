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

package behavior

import (
	"encoding/json"
	"fmt"
	"path"
	"reflect"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The limit of the items of a list on each host. DefaultLimit is the
// default tag of the limit of each list, which the generator writes: the
// spec, the flag of the CLI and the decoder of the route read it.
const (
	//hiddendefault:allow the generator writes it as the default tag of the limit of each list
	DefaultLimit = 100
	MaxLimit     = 1000
)

// The JSON names of the fields of a list's request and rows.
const (
	FieldMatch     = "match"
	FieldLimit     = "limit"
	FieldTruncated = "truncated"
)

// List reports whether m is a list: a read of the items of a collection,
// which each host cuts with the match and the limit of the request.
func (m *Method) List() bool {
	return m.Name == verbList
}

// Match names the string field of an item, by its JSON name, that the match
// of a list reads, such as key for sysctl. A list whose items have a name
// reads it with no Match.
func (m *Method) Match(
	field string,
) *Method {
	m.MatchOn = field

	return m
}

// MatchKey is the JSON name of the item field that the match of list m
// reads: the field that Match names, or name when the item has a string
// name. Empty means that the list takes only a limit.
func (m *Method) MatchKey() string {
	if !m.List() {
		return ""
	}
	if m.MatchOn != "" {
		return m.MatchOn
	}
	if f, ok := itemField(m, "name"); ok && f.Type.Kind() == reflect.String {
		return "name"
	}

	return ""
}

// listProblems is what breaks RuleList on m. The request of a list has match
// and limit, and its rows have truncated, so its own fields cannot have the
// names.
func listProblems(
	m *Method,
) []string {
	if !m.List() {
		if m.MatchOn != "" {
			return []string{".Match is on a method that is not a list"}
		}

		return nil
	}
	var out []string
	if m.Verb != types.VerbRead || m.Out.Kind() != reflect.Slice {
		out = append(out, "a list is a read whose output is a slice of items")
	}
	for _, name := range []string{FieldMatch, FieldLimit} {
		if _, ok := fieldOf(m.In, name); ok {
			out = append(
				out,
				fmt.Sprintf("input field %s is a field of the request of each list", name),
			)
		}
	}
	if _, ok := itemField(m, FieldTruncated); ok {
		out = append(out, "output field truncated is a field of the rows of each list")
	}
	if m.MatchOn != "" {
		if f, ok := itemField(m, m.MatchOn); !ok || f.Type.Kind() != reflect.String {
			out = append(
				out,
				fmt.Sprintf(".Match names %s, which is not a string field of the item", m.MatchOn),
			)
		}
	}

	return out
}

// MatchDoc is the description of the match of list m, in its request, its
// flag and its form.
func (m *Method) MatchDoc() string {
	key := m.MatchKey()
	if key == "name" {
		return "Only the items whose name matches this pattern, such as nginx*"
	}

	return "Only the items whose " + key + " matches this pattern; * matches any text"
}

// LimitDoc is the description of the limit of each list.
var LimitDoc = fmt.Sprintf("The most items for each host; %d when it is not set", DefaultLimit)

// itemField is the field of an item of m's output with the JSON name.
func itemField(
	m *Method,
	name string,
) (reflect.StructField, bool) {
	t := m.Out
	for t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Pointer) {
		t = t.Elem()
	}

	return fieldOf(t, name)
}

// fieldOf is the field of struct t with the JSON name.
func fieldOf(
	t reflect.Type,
	name string,
) (reflect.StructField, bool) {
	if t == nil || t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && jsontag.Name(f) == name {
			return f, true
		}
	}

	return reflect.StructField{}, false
}

// Cut is data, the answer of list m on one host, as the request asks for
// it: the items whose MatchKey field matches match, as path.Match reads the
// pattern, then the first limit of them, in the order of the method. A limit
// of zero keeps each item, for a job that no route decoded, as the route
// gives the default of the limit. truncated is true when the limit dropped an item
// that matched. A pattern that path.Match cannot read is ErrInvalid.
func (m *Method) Cut(
	data json.RawMessage,
	match string,
	limit int,
) (json.RawMessage, bool, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, false, fmt.Errorf("the answer of %s is not a list: %w", m.Name, err)
	}
	key := m.MatchKey()
	kept := make([]json.RawMessage, 0, len(items))
	truncated := false
	for _, item := range items {
		if match != "" && key != "" {
			var fields map[string]any
			if err := json.Unmarshal(item, &fields); err != nil {
				return nil, false, fmt.Errorf("an item of %s: %w", m.Name, err)
			}
			name, _ := fields[key].(string)
			ok, err := path.Match(match, name)
			if err != nil {
				return nil, false, fmt.Errorf("%w: match %q: %w", ErrInvalid, match, err)
			}
			if !ok {
				continue
			}
		}
		if limit > 0 && len(kept) == limit {
			truncated = true

			break
		}
		kept = append(kept, item)
	}

	out, err := json.Marshal(kept)

	return out, truncated, err
}
