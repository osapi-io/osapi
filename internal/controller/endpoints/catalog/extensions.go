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

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Endpoints is each endpoint group of an extension in groups, in their
// order, with the spec of each method. A group of an extension has a dot in
// its name, and a built-in group has none.
func Endpoints(
	groups []*endpoint.Group,
) []Endpoint {
	out := []Endpoint{}
	sources := extensions.Sources()
	for _, g := range groups {
		if !strings.Contains(g.Name, ".") {
			continue
		}
		e := Endpoint{
			Source:  sources[g.Name],
			Name:    g.Name,
			Title:   g.Title,
			Doc:     g.Doc,
			Area:    string(g.Area),
			Methods: []EndpointMethod{},
		}
		for _, m := range g.Methods {
			e.Methods = append(e.Methods, EndpointMethod{
				Name:       m.Name,
				Doc:        m.CommandShort(),
				Long:       m.CommandLong(),
				HTTPMethod: m.HTTPMethod(),
				Path:       g.Path(m),
				Operation:  OperationID(m.OperationID(g)),
				Permission: g.Permission(m),
				Fields:     endpointFields(m.In),
				Columns:    columns(m.Out),
			})
		}
		out = append(out, e)
	}

	return out
}

// endpointFields is the form of the input in of a method of an endpoint
// group: a field tagged in:"path" or in:"query" is in that place, each field
// of the struct tagged in:"body" is in the body, and so is each other field.
func endpointFields(
	in reflect.Type,
) []Field {
	out := []Field{}
	for _, f := range jsontag.Fields(in) {
		switch place := f.Tag.Get("in"); place {
		case string(types.FieldInPath), string(types.FieldInQuery):
			out = append(out, field(f, jsontag.Name(f), types.FieldIn(place)))
		case string(types.FieldInBody):
			for _, bf := range jsontag.Fields(f.Type) {
				out = append(out, field(bf, jsontag.Name(bf), types.FieldInBody))
			}
		default:
			out = append(out, field(f, jsontag.Name(f), types.FieldInBody))
		}
	}

	return out
}

// Collectors is each gohai extension of specs, in their order, with the
// fields of its fact.
func Collectors(
	specs []collectors.Spec,
) []Collector {
	out := make([]Collector, 0, len(specs))
	for _, spec := range specs {
		c := Collector{Name: spec.Name, Fields: make([]FactField, 0, len(spec.Fields))}
		for _, f := range spec.Fields {
			c.Fields = append(c.Fields, FactField{Name: f.Name, Type: f.Type, Doc: f.Doc})
		}
		out = append(out, c)
	}

	return out
}
