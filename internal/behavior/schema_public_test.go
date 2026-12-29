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

package behavior_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// onOff is a switch, a closed set for the enum rule.
type onOff string

func (onOff) Values() []onOff { return []onOff{"on", "off"} }

func (v onOff) Valid() bool { return v == "on" || v == "off" }

type SchemaPublicTestSuite struct {
	suite.Suite
}

type nested struct {
	Name string `json:"name" doc:"test"`
}

type everything struct {
	Plain     string            `doc:"no json tag"`
	Named     string            `doc:"test"        json:"named,omitempty"`
	Commaonly string            `doc:"test"        json:",omitempty"`
	Skipped   string            `                  json:"-"`
	unexport  string            //nolint:unused
	Flag      bool              `doc:"test"        json:"flag"`
	Count     int               `doc:"test"        json:"count"           validate:"min=1,max=10"`
	Ratio     float64           `doc:"test"        json:"ratio"           validate:"min=0.5"`
	Size      uint8             `doc:"test"        json:"size"`
	Tags      []string          `doc:"test"        json:"tags"            validate:"min=1,max=3"`
	Exact     string            `doc:"test"        json:"exact"           validate:"len=4"`
	Mode      onOff             `doc:"test"        json:"mode"            validate:"required,enum"`
	Addr      string            `doc:"test"        json:"addr"            validate:"omitempty,ip"`
	Custom    string            `doc:"test"        json:"custom"          validate:"test_custom"`
	Port      string            `doc:"A port"      json:"port"            validate:"port_mapping"`
	Formatted string            `doc:"test"        json:"formatted"       validate:"test_format"`
	Labels    map[string]string `doc:"test"        json:"labels"`
	Child     *nested           `doc:"test"        json:"child"`
	Items     [2]nested         `doc:"test"        json:"items"           validate:"dive"`
	Pass      secret.Value      `doc:"test"        json:"pass"`
	Dir       string            `doc:"test"        json:"dir"             validate:"startswith=/etc"`
	Keys      map[string]any    `doc:"test"        json:"keys"`
}

type badKind struct {
	C chan int `json:"c" doc:"test"`
}

type badSlice struct {
	C []chan int `json:"c" doc:"test"`
}

type badMap struct {
	C map[string]chan int `json:"c" doc:"test"`
}

type badTag struct {
	X string `json:"x" validate:"not_registered" doc:"test"`
}

type badBound struct {
	X string `json:"x" validate:"min=lots" doc:"test"`
}

func (s *SchemaPublicTestSuite) SetupSuite() {
	rule.Register("test_custom", rule.Pattern(`^x+$`))
	rule.Register("test_format", rule.Format("hostname"))
}

// treeNode holds itself, as a step's steps are steps.
type treeNode struct {
	Name     string     `json:"name"`
	Children []treeNode `json:"children"`
	Parent   *treeNode  `json:"parent"`
}

// diveIn has a dive into the keys of a map, which have no items in the spec.
type diveIn struct {
	Vars map[[2]string]string `json:"vars" validate:"dive,keys,dive,max=3,endkeys" doc:"test"`
}

// valued has rules on the values of a map.
type valued struct {
	Vars map[string]string `json:"vars" validate:"omitempty,dive,max=9,test_custom" doc:"test"`
}

// keyed has rules on the keys of a map.
type keyed struct {
	Vars map[string]string `json:"vars" validate:"omitempty,dive,keys,max=9,test_custom,endkeys" doc:"test"`
}

