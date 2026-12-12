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
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

type ServerTestSuite struct {
	suite.Suite
}

func TestServerTestSuite(t *testing.T) {
	suite.Run(t, new(ServerTestSuite))
}

func (s *ServerTestSuite) TearDownSubTest() {
	openAPI = endpoint.OpenAPI
}

func (s *ServerTestSuite) TestNew() {
	behavior.RegisterGroup("mcp-test", group)
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(srv *Server, logs string)
	}{
		{
			name: "when a behavior whose spec does not build is logged and has no tool",
			setup: func() {
				openAPI = func(*endpoint.Group) (*openapi3.T, error) { return nil, errors.New("no spec") }
			},
			validateFunc: func(srv *Server, logs string) {
				s.Empty(srv.tools)
				s.Contains(logs, "skipped a tool of /mcp")
				s.Contains(logs, "mcp-test: no spec")
			},
		},
		{
			name:  "when each operation of the behavior is a tool",
			setup: func() {},
			validateFunc: func(srv *Server, logs string) {
				s.Len(srv.tools, 1)
				s.Empty(logs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			var logs bytes.Buffer
			srv := New(slog.New(slog.NewTextHandler(&logs, nil)), echo.New(),
				[]*behavior.Behavior{{Name: "mcp-test"}}, nil)
			tc.validateFunc(srv, logs.String())
		})
	}
}
