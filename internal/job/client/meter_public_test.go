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
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/telemetry/metrics"
)

type MeterPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	jobsClient     *client.Client
	ctx            context.Context
}

func (s *MeterPublicTestSuite) getFreePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

func (s *MeterPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()

	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
	}
	var err error
	s.jobsClient, err = newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
}

func (s *MeterPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// failingProvider is a meter provider whose counter named fail is not made.
type failingProvider struct {
	noop.MeterProvider
	fail string
}

func (p failingProvider) Meter(
	string,
	...metric.MeterOption,
) metric.Meter {
	return failingMeter{fail: p.fail}
}

// failingMeter is a meter whose counter named fail is not made.
type failingMeter struct {
	noop.Meter
	fail string
}

func (m failingMeter) Int64Counter(
	name string,
	opts ...metric.Int64CounterOption,
) (metric.Int64Counter, error) {
	if name == m.fail {
		return nil, errors.New("no counter")
	}

	return m.Meter.Int64Counter(name, opts...)
}

func (s *MeterPublicTestSuite) TestSetMeterProvider() {
	tests := []struct {
		name         string
		validateFunc func(*metrics.Server)
	}{
		{
			name: "creates OTEL instruments",
			validateFunc: func(srv *metrics.Server) {
				s.Require().NotNil(srv)

				s.NoError(s.jobsClient.SetMeterProvider(srv.MeterProvider()))
			},
		},
		{
			name: "when the counter is not made returns the error",
			validateFunc: func(*metrics.Server) {
				s.EqualError(
					s.jobsClient.SetMeterProvider(
						failingProvider{fail: instruments.JobsCreated.Name},
					),
					"the instrument "+instruments.JobsCreated.Name+": no counter",
				)
			},
		},
		{
			name: "when the counter of the cut jobs is not made returns the error",
			validateFunc: func(*metrics.Server) {
				s.EqualError(
					s.jobsClient.SetMeterProvider(failingProvider{fail: instruments.JobsCut.Name}),
					"the instrument "+instruments.JobsCut.Name+": no counter",
				)
			},
		},
		{
			name: "when the counter of the ignored records is not made returns the error",
			validateFunc: func(*metrics.Server) {
				s.EqualError(
					s.jobsClient.SetMeterProvider(
						failingProvider{fail: instruments.RecordsIgnored.Name},
					),
					"the instrument "+instruments.RecordsIgnored.Name+": no counter",
				)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			port := s.getFreePort()
			srv, err := metrics.New("127.0.0.1", port, slog.Default())
			s.Require().NoError(err)
			tt.validateFunc(srv)

			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			srv.Stop(ctx)
		})
	}
}

func TestMeterPublicTestSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(MeterPublicTestSuite))
}
