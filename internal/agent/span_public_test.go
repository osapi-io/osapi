// Copyright (c) 2026 John Dewey
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package agent_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type SpanPublicTestSuite struct {
	suite.Suite
}

func TestSpanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpanPublicTestSuite))
}

// attrs are the attributes of a span as a map, for comparison.
func attrs(
	kvs []attribute.KeyValue,
) map[string]string {
	out := map[string]string{}
	for _, kv := range kvs {
		out[string(kv.Key)] = kv.Value.String()
	}

	return out
}

func (s *SpanPublicTestSuite) TestIdentityAttrs() {
	tests := []struct {
		name  string
		facts *facts.Registration
		want  map[string]string
	}{
		{
			name:  "when facts are collected adds the architecture",
			facts: &facts.Registration{Architecture: "arm64"},
			want: map[string]string{
				"osapi.agent.hostname":   "web-01",
				"osapi.agent.machine_id": "abc123",
				"host.arch":              "arm64",
			},
		},
		{
			name:  "when facts are not collected yet has the hostname and machine ID",
			facts: nil,
			want: map[string]string{
				"osapi.agent.hostname":   "web-01",
				"osapi.agent.machine_id": "abc123",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			a := newTestAgent(newTestAgentParams{})

			got := agent.ExportIdentityAttrs(a, "web-01", "abc123", tc.facts)

			s.Equal(tc.want, attrs(got))
		})
	}
}

func (s *SpanPublicTestSuite) TestRecordOutcome() {
	changed := true
	tests := []struct {
		name        string
		response    job.Response
		requestType types.JobType
		validate    func(span sdktrace.ReadOnlySpan)
	}{
		{
			name:        "when a write completes records the status and changed",
			response:    job.Response{Status: types.AgentJobStatusCompleted, Changed: &changed},
			requestType: types.JobTypeModify,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(
					map[string]string{"job.status": "completed", "job.changed": "true"},
					attrs(span.Attributes()),
				)
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:        "when a read completes records only the status",
			response:    job.Response{Status: types.AgentJobStatusCompleted},
			requestType: types.JobTypeQuery,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "completed"}, attrs(span.Attributes()))
			},
		},
		{
			name: "when the job fails marks the span as an error",
			response: job.Response{
				Status: types.AgentJobStatusFailed,
				Error:  "permission denied",
			},
			requestType: types.JobTypeModify,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "failed"}, attrs(span.Attributes()))
				s.Equal(codes.Error, span.Status().Code)
				s.Equal("permission denied", span.Status().Description)
			},
		},
		{
			name: "when the job fails with another cause marks the span as an error",
			response: job.Response{
				Status:    types.AgentJobStatusFailed,
				Error:     "service not managed",
				ErrorCode: job.ErrorCodeNotManaged,
			},
			requestType: types.JobTypeModify,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "failed"}, attrs(span.Attributes()))
				s.Equal(codes.Error, span.Status().Code)
				s.Equal("service not managed", span.Status().Description)
				s.Empty(span.Events())
			},
		},
		{
			name: "when a read does not find the item adds an event and is not an error",
			response: job.Response{
				Status:    types.AgentJobStatusNotFound,
				Error:     "service not found",
				ErrorCode: job.ErrorCodeNotFound,
			},
			requestType: types.JobTypeQuery,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "not_found"}, attrs(span.Attributes()))
				s.Equal(codes.Unset, span.Status().Code)
				s.Require().Len(span.Events(), 1)
				s.Equal("job.not_found", span.Events()[0].Name)
				s.Equal(
					map[string]string{"job.error": "service not found"},
					attrs(span.Events()[0].Attributes),
				)
			},
		},
		{
			name: "when a read fails with the cause not_found marks the span as an error",
			response: job.Response{
				Status:    types.AgentJobStatusFailed,
				Error:     "service not found",
				ErrorCode: job.ErrorCodeNotFound,
			},
			requestType: types.JobTypeQuery,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "failed"}, attrs(span.Attributes()))
				s.Equal(codes.Error, span.Status().Code)
				s.Empty(span.Events())
			},
		},
		{
			name: "when a write does not find the item marks the span as an error",
			response: job.Response{
				Status:    types.AgentJobStatusFailed,
				Error:     "service not found",
				ErrorCode: job.ErrorCodeNotFound,
			},
			requestType: types.JobTypeModify,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "failed"}, attrs(span.Attributes()))
				s.Equal(codes.Error, span.Status().Code)
				s.Equal("service not found", span.Status().Description)
				s.Empty(span.Events())
			},
		},
		{
			name: "when the host skips adds an event and is not an error",
			response: job.Response{
				Status: types.AgentJobStatusSkipped,
				Error:  "operation not supported on this OS family",
			},
			requestType: types.JobTypeQuery,
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(map[string]string{"job.status": "skipped"}, attrs(span.Attributes()))
				s.Equal(codes.Unset, span.Status().Code)
				s.Require().Len(span.Events(), 1)
				s.Equal("job.skipped", span.Events()[0].Name)
				s.Equal(
					map[string]string{
						"job.skip_reason": "operation not supported on this OS family",
					},
					attrs(span.Events()[0].Attributes),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			_, span := tp.Tracer("test").Start(context.Background(), "job.process")

			agent.ExportRecordOutcome(span, tc.response, tc.requestType)
			span.End()

			s.Require().Len(recorder.Ended(), 1)
			tc.validate(recorder.Ended()[0])
		})
	}
}
