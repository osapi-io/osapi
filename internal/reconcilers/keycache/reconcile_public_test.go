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

package keycache_test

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
	"github.com/osapi-io/osapi/internal/reconcilers/keycache"
	"github.com/osapi-io/osapi/internal/reconcilers/keycache/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// machineID is the machine of the record that each row changes.
const machineID = "4f0a9c2e7b1d3e5f8a6c0b2d4e6f8a1c"

// reconcileSpan is the span of the reconcile that the manager starts.
var reconcileSpan = trace.NewSpanContext(trace.SpanContextConfig{
	TraceID:    trace.TraceID{1},
	SpanID:     trace.SpanID{1},
	TraceFlags: trace.FlagsSampled,
})

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name string
		key  string
		// cached is whether the cache has the key of the machine; nil is
		// no call to the cache.
		cached *bool
		// noAudit is a controller that keeps no audit log.
		noAudit  bool
		writeErr error
		// validateFunc gets the audit entry that the row wrote, or nil.
		validateFunc func(error, []sdktrace.ReadOnlySpan, *audit.Entry)
	}{
		{
			name:   "when the cache had the key, it drops it and writes an audit entry",
			key:    "accepted." + machineID,
			cached: ptr(true),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Equal("keycache.forget", spans[0].Name())
				s.Equal(reconcileSpan.SpanID(), spans[0].Parent().SpanID())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.ElementsMatch([]attribute.KeyValue{
					attribute.String("osapi.agent.machine_id", machineID),
					attribute.Bool("osapi.keycache.dropped", true),
				}, spans[0].Attributes())
				s.Require().NotNil(e)
				s.Equal(audit.ActorReconciler, e.Actor)
				s.Equal(internalreconciler.Lookup(keycache.Reconciler.Name()).Principal(), e.User)
				s.Equal("agent.key.forget", e.Action)
				s.Equal(machineID, e.Target)
				s.Equal(http.StatusOK, e.ResponseCode)
				s.Equal("accepted."+machineID+": dropped the cached key", e.RequestSummary)
				s.Equal(reconcileSpan.TraceID().String(), e.TraceID)
			},
		},
		{
			name:   "when the cache did not have the key, it writes no audit entry",
			key:    "accepted." + machineID,
			cached: ptr(false),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Contains(spans[0].Attributes(), attribute.Bool("osapi.keycache.dropped", false))
				s.Nil(e)
			},
		},
		{
			name:    "when the controller keeps no audit log, it drops the key and writes nothing",
			key:     "accepted." + machineID,
			cached:  ptr(true),
			noAudit: true,
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Nil(e)
			},
		},
		{
			name:     "when the audit entry cannot be written, the key runs again and the span fails",
			key:      "accepted." + machineID,
			cached:   ptr(true),
			writeErr: errors.New("nats: no responders"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, _ *audit.Entry) {
				s.EqualError(err, "nats: no responders")
				s.NotErrorIs(err, reconciler.ErrEnded)
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
			},
		},
		{
			name: "when the key is not the record of an admitted machine, it does nothing",
			key:  "enrollment." + machineID,
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Empty(spans)
				s.Nil(e)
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
			keys := mocks.NewMockForgetter(ctrl)
			if tc.cached != nil {
				keys.EXPECT().ForgetAgentKey(machineID).Return(*tc.cached)
			}
			deps := keycache.Deps{Keys: keys}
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
			res, err := keycache.Reconcile(ctx, deps, reconciler.Request{Key: tc.key})

			s.Zero(res)
			tc.validateFunc(err, recorder.Ended(), written)
		})
	}
}

// ptr is a pointer to v.
func ptr(
	v bool,
) *bool {
	return &v
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
