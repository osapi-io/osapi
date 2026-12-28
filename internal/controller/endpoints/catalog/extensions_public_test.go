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

package catalog_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoints/catalog"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ExtensionsPublicTestSuite struct {
	suite.Suite
}

type greetInput struct {
	Name string    `json:"name" in:"path"  validate:"required" doc:"Who to greet."`
	Loud bool      `json:"loud" in:"query"                     doc:"Shout the greeting."`
	Body greetBody `json:"body" in:"body"`
}

type greetBody struct {
	Text string `json:"text" validate:"required" doc:"The words."`
}

type greetOutput struct {
	Greeting string `json:"greeting" doc:"The greeting."`
}

type listInput struct {
	Limit int `json:"limit" doc:"The most rows."`
}

// greet is an endpoint group of an extension, with a read and a write.
func greet() *endpoint.Group {
	return endpoint.Define("acme.greet", "The greetings.",
		endpoint.Area(types.AreaNode),
		endpoint.Title("Greet API"),
		endpoint.Get[listInput, greetOutput]("list").
			Describe("List the greetings").
			Explain("Each greeting that the host keeps."),
		endpoint.Post[greetInput, greetOutput]("send").Key("name").
			Describe("Send a greeting"),
	)
}

// TestEndpoints: the catalog has each group of an extension with the spec
// of each method, and no built-in group.
func (s *ExtensionsPublicTestSuite) TestEndpoints() {
	greeting := []catalog.Column{{
		Name: "greeting", Label: "Greeting", Doc: "The greeting.", Kind: "value",
	}}
	tests := []struct {
		name   string
		groups []*endpoint.Group
		// register puts the groups in the registry, which the source reads.
		register     bool
		validateFunc func(got []catalog.Endpoint)
	}{
		{
			name:   "when a group is of an extension it has its methods",
			groups: []*endpoint.Group{greet()},
			validateFunc: func(got []catalog.Endpoint) {
				s.Equal([]catalog.Endpoint{{
					Name:  "acme.greet",
					Title: "Greet API",
					Doc:   "The greetings.",
					Area:  "node",
					Methods: []catalog.EndpointMethod{
						{
							Name:       "list",
							Doc:        "List the greetings",
							Long:       "Each greeting that the host keeps.",
							HTTPMethod: "GET",
							Path:       "/api/acme.greet",
							Operation:  "GetAcmeGreetList",
							Permission: "acme.greet:read",
							Fields: []catalog.Field{{
								Name: "limit", In: types.FieldInBody,
								Kind: types.FieldNumber, Doc: "The most rows.",
							}},
							Columns: greeting,
						},
						{
							Name:       "send",
							Doc:        "Send a greeting",
							HTTPMethod: "POST",
							Path:       "/api/acme.greet/{name}",
							Operation:  "PostAcmeGreetSend",
							Permission: "acme.greet:write",
							Fields: []catalog.Field{
								{
									Name: "name", In: types.FieldInPath, Kind: types.FieldString,
									Required: true, Doc: "Who to greet.",
								},
								{
									Name: "loud", In: types.FieldInQuery, Kind: types.FieldBool,
									Doc: "Shout the greeting.",
								},
								{
									Name: "text", In: types.FieldInBody, Kind: types.FieldString,
									Required: true, Doc: "The words.",
								},
							},
							Columns: greeting,
						},
					},
				}}, got)
			},
		},
		{
			name:     "when a group is registered it has its vendor and module@version",
			groups:   []*endpoint.Group{greet()},
			register: true,
			validateFunc: func(got []catalog.Endpoint) {
				s.Require().Len(got, 1)
				s.Equal("acme github.com/osapi-io/osapi@(devel)", got[0].Source)
			},
		},
		{
			name:   "when a group has no title its name is the title",
			groups: []*endpoint.Group{endpoint.Define("acme.quiet", "Nothing to say.")},
			validateFunc: func(got []catalog.Endpoint) {
				s.Require().Len(got, 1)
				s.Equal("acme.quiet", got[0].Title)
				s.Equal([]catalog.EndpointMethod{}, got[0].Methods)
			},
		},
		{
			name:   "when a group is built in it is not listed",
			groups: []*endpoint.Group{endpoint.Define("greet", "A built-in group.")},
			validateFunc: func(got []catalog.Endpoint) {
				s.Equal([]catalog.Endpoint{}, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			for _, g := range tt.groups {
				if tt.register {
					endpoint.Register(g)
					defer endpoint.Unregister(g.Name)
				}
			}
			tt.validateFunc(catalog.Endpoints(tt.groups))
		})
	}
}

// TestCollectors: the catalog has each gohai extension with the fields of
// its fact, as gohai extension get gives them.
func (s *ExtensionsPublicTestSuite) TestCollectors() {
	tests := []struct {
		name         string
		specs        []collectors.Spec
		validateFunc func(got []catalog.Collector)
	}{
		{
			name: "when an extension has fields each has its type and its doc",
			specs: []collectors.Spec{{
				Name: "acme.raid",
				Fields: []collectors.Field{
					{Name: "disks", Type: "int", Doc: "The disks."},
					{Name: "levels", Type: "[]string"},
				},
			}},
			validateFunc: func(got []catalog.Collector) {
				s.Equal([]catalog.Collector{{
					Name: "acme.raid",
					Fields: []catalog.FactField{
						{Name: "disks", Type: "int", Doc: "The disks."},
						{Name: "levels", Type: "[]string"},
					},
				}}, got)
			},
		},
		{
			name:  "when an extension has no field it has an empty list",
			specs: []collectors.Spec{{Name: "acme.tape"}},
			validateFunc: func(got []catalog.Collector) {
				s.Equal(
					[]catalog.Collector{{Name: "acme.tape", Fields: []catalog.FactField{}}},
					got,
				)
			},
		},
		{
			name: "when the binary has no extension the list is empty",
			validateFunc: func(got []catalog.Collector) {
				s.Equal([]catalog.Collector{}, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(catalog.Collectors(tt.specs))
		})
	}
}

func TestExtensionsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionsPublicTestSuite))
}
