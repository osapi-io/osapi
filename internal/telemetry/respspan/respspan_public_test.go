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

package respspan_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/respspan"
)

type RespspanPublicTestSuite struct {
	suite.Suite

	spans *tracetest.SpanRecorder
}

func (s *RespspanPublicTestSuite) SetupTest() {
	s.spans = tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *RespspanPublicTestSuite) TestMiddleware() {
	tests := []struct {
		name     string
		parent   bool
		plain    bool
		handler  func(c *echo.Context) error
		wantSpan bool
		// wantItems is the text of the items of response.encode, or empty
		// when it has none.
		wantItems string
	}{
		{
			name:   "when the handler marks its answer and writes a body there is a span",
			parent: true,
			handler: func(c *echo.Context) error {
				out := map[string]string{"key": "value"}
				respspan.Handled(c, out)

				return c.JSON(http.StatusOK, out)
			},
			wantSpan:  true,
			wantItems: "1",
		},
		{
			name:   "when the answer has items the encode counts them",
			parent: true,
			handler: func(c *echo.Context) error {
				out := struct {
					Total int      `json:"total_items"`
					Items []string `json:"items"`
				}{Total: 2, Items: []string{"a", "b"}}
				respspan.Handled(c, &out)

				return c.JSON(http.StatusOK, out)
			},
			wantSpan:  true,
			wantItems: "2",
		},
		{
			name:   "when the answer has results the encode counts them",
			parent: true,
			handler: func(c *echo.Context) error {
				out := struct {
					Results []int `json:"results,omitempty"`
				}{Results: []int{1, 2, 3, 4, 5, 6}}
				respspan.Handled(c, out)

				return c.JSON(http.StatusOK, out)
			},
			wantSpan:  true,
			wantItems: "6",
		},
		{
			name:   "when the answer is a list the encode counts it",
			parent: true,
			handler: func(c *echo.Context) error {
				out := []string{"a", "b", "c"}
				respspan.Handled(c, out)

				return c.JSON(http.StatusOK, out)
			},
			wantSpan:  true,
			wantItems: "3",
		},
		{
			name:   "when the answer is a nil pointer the encode counts none",
			parent: true,
			handler: func(c *echo.Context) error {
				var out *struct{}
				respspan.Handled(c, out)

				return c.JSON(http.StatusOK, out)
			},
			wantSpan:  true,
			wantItems: "0",
		},
		{
			name:   "when a handler marks, writes, then is marked again the first mark wins",
			parent: true,
			handler: func(c *echo.Context) error {
				respspan.Handled(c, nil)
				err := c.JSON(http.StatusOK, map[string]string{"key": "value"})
				respspan.Handled(c, []string{"a", "b"})

				return err
			},
			wantSpan: true,
		},
		{
			name:   "when the only mark is after the write there is none",
			parent: true,
			handler: func(c *echo.Context) error {
				err := c.JSON(http.StatusOK, map[string]string{"key": "value"})
				time.Sleep(time.Millisecond)
				respspan.Handled(c, nil)

				return err
			},
		},
		{
			name:   "when the handler does not mark its answer there is none",
			parent: true,
			handler: func(c *echo.Context) error {
				return c.JSON(http.StatusOK, map[string]string{"key": "value"})
			},
		},
		{
			name:   "when the response has no body there is none",
			parent: true,
			handler: func(c *echo.Context) error {
				respspan.Handled(c, nil)

				return c.NoContent(http.StatusNoContent)
			},
		},
		{
			name: "when the request has no span there is none",
			handler: func(c *echo.Context) error {
				respspan.Handled(c, nil)

				return c.JSON(http.StatusOK, map[string]string{"key": "value"})
			},
		},
		{
			name:   "when the response is not echo's there is none",
			parent: true,
			plain:  true,
			handler: func(c *echo.Context) error {
				respspan.Handled(c, nil)
				_, err := c.Response().Write([]byte("{}"))

				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			ctx := context.Background()
			if tc.parent {
				c, parent := otel.Tracer("test").Start(ctx, "GET /x")
				defer parent.End()
				ctx = c
			}

			req := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(ctx)
			rec := httptest.NewRecorder()
			c := echo.New().NewContext(req, rec)
			if tc.plain {
				c.SetResponse(httptest.NewRecorder())
			}

			s.Require().NoError(respspan.Middleware(tc.handler)(c))

			byName := map[string]sdktrace.ReadOnlySpan{}
			for _, sp := range s.spans.Ended() {
				if sp.Name() == respspan.SpanEncode || sp.Name() == respspan.SpanWrite {
					byName[sp.Name()] = sp
				}
			}
			if !tc.wantSpan {
				s.Empty(byName)

				return
			}
			s.Require().Len(byName, 2)
			encode, write := byName[respspan.SpanEncode], byName[respspan.SpanWrite]
			parent := trace.SpanContextFromContext(ctx).SpanID()
			s.Equal(parent, encode.Parent().SpanID())
			s.Equal(parent, write.Parent().SpanID())
			s.True(encode.EndTime().After(encode.StartTime()), "the encode takes time")
			s.Equal(encode.EndTime(), write.StartTime(), "the write starts when the encode ends")
			s.False(write.EndTime().Before(write.StartTime()))
			var size int64
			for _, kv := range write.Attributes() {
				if kv.Key == respspan.AttrBodySize {
					size = kv.Value.AsInt64()
				}
			}
			s.Equal(int64(len(rec.Body.Bytes())), size, "the size is the body written")
			attrs := map[string]string{}
			for _, kv := range encode.Attributes() {
				attrs[string(kv.Key)] = kv.Value.String()
			}
			s.Equal(`["application/json"]`, attrs[string(respspan.AttrContentType)])
			s.Equal(tc.wantItems, attrs[string(respspan.AttrItems)])
		})
	}
}

func TestRespspanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RespspanPublicTestSuite))
}
