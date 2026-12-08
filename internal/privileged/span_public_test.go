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
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.
package privileged_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/privileged"
)

type SpanPublicTestSuite struct {
	suite.Suite

	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestSpanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpanPublicTestSuite))
}

func (s *SpanPublicTestSuite) SetupSubTest() {
	s.recorder = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *SpanPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

func (s *SpanPublicTestSuite) TestBrokerSpans() {
	received := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	runStart, runEnd := received.Add(20*time.Millisecond), received.Add(900*time.Millisecond)
	responded := received.Add(time.Second)

	tests := []struct {
		name      string
		resp      privileged.Response
		wantSpans []string
	}{
		{
			name: "when a unit ran, serve and unit have the times of the broker",
			resp: privileged.Response{
				Received: received, RunStart: runStart, RunEnd: runEnd,
				Unit: "osapi-privileged-privtest-1-1.service", PeerUID: 1000,
			},
			wantSpans: []string{"privileged unit", "privileged serve"},
		},
		{
			name:      "when the broker refused before a run, only serve has a span",
			resp:      privileged.Response{Received: received, PeerUID: 1000},
			wantSpans: []string{"privileged serve"},
		},
		{
			name:      "when the response has no times, there is no span",
			resp:      privileged.Response{},
			wantSpans: []string{},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			privileged.BrokerSpans(context.Background(), tc.resp, responded)

			ended := s.recorder.Ended()
			names := make([]string, 0, len(ended))
			byName := map[string]sdktrace.ReadOnlySpan{}
			for _, sp := range ended {
				names = append(names, sp.Name())
				byName[sp.Name()] = sp
			}
			s.Equal(tc.wantSpans, names)
			if serve, ok := byName["privileged serve"]; ok {
				s.Equal(received, serve.StartTime())
				s.Equal(responded, serve.EndTime())
			}
			if unit, ok := byName["privileged unit"]; ok {
				s.Equal(runStart, unit.StartTime())
				s.Equal(runEnd, unit.EndTime())
			}
		})
	}
}
