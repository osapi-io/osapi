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

package natsserver_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

// startResult is what a row of TestStart checks: the components and the
// error of Start, the version of the loops, the service of the tracer,
// the spans that reached it, and whether it stopped.
type startResult struct {
	// log is what the start logged.
	log string
	// cfg is the config of the row.
	cfg     config.Config
	n       int
	version string
	err     error
	service string
	spans   *tracetest.SpanRecorder
	stopped *bool
	cleanup func()
	// notified are the states that systemd got.
	notified []string
}

func (s *MethodsPublicTestSuite) TestStart() {
	tests := []struct {
		name           string
		metrics        bool
		badMetricsCert bool
		// metricsTLS turns on TLS of the metrics server, with no certificate.
		metricsTLS bool
		// pprof turns on the pprof listener.
		pprof  bool
		newErr error
		// loopsErr is the error of the start of the loops of the server.
		loopsErr     error
		tracerErr    error
		notifyErr    error
		validateFunc func(r startResult)
	}{
		{
			name: "when the file has a key that osapi does not have, it warns of the key and starts",
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal(1, r.n)
				s.Contains(r.log, "level=WARN")
				s.Contains(r.log, "key=agent.nosuchkey")
				s.Contains(r.log, "fix=\"Correct the name of the key, or remove it.")
			},
		},
		{
			name: "when it starts, systemd gets that NATS is ready",
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal([]string{"READY=1"}, r.notified)
			},
		},
		{
			name:      "when systemd does not get the state, NATS runs",
			notifyErr: errors.New("no socket"),
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal(1, r.n)
			},
		},
		{
			name:           "when the metrics server is on and its certificate does not load, it is the error",
			metrics:        true,
			badMetricsCert: true,
			validateFunc: func(r startResult) {
				s.ErrorContains(r.err, "metrics server: tls")
			},
		},
		{
			name: "when the metrics server is off, the NATS server is the one component",
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal(1, r.n)
				s.Equal("v1.2.3", r.version)
			},
		},
		{
			name:       "when the metrics server makes its certificate, NATS keeps its audit entry",
			metrics:    true,
			metricsTLS: true,
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				b, err := os.ReadFile(server.Pending(r.cfg.NATS.Server, nil).File())
				s.Require().NoError(err)
				s.Contains(string(b), `"target":"nats-metrics"`)
				s.Contains(string(b), `"user":"nats"`)
			},
		},
		{
			name:    "when the metrics server is on, it is a component too",
			metrics: true,
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal(2, r.n)
			},
		},
		{
			name:  "when the pprof listener is on, it is a component too",
			pprof: true,
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal(2, r.n)
			},
		},
		{
			name:   "when the NATS server cannot start, it is the error, and the tracer stops",
			newErr: errors.New("port in use"),
			validateFunc: func(r startResult) {
				s.EqualError(r.err, "start the NATS server: port in use")
				s.True(*r.stopped)
				s.Empty(r.notified)
			},
		},
		{
			name:     "when the loops of the server cannot start, it is the error, and the server stops",
			loopsErr: errors.New("no handler"),
			validateFunc: func(r startResult) {
				s.EqualError(r.err, "start the NATS server: no handler")
				s.True(*r.stopped)
			},
		},
		{
			name: "when it starts, a span of the server reaches the tracer of osapi-nats, which stops last",
			validateFunc: func(r startResult) {
				s.Require().NoError(r.err)
				s.Equal("osapi-nats", r.service)
				s.Require().Len(r.spans.Ended(), 1)
				s.Equal("nats.server.test", r.spans.Ended()[0].Name())
				s.False(*r.stopped)
				r.cleanup()
				s.True(*r.stopped)
			},
		},
		{
			name:      "when the tracer cannot start, it is the error",
			tracerErr: errors.New("no exporter"),
			validateFunc: func(r startResult) {
				s.EqualError(r.err, "start the tracer: no exporter")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var version string
			var report *cryptoreport.Report
			srv := mocks.NewMockServer(gomock.NewController(s.T()))
			srv.EXPECT().StartLoops(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(
					_ context.Context, v string, _ config.ProcessConditions, r *cryptoreport.Report,
				) error {
					version, report = v, r

					return tc.loopsErr
				}).
				AnyTimes()
			if tc.loopsErr != nil {
				srv.EXPECT().Stop(gomock.Any())
			}
			cfg := config.Config{}
			cfg.NATS.Server.Metrics = config.MetricsServer{Enabled: tc.metrics, Host: "127.0.0.1"}
			cfg.NATS.Server.Pprof = config.NATSServerPprof{Enabled: tc.pprof, Port: 6060}
			if tc.metricsTLS {
				cfg.NATS.Server.Metrics.TLS = config.ServerTLS{Enabled: true}
				cfg.NATS.Server.KeyDir = s.T().TempDir()
				cfg.NATS.Server.StoreDir = s.T().TempDir()
			}
			if tc.badMetricsCert {
				cfg.NATS.Server.Metrics.TLS = config.ServerTLS{
					Enabled:  true,
					CertFile: "/no/such.crt",
					KeyFile:  "/no/such.key",
				}
			}
			// The tracer is the global provider, as tracing.InitTracer sets it.
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			var service string
			var stopped bool
			var log bytes.Buffer
			file := filepath.Join(s.T().TempDir(), "osapi.yaml")
			s.Require().NoError(os.WriteFile(file, []byte("agent:\n  nosuchkey: 1\n"), 0o600))
			var notified []string
			d := natsserver.Deps{
				Config:     cfg,
				ConfigFile: file,
				Logger:     slog.New(slog.NewTextHandler(&log, nil)),
				Version:    "v1.2.3",
				Tracer: func(_ context.Context, name string) (func(context.Context) error, error) {
					service = name
					otel.SetTracerProvider(
						sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
					)

					return func(context.Context) error { stopped = true; return nil }, tc.tracerErr
				},
				NewServer: func(
					ctx context.Context,
					_ *slog.Logger,
					_ config.NATS,
					_ *sdkmetric.MeterProvider,
				) (natsserver.Server, error) {
					_, span := otel.Tracer("test").Start(ctx, "nats.server.test")
					span.End()

					return srv, tc.newErr
				},
				Notify: func(state string) error {
					notified = append(notified, state)

					return tc.notifyErr
				},
			}

			r, err := natsserver.Start(context.Background(), d)
			tc.validateFunc(startResult{
				log: log.String(),
				cfg: cfg, n: len(r.Components), version: version, err: err, service: service,
				spans: spans, stopped: &stopped, notified: notified,
				cleanup: func() { r.Cleanup(context.Background()) },
			})
			if err == nil {
				s.Require().NotNil(report)
				s.Equal("NATS operator, account and user JWTs", report.Algorithms[0].Name)
			}
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
