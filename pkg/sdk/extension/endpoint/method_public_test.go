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
	"errors"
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

	// seq names each group of a test apart, because the registry of the
	// groups keeps each one.
	seq int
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

// methodOf is the internal method of m, in a group of its own, and the
// spec of the group as JSON.
func (s *MethodPublicTestSuite) methodOf(
	m *endpoint.Method,
	opts ...endpoint.Option,
) (*internalendpoint.Method, string) {
	s.seq++
	g := endpoint.Define("pages"+strconv.Itoa(s.seq), "The pages of the fleet",
		append([]endpoint.Option{
			endpoint.Area(types.AreaFleet),
			endpoint.Tag("pages", "Pages", "Read the pages."),
			endpoint.Uses[deps](),
			m,
		}, opts...)...)
	endpoint.Register(g)
	def := internalendpoint.Lookup(g.Name())
	doc, err := internalendpoint.OpenAPI(def)
	s.Require().NoError(err)
	data, err := json.Marshal(doc)
	s.Require().NoError(err)

	return def.Methods[0], string(data)
}

func (s *MethodPublicTestSuite) TestMethod() {
	tests := []struct {
		name         string
		method       *endpoint.Method
		validateFunc func(m *internalendpoint.Method, spec string)
	}{
		{
			name: "when a method has a fixed segment, a key, an action and a Location",
			method: endpoint.Post[getInput, pageOut]("drain").
				Sub("agent").
				Key("name").
				Action("drain").
				Location("job_id"),
			validateFunc: func(m *internalendpoint.Method, spec string) {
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
			validateFunc: func(m *internalendpoint.Method, _ string) {
				after, next, ok := m.Paging()
				s.True(ok)
				s.Equal("after", after)
				s.Equal("next", next)
				s.Require().Len(m.Answering(), 1)
				s.Equal(http.StatusServiceUnavailable, m.Answering()[0].Code)
			},
		},
		{
			name: "when a method has a permission of its own, and one that needs no auth",
			method: endpoint.Get[getInput, note]("get").
				Permission(types.Permission("notes:audit")).
				Public(),
			validateFunc: func(_ *internalendpoint.Method, spec string) {
				s.Contains(spec, `"security":[]`)
			},
		},
		{
			name: "when the command of a method has its own name, notes and words",
			method: endpoint.Get[getInput, note]("list").
				CommandSub("vault").
				Use("ls").
				Notes("--json has each field.").
				Says("draining"),
			validateFunc: func(m *internalendpoint.Method, _ string) {
				s.Equal("ls", m.CommandName())
				s.Equal("--json has each field.", m.PageNotes())
				s.Equal("draining", m.Saying())
			},
		},
		{
			name: "when a write has no command, and its examples no read back",
			method: endpoint.Post[putInput, putResult]("join").
				NoCommand().
				NoCheck("no command reads the join back").
				Example("--text a").
				CheckFails("client pages get", "--name a", "not found"),
			validateFunc: func(m *internalendpoint.Method, _ string) {
				s.Equal("no command reads the join back", m.Unchecked())
				s.Require().Len(m.Examples(), 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(s.methodOf(tc.method))
		})
	}
}

func (s *MethodPublicTestSuite) TestErrors() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a handler names what failed, errors.Is matches the sentinel",
			validateFunc: func() {
				err := endpoint.Errorf(errMissing, "no note %q", "a")
				s.ErrorIs(err, errMissing)
				s.EqualError(err, `no note "a"`)
			},
		},
		{
			name: "when the controller fails, the answer has the message, not the cause",
			validateFunc: func() {
				err := endpoint.Internal("read the notes", errors.New("nats down"))
				s.Equal(
					internalendpoint.Internal("read the notes", errors.New("nats down")).Error(),
					err.Error(),
				)
			},
		},
		{
			name: "when a method answers with its output, the error carries the code",
			validateFunc: func() {
				s.Equal(internalendpoint.Answer(http.StatusServiceUnavailable),
					endpoint.Answer(http.StatusServiceUnavailable))
			},
		},
		{
			name: "when an error has a reason of its own, the spec maps it",
			validateFunc: func() {
				m, _ := s.methodOf(endpoint.Get[getInput, note]("get").Errors(
					endpoint.Conflict(errChanged, "osapi did not deploy it.").
						Because(types.Reason("not_managed")),
				))
				s.Require().Len(m.Mapped(), 1)
				s.Equal(types.Reason("not_managed"), m.Mapped()[0].Reason)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodPublicTestSuite) TestGroupDocs() {
	tests := []struct {
		name         string
		validateFunc func(def *internalendpoint.Group)
	}{
		{
			name: "when a group documents its command, a segment and a type",
			validateFunc: func(def *internalendpoint.Group) {
				s.Equal("Most commands read the pages.", def.CommandLong)
				s.Equal("The stale pages", def.SubDocs["stale"])
				s.NotEmpty(def.Docs)
				s.NotEmpty(def.Examples)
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

func TestMethodPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodPublicTestSuite))
}
