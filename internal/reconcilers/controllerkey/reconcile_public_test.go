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

package controllerkey_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey/mocks"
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

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		switched     bool
		stepErr      error
		validateFunc func(reconciler.Result, error, []sdktrace.ReadOnlySpan, trace.SpanContext)
	}{
		{
			name:     "when the rotation switches, the key is done and the step runs in a span under the reconcile",
			switched: true,
			validateFunc: func(
				res reconciler.Result,
				err error,
				spans []sdktrace.ReadOnlySpan,
				stepped trace.SpanContext,
			) {
				s.NoError(err)
				s.Zero(res)
				s.Require().Len(spans, 1)
				s.Equal("controller_key.step", spans[0].Name())
				s.Equal(reconcileSpan.SpanID(), spans[0].Parent().SpanID())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.Equal(
					[]attribute.KeyValue{attribute.Bool("osapi.controller_key.switched", true)},
					spans[0].Attributes(),
				)
				s.Equal(spans[0].SpanContext().SpanID(), stepped.SpanID())
			},
		},
		{
			name: "when the rotation waits, the key is done and the span says that it did not switch",
			validateFunc: func(
				res reconciler.Result,
				err error,
				spans []sdktrace.ReadOnlySpan,
				_ trace.SpanContext,
			) {
				s.NoError(err)
				s.Zero(res)
				s.Require().Len(spans, 1)
				s.Equal(
					[]attribute.KeyValue{attribute.Bool("osapi.controller_key.switched", false)},
					spans[0].Attributes(),
				)
			},
		},
		{
			name:    "when the step fails, the key runs again after a backoff and the span fails",
			stepErr: errors.New("read the controller key record: kv down"),
			validateFunc: func(
				_ reconciler.Result,
				err error,
				spans []sdktrace.ReadOnlySpan,
				stepped trace.SpanContext,
			) {
				s.EqualError(err, "read the controller key record: kv down")
				s.NotErrorIs(err, reconciler.ErrEnded)
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Equal(spans[0].SpanContext().SpanID(), stepped.SpanID())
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
			rotation := mocks.NewMockStepper(ctrl)
			var stepped trace.SpanContext
			rotation.EXPECT().
				Step(gomock.Any()).
				DoAndReturn(func(ctx context.Context) (bool, error) {
					stepped = trace.SpanContextFromContext(ctx)

					return tc.switched, tc.stepErr
				})

			// The manager runs Reconcile in the span of the reconcile.
			ctx := trace.ContextWithSpanContext(context.Background(), reconcileSpan)
			res, err := controllerkey.Reconcile(
				ctx,
				controllerkey.Deps{Rotation: rotation},
				reconciler.Request{Key: reconciler.Tick},
			)

			tc.validateFunc(res, err, recorder.Ended(), stepped)
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
