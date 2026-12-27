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

package greet_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"

	"example.com/acme/greet"
	"example.com/acme/greet/gen"

	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/server"
)

type GreetPublicTestSuite struct {
	suite.Suite
}

// TestRoutes sends a request to each route that osapi extension generate
// wrote, through the route server of osapi, as the controller serves it.
// It is a check of the generated code of a group: an extension tests its
// methods, and the routes are the part of osapi.
func (s *GreetPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		wantCode int
		wantBody string
	}{
		{
			name:     "when list is sent, the greetings are the answer",
			method:   http.MethodGet,
			path:     "/api/acme.greet",
			wantCode: http.StatusOK,
			wantBody: `{"items":["hello"]}`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := server.New(slog.Default(), nil, nil, greet.Deps{})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			rec := httptest.NewRecorder()

			e.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, http.NoBody))

			s.Equal(tc.wantCode, rec.Code)
			s.JSONEq(tc.wantBody, rec.Body.String())
		})
	}
}

func TestGreetPublicTestSuite(t *testing.T) {
	suite.Run(t, new(GreetPublicTestSuite))
}
