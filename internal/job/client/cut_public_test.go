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

package client_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

type CutPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	jobs           *client.Client
	spans          *tracetest.SpanRecorder
	previous       trace.TracerProvider
	reader         *sdkmetric.ManualReader
}

func (s *CutPublicTestSuite) SetupSubTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	jobs, err := newTrusted(s.mockNATSClient, &client.Options{JobsBucket: "jobs"})
	s.Require().NoError(err)
	s.jobs = jobs
	s.reader = sdkmetric.NewManualReader()
	s.jobs.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.reader)))
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *CutPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// span is the attributes of the ended span name, or nil.
func (s *CutPublicTestSuite) span(
	name string,
) []string {
	for _, sp := range s.spans.Ended() {
		if sp.Name() == name {
			return attrMap(sp)
		}
	}

	return nil
}

// cuts is the count of jobs_cut_total of operation.
func (s *CutPublicTestSuite) cuts(
	operation string,
) int64 {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(s.reader.Collect(context.Background(), &rm))
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != instruments.JobsCut.Name || !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				if v, _ := dp.Attributes.Value("operation"); v.AsString() == operation {
					return dp.Value
				}
			}
		}
	}

	return 0
}

func (s *CutPublicTestSuite) TestWriteCut() {
	tests := []struct {
		name         string
		putErr       error
		validateFunc func(error)
	}{
		{
			name: "when the put succeeds, the marker has the operation, in the span job.cut",
			validateFunc: func(err error) {
				s.NoError(err)
				s.ElementsMatch([]string{
					"osapi.job.id=job-1", "osapi.job.operation=behavior.package.update",
				}, s.span("job.cut"))
			},
		},
		{
			name:   "when the put fails, it is the error",
			putErr: errors.New("nats down"),
			validateFunc: func(err error) {
				s.EqualError(err, "write the cut of the job job-1: nats down")
				s.NotNil(s.span("job.cut"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", "cut.job-1.m1",
					[]byte(`{"operation":"behavior.package.update"}`)).
				Return(uint64(1), tc.putErr)

			tc.validateFunc(s.jobs.WriteCut(context.Background(), "job-1", "m1",
				"behavior.package.update"))
		})
	}
}

func (s *CutPublicTestSuite) TestSettleCut() {
	const key = "cut.job-1.m1"
	tests := []struct {
		name         string
		getErr       error
		auditErr     error
		noLog        bool
		deleteErr    error
		validateFunc func(err error, entries []audit.Entry)
	}{
		{
			name: "when the marker is there, it writes job.cut as the agent, counts it and deletes it",
			validateFunc: func(err error, entries []audit.Entry) {
				s.NoError(err)
				s.Require().Len(entries, 1)
				s.Equal(audit.ActorAgent, entries[0].Actor)
				s.Equal("m1", entries[0].User)
				s.Equal("job.cut", entries[0].Action)
				s.Equal("job-1", entries[0].Target)
				s.Equal(200, entries[0].ResponseCode)
				s.Equal("the agent stopped before the job behavior.package.update ended: "+
					"NATS gives it to the next start", entries[0].RequestSummary)
				s.Equal(int64(1), s.cuts("behavior.package.update"))
				s.ElementsMatch([]string{
					"osapi.job.id=job-1", "osapi.agent.machine_id=m1",
					"osapi.job.operation=behavior.package.update",
				}, s.span("job.settle_cut"))
			},
		},
		{
			name:   "when the marker is gone, it is settled",
			getErr: jetstream.ErrKeyNotFound,
			validateFunc: func(err error, entries []audit.Entry) {
				s.NoError(err)
				s.Empty(entries)
				s.Zero(s.cuts("behavior.package.update"))
			},
		},
		{
			name:   "when the read fails, it is the error",
			getErr: errors.New("nats down"),
			validateFunc: func(err error, entries []audit.Entry) {
				s.EqualError(err, "read the cut of the job job-1: nats down")
				s.Empty(entries)
			},
		},
		{
			name:     "when the entry does not write, the marker stays for the next pass",
			auditErr: errors.New("stream down"),
			validateFunc: func(err error, _ []audit.Entry) {
				s.EqualError(err, "audit the cut of the job job-1: stream down")
				s.Zero(s.cuts("behavior.package.update"))
			},
		},
		{
			name:      "when the delete fails, it is the error",
			deleteErr: errors.New("nats down"),
			validateFunc: func(err error, entries []audit.Entry) {
				s.EqualError(err, "delete the cut of the job job-1: nats down")
				s.Len(entries, 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var entries []audit.Entry
			s.jobs.SetAudit(auditLog(s.mockCtrl, &entries, tc.auditErr))
			entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().
				Value().
				Return([]byte(`{"operation":"behavior.package.update"}`)).
				AnyTimes()
			get := s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", key)
			if tc.getErr != nil {
				get.Return(nil, tc.getErr)
			} else {
				get.Return(entry, nil)
			}
			if tc.getErr == nil && tc.auditErr == nil {
				s.mockNATSClient.EXPECT().KVDelete(gomock.Any(), "jobs", key).Return(tc.deleteErr)
			}

			// The reconcile of the marker is a span of the reconciler.
			ctx, parent := otel.Tracer("test").Start(context.Background(), "reconciler.reconcile")
			err := s.jobs.SettleCut(ctx, key)
			parent.End()

			tc.validateFunc(err, entries)
		})
	}
}

func TestCutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CutPublicTestSuite))
}
