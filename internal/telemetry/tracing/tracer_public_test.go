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

package tracing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/sdk/resource"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/telemetry/tracing"
)

type InitTracerPublicTestSuite struct {
	suite.Suite

	ctx context.Context
}

func (s *InitTracerPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
}

func (s *InitTracerPublicTestSuite) TearDownSubTest() {
	tracing.ResetResourceNewFn()
	tracing.ResetStdouttraceNewFn()
	tracing.ResetOtlptraceNewFn()
}

func (s *InitTracerPublicTestSuite) TestInitTracer() {
	tests := []struct {
		name         string
		cfg          config.TracingConfig
		setupFn      func()
		validateFunc func(func(context.Context) error, error)
	}{
		{
			name: "when disabled returns noop provider",
			cfg: config.TracingConfig{
				Enabled: false,
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Require().NoError(err)
				// With the noop provider, a span is not valid.
				_, span := otel.Tracer("test").Start(s.ctx, "test-span")
				defer span.End()
				s.False(span.SpanContext().IsValid())
				s.NoError(shutdown(s.ctx))
			},
		},
		{
			name: "when stdout exporter configured",
			cfg: config.TracingConfig{
				Enabled:  true,
				Exporter: "stdout",
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Require().NoError(err)
				_, span := otel.Tracer("test").Start(s.ctx, "test-span")
				defer span.End()
				s.True(span.SpanContext().IsValid())
				s.NoError(shutdown(s.ctx))
			},
		},
		{
			name: "when unsupported exporter returns error",
			cfg: config.TracingConfig{
				Enabled:  true,
				Exporter: "invalid",
			},
			validateFunc: func(_ func(context.Context) error, err error) {
				s.ErrorContains(err, "unsupported tracing exporter")
			},
		},
		{
			name: "when resource creation fails returns error",
			cfg: config.TracingConfig{
				Enabled: true,
			},
			setupFn: func() {
				tracing.SetResourceNewFn(func(
					_ context.Context,
					_ ...resource.Option,
				) (*resource.Resource, error) {
					return nil, errors.New("resource creation failed")
				})
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Error(err)
				s.Nil(shutdown)
				s.Contains(err.Error(), "creating resource")
			},
		},
		{
			name: "when stdout exporter creation fails returns error",
			cfg: config.TracingConfig{
				Enabled:  true,
				Exporter: "stdout",
			},
			setupFn: func() {
				tracing.SetStdouttraceNewFn(func(
					_ ...stdouttrace.Option,
				) (*stdouttrace.Exporter, error) {
					return nil, errors.New("stdout exporter failed")
				})
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Error(err)
				s.Nil(shutdown)
				s.Contains(err.Error(), "creating stdout exporter")
			},
		},
		{
			name: "when OTLP exporter configured creates valid provider",
			cfg: config.TracingConfig{
				Enabled:      true,
				Exporter:     "otlp",
				OTLPEndpoint: "localhost:4317",
			},
			setupFn: func() {
				tracing.SetOtlptraceNewFn(func(
					_ context.Context,
					_ ...otlptracegrpc.Option,
				) (*otlptrace.Exporter, error) {
					return tracing.ExportNewNoopOTLPExporter(), nil
				})
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.NoError(err)
				s.NotNil(shutdown)

				_, span := otel.Tracer("test").Start(s.ctx, "test-span")
				defer span.End()
				s.True(span.SpanContext().IsValid())

				s.NoError(shutdown(s.ctx))
			},
		},
		{
			name: "when the OTLP exporter has TLS on, it connects with TLS",
			cfg: config.TracingConfig{
				Enabled:      true,
				Exporter:     "otlp",
				OTLPEndpoint: "collector:4317",
				TLS:          config.ClientTLS{Enabled: true, ServerName: "collector"},
			},
			setupFn: func() {
				tracing.SetOtlptraceNewFn(func(
					_ context.Context,
					opts ...otlptracegrpc.Option,
				) (*otlptrace.Exporter, error) {
					// The endpoint and the TLS credentials.
					s.Len(opts, 2)

					return tracing.ExportNewNoopOTLPExporter(), nil
				})
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Require().NoError(err)
				s.NoError(shutdown(s.ctx))
			},
		},
		{
			name: "when the OTLP exporter's TLS does not load returns error",
			cfg: config.TracingConfig{
				Enabled:      true,
				Exporter:     "otlp",
				OTLPEndpoint: "collector:4317",
				TLS:          config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.crt"},
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.ErrorContains(err, "telemetry.tracing.tls")
				s.Nil(shutdown)
			},
		},
		{
			name: "when OTLP exporter creation fails returns error",
			cfg: config.TracingConfig{
				Enabled:      true,
				Exporter:     "otlp",
				OTLPEndpoint: "localhost:4317",
			},
			setupFn: func() {
				tracing.SetOtlptraceNewFn(func(
					_ context.Context,
					_ ...otlptracegrpc.Option,
				) (*otlptrace.Exporter, error) {
					return nil, errors.New("otlp exporter failed")
				})
			},
			validateFunc: func(shutdown func(context.Context) error, err error) {
				s.Error(err)
				s.Nil(shutdown)
				s.Contains(err.Error(), "creating OTLP exporter")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setupFn != nil {
				tc.setupFn()
			}

			shutdown, err := tracing.InitTracer(s.ctx, "test-service", tc.cfg)

			tc.validateFunc(shutdown, err)
		})
	}
}

func TestInitTracerPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(InitTracerPublicTestSuite))
}
