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

package mcp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/suite"
)

type SchemaTestSuite struct {
	suite.Suite
}

func TestSchemaTestSuite(t *testing.T) {
	suite.Run(t, new(SchemaTestSuite))
}

// doc is a spec with a shared parameter and two schemas.
var doc = map[string]any{
	"components": map[string]any{
		"parameters": map[string]any{
			"Hostname": map[string]any{
				"name": "hostname", "in": "path", "required": true,
				"schema": map[string]any{"type": "string"},
			},
		},
		"schemas": map[string]any{
			"Body": map[string]any{
				"type": "object", "required": []any{"value"},
				"properties": map[string]any{"value": map[string]any{"type": "string"}},
			},
			"Loop": map[string]any{"$ref": "#/components/schemas/Loop"},
		},
	},
}

func (s *SchemaTestSuite) TestInputSchema() {
	tests := []struct {
		name         string
		op           map[string]any
		validateFunc func(in input, err error)
	}{
		{
			name: "when the parameters and the body are one object, with the examples",
			op: map[string]any{
				"parameters": []any{
					map[string]any{"$ref": "#/components/parameters/Hostname"},
					map[string]any{"name": "limit", "in": "query", "description": "How many"},
				},
				"requestBody": map[string]any{"content": map[string]any{
					"application/json": map[string]any{
						"schema": map[string]any{"$ref": "#/components/schemas/Body"},
					},
				}},
				"x-osapi-examples": []any{map[string]any{"input": map[string]any{"value": "1"}}},
			},
			validateFunc: func(in input, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"hostname"}, in.path)
				s.Equal([]string{"limit"}, in.query)
				s.True(in.body)
				s.Equal([]string{"hostname", "value"}, in.schema["required"])
				s.Equal(map[string]any{"description": "How many"},
					in.schema["properties"].(map[string]any)["limit"])
				s.Equal([]any{map[string]any{"value": "1"}}, in.schema["examples"])
			},
		},
		{
			name: "when an operation with no input is an empty object",
			op:   map[string]any{},
			validateFunc: func(in input, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]any{"type": "object", "properties": map[string]any{}}, in.schema)
			},
		},
		{
			name: "when a parameter in a header is refused",
			op: map[string]any{"parameters": []any{
				map[string]any{"name": "X-Token", "in": "header"},
			}},
			validateFunc: func(_ input, err error) {
				s.EqualError(
					err,
					"the parameter X-Token is in the header, which a tool cannot give",
				)
			},
		},
		{
			name: "when a parameter that refers to nothing is refused",
			op: map[string]any{"parameters": []any{
				map[string]any{"$ref": "#/components/parameters/Missing"},
			}},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "#/components/parameters/Missing is not in the spec")
			},
		},
		{
			name: "when a body that is not JSON is refused",
			op: map[string]any{"requestBody": map[string]any{"content": map[string]any{
				"multipart/form-data": map[string]any{},
			}}},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "the body is not JSON")
			},
		},
		{
			name: "when a body that refers to itself is refused",
			op: map[string]any{"requestBody": map[string]any{"content": map[string]any{
				"application/json": map[string]any{
					"schema": map[string]any{"$ref": "#/components/schemas/Loop"},
				},
			}}},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "#/components/schemas/Loop refers to itself")
			},
		},
		{
			name: "when a body that is not an object is refused",
			op: map[string]any{"requestBody": map[string]any{"content": map[string]any{
				"application/json": map[string]any{"schema": map[string]any{"type": "array"}},
			}}},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "the body is not an object")
			},
		},
		{
			name: "when a property of the body with the name of a parameter is refused",
			op: map[string]any{
				"parameters": []any{map[string]any{"name": "value", "in": "query"}},
				"requestBody": map[string]any{"content": map[string]any{
					"application/json": map[string]any{
						"schema": map[string]any{"$ref": "#/components/schemas/Body"},
					},
				}},
			},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "value is a parameter and a property of the body")
			},
		},
		{
			name: "when a schema that the SDK would refuse is refused",
			op: map[string]any{"parameters": []any{map[string]any{
				"name": "a", "in": "query", "schema": map[string]any{"x-mcp-header": "A"},
			}}},
			validateFunc: func(_ input, err error) {
				s.EqualError(err, "the input schema has an x-mcp-header annotation")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(inputSchema(doc, tc.op))
		})
	}
}

func (s *SchemaTestSuite) TestServable() {
	tests := []struct {
		name    string
		schema  map[string]any
		wantErr string
	}{
		{name: "when an object marshals", schema: map[string]any{"type": "object"}},
		{
			name:    "when a schema that does not marshal is refused",
			schema:  map[string]any{"maximum": math.Inf(1)},
			wantErr: "the input schema does not marshal: json: unsupported value: +Inf",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := servable(tc.schema)
			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.EqualError(err, tc.wantErr)
		})
	}
}

func (s *SchemaTestSuite) TestLookup() {
	tests := []struct {
		name    string
		ref     string
		want    any
		wantErr string
	}{
		{
			name: "when a ref names a schema",
			ref:  "#/components/schemas/Loop",
			want: map[string]any{"$ref": "#/components/schemas/Loop"},
		},
		{
			name:    "when a ref outside the spec is refused",
			ref:     "other.yaml#/Body",
			wantErr: "other.yaml#/Body is not a ref in the spec",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := lookup(doc, tc.ref)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *SchemaTestSuite) TestInline() {
	tests := []struct {
		name    string
		v       any
		want    any
		wantErr string
	}{
		{
			name: "when a list of refs is the schemas that they name, with no validate tags",
			v: []any{
				map[string]any{"$ref": "#/components/schemas/Body"},
				map[string]any{"type": "string", "x-oapi-codegen-extra-tags": map[string]any{}},
			},
			want: []any{
				map[string]any{
					"type": "object", "required": []any{"value"},
					"properties": map[string]any{"value": map[string]any{"type": "string"}},
				},
				map[string]any{"type": "string"},
			},
		},
		{
			name:    "when a ref in a list that names nothing is refused",
			v:       []any{map[string]any{"$ref": "#/components/schemas/Missing"}},
			wantErr: "#/components/schemas/Missing is not in the spec",
		},
		{
			name: "when a ref in a property that names nothing is refused",
			v: map[string]any{"properties": map[string]any{
				"a": map[string]any{"$ref": "#/components/schemas/Missing"},
			}},
			wantErr: "#/components/schemas/Missing is not in the spec",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := inline(doc, tc.v, 0)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
