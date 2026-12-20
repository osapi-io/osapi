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

package health_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

type MetricsRefreshPublicTestSuite struct {
	suite.Suite

	ctx    context.Context
	logger *slog.Logger
}

func (s *MetricsRefreshPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
}

func (s *MetricsRefreshPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *MetricsRefreshPublicTestSuite) newMetricsProvider(
	callCount *atomic.Int32,
) *health.ClosureMetricsProvider {
	return &health.ClosureMetricsProvider{
		NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
			callCount.Add(1)

			return &natsconn.Connection{URL: "nats://localhost:4222"}, nil
		},
		StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
			return nil, nil
		},
		KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
			return nil, nil
		},
		ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
			return nil, nil
		},
		JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
			return nil, nil
		},
		AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
			return nil, nil
		},
		ComponentRegistryFn: nil,
	}
}

func (s *MetricsRefreshPublicTestSuite) TestRefreshMetrics() {
	tests := []struct {
		name        string
		registryErr error
		wantErr     string
		// wantReads is the count of the reads after a status that follows the
		// refresh: one when the cache answers, two when it does not.
		wantReads int32
	}{
		{name: "when each read works, the status answers from the cache", wantReads: 1},
		{
			name:        "when the registry does not read, it is an error, and nothing is cached",
			registryErr: errors.New("list registry keys: boom"),
			wantErr:     "the registry did not read in full",
			wantReads:   2,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(
				sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
			)
			defer otel.SetTracerProvider(previous)
			// The mock fails on an entry: the list writes none.
			reconcilers, err := reconciler.New(reconciler.Config{
				Definitions: []*reconciler.Definition{},
				Audit:       auditmocks.NewMockWriter(gomock.NewController(s.T())),
			})
			s.Require().NoError(err)
			var callCount atomic.Int32
			metrics := s.newMetricsProvider(&callCount)
			metrics.ComponentRegistryFn = func(context.Context) ([]health.ComponentEntry, error) {
				return nil, tc.registryErr
			}
			metrics.ReconcilersFn = reconcilers.List
			handler := health.New(s.logger, &health.NATSChecker{}, time.Now(), "0.1.0", metrics)

			ctx, run := opspan.Root(s.ctx, "test", "reconciler.reconcile")
			err = handler.RefreshMetrics(ctx)
			run.End()

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.NotNil(handler.Status(s.ctx).NATS)
			s.Equal(tc.wantReads, callCount.Load())
			s.Equal("ok", checkOf(handler.Status(s.ctx), "reconcilers").Status)
			// A status outside a trace opens no span: the refresh has the only one.
			spans := recorder.Ended()
			s.Require().Len(spans, 2)
			s.Equal("reconciler.list", spans[0].Name())
			s.Equal(run.SpanContext().SpanID(), spans[0].Parent().SpanID())
		})
	}
}

func TestMetricsRefreshPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MetricsRefreshPublicTestSuite))
}
