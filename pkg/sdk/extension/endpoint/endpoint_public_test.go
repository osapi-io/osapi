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
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/suite"

	internalendpoint "github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type EndpointPublicTestSuite struct {
	suite.Suite
}

type (
	deps     struct{}
	getInput struct {
		Name string `json:"name" query:"name" validate:"required" doc:"The name of the note."`
	}
	note struct {
		Text string `json:"text" doc:"The text of the note."`
	}
	putInput struct {
		Text string `json:"text" validate:"required" doc:"The text of the note."`
	}
	putResult struct {
		Revision int `json:"revision" doc:"The new revision."`
	}
)

var (
	errOff      = errors.New("off")
	errMissing  = errors.New("missing")
	errChanged  = errors.New("changed")
	errRefused  = errors.New("refused")
	errNotValid = errors.New("not valid")
)

func get(
	_ context.Context,
	_ deps,
	in getInput,
) (note, error) {
	return note{Text: in.Name}, nil
}

func put(
	_ context.Context,
	_ deps,
	_ putInput,
) (putResult, error) {
	return putResult{Revision: 1}, nil
}

func deleteNote(
	_ context.Context,
	_ deps,
	_ getInput,
) (putResult, error) {
	return putResult{Revision: 2}, nil
}

func (s *EndpointPublicTestSuite) TearDownTest() {
	s.NoError(wiring.Take())
	unregisterAll()
}

// unregisterAll removes each group that a test registered, so that a second
// run of the tests, such as go test -count=2, registers each one again. The
// binary of the tests has no other group.
func unregisterAll() {
	for _, g := range internalendpoint.All() {
		internalendpoint.Unregister(g.Name)
	}
}

func (s *EndpointPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		validateFunc func(g *endpoint.Group, def *internalendpoint.Group)
	}{
		{
			name: "when each option and each method reach the definition",
			validateFunc: func(g *endpoint.Group, def *internalendpoint.Group) {
				s.Equal("notes", g.Name())
				s.Equal("The notes of the fleet", def.Doc)
				s.Equal(types.AreaFleet, def.Area)
				s.Equal("Notes API", def.Title)
				s.Equal("notebook", def.Resource)
				s.Equal(types.Permission("notebook:read"), def.Declared()[0].Permission)
				s.Equal("notes", def.Tag)
				s.Equal("Notes", def.TagDisplay)
				s.Equal("Read and write the notes.", def.TagDoc)
				s.Equal(reflect.TypeFor[deps](), def.Deps)
				s.Require().Len(def.Methods, 4)
				s.Equal(http.MethodPost, def.Methods[2].HTTPMethod())
				s.Equal(http.MethodDelete, def.Methods[3].HTTPMethod())

				read := def.Methods[0]
				s.Equal(http.MethodGet, read.HTTPMethod())
				s.Equal("GetNotes", read.OperationID(def))
				s.NotNil(read.Handler())
				s.Equal("Get the note", read.CommandShort())
				s.Equal("It prints the note.", read.CommandLong())
				s.Require().Len(read.Examples(), 1)
				s.Equal("--name a", read.Examples()[0].Flags)

				write := def.Methods[1]
				s.Equal(http.MethodPut, write.HTTPMethod())
				s.Equal(http.StatusCreated, write.SuccessStatus())
				s.Len(write.Refusals(), 1)
				s.Len(read.Refusals(), 1)

				doc, err := internalendpoint.OpenAPI(def)
				s.Require().NoError(err)
				var op *openapi3.Operation
				for _, item := range doc.Paths.Map() {
					if item.Put != nil {
						op = item.Put
					}
				}
				s.Require().NotNil(op)
				for _, code := range []string{"400", "403", "404", "409", "503"} {
					s.NotNil(op.Responses.Value(code))
				}
				var get *openapi3.Operation
				for _, item := range doc.Paths.Map() {
					if item.Get != nil {
						get = item.Get
					}
				}
				s.Require().NotNil(get)
				s.Equal("Get the note", get.Summary)
				s.Equal("Returns the note of the name.", get.Description)
				s.Equal("The note.", *get.Responses.Value("200").Value.Description)
				s.Equal(note{Text: "a"}, read.Examples()[0].Output)
				s.Require().Len(read.Examples()[0].Checks, 1)
				s.Equal("client notes get", read.Examples()[0].Checks[0].Command)
				admin := map[string]bool{}
				for _, d := range def.Declared() {
					admin[d.Where] = d.AdminOnly
				}
				s.Equal(map[string]bool{
					"notes get":    false,
					"notes update": true,
					"notes create": true,
					"notes delete": true,
				}, admin)
				s.Empty(internalendpoint.Validate(def))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			g := endpoint.Register(endpoint.Define("notes", "The notes of the fleet",
				endpoint.Area(types.AreaFleet),
				endpoint.Title("Notes API"),
				endpoint.Resource("notebook"),
				endpoint.Tag("notes", "Notes", "Read and write the notes."),
				endpoint.Uses[deps](),
				endpoint.Get[getInput, note]("get").
					Handle(get).
					ID("GetNotes").
					Describe("Get the note").
					Explain("Returns the note of the name.").
					Returns("The note.").
					Command("Get the note", "It prints the note.").
					Example("--name a").
					Prints(note{Text: "a"}).
					Check("client notes get", "--name a", "text", "a").
					Fails("no name", getInput{}).
					Errors(endpoint.NotFound(errMissing, "No note has the name.")),
				endpoint.Put[putInput, putResult]("update").
					Handle(put).
					ID("PutNotes").
					AdminOnly().
					Status(http.StatusCreated).
					Describe("Write the note").
					Returns("The new revision.").
					Fails("no text", putInput{}).
					Errors(
						endpoint.Invalid(errNotValid, "The note is not valid."),
						endpoint.Forbidden(errRefused, "The caller cannot write it."),
						endpoint.NotFound(errMissing, "No note has the name."),
						endpoint.Conflict(errChanged, "The note changed."),
						endpoint.Unavailable(errOff, "The notes are off."),
					),
				endpoint.Post[putInput, putResult]("create").
					Handle(put).
					ID("PostNotes").
					AdminOnly().
					Describe("Make the note").
					Returns("The new revision.").
					Fails("no text", putInput{}),
				endpoint.Delete[getInput, putResult]("delete").
					Handle(deleteNote).
					ID("DeleteNotes").
					AdminOnly().
					Describe("Delete the note").
					Returns("The new revision.").
					Fails("no name", getInput{}),
			))
			tc.validateFunc(g, internalendpoint.Lookup("notes"))
		})
	}
}

