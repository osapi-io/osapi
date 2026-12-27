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

// Package jsontag reads the json tag of a struct field: the name that
// encoding/json gives the field. Each package that names a field as JSON
// does, such as a schema, a route or a flag, reads it here, so the names
// agree.
package jsontag

import (
	"reflect"
	"slices"
	"strings"
)

// Name is the name of f in JSON: the name of its json tag, or its Go name
// when the tag gives no name. It is "" for a field that JSON leaves out,
// with the tag "-". The tag "-," names the field "-", as encoding/json
// reads it.
func Name(
	f reflect.StructField,
) string {
	name, out := tagName(f)
	if out || name != "" {
		return name
	}

	return f.Name
}

// Fields are the fields of t that JSON reads: each exported one with no
// json:"-". A type that is not a struct has none. A schema, a route and a
// command each read the fields of an input here.
func Fields(
	t reflect.Type,
) []reflect.StructField {
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []reflect.StructField
	for f := range t.Fields() {
		if f.IsExported() && Name(f) != "" {
			out = append(out, f)
		}
	}

	return out
}

// Tagged is the name that the json tag of f gives, or "" when the tag gives
// no name or JSON leaves the field out.
func Tagged(
	f reflect.StructField,
) string {
	name, _ := tagName(f)

	return name
}

// HasOption is whether the json tag of f has the option opt after its
// name, such as omitempty or omitzero.
func HasOption(
	f reflect.StructField,
	opt string,
) bool {
	_, opts, _ := strings.Cut(f.Tag.Get("json"), ",")

	return slices.Contains(strings.Split(opts, ","), opt)
}

// tagName is the part of the json tag of f before its first comma, and
// whether JSON leaves the field out, with the tag "-". Then the name is "".
func tagName(
	f reflect.StructField,
) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", true
	}
	name, _, _ := strings.Cut(tag, ",")

	return name, false
}
