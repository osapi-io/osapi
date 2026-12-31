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

package job_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
)

type TracePublicTestSuite struct {
	suite.Suite
}

func (s *TracePublicTestSuite) TestTraceParent() {
	traceID, err := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	s.Require().NoError(err)
	spanID, err := trace.SpanIDFromHex("b7ad6b7169203331")
	s.Require().NoError(err)
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled,
	})
	tests := []struct {
		name         string
		ctx          context.Context
		validateFunc func(ctx context.Context, got string)
	}{
		{
			name: "when ctx has a span, it is its traceparent, which TraceOf reads back",
			ctx:  trace.ContextWithSpanContext(context.Background(), sc),
			validateFunc: func(ctx context.Context, got string) {
				s.Equal("00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", got)
				s.True(sc.WithRemote(true).Equal(job.TraceOf(ctx, got)))
			},
		},
		{
			name: "when ctx has no span, it is empty, and TraceOf is not valid",
			ctx:  context.Background(),
			validateFunc: func(ctx context.Context, got string) {
				s.Empty(got)
				s.False(job.TraceOf(ctx, got).IsValid())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.ctx, job.TraceParent(tc.ctx))
		})
	}
}

func TestTracePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TracePublicTestSuite))
}
