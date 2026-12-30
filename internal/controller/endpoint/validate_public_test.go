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

package endpoint_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/secret"
)

// ValidatePublicTestSuite covers what the DSL audit added to the endpoint
// layer (osapi #974, #977, #982): the optional rule, secret in the spec,
// and dive on the items of a list.
type ValidatePublicTestSuite struct {
	suite.Suite
}

func (s *ValidatePublicTestSuite) TestSentEmpty() {
	type body struct {
		Note   string          `json:"note"           validate:"max=9,omitempty"`
		Kept   string          `json:"kept,omitempty" validate:"omitempty"`
		Zero   struct{ N int } `json:"zero,omitzero"  validate:"omitempty"`
		Need   string          `json:"need"           validate:"required"`
		Hidden string          `json:"-"              validate:"omitempty"`
		NoName string          `                      validate:"omitempty"`
	}
	fs := make([]reflect.StructField, 0, 6)
	for f := range reflect.TypeFor[body]().Fields() {
		fs = append(fs, f)
	}
	s.Equal(
		[]string{"note"},
		endpoint.SentEmpty(fs),
		"omitempty anywhere in validate, omitzero is omitempty, and no json name is not a body field",
	)

	g := endpoint.Define("node", "The nodes",
		endpoint.SubDoc("one", "One node"),
		endpoint.Post[pointerBodyIn, Node]("reject").Sub("one"))
	problems := endpoint.Validate(g)
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, p.Message)
	}
	s.Contains(msgs, "optional body field reason is sent as its zero value when it is empty.")
}

type pointerBodyIn struct {
	ID   string         `json:"id" in:"path" validate:"required"`
	Body *sentEmptyBody `          in:"body" validate:"required"`
}

type secretIn struct {
	Password secret.Value            `json:"password" validate:"required"`
	Env      map[string]secret.Value `json:"env"      validate:"omitempty"`
	Vars     map[string]secret.Value `json:"vars"`
	Tags     []string                `json:"tags"     validate:"omitempty,max=3,dive,max=9"`
	Free     map[string]any          `json:"free"     validate:"omitempty,dive,required"`
	Keyed    map[string]string       `json:"keyed"    validate:"omitempty,dive,keys,max=9,endkeys,max=8"`
}

func (s *ValidatePublicTestSuite) TestSecretAndDiveInTheSpec() {
	doc, err := endpoint.OpenAPI(
		endpoint.Define("node", "The nodes", endpoint.Post[secretIn, Node]("create")))
	s.Require().NoError(err)
	var body map[string]any
	for _, path := range doc.Paths.Map() {
		schema := path.Post.RequestBody.Value.Content["application/json"].Schema.Value
		pw := schema.Properties["password"].Value
		s.True(pw.WriteOnly, "a secret is write-only")
		s.Equal("password", pw.Format)
		s.Equal(true, pw.Extensions[endpoint.SecretExtension])
		s.Equal(secret.Takes, pw.Description, "its description says what it takes")
		env := schema.Properties["env"].Value
		s.True(env.WriteOnly, "a map of secrets is write-only")
		s.Equal("password", env.AdditionalProperties.Schema.Value.Format, "each value is a secret")
		s.Equal(true, schema.Properties["vars"].Value.Extensions[endpoint.SecretExtension],
			"a field with no validate tag is marked too")
		tags := schema.Properties["tags"].Value
		s.Equal(uint64(3), *tags.MaxItems, "max before dive is the list's")
		s.Equal(uint64(9), *tags.Items.Value.MaxLength, "max after dive is each item's")
		s.Nil(schema.Properties["free"].Value.AdditionalProperties.Schema)
		s.Nil(schema.Properties["keyed"].Value.PropertyNames)
		values := schema.Properties["keyed"].Value.AdditionalProperties.Schema.Value
		s.Require().NotNil(values.MaxLength)
		s.Equal(uint64(8), *values.MaxLength)
		body = map[string]any{"ok": true}
	}
	s.NotNil(body)
}

func (s *ValidatePublicTestSuite) TestSecretFields() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the secret fields are the fields of a secret.Value and the maps of them",
			validateFunc: func() {
				defer endpoint.Unregister("zzsecretfields")
				endpoint.Register(endpoint.Define("zzsecretfields", "Secret fields",
					endpoint.Post[secretIn, Node]("create")))
				got := endpoint.SecretFields()
				s.True(got["password"], "a secret.Value field")
				s.True(got["env"], "a map of them")
				s.False(got["tags"], "a field of another type")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestValidatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatePublicTestSuite))
}
