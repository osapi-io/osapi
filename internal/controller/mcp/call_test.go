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
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
)

type CallTestSuite struct {
	suite.Suite
}

func TestCallTestSuite(t *testing.T) {
	suite.Run(t, new(CallTestSuite))
}

func (s *CallTestSuite) TestRequest() {
	tests := []struct {
		name         string
		tool         *Tool
		args         map[string]any
		validateFunc func(query string, body string, isError bool)
	}{
		{
			name: "when a list is a query parameter for each item, and an absent one is none",
			tool: &Tool{
				Method:      http.MethodGet,
				Path:        "/api/x",
				queryParams: []string{"tag", "limit"},
			},
			args: map[string]any{"tag": []any{"a", "b"}},
			validateFunc: func(query string, body string, isError bool) {
				s.Equal("tag=a&tag=b", query)
				s.Empty(body)
				s.False(isError)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var query, body string
			e := echo.New()
			e.GET("/api/x", func(c *echo.Context) error {
				query = c.Request().URL.RawQuery
				data, err := io.ReadAll(c.Request().Body)
				s.NoError(err)
				body = string(data)

				return c.String(http.StatusOK, "plain")
			})
			srv := &Server{e: e}
			res := srv.request(
				s.T().Context(),
				caller{req: httptest.NewRequest(http.MethodPost, "/mcp", nil)},
				tc.tool,
				tc.args,
			)
			tc.validateFunc(query, body, res.IsError)
		})
	}
}

func (s *CallTestSuite) TestArguments() {
	tests := []struct {
		name    string
		raw     string
		want    map[string]any
		wantErr string
	}{
		{name: "when no arguments are an empty object", raw: "", want: map[string]any{}},
		{name: "when null is an empty object", raw: "null", want: map[string]any{}},
		{
			name: "when an object is the arguments",
			raw:  `{"a":1}`,
			want: map[string]any{"a": float64(1)},
		},
		{name: "when a list is refused", raw: `[1]`, wantErr: "the arguments are not an object"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := arguments(json.RawMessage(tc.raw))
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *CallTestSuite) TestLiteral() {
	secretField := map[string]any{"type": "string", "x-osapi-secret": true}
	tests := []struct {
		name   string
		schema any
		v      any
		want   string
	}{
		{
			name: "when a value of a map of secrets is refused by its key",
			schema: map[string]any{"properties": map[string]any{
				"env": map[string]any{"additionalProperties": secretField},
			}},
			v:    map[string]any{"env": map[string]any{"TOKEN": "abc"}},
			want: "env.TOKEN",
		},
		{
			name:   "when a value in a list of secrets is refused by its index",
			schema: map[string]any{"items": secretField},
			v:      []any{"secret://default/a", "abc"},
			want:   "1",
		},
		{
			name:   "when a string that is not a secret is no refusal",
			schema: map[string]any{"type": "string"},
			v:      "abc",
		},
		{
			name:   "when a number is no refusal",
			schema: secretField,
			v:      float64(1),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, literal(tc.schema, tc.v, ""))
		})
	}
}

func (s *CallTestSuite) TestText() {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{name: "when a string is itself", v: "web-01", want: "web-01"},
		{name: "when a number has no exponent", v: float64(1e6), want: "1000000"},
		{name: "when a bool is its word", v: true, want: "true"},
		{name: "when null is empty", v: nil, want: ""},
		{name: "when an object is its JSON", v: map[string]any{"a": "b"}, want: `{"a":"b"}`},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, text(tc.v))
		})
	}
}
