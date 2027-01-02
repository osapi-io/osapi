// Copyright (c) 2027 John Dewey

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

package jobevict_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/jobevict"
	"github.com/osapi-io/osapi/internal/reconcilers/jobevict/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// reconcileSpan is the span of the reconcile that the manager starts.
var reconcileSpan = trace.NewSpanContext(trace.SpanContextConfig{
	TraceID:    trace.TraceID{1},
	SpanID:     trace.SpanID{1},
	TraceFlags: trace.FlagsSampled,
})

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name string
		// removed and evictErr are what the removal gives.
		removed  int
		evictErr error
		// noAudit is a controller that keeps no audit log.
		noAudit  bool
		writeErr error
		// validateFunc gets the audit entry that the row wrote, or nil.
		validateFunc func(error, []sdktrace.ReadOnlySpan, *audit.Entry)
	}{
		{
			name:    "when it removes jobs, it writes the audit entry job.evict",
			removed: 3,
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Equal("job.evict", spans[0].Name())
				s.Equal(reconcileSpan.SpanID(), spans[0].Parent().SpanID())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.Equal([]attribute.KeyValue{attribute.Int("osapi.job.removed", 3)},
					spans[0].Attributes())
				s.Require().NotNil(e)
				s.Equal(audit.ActorReconciler, e.Actor)
				s.Equal(internalreconciler.Lookup(jobevict.Reconciler.Name()).Principal(), e.User)
				s.Equal("job.evict", e.Action)
				s.Equal("job-queue", e.Target)
				s.Equal(http.StatusOK, e.ResponseCode)
				s.Equal("removed the 3 oldest finished jobs", e.RequestSummary)
				s.Equal(reconcileSpan.TraceID().String(), e.TraceID)
			},
		},
		{
			name: "when it removes no job, it writes no audit entry",
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Nil(e)
			},
		},
		{
			name:     "when the removal fails before it removes a job, the key runs again and writes no entry",
			evictErr: errors.New("purge refused"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.EqualError(err, "purge refused")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Nil(e)
			},
		},
		{
			name:     "when the removal fails after it removed jobs, the entry has 500 and the error",
			removed:  2,
			evictErr: errors.New("purge refused"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.EqualError(err, "purge refused")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Require().NotNil(e)
				s.Equal(http.StatusInternalServerError, e.ResponseCode)
				s.Equal("removed the 2 oldest finished jobs: purge refused", e.RequestSummary)
			},
		},
		{
			name:    "when the controller keeps no audit log, it removes the jobs and writes nothing",
			removed: 3,
			noAudit: true,
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Nil(e)
			},
		},
		{
			name:     "when the audit entry cannot be written, the key runs again and the span fails",
			removed:  3,
			writeErr: errors.New("nats: no responders"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, _ *audit.Entry) {
				s.EqualError(err, "nats: no responders")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			ctrl := gomock.NewController(s.T())
			jobs := mocks.NewMockEvictor(ctrl)
			jobs.EXPECT().EvictFull(gomock.Any(), "job-store-full").Return(tc.removed, tc.evictErr)
			deps := jobevict.Deps{Jobs: jobs, Bucket: "job-queue"}
			var written *audit.Entry
			if !tc.noAudit {
				w := auditmocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						written = &e

						return tc.writeErr
					}).
					MaxTimes(1)
				deps.Audit = w
			}

			// The manager runs Reconcile in the span of the reconcile.
			ctx := trace.ContextWithSpanContext(context.Background(), reconcileSpan)
			res, err := jobevict.Reconcile(ctx, deps, reconciler.Request{Key: "job-store-full"})

			s.Zero(res)
			tc.validateFunc(err, recorder.Ended(), written)
		})
	}
}
