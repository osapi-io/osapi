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
	"net/http"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/endpoint"
)

type EndpointPublicTestSuite struct {
	suite.Suite
}

type deps struct{}

type noteInput struct{}

type note struct {
	Name string `json:"name"`
}

func (s *EndpointPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a group is defined, it has the deps, the docs and each verb",
			validateFunc: func() {
				g := endpoint.Define("rtnote", "Notes",
					endpoint.Uses[deps](),
					endpoint.Doc[note]("A note."),
					endpoint.Get[noteInput, note]("get"),
					endpoint.Put[noteInput, note]("update"),
					endpoint.Post[noteInput, note]("create"),
					endpoint.Delete[noteInput, note]("delete"),
				)
				s.Equal(reflect.TypeFor[deps](), g.Deps)
				s.Equal("A note.", g.Docs[reflect.TypeFor[note]()])
				verbs := make([]string, 0, len(g.Methods))
				for _, m := range g.Methods {
					verbs = append(verbs, m.HTTPMethod())
				}
				s.Equal([]string{
					http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete,
				}, verbs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestEndpointPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EndpointPublicTestSuite))
}
