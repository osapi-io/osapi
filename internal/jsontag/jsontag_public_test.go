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

package jsontag_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/jsontag"
)

// fields has a field of each kind of json tag, and one that is not
// exported.
type fields struct {
	Named    string `json:"name"`
	WithOpts string `json:"size,omitempty"`
	OnlyOpts string `json:",omitempty"`
	Untagged string
	Left     string `json:"-"`
	Other    string `                      yaml:"other"`
	_        string
}

// dash is a field with the tag "-,", which encoding/json names "-". The
// row builds it, as staticcheck refuses the tag in a struct type.
var dash = reflect.StructField{Name: "Dash", Tag: `json:"-,"`}

// field is the field name of fields.
func field(
	name string,
) reflect.StructField {
	f, _ := reflect.TypeFor[fields]().FieldByName(name)

	return f
}

type JSONTagPublicTestSuite struct {
	suite.Suite
}

func TestJSONTagPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JSONTagPublicTestSuite))
}

func (s *JSONTagPublicTestSuite) TestName() {
	tests := []struct {
		name         string
		field        reflect.StructField
		validateFunc func(got string)
	}{
		{
			name:         "when the tag names the field, it is that name",
			field:        field("Named"),
			validateFunc: func(got string) { s.Equal("name", got) },
		},
		{
			name:         "when the tag has options, it is the name before them",
			field:        field("WithOpts"),
			validateFunc: func(got string) { s.Equal("size", got) },
		},
		{
			name:         "when the tag has only options, it is the Go name",
			field:        field("OnlyOpts"),
			validateFunc: func(got string) { s.Equal("OnlyOpts", got) },
		},
		{
			name:         "when the field has no json tag, it is the Go name",
			field:        field("Untagged"),
			validateFunc: func(got string) { s.Equal("Untagged", got) },
		},
		{
			name:         "when another tag is there, it is the Go name",
			field:        field("Other"),
			validateFunc: func(got string) { s.Equal("Other", got) },
		},
		{
			name:         "when JSON leaves the field out, it is empty",
			field:        field("Left"),
			validateFunc: func(got string) { s.Empty(got) },
		},
		{
			name:         "when the tag is -, with a comma, the field is named -, as encoding/json names it",
			field:        dash,
			validateFunc: func(got string) { s.Equal("-", got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(jsontag.Name(tc.field))
		})
	}
}

func (s *JSONTagPublicTestSuite) TestFields() {
	names := func(fs []reflect.StructField) []string {
		out := make([]string, 0, len(fs))
		for _, f := range fs {
			out = append(out, f.Name)
		}

		return out
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the type is a struct, the fields are each exported one that JSON reads",
			validateFunc: func() {
				s.Equal(
					[]string{"Named", "WithOpts", "OnlyOpts", "Untagged", "Other"},
					names(jsontag.Fields(reflect.TypeFor[fields]())),
				)
			},
		},
		{
			name: "when the type is not a struct, it has no field",
			validateFunc: func() {
				s.Empty(jsontag.Fields(reflect.TypeFor[string]()))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *JSONTagPublicTestSuite) TestTagged() {
	tests := []struct {
		name         string
		field        reflect.StructField
		validateFunc func(got string)
	}{
		{
			name:         "when the tag names the field, it is that name",
			field:        field("Named"),
			validateFunc: func(got string) { s.Equal("name", got) },
		},
		{
			name:         "when the tag has options, it is the name before them",
			field:        field("WithOpts"),
			validateFunc: func(got string) { s.Equal("size", got) },
		},
		{
			name:         "when the tag has only options, it is empty",
			field:        field("OnlyOpts"),
			validateFunc: func(got string) { s.Empty(got) },
		},
		{
			name:         "when the field has no json tag, it is empty",
			field:        field("Untagged"),
			validateFunc: func(got string) { s.Empty(got) },
		},
		{
			name:         "when JSON leaves the field out, it is empty",
			field:        field("Left"),
			validateFunc: func(got string) { s.Empty(got) },
		},
		{
			name:         "when the tag is -, with a comma, the field is named -, as encoding/json names it",
			field:        dash,
			validateFunc: func(got string) { s.Equal("-", got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(jsontag.Tagged(tc.field))
		})
	}
}

func (s *JSONTagPublicTestSuite) TestHasOption() {
	tests := []struct {
		name         string
		field        reflect.StructField
		opt          string
		validateFunc func(got bool)
	}{
		{
			name:         "when the tag has the option after its name, it is true",
			field:        field("WithOpts"),
			opt:          "omitempty",
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name:         "when the tag has only options, it is true",
			field:        field("OnlyOpts"),
			opt:          "omitempty",
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name:         "when the tag has a different option, it is false",
			field:        field("WithOpts"),
			opt:          "omitzero",
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "when the tag has no options, it is false",
			field:        field("Named"),
			opt:          "omitempty",
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "when the name is the option, it is false",
			field:        reflect.StructField{Name: "N", Tag: `json:"omitempty"`},
			opt:          "omitempty",
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "when the field has no json tag, it is false",
			field:        field("Untagged"),
			opt:          "omitempty",
			validateFunc: func(got bool) { s.False(got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(jsontag.HasOption(tc.field, tc.opt))
		})
	}
}
