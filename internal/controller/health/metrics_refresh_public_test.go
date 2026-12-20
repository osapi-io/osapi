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

	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/natsconn"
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
			var callCount atomic.Int32
			metrics := s.newMetricsProvider(&callCount)
			metrics.ComponentRegistryFn = func(context.Context) ([]health.ComponentEntry, error) {
				return nil, tc.registryErr
			}
			handler := health.New(s.logger, &health.NATSChecker{}, time.Now(), "0.1.0", metrics)

			err := handler.RefreshMetrics(s.ctx)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.NotNil(handler.Status(s.ctx).NATS)
			s.Equal(tc.wantReads, callCount.Load())
		})
	}
}

func TestMetricsRefreshPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MetricsRefreshPublicTestSuite))
}
