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

package metrics_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	prometheusExporter "go.opentelemetry.io/otel/exporters/prometheus"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/telemetry/metrics"
)

type ConfigPublicTestSuite struct {
	suite.Suite

	// spans are the spans that a row of TestFromConfig ended, keyDir is its
	// key directory, and pendingFile is the file of its pending entries.
	spans       *tracetest.SpanRecorder
	keyDir      string
	pendingFile string
}

func (s *ConfigPublicTestSuite) TestFromConfig() {
	tests := []struct {
		name string
		cfg  config.MetricsServer
		// before runs with the key directory before FromConfig.
		before func(keyDir string)
		// validateFunc gets the pending audit entries of the journal, or
		// "" for none.
		validateFunc func(got *metrics.Server, err error, pending string)
	}{
		{
			name: "when the config turns it off, there is no server, and no meter provider",
			cfg:  config.MetricsServer{},
			validateFunc: func(got *metrics.Server, err error, _ string) {
				s.Require().NoError(err)
				s.Nil(got)
				s.Nil(got.MeterProvider())
			},
		},
		{
			name: "when TLS is on with no certificate, it makes and serves a self-signed one, and audits it",
			cfg: config.MetricsServer{
				Enabled: true, Host: "127.0.0.1",
				TLS: config.ServerTLS{Enabled: true},
			},
			validateFunc: func(got *metrics.Server, err error, pending string) {
				s.Require().NoError(err)
				s.NotNil(got)
				s.Contains(pending, `"action":"cert.create"`)
				s.Contains(pending, `"target":"metrics"`)
				spans := s.spans.Ended()
				i := slices.IndexFunc(spans, func(sp sdktrace.ReadOnlySpan) bool {
					return sp.Name() == "metrics.cert.create"
				})
				s.Require().GreaterOrEqual(i, 0)
				certFile, keyFile := config.SelfSignedFiles(s.keyDir, "metrics")
				s.Contains(spans[i].Attributes(), attribute.String("osapi.path", certFile))
				key, err := os.ReadFile(keyFile)
				s.Require().NoError(err)
				entries, err := audittest.Pending(s.pendingFile)
				s.Require().NoError(err)
				s.Empty(audittest.Leaks(string(key), entries, spans))
			},
		},
		{
			name: "when TLS is on and the certificate is there, it makes none and audits nothing",
			cfg: config.MetricsServer{
				Enabled: true, Host: "127.0.0.1",
				TLS: config.ServerTLS{Enabled: true},
			},
			before: func(keyDir string) {
				_, err := config.ServerTLS{Enabled: true}.WithCurrentSelfSigned(keyDir, "metrics")
				s.Require().NoError(err)
			},
			validateFunc: func(got *metrics.Server, err error, pending string) {
				s.Require().NoError(err)
				s.NotNil(got)
				s.Empty(pending)
			},
		},
		{
			name: "when TLS is on with a certificate, it is made",
			cfg: config.MetricsServer{
				Enabled: true, Host: "127.0.0.1",
				TLS: func() config.ServerTLS {
					cert, key := writeCert(s.T())

					return config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}
				}(),
			},
			validateFunc: func(got *metrics.Server, err error, _ string) {
				s.Require().NoError(err)
				s.NotNil(got)
			},
		},
		{
			name: "when the config turns it on, it is made with a meter provider",
			cfg:  config.MetricsServer{Enabled: true, Host: "127.0.0.1", Port: 0},
			validateFunc: func(got *metrics.Server, err error, _ string) {
				s.Require().NoError(err)
				s.Require().NotNil(got)
				s.NotNil(got.MeterProvider())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.spans = tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
			defer otel.SetTracerProvider(previous)
			keyDir := s.T().TempDir()
			s.keyDir = keyDir
			if tc.before != nil {
				tc.before(keyDir)
			}
			p := audit.Pending{
				Dir: s.T().TempDir(), User: "agent", Log: slog.New(slog.DiscardHandler),
			}

			got, err := metrics.FromConfig(
				context.Background(), tc.cfg, keyDir, "agent.pki.key_dir", "metrics", p,
			)
			s.pendingFile = p.File()
			//nolint:errcheck // a row with no pending entry has no file, which reads as empty
			pending, _ := os.ReadFile(p.File())
			tc.validateFunc(got, err, string(pending))
		})
	}

	// A metrics server whose self-signed
	// certificate cannot be made does not start, and does not fall back to plain
	// HTTP.
	blocked := filepath.Join(s.T().TempDir(), "file")
	s.Require().NoError(os.WriteFile(blocked, nil, 0o600))
	got, err := metrics.FromConfig(context.Background(), config.MetricsServer{
		Enabled: true, Host: "127.0.0.1", TLS: config.ServerTLS{Enabled: true},
	}, filepath.Join(blocked, "pki"), "nats.server.key_dir", "metrics",
		audit.Pending{Log: slog.New(slog.DiscardHandler)})
	s.Nil(got, "no fall back to plain HTTP")
	s.ErrorContains(err, "set nats.server.key_dir to a directory",
		"the error names the config key of the key directory")

	got, err = metrics.FromConfig(context.Background(), config.MetricsServer{
		Enabled: true, Host: "127.0.0.1",
		TLS: config.ServerTLS{Enabled: true, CertFile: "/no/such.crt", KeyFile: "/no/such.key"},
	}, "", "nats.server.key_dir", "metrics", audit.Pending{Log: slog.New(slog.DiscardHandler)})
	s.Nil(got, "a certificate that does not load does not start it")
	s.ErrorContains(err, "metrics server: tls")

	// A metrics server whose exporter cannot be made
	// is the error, not a process with no metrics.
	metrics.SetPrometheusNewFn(func(
		_ ...prometheusExporter.Option,
	) (*prometheusExporter.Exporter, error) {
		return nil, errors.New("exporter error")
	})
	defer metrics.ResetPrometheusNewFn()

	noExporterGot, noExporterErr := metrics.FromConfig(
		context.Background(),
		config.MetricsServer{Enabled: true, Host: "127.0.0.1"},
		s.T().TempDir(),
		"agent.pki.key_dir",
		"metrics",
		audit.Pending{Log: slog.New(slog.DiscardHandler)},
	)
	s.Nil(noExporterGot)
	s.ErrorContains(noExporterErr, "exporter error")
}

func TestConfigPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ConfigPublicTestSuite))
}

// writeCert writes a self-signed certificate for localhost and its key, and
// returns their paths.
func writeCert(
	t *testing.T,
) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
			x509.ExtKeyUsageClientAuth,
		},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cert, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := os.WriteFile(
		cert,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		keyFile,
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	return cert, keyFile
}
