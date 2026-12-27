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

package server_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/server"
)

type ServerPublicTestSuite struct {
	suite.Suite
}

type deps struct{}

type noteInput struct {
	Name  string `json:"name"  in:"path"`
	Limit int    `json:"limit" in:"query"`
}

type note struct {
	Name string `json:"name"`
}

func (s *ServerPublicTestSuite) TestDecode() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the request has the key and the query, the input has them",
			validateFunc: func() {
				c := echo.New().NewContext(
					httptest.NewRequest(http.MethodGet, "/?limit=3", http.NoBody),
					httptest.NewRecorder(),
				)
				c.SetPathValues(echo.PathValues{{Name: "name", Value: "a"}})
				var in noteInput
				_, ok := server.Param(c, "name", &in.Name)
				s.True(ok)
				_, ok = server.Query(c, "limit", &in.Limit)
				s.True(ok)
				s.Equal(noteInput{Name: "a", Limit: 3}, in)
			},
		},
		{
			name: "when the group serves a method, its handler is made",
			validateFunc: func() {
				g := endpoint.Define("rtnote", "Notes",
					endpoint.Uses[deps](), endpoint.Get[noteInput, note]("get"))
				h := server.Serve(
					server.New(slog.Default(), nil, nil, deps{}),
					g,
					"get",
					func(context.Context, deps, noteInput) (note, error) { return note{}, nil },
					func(*echo.Context) (noteInput, string, bool) { return noteInput{}, "", true },
				)
				s.NotNil(h)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestServerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServerPublicTestSuite))
}
