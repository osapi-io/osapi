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
	"errors"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

type xInput struct {
	Name string `json:"name" in:"query"`
}

// group is a group of one read, as an extension could serve.
var group = endpoint.Define("x", "X", endpoint.Get[xInput, struct{}]("get"))

type ToolsTestSuite struct {
	suite.Suite
}

func TestToolsTestSuite(t *testing.T) {
	suite.Run(t, new(ToolsTestSuite))
}

func (s *ToolsTestSuite) TearDownSubTest() {
	openAPI = endpoint.OpenAPI
	marshal = defaultMarshal
}

func (s *ToolsTestSuite) TestToolsOf() {
	b := &behavior.Behavior{Name: "x"}
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(tools []*Tool, errs []error)
	}{
		{
			name: "when the spec of the group does not build",
			setup: func() {
				openAPI = func(*endpoint.Group) (*openapi3.T, error) { return nil, errors.New("no spec") }
			},
			validateFunc: func(tools []*Tool, errs []error) {
				s.Empty(tools)
				s.EqualError(errors.Join(errs...), "x: no spec")
			},
		},
		{
			name:  "when the spec does not marshal",
			setup: func() { marshal = func(any) ([]byte, error) { return nil, errors.New("no json") } },
			validateFunc: func(tools []*Tool, errs []error) {
				s.Empty(tools)
				s.EqualError(errors.Join(errs...), "x: no json")
			},
		},
		{
			name:  "when the JSON of the spec is not an object",
			setup: func() { marshal = func(any) ([]byte, error) { return []byte(`[]`), nil } },
			validateFunc: func(tools []*Tool, errs []error) {
				s.Empty(tools)
				s.ErrorContains(errors.Join(errs...), "x: json: cannot unmarshal array")
			},
		},
		{
			name: "when an operation that is not a tool is an error and the others are tools",
			setup: func() {
				marshal = func(any) ([]byte, error) {
					return []byte(`{"paths":{"/api/x":{"parameters":[],` +
						`"get":{"operationId":"GetX","x-osapi-method":"get"},` +
						`"put":{"operationId":"PutX","x-osapi-method":"put"},` +
						`"post":{"operationId":"PostX","requestBody":{"content":{"text/plain":{}}}}}}}`), nil
				}
			},
			validateFunc: func(tools []*Tool, errs []error) {
				s.Require().Len(tools, 1)
				s.Equal("GetX", tools[0].Tool.Name)
				s.Equal("x:read", string(tools[0].Permission))
				s.Nil(tools[0].Tool.Annotations)
				s.ElementsMatch([]string{
					`POST /api/x: PostX: the body is not JSON`,
					`PUT /api/x: PutX: the group x has no method "put"`,
				}, messages(errs))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(toolsOf(b, group))
		})
	}
}

// messages are the texts of errs.
func messages(
	errs []error,
) []string {
	out := make([]string, 0, len(errs))
	for _, err := range errs {
		out = append(out, err.Error())
	}

	return out
}