func (s *EndpointPublicTestSuite) TestRegister() {
	tests := []struct {
		name         string
		validateFunc func(err error)
	}{
		{
			name: "when a second group has the name, the error names the package of the test",
			validateFunc: func(err error) {
				s.ErrorContains(err,
					"registered by github.com/osapi-io/osapi/pkg/sdk/extension/endpoint_test")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			endpoint.Register(endpoint.Define("twice", "x"))
			endpoint.Register(endpoint.Define("twice", "x"))
			tc.validateFunc(wiring.Take())
		})
	}
}

func (s *EndpointPublicTestSuite) TestGroupDocs() {
	tests := []struct {
		name         string
		validateFunc func(def *internalendpoint.Group)
	}{
		{
			name: "when a group documents its command, a segment and a type",
			validateFunc: func(def *internalendpoint.Group) {
				s.Equal("Most commands read the pages.", def.CommandLong)
				s.Equal("The stale pages", def.SubDocs["stale"])
				s.Equal("A note of the fleet.", def.Docs[reflect.TypeFor[note]()])
				s.Equal(`{"a":1}`, def.Examples[reflect.TypeFor[note]()]["text"])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			g := endpoint.Register(endpoint.Define("pagesdocs", "The pages of the fleet",
				endpoint.Area(types.AreaFleet),
				endpoint.Tag("pages", "Pages", "Read the pages."),
				endpoint.Uses[deps](),
				endpoint.CommandLong("Most commands read the pages."),
				endpoint.SubDoc("stale", "The stale pages"),
				endpoint.Doc[note]("A note of the fleet."),
				endpoint.Example[note]("text", `{"a":1}`),
				endpoint.Get[getInput, note]("get").Sub("stale"),
			))
			tc.validateFunc(internalendpoint.Lookup(g.Name()))
		})
	}
}

func TestEndpointPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EndpointPublicTestSuite))
}
