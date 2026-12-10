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

package revocation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation/mocks"
)

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		noRevoker    bool
		sendErr      error
		validateFunc func(reconciler.Result, error, []sdktrace.ReadOnlySpan)
	}{
		{
			name: "when the send succeeds, the key is done in a span",
			validateFunc: func(res reconciler.Result, err error, spans []sdktrace.ReadOnlySpan) {
				s.NoError(err)
				s.Zero(res)
				s.Require().Len(spans, 1)
				s.Equal("revocation.send", spans[0].Name())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.Empty(spans[0].Attributes())
			},
		},
		{
			name:    "when the send fails, the key runs again after a backoff and the span fails",
			sendErr: errors.New("nats: no responders"),
			validateFunc: func(_ reconciler.Result, err error, spans []sdktrace.ReadOnlySpan) {
				s.EqualError(err, "nats: no responders")
				s.NotErrorIs(err, reconciler.ErrEnded)
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Equal("nats: no responders", spans[0].Status().Description)
			},
		},
		{
			name:      "when the controller has no account JWT, it sends nothing and starts no span",
			noRevoker: true,
			validateFunc: func(res reconciler.Result, err error, spans []sdktrace.ReadOnlySpan) {
				s.NoError(err)
				s.Zero(res)
				s.Empty(spans)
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
			deps := revocation.Deps{}
			if !tc.noRevoker {
				sender := mocks.NewMockSender(ctrl)
				sender.EXPECT().Send(gomock.Any()).Return(tc.sendErr)
				deps.Revoker = sender
			}

			res, err := revocation.Reconcile(
				context.Background(),
				deps,
				reconciler.Request{Key: reconciler.Tick},
			)

			tc.validateFunc(res, err, recorder.Ended())
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
