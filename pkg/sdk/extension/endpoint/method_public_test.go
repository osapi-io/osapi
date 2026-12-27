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
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/suite"

	internalendpoint "github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodPublicTestSuite struct {
	suite.Suite
}

type (
	page struct {
		After string `json:"after" query:"after" validate:"omitempty" doc:"Where the page starts."`
	}
	pageOut struct {
		Next  string `json:"next"   doc:"Where the next page starts."`
		JobID string `json:"job_id" doc:"The ID of the job."`
	}
)

// groups names each group of a test apart, because the registry of the
// groups keeps each one.
var groups int

// groupOf is the internal definition of a group of its own with m, and the
// spec of the group as JSON.
func groupOf(
	t *testing.T,
	m *endpoint.Method,
) (*internalendpoint.Group, string) {
	t.Helper()
	groups++
	g := endpoint.Register(endpoint.Define("pages"+strconv.Itoa(groups), "The pages of the fleet",
		endpoint.Area(types.AreaFleet),
		endpoint.Tag("pages", "Pages", "Read the pages."),
		endpoint.Uses[deps](),
		m,
	))
	def := internalendpoint.Lookup(g.Name())
	doc, err := internalendpoint.OpenAPI(def)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}

	return def, string(data)
}

func (s *MethodPublicTestSuite) TearDownTest() {
	unregisterAll()
}

func (s *MethodPublicTestSuite) TestMethod() {
	tests := []struct {
		name         string
		method       *endpoint.Method
		validateFunc func(def *internalendpoint.Group, spec string)
	}{
		{
			name: "when a method has a fixed segment, a key, an action and a Location",
			method: endpoint.Post[getInput, pageOut]("drain").
				Sub("agent").
				Key("name").
				Action("drain").
				Location("job_id"),
			validateFunc: func(def *internalendpoint.Group, spec string) {
				m := def.Methods[0]
				s.Equal("agent", m.SubPath())
				s.Equal([]string{"name"}, m.Keys())
				s.Equal([]string{"job_id"}, m.LocationFields())
				s.Contains(spec, "/drain")
			},
		},
		{
			name: "when a method answers a page at a time, and with its output on a 503",
			method: endpoint.Get[page, pageOut]("list").
				Pages("after", "next").
				Answers(http.StatusServiceUnavailable, "A check failed."),
			validateFunc: func(def *internalendpoint.Group, _ string) {
				after, next, ok := def.Methods[0].Paging()
				s.True(ok)
				s.Equal("after", after)
				s.Equal("next", next)
				s.Require().Len(def.Methods[0].Answering(), 1)
				s.Equal(http.StatusServiceUnavailable, def.Methods[0].Answering()[0].Code)
			},
		},
		{
			name:   "when a method has a permission of its own, the group gives it",
			method: endpoint.Get[getInput, note]("get").Permission(types.Permission("notes:audit")),
			validateFunc: func(def *internalendpoint.Group, _ string) {
				s.Equal(types.Permission("notes:audit"), def.Permission(def.Methods[0]))
			},
		},
		{
			name:   "when a method needs no auth, its spec has no security",
			method: endpoint.Get[getInput, note]("get").Public(),
			validateFunc: func(_ *internalendpoint.Group, spec string) {
				s.Contains(spec, `"security":[]`)
			},
		},
		{
			name: "when the command of a method has its own word, name, notes and words",
			method: endpoint.Get[getInput, note]("list").
				CommandSub("vault").
				Use("ls").
				Notes("--json has each field.").
				Says("draining"),
			validateFunc: func(def *internalendpoint.Group, _ string) {
				m := def.Methods[0]
				s.Equal("vault", m.SubPath())
				s.Equal("ls", m.CommandName())
				s.Equal("--json has each field.", m.PageNotes())
				s.Equal("draining", m.Saying())
			},
		},
		{
			name:   "when a method has no command, a program calls it",
			method: endpoint.Post[putInput, putResult]("join").NoCommand(),
			validateFunc: func(_ *internalendpoint.Group, spec string) {
				s.Contains(spec, `"`+internalendpoint.ProgramExtension+`":true`)
			},
		},
		{
			name: "when a write example reads back a failure, or no read shows it",
			method: endpoint.Post[putInput, putResult]("create").
				NoCheck("no command reads the create back").
				Example("--text a").
				CheckFails("client pages get", "--name a", "not found"),
			validateFunc: func(def *internalendpoint.Group, _ string) {
				m := def.Methods[0]
				s.Equal("no command reads the create back", m.Unchecked())
				s.Require().Len(m.Examples(), 1)
				s.Require().Len(m.Examples()[0].Checks, 1)
				s.Equal("not found", m.Examples()[0].Checks[0].Fails)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(groupOf(s.T(), tc.method))
		})
	}
}

func TestMethodPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodPublicTestSuite))
}