func (s *SchemaPublicTestSuite) TestSchemaFor() {
	tests := []struct {
		name         string
		t            reflect.Type
		wantErr      string
		validateFunc func(*behavior.Schema)
	}{
		{
			name: "when the rules after dive have no items, they constrain nothing",
			t:    reflect.TypeFor[diveIn](),
			validateFunc: func(sch *behavior.Schema) {
				s.Nil(sch.Properties["vars"].PropertyNames.MaxLength)
			},
		},
		{
			name: "when a map has rules after dive, they are its additionalProperties",
			t:    reflect.TypeFor[valued](),
			validateFunc: func(sch *behavior.Schema) {
				values := sch.Properties["vars"].AdditionalProperties
				s.Require().NotNil(values.MaxLength)
				s.Equal(9, *values.MaxLength)
				s.Equal(`^x+$`, values.Pattern)
				s.Nil(sch.Properties["vars"].MaxLength)
			},
		},
		{
			name: "when a map has rules between keys and endkeys, they are its propertyNames",
			t:    reflect.TypeFor[keyed](),
			validateFunc: func(sch *behavior.Schema) {
				keys := sch.Properties["vars"].PropertyNames
				s.Require().NotNil(keys)
				s.Equal("string", keys.Type)
				s.Equal(9, *keys.MaxLength)
				s.Equal(`^x+$`, keys.Pattern)
				s.Empty(sch.Properties["vars"].AdditionalProperties.Pattern)
			},
		},
		{
			name: "when every supported kind and tag is used",
			t:    reflect.TypeFor[*everything](),
			validateFunc: func(sch *behavior.Schema) {
				assert.Equal(s.T(), "object", sch.Type)
				assert.Equal(s.T(), []string{
					"Plain", "named", "Commaonly", "flag", "count", "ratio", "size", "tags",
					"exact", "mode", "addr", "custom", "port", "formatted", "labels", "child",
					"items", "pass", "dir", "keys",
				}, sch.Order)
				assert.Equal(s.T(), []string{"mode"}, sch.Required)

				p := sch.Properties
				assert.Equal(s.T(), "no json tag", p["Plain"].Description)
				assert.Equal(s.T(), "boolean", p["flag"].Type)
				assert.Equal(s.T(), "integer", p["count"].Type)
				assert.Equal(s.T(), 1.0, *p["count"].Minimum)
				assert.Equal(s.T(), 10.0, *p["count"].Maximum)
				assert.Equal(s.T(), "number", p["ratio"].Type)
				assert.Equal(s.T(), 0.5, *p["ratio"].Minimum)
				assert.Nil(s.T(), p["ratio"].Maximum)
				assert.Equal(s.T(), "integer", p["size"].Type)
				assert.Equal(s.T(), "array", p["tags"].Type)
				assert.Equal(s.T(), 1, *p["tags"].MinItems)
				assert.Equal(s.T(), 3, *p["tags"].MaxItems)
				assert.Equal(s.T(), 4, *p["exact"].MinLength)
				assert.Equal(s.T(), 4, *p["exact"].MaxLength)
				assert.Equal(s.T(), []string{"on", "off"}, p["mode"].Enum)
				assert.Equal(s.T(), "ip", p["addr"].Format)
				assert.Equal(s.T(), `^x+$`, p["custom"].Pattern)
				assert.Equal(s.T(), "A port. Each port is from 1 to 65535.", p["port"].Description)
				assert.Equal(s.T(), "hostname", p["formatted"].Format)
				assert.Equal(s.T(), "password", p["pass"].Format)
				assert.True(s.T(), p["pass"].WriteOnly)
				assert.False(s.T(), p["formatted"].WriteOnly)
				assert.Equal(s.T(), `^/etc`, p["dir"].Pattern)
				assert.Equal(s.T(), "string", p["labels"].AdditionalProperties.Type)
				assert.Equal(s.T(), "object", p["keys"].Type)
				assert.Equal(s.T(), &behavior.Schema{}, p["keys"].AdditionalProperties)
				assert.Equal(s.T(), "object", p["child"].Type)
				assert.Equal(s.T(), "string", p["items"].Items.Properties["name"].Type)
				assert.NotContains(s.T(), p, "Skipped")
				assert.NotContains(s.T(), p, "unexport")
			},
		},
		{
			name: "when a struct holds itself",
			t:    reflect.TypeFor[treeNode](),
			validateFunc: func(sch *behavior.Schema) {
				kids := sch.Properties["children"]
				assert.Equal(s.T(), "array", kids.Type)
				assert.Equal(s.T(), "object", kids.Items.Type)
				assert.Equal(s.T(), "a treeNode, as above", kids.Items.Description)
				assert.Nil(s.T(), kids.Items.Properties)
				assert.Equal(s.T(), "a treeNode, as above", sch.Properties["parent"].Description)
			},
		},
		{
			name:    "when a field has no schema",
			t:       reflect.TypeFor[badKind](),
			wantErr: "kind chan",
		},
		{
			name:    "when a slice element has no schema",
			t:       reflect.TypeFor[badSlice](),
			wantErr: "kind chan",
		},
		{
			name:    "when a map value has no schema",
			t:       reflect.TypeFor[badMap](),
			wantErr: "kind chan",
		},
		{
			name:    "when a tag is not registered",
			t:       reflect.TypeFor[badTag](),
			wantErr: "not_registered",
		},
		{
			name:    "when a bound is not a number",
			t:       reflect.TypeFor[badBound](),
			wantErr: "not a number",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sch, err := behavior.SchemaFor(tc.t)
			if tc.wantErr != "" {
				s.Require().Error(err)
				assert.Contains(s.T(), err.Error(), tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(sch)
		})
	}
}

func (s *SchemaPublicTestSuite) TestRequired() {
	type in struct {
		Name  string `validate:"required,max=8"`
		Size  int    `validate:"omitempty,min=1"`
		Label string `validate:"required_if=Size 1"`
		Plain string
	}
	tests := []struct {
		name  string
		field string
		want  bool
	}{
		{name: "when the tag has the rule required", field: "Name", want: true},
		{name: "when the tag has other rules", field: "Size"},
		{name: "when the tag has a rule that starts with required", field: "Label"},
		{name: "when the field has no validate tag", field: "Plain"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			f, ok := reflect.TypeFor[in]().FieldByName(tc.field)
			s.Require().True(ok)
			s.Equal(tc.want, behavior.Required(f))
		})
	}
}

func TestSchemaPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SchemaPublicTestSuite))
}

type shapeIn struct {
	Key   string `json:"key"   validate:"required"`
	Value string `json:"value" validate:"omitempty"`
	Skip  string `json:"-"`
}

type emptyIn struct{}

type spanTree struct {
	Name     string     `json:"name"`
	Children []spanTree `json:"children,omitempty"`
}

func (s *SchemaPublicTestSuite) TestShape() {
	schemaOf := func(t reflect.Type) *behavior.Schema {
		sch, err := behavior.SchemaFor(t)
		s.Require().NoError(err)

		return sch
	}
	tests := []struct {
		name   string
		t      reflect.Type
		schema func(reflect.Type) *behavior.Schema
		input  bool
		want   string
	}{
		{
			name:   "an input marks its required fields",
			t:      reflect.TypeFor[shapeIn](),
			schema: schemaOf,
			input:  true,
			want:   "shapeIn { key*, value }",
		},
		{
			name:   "an output marks no field required",
			t:      reflect.TypeFor[shapeIn](),
			schema: schemaOf,
			want:   "shapeIn { key, value }",
		},
		{
			name:   "a slice is its item type with []",
			t:      reflect.TypeFor[[]shapeIn](),
			schema: schemaOf,
			want:   "[]shapeIn { key, value }",
		},
		{
			name:   "a type with no field is its name",
			t:      reflect.TypeFor[emptyIn](),
			schema: func(reflect.Type) *behavior.Schema { return &behavior.Schema{} },
			input:  true,
			want:   "emptyIn",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Shape(tc.t, tc.schema(tc.t), tc.input))
		})
	}
}

func (s *SchemaPublicTestSuite) TestFieldShape() {
	tests := []struct {
		name  string
		t     reflect.Type
		input bool
		want  string
	}{
		{
			name:  "a field with no json name, or json \"-\", or unexported, is left out",
			t:     reflect.TypeFor[shapeIn](),
			input: true,
			want:  "shapeIn { key*, value }",
		},
		{
			name: "a type that holds itself has a shape",
			t:    reflect.TypeFor[spanTree](),
			want: "spanTree { name, children }",
		},
		{
			name: "a slice of a type that holds itself has a shape",
			t:    reflect.TypeFor[[]spanTree](),
			want: "[]spanTree { name, children }",
		},
		{
			name:  "a type that is not a struct is its name",
			t:     reflect.TypeFor[string](),
			input: true,
			want:  "string",
		},
		{
			name:  "a struct with no exported field has no shape",
			t:     reflect.TypeFor[struct{ quiet int }](),
			input: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.FieldShape(tc.t, tc.input))
		})
	}
}
