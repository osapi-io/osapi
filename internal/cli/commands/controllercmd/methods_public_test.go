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

package controllercmd_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

// result is what Start made, and what its cleanup did.
type result struct {
	// log is what the start logged.
	log string
	// cfg is the config of the row.
	cfg     config.Config
	n       int
	opts    int
	err     error
	cleanup func()
	stopped *bool
}

func (s *MethodsPublicTestSuite) TestStart() {
	tests := []struct {
		name           string
		metrics        bool
		badMetricsCert bool
		// metricsTLS turns on TLS of the metrics server, with no certificate.
		metricsTLS   bool
		tracerErr    error
		newErr       error
		validateFunc func(got result)
	}{
		{
			name: "when the file has a key that osapi does not have, it warns of the key and starts",
			validateFunc: func(got result) {
				s.Require().NoError(got.err)
				s.Equal(1, got.n)
				s.Contains(got.log, "level=WARN")
				s.Contains(got.log, "key=agent.nosuchkey")
				s.Contains(got.log, "fix=\"Correct the name of the key, or remove it.")
			},
		},
		{
			name:       "when the metrics server makes its certificate, the controller keeps its audit entry",
			metrics:    true,
			metricsTLS: true,
			validateFunc: func(got result) {
				s.Require().NoError(got.err)
				b, err := os.ReadFile(controller.Pending(got.cfg, nil).File())
				s.Require().NoError(err)
				s.Contains(string(b), `"target":"controller-metrics"`)
				s.Contains(string(b), `"user":"controller"`)
			},
		},
		{
			name: "when it starts, the controller is the one component, and the cleanup stops the tracer",
			validateFunc: func(got result) {
				s.Require().NoError(got.err)
				s.Equal(1, got.n)
				s.Equal(1, got.opts)
				got.cleanup()
				s.True(*got.stopped)
			},
		},
		{
			name:           "when the metrics server is on and its certificate does not load, it is the error",
			metrics:        true,
			badMetricsCert: true,
			validateFunc: func(got result) {
				s.ErrorContains(got.err, "metrics server: tls")
			},
		},
		{
			name:    "when the metrics server is on, it is a component, and the API meters on it",
			metrics: true,
			validateFunc: func(got result) {
				s.Require().NoError(got.err)
				s.Equal(2, got.n)
				s.Equal(2, got.opts)
			},
		},
		{
			name:      "when the tracer cannot start, it is the error",
			tracerErr: errors.New("no exporter"),
			validateFunc: func(got result) {
				s.EqualError(got.err, "start the tracer: no exporter")
			},
		},
		{
			name:   "when the controller cannot start, it is the error",
			newErr: errors.New("no NATS"),
			validateFunc: func(got result) {
				s.EqualError(got.err, "start the controller: no NATS")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var stopped bool
			var opts int
			cfg := config.Config{}
			cfg.Controller.Metrics = config.MetricsServer{Enabled: tc.metrics, Host: "127.0.0.1"}
			if tc.metricsTLS {
				cfg.Controller.Metrics.TLS = config.ServerTLS{Enabled: true}
				cfg.Controller.PKI.KeyDir = s.T().TempDir()
			}
			if tc.badMetricsCert {
				cfg.Controller.Metrics.TLS = config.ServerTLS{
					Enabled:  true,
					CertFile: "/no/such.crt",
					KeyFile:  "/no/such.key",
				}
			}
			var log bytes.Buffer
			file := filepath.Join(s.T().TempDir(), "osapi.yaml")
			s.Require().NoError(os.WriteFile(file, []byte("agent:\n  nosuchkey: 1\n"), 0o600))
			d := controllercmd.Deps{
				Config:     cfg,
				ConfigFile: file,
				Logger:     slog.New(slog.NewTextHandler(&log, nil)),
				Version:    "v1.2.3",
				Tracer: func(context.Context, string) (func(context.Context) error, error) {
					return func(context.Context) error { stopped = true; return nil }, tc.tracerErr
				},
				NewController: func(
					_ context.Context, _ *slog.Logger, _ config.Config, o ...controller.Option,
				) (controllercmd.Controller, error) {
					opts = len(o)

					c := mocks.NewMockController(gomock.NewController(s.T()))
					c.EXPECT().SubComponents().Return(nil).AnyTimes()

					return c, tc.newErr
				},
			}

			r, err := controllercmd.Start(context.Background(), d)
			tc.validateFunc(result{
				log:     log.String(),
				cfg:     cfg,
				n:       len(r.Components),
				opts:    opts,
				err:     err,
				cleanup: func() { r.Cleanup(context.Background()) },
				stopped: &stopped,
			})
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
