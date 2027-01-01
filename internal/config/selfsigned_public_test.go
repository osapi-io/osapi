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
package config_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
)

type SelfSignedPublicTestSuite struct {
	suite.Suite
}

func TestSelfSignedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SelfSignedPublicTestSuite))
}

// atomicWrite is the write of a self-signed certificate that a test
// replaces and puts back.
var atomicWrite = config.SelfSignedWrite

func (s *SelfSignedPublicTestSuite) TearDownTest() {
	config.SelfSignedHostname = os.Hostname
	config.SelfSignedWrite = atomicWrite
}

// cert is the certificate in file.
func (s *SelfSignedPublicTestSuite) cert(
	file string,
) *x509.Certificate {
	data, err := os.ReadFile(file)
	s.Require().NoError(err)
	block, _ := pem.Decode(data)
	c, err := x509.ParseCertificate(block.Bytes)
	s.Require().NoError(err)

	return c
}

func (s *SelfSignedPublicTestSuite) TestCertSources() {
	var c config.Config
	c.Controller.PKI.KeyDir = "/ctl"
	c.Controller.API.TLS = config.ServerTLS{CertFile: "/op/api.crt", KeyFile: "/op/api.key"}
	c.NATS.Server.KeyDir = "/nats"
	c.Agent.PKI.KeyDir = "/agent"

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a cert_file is set, it is the operator's",
			validateFunc: func() {
				got := config.CertSources(c)
				s.Require().Len(got, 5)
				s.Equal("api", got[0].Name)
				s.Equal("/op/api.crt", got[0].CertFile)
				s.False(got[0].SelfSigned)
			},
		},
		{
			name: "when no cert_file is set, it is the self-signed one in the key directory",
			validateFunc: func() {
				got := config.CertSources(c)
				metricsCert, _ := config.SelfSignedFiles("/ctl", "controller-metrics")
				s.Equal(metricsCert, got[1].CertFile)
				s.True(got[1].SelfSigned)
			},
		},
		{
			name: "when the sources are of some components, they are only theirs",
			validateFunc: func() {
				agent := config.CertSourcesOf(c, "agent")
				s.Require().Len(agent, 1)
				s.Equal("agent-metrics", agent[0].Name)
				s.Len(config.CertSourcesOf(c, "controller", "nats"), 4)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestWithCurrentSelfSigned holds that a metrics certificate follows a rename
// of the host, and stays the same while the name does (osapi-io/osapi#1493).
func (s *SelfSignedPublicTestSuite) TestWithCurrentSelfSigned() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a renamed host gets a certificate for its new name",
			validateFunc: func() {
				dir := s.T().TempDir()
				config.SelfSignedHostname = func() (string, error) { return "ubuntu-1", nil }
				first, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					dir,
					"agent-metrics",
				)
				s.Require().NoError(err)
				before := s.cert(first.CertFile)

				again, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					dir,
					"agent-metrics",
				)
				s.Require().NoError(err)
				s.Equal(
					before.Raw,
					s.cert(again.CertFile).Raw,
					"the same name keeps the certificate",
				)

				config.SelfSignedHostname = func() (string, error) { return "web-01", nil }
				renamed, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					dir,
					"agent-metrics",
				)
				s.Require().NoError(err)
				after := s.cert(renamed.CertFile)
				s.NotEqual(before.Raw, after.Raw)
				s.Contains(after.DNSNames, "web-01")
				s.NotContains(after.DNSNames, "ubuntu-1")
			},
		},
		{
			name: "a file that is not a certificate is made again",
			validateFunc: func() {
				dir := s.T().TempDir()
				config.SelfSignedHostname = func() (string, error) { return "web-01", nil }
				crt, _ := config.SelfSignedFiles(dir, "agent-metrics")
				s.Require().NoError(os.WriteFile(crt, []byte("nope"), 0o644))
				got, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					dir,
					"agent-metrics",
				)
				s.Require().NoError(err)
				s.Contains(s.cert(got.CertFile).DNSNames, "web-01")
			},
		},
		{
			name: "a cert_file of the operator and TLS off are as they are",
			validateFunc: func() {
				in := config.ServerTLS{Enabled: true, CertFile: "/etc/x.crt", KeyFile: "/etc/x.key"}
				got, err := in.WithCurrentSelfSigned(s.T().TempDir(), "agent-metrics")
				s.Require().NoError(err)
				s.Equal(in, got)
				got, err = config.ServerTLS{}.WithCurrentSelfSigned(
					s.T().TempDir(),
					"agent-metrics",
				)
				s.Require().NoError(err)
				s.Equal(config.ServerTLS{}, got)
			},
		},
		{
			name: "PEM that is not a certificate is made again",
			validateFunc: func() {
				dir := s.T().TempDir()
				config.SelfSignedHostname = func() (string, error) { return "web-01", nil }
				crt, _ := config.SelfSignedFiles(dir, "agent-metrics")
				s.Require().NoError(os.WriteFile(
					crt,
					[]byte(
						"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n",
					),
					0o644,
				))
				got, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					dir,
					"agent-metrics",
				)
				s.Require().NoError(err)
				s.Contains(s.cert(got.CertFile).DNSNames, "web-01")
			},
		},
		{
			name: "a hostname that does not read has the loopback names only",
			validateFunc: func() {
				config.SelfSignedHostname = func() (string, error) {
					return "web-01", errors.New("no name")
				}
				got, err := config.ServerTLS{
					Enabled: true,
				}.WithCurrentSelfSigned(
					s.T().TempDir(),
					"agent-metrics",
				)
				s.Require().NoError(err)
				s.Equal([]string{"localhost"}, s.cert(got.CertFile).DNSNames)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SelfSignedPublicTestSuite) TestNeedsSelfSigned() {
	tests := []struct {
		name string
		in   config.ServerTLS
		// before makes the certificate of a start before, for the host.
		before       string
		current      bool
		validateFunc func(needs bool)
	}{
		{
			name:         "when TLS is off, no certificate is due",
			validateFunc: func(needs bool) { s.False(needs) },
		},
		{
			name:         "when TLS names a cert_file, no certificate is due",
			in:           config.ServerTLS{Enabled: true, CertFile: "/etc/osapi/tls/x.crt"},
			validateFunc: func(needs bool) { s.False(needs) },
		},
		{
			name:         "when there is no certificate, it is due",
			in:           config.ServerTLS{Enabled: true},
			validateFunc: func(needs bool) { s.True(needs) },
		},
		{
			name:         "when the certificate loads, it is not due",
			in:           config.ServerTLS{Enabled: true},
			before:       "web-01",
			validateFunc: func(needs bool) { s.False(needs) },
		},
		{
			name:         "when the certificate names another host, it is due for current only",
			in:           config.ServerTLS{Enabled: true},
			before:       "ubuntu-1",
			current:      true,
			validateFunc: func(needs bool) { s.True(needs) },
		},
		{
			name:         "when the certificate names this host, it is not due for current",
			in:           config.ServerTLS{Enabled: true},
			before:       "web-01",
			current:      true,
			validateFunc: func(needs bool) { s.False(needs) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			if tc.before != "" {
				config.SelfSignedHostname = func() (string, error) { return tc.before, nil }
				_, err := config.ServerTLS{Enabled: true}.WithSelfSigned(dir, "agent-metrics")
				s.Require().NoError(err)
			}
			config.SelfSignedHostname = func() (string, error) { return "web-01", nil }

			tc.validateFunc(tc.in.NeedsSelfSigned(dir, "agent-metrics", tc.current))
		})
	}
}

func (s *SelfSignedPublicTestSuite) TestNewSelfSigned() {
	cert, key, err := config.NewSelfSigned()
	s.Require().NoError(err)
	pair, err := tls.X509KeyPair(cert, key)
	s.Require().NoError(err, "the certificate and key are a pair")
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	s.Require().NoError(err)
	s.Contains(leaf.DNSNames, "localhost")
	name := "the self-signed certificate"

	boom := errors.New("boom")
	for _, tc := range []struct {
		name    string
		set     func()
		wantErr string
	}{
		{
			name: "when the key cannot be made, it is the error",
			set: func() {
				config.SetSelfSignedFns(
					func(elliptic.Curve, io.Reader) (*ecdsa.PrivateKey, error) { return nil, boom },
					nil, nil)
			},
			wantErr: "make the key of " + name + ": boom",
		},
		{
			name: "when the certificate cannot be made, it is the error",
			set: func() {
				config.SetSelfSignedFns(nil,
					func(io.Reader, *x509.Certificate, *x509.Certificate, any, any) ([]byte, error) {
						return nil, boom
					}, nil)
			},
			wantErr: "make " + name + ": boom",
		},
		{
			name: "when the key cannot be encoded, it is the error",
			set: func() {
				config.SetSelfSignedFns(nil, nil,
					func(any) ([]byte, error) { return nil, boom })
			},
			wantErr: "encode the key of " + name + ": boom",
		},
	} {
		s.Run(tc.name, func() {
			tc.set()

			_, _, err := config.NewSelfSigned()
			s.EqualError(err, tc.wantErr)
		})
	}
}

func (s *SelfSignedPublicTestSuite) TestWithSelfSigned() {
	s.Run("TLS off is as it is", func() {
		got, err := config.ServerTLS{}.WithSelfSigned(s.T().TempDir(), "nats")
		s.Require().NoError(err)
		s.Equal(config.ServerTLS{}, got)
	})
	s.Run("a cert_file of the operator is kept", func() {
		in := config.ServerTLS{Enabled: true, CertFile: "/etc/x.crt", KeyFile: "/etc/x.key"}
		got, err := in.WithSelfSigned(s.T().TempDir(), "nats")
		s.Require().NoError(err)
		s.Equal(in, got)
	})
	s.Run("a certificate that a crash cut short is made again", func() {
		dir := s.T().TempDir()
		first, err := config.ServerTLS{Enabled: true}.WithSelfSigned(dir, "api")
		s.Require().NoError(err)
		data, err := os.ReadFile(first.CertFile)
		s.Require().NoError(err)
		s.Require().NoError(os.WriteFile(first.CertFile, data[:len(data)/2], 0o644))

		got, err := config.ServerTLS{Enabled: true}.WithSelfSigned(dir, "api")
		s.Require().NoError(err)
		_, err = tls.LoadX509KeyPair(got.CertFile, got.KeyFile)
		s.NoError(err, "the pair loads again")
	})
	s.Run("TLS on with no cert_file makes the certificate, for the host and each URL", func() {
		config.SelfSignedHostname = func() (string, error) { return "web-01", nil }
		dir := s.T().TempDir()
		got, err := config.ServerTLS{Enabled: true}.WithSelfSigned(
			dir, "nats", "tls://nats.example.com:4222", "https://192.0.2.5", "::bad",
		)
		s.Require().NoError(err)
		s.Equal(filepath.Join(dir, "nats.crt"), got.CertFile)
		s.Equal(filepath.Join(dir, "nats.key"), got.KeyFile)
		c := s.cert(got.CertFile)
		s.ElementsMatch([]string{"localhost", "web-01", "nats.example.com"}, c.DNSNames)
		s.Len(c.IPAddresses, 3, "127.0.0.1, ::1 and 192.0.2.5")
		info, err := os.Stat(got.KeyFile)
		s.Require().NoError(err)
		s.Equal(os.FileMode(0o600), info.Mode().Perm())

		// A second start serves the same certificate.
		again, err := config.ServerTLS{Enabled: true}.WithSelfSigned(dir, "nats")
		s.Require().NoError(err)
		s.Equal(c.Raw, s.cert(again.CertFile).Raw)
	})
	s.Run("a host with no name has the loopback names only", func() {
		config.SelfSignedHostname = func() (string, error) { return "", nil }
		got, err := config.ServerTLS{Enabled: true}.WithSelfSigned(s.T().TempDir(), "api")
		s.Require().NoError(err)
		s.Equal([]string{"localhost"}, s.cert(got.CertFile).DNSNames)
	})
	s.Run("a hostname that does not read has the loopback names only", func() {
		config.SelfSignedHostname = func() (string, error) { return "web-01", errors.New("no name") }
		got, err := config.ServerTLS{Enabled: true}.WithSelfSigned(s.T().TempDir(), "api")
		s.Require().NoError(err)
		s.Equal([]string{"localhost"}, s.cert(got.CertFile).DNSNames)
		config.SelfSignedHostname = os.Hostname
	})
	s.Run("a key directory that cannot be made is the error", func() {
		blocked := filepath.Join(s.T().TempDir(), "file")
		s.Require().NoError(os.WriteFile(blocked, nil, 0o600))
		_, err := config.ServerTLS{
			Enabled: true,
		}.WithSelfSigned(
			filepath.Join(blocked, "pki"),
			"api",
		)
		s.ErrorContains(err, "make the key directory")
	})
	s.Run("a key that cannot be made is the error", func() {
		config.SetSelfSignedFns(
			func(elliptic.Curve, io.Reader) (*ecdsa.PrivateKey, error) {
				return nil, errors.New("no entropy")
			}, nil, nil)
		_, err := config.ServerTLS{Enabled: true}.WithSelfSigned(s.T().TempDir(), "api")
		s.ErrorContains(err, "make the key of")
	})
	s.Run("a key that cannot be written is the error", func() {
		config.SelfSignedWrite = func(string, []byte, os.FileMode) error { return errors.New("disk full") }
		_, err := config.ServerTLS{Enabled: true}.WithSelfSigned(s.T().TempDir(), "api")
		s.ErrorContains(err, "write the key of")
	})
	s.Run("a certificate that cannot be written is the error", func() {
		config.SelfSignedWrite = func(name string, data []byte, perm os.FileMode) error {
			if filepath.Ext(name) == ".crt" {
				return errors.New("disk full")
			}

			return os.WriteFile(name, data, perm)
		}
		_, err := config.ServerTLS{Enabled: true}.WithSelfSigned(s.T().TempDir(), "api")
		s.ErrorContains(err, "api.crt: disk full")
	})
}

func (s *SelfSignedPublicTestSuite) TearDownSubTest() {
	config.ResetSelfSignedFns()
}
