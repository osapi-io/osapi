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

package bus_test

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
)

type ServedCertPublicTestSuite struct {
	suite.Suite
}

func TestServedCertPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServedCertPublicTestSuite))
}

// tlsServer starts an embedded NATS server with its self-signed
// certificate, and is the connection to it and the file of the
// certificate.
func (s *ServedCertPublicTestSuite) tlsServer() (config.NATSConnection, string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := l.Addr().(*net.TCPAddr).Port
	s.Require().NoError(l.Close())
	keyDir := s.T().TempDir()
	cfg := config.NATS{
		Server: config.NATSServer{
			Host: "127.0.0.1", Port: port, StoreDir: s.T().TempDir(), KeyDir: keyDir,
			Namespace: "test", Auth: config.NATSServerAuth{Type: "none"},
			TLS: config.ServerTLS{Enabled: true},
		},
		Stream: config.NATSStream{
			Name: "JOBS", Subjects: "jobs.>", MaxAge: "1h", Storage: "memory", Replicas: 1,
		},
		KV:  config.NATSKV{Bucket: "job-queue"},
		DLQ: config.NATSDLQ{MaxAge: "24h", Storage: "memory", Replicas: 1},
	}
	srv, err := server.New(context.Background(), slog.New(slog.DiscardHandler), cfg,
		sdkmetric.NewMeterProvider())
	s.Require().NoError(err)
	s.T().Cleanup(func() { srv.Stop(context.Background()) })
	certFile, _ := config.SelfSignedFiles(config.NATSTLSDir(keyDir), "nats")

	return config.NATSConnection{
		URLs: []string{"tls://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port))},
	}, certFile
}

func (s *ServedCertPublicTestSuite) TestServedCert() {
	conn, certFile := s.tlsServer()
	served, err := os.ReadFile(certFile)
	s.Require().NoError(err)
	other, _, err := config.NewSelfSigned()
	s.Require().NoError(err)
	otherFile := filepath.Join(s.T().TempDir(), "other.crt")
	s.Require().NoError(os.WriteFile(otherFile, other, 0o600))

	tests := []struct {
		name         string
		tls          config.ClientTLS
		validateFunc func(cert []byte, err error)
	}{
		{
			name: "it is the certificate that the server serves, which the connection trusts",
			tls:  config.ClientTLS{Enabled: true, CAFile: certFile},
			validateFunc: func(cert []byte, err error) {
				s.Require().NoError(err)
				s.Equal(pki.CertFingerprint(served), pki.CertFingerprint(cert))
			},
		},
		{
			name: "with insecure_skip_verify, it is the certificate that the server serves",
			tls:  config.ClientTLS{Enabled: true, InsecureSkipVerify: true},
			validateFunc: func(cert []byte, err error) {
				s.Require().NoError(err)
				s.Equal(pki.CertFingerprint(served), pki.CertFingerprint(cert))
			},
		},
		{
			name: "a certificate that the connection does not trust is an error",
			tls:  config.ClientTLS{Enabled: true, CAFile: otherFile},
			validateFunc: func(cert []byte, err error) {
				s.ErrorContains(err, "read the certificate that NATS serves")
				s.Nil(cert)
			},
		},
		{
			name: "with no TLS, NATS serves no certificate",
			validateFunc: func(_ []byte, err error) {
				s.ErrorIs(err, bus.ErrNoTLS)
			},
		},
		{
			name: "a client certificate that does not load is an error",
			tls: config.ClientTLS{
				Enabled:  true,
				CertFile: "/no/such.crt",
				KeyFile:  "/no/such.key",
			},
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "nats tls")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c := conn
			c.TLS = tc.tls

			tc.validateFunc(bus.ServedCert(context.Background(), c))
		})
	}
}
