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
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/tlspolicy"
)

// TLSPublicTestSuite writes its certificates with os, not avfs: ClientTLS,
// ServerTLS and the certificate reloader read the files of their config
// with os.ReadFile and os.Stat, so a file in memory is not one that they can
// read.
type TLSPublicTestSuite struct {
	suite.Suite
}

func (s *TLSPublicTestSuite) TestClientConfig() {
	cert, key := writeCert(s.T())
	notPEM := filepath.Join(s.T().TempDir(), "not.pem")
	s.Require().NoError(os.WriteFile(notPEM, []byte("not a certificate"), 0o600))
	server, err := config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}.Config()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		c            config.ClientTLS
		noSystem     bool
		validateFunc func(*tls.Config, error)
	}{
		{
			name: "when nothing is set, it trusts the system roots, with only approved suites and groups",
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.Nil(got.RootCAs)
				s.Equal(uint16(tls.VersionTLS12), got.MinVersion)
				s.True(tlspolicy.Approved(got, false))
			},
		},
		{
			name: "when it has a CA, a client certificate and a server name, it uses each",
			c: config.ClientTLS{
				CAFile:     cert,
				CertFile:   cert,
				KeyFile:    key,
				ServerName: "api.lab",
			},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.NotNil(got.RootCAs)
				s.Len(got.Certificates, 1)
				s.Equal("api.lab", got.ServerName)
			},
		},
		{
			name:     "when the system roots cannot be read, it trusts the CA alone",
			c:        config.ClientTLS{CAFile: cert},
			noSystem: true,
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				pemData, err := os.ReadFile(cert)
				s.Require().NoError(err)
				want := x509.NewCertPool()
				s.Require().True(want.AppendCertsFromPEM(pemData))
				s.True(want.Equal(got.RootCAs))
			},
		},
		{
			name: "when it skips the check, the config says so",
			c:    config.ClientTLS{InsecureSkipVerify: true},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.True(got.InsecureSkipVerify)
			},
		},
		{
			name: "when it has a fingerprint, it connects to the server whose certificate has it, and reads no CA",
			c: config.ClientTLS{
				Fingerprint: fingerprint(s.T(), cert),
				CAFile:      "/no/such/ca.crt",
			},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.Nil(got.RootCAs)
				s.NoError(handshake(server, got))
			},
		},
		{
			name: "when the server has another certificate than the fingerprint, the error says that the pin is old",
			c:    config.ClientTLS{Fingerprint: "SHA256:" + strings.Repeat("0", 64)},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				err = handshake(server, got)
				s.ErrorContains(err, "the pin is old")
				s.ErrorContains(err, "run osapi cluster apply again")
			},
		},
		{
			name: "when it has a fingerprint and skips the check, it still checks the fingerprint",
			c: config.ClientTLS{
				Fingerprint: "SHA256:" + strings.Repeat("0", 64), InsecureSkipVerify: true,
			},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.ErrorContains(handshake(server, got), "tls.fingerprint pins")
			},
		},
		{
			name: "when it has a fingerprint and the server shows no certificate, it is an error",
			c:    config.ClientTLS{Fingerprint: fingerprint(s.T(), cert)},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.ErrorContains(got.VerifyConnection(tls.ConnectionState{}), "tls.fingerprint pins")
			},
		},
		{
			name: "when it has a fingerprint, a client certificate and a server name, it uses each",
			c: config.ClientTLS{
				Fingerprint: fingerprint(s.T(), cert), CertFile: cert, KeyFile: key,
				ServerName: "api.example.com",
			},
			validateFunc: func(got *tls.Config, err error) {
				s.Require().NoError(err)
				s.Len(got.Certificates, 1)
				s.Equal("api.example.com", got.ServerName)
			},
		},
		{
			name: "when the CA cannot be read, it is an error",
			c:    config.ClientTLS{CAFile: "/no/such/ca.crt"},
			validateFunc: func(_ *tls.Config, err error) {
				s.ErrorContains(err, "read ca_file")
			},
		},
		{
			name: "when the CA has no certificate, it is an error",
			c:    config.ClientTLS{CAFile: notPEM},
			validateFunc: func(_ *tls.Config, err error) {
				s.ErrorContains(err, "no PEM certificate")
			},
		},
		{
			name: "when the client certificate does not load, it is an error",
			c:    config.ClientTLS{CertFile: notPEM, KeyFile: notPEM},
			validateFunc: func(_ *tls.Config, err error) {
				s.ErrorContains(err, "load the client certificate")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.noSystem {
				config.SetSystemCertPoolFn(func() (*x509.CertPool, error) {
					return nil, errors.New("no system roots")
				})
			}
			tc.validateFunc(tc.c.Config())
		})
	}
}

func (s *TLSPublicTestSuite) TestWarn() {
	tests := []struct {
		name         string
		c            config.ClientTLS
		validateFunc func(string)
	}{
		{
			name: "when it checks the certificate, it logs no warning",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when it skips the check, it warns with the key",
			c:    config.ClientTLS{InsecureSkipVerify: true},
			validateFunc: func(got string) {
				s.Contains(got, "controller.client.tls.insecure_skip_verify")
			},
		},
		{
			name: "when it skips the check but has a fingerprint, it checks that, and logs no warning",
			c:    config.ClientTLS{InsecureSkipVerify: true, Fingerprint: "SHA256:00"},
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, nil))

			tc.c.Warn(log, "controller.client.tls")

			tc.validateFunc(buf.String())
		})
	}
}

// fingerprint is the fingerprint of the certificate in the file cert.
func fingerprint(
	t *testing.T,
	cert string,
) string {
	data, err := os.ReadFile(cert)
	require.NoError(t, err)

	return pki.CertFingerprint(data)
}

// handshake runs a TLS handshake between server and client over loopback
// TCP, and returns the client's error.
func handshake(
	server *tls.Config,
	client *tls.Config,
) error {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", server)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_ = c.(*tls.Conn).Handshake()
		_ = c.Close()
	}()
	d := &net.Dialer{Timeout: 5 * time.Second}
	c, err := tls.DialWithDialer(d, "tcp", ln.Addr().String(), client)
	if err == nil {
		_ = c.Close()
	}
	<-done

	return err
}

func (s *TLSPublicTestSuite) TearDownSubTest() {
	config.ResetSystemCertPoolFn()
}

// replace writes the certificate and key of from over to, a second later,
// so that a reader that compares modification times sees the change.
func (s *TLSPublicTestSuite) replace(
	fromCert string,
	fromKey string,
	toCert string,
	toKey string,
) {
	for _, f := range [][2]string{{fromCert, toCert}, {fromKey, toKey}} {
		data, err := os.ReadFile(f[0])
		s.Require().NoError(err)
		s.Require().NoError(os.WriteFile(f[1], data, 0o600))
		later := time.Now().Add(time.Second)
		s.Require().NoError(os.Chtimes(f[1], later, later))
	}
}

// leaf is the leaf of the certificate that server serves now, or nil with no
// server.
func (s *TLSPublicTestSuite) leaf(
	server *tls.Config,
) []byte {
	if server == nil {
		return nil
	}
	got, err := server.GetCertificate(&tls.ClientHelloInfo{})
	s.Require().NoError(err)

	return got.Certificate[0]
}

// tlsFixture is a server with its certificate, a second pair to put in its
// place, and a ca_file that holds the first certificate.
type tlsFixture struct {
	cert    string
	key     string
	next    string
	nextKey string
	ca      string
	server  *tls.Config
}

// fixture writes a fixture whose certificate names names, and whose second
// pair names nextNames and nextIPs.
func (s *TLSPublicTestSuite) fixture(
	names []string,
	nextNames []string,
	nextIPs []net.IP,
) tlsFixture {
	f := tlsFixture{ca: filepath.Join(s.T().TempDir(), "ca.crt")}
	f.cert, f.key = writeCertFor(s.T(), names, nil)
	f.next, f.nextKey = writeCertFor(s.T(), nextNames, nextIPs)
	current, err := os.ReadFile(f.cert)
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(f.ca, current, 0o600))
	f.server, err = config.ServerTLS{Enabled: true, CertFile: f.cert, KeyFile: f.key}.Config()
	s.Require().NoError(err)

	return f
}

func (s *TLSPublicTestSuite) TestServerConfig() {
	tests := []struct {
		name         string
		tls          func(cert, key string) config.ServerTLS
		change       func(cert, key string)
		validateFunc func(got *tls.Config, err error, first []byte)
	}{
		{
			name: "when TLS is off, it serves plain HTTP",
			tls: func(string, string) config.ServerTLS {
				return config.ServerTLS{}
			},
			validateFunc: func(got *tls.Config, err error, _ []byte) {
				s.Require().NoError(err)
				s.Nil(got)
			},
		},
		{
			name: "when TLS is on with no files, it fails",
			tls: func(string, string) config.ServerTLS {
				return config.ServerTLS{Enabled: true}
			},
			validateFunc: func(_ *tls.Config, err error, _ []byte) {
				s.ErrorContains(err, "tls.enabled needs cert_file and key_file")
			},
		},
		{
			name: "when cert_file does not read, it fails",
			tls: func(_, key string) config.ServerTLS {
				return config.ServerTLS{Enabled: true, CertFile: key + ".missing", KeyFile: key}
			},
			validateFunc: func(_ *tls.Config, err error, _ []byte) {
				s.ErrorContains(err, "read the server certificate")
			},
		},
		{
			name: "when cert_file is not a certificate, it fails",
			tls: func(_, key string) config.ServerTLS {
				return config.ServerTLS{Enabled: true, CertFile: key, KeyFile: key}
			},
			validateFunc: func(_ *tls.Config, err error, _ []byte) {
				s.ErrorContains(err, "load the server certificate")
			},
		},
		{
			name: "when the files are unchanged, it serves the same certificate",
			tls:  enabledServer,
			validateFunc: func(got *tls.Config, err error, first []byte) {
				s.Require().NoError(err)
				s.Equal(first, s.leaf(got))
			},
		},
		{
			name: "when TLS is on, it serves what Negotiation says",
			tls:  enabledServer,
			validateFunc: func(got *tls.Config, err error, _ []byte) {
				s.Require().NoError(err)
				s.Equal(uint16(tls.VersionTLS12), got.MinVersion)
			},
		},
		{
			name: "when the certificate is replaced right after a handshake, the next handshake serves the new one",
			tls:  enabledServer,
			change: func(cert, key string) {
				other, otherKey := writeCert(s.T())
				s.replace(other, otherKey, cert, key)
			},
			validateFunc: func(got *tls.Config, err error, first []byte) {
				s.Require().NoError(err)
				s.NotEqual(first, s.leaf(got))
			},
		},
		{
			name: "when the new pair does not load, it keeps the last one",
			tls:  enabledServer,
			change: func(cert, _ string) {
				s.Require().NoError(os.WriteFile(cert, []byte("not a certificate"), 0o600))
				later := time.Now().Add(2 * time.Second)
				s.Require().NoError(os.Chtimes(cert, later, later))
			},
			validateFunc: func(got *tls.Config, err error, first []byte) {
				s.Require().NoError(err)
				s.Equal(first, s.leaf(got))
			},
		},
		{
			name: "when a file is missing, it keeps the last one",
			tls:  enabledServer,
			change: func(cert, _ string) {
				s.Require().NoError(os.Remove(cert))
			},
			validateFunc: func(got *tls.Config, err error, first []byte) {
				s.Require().NoError(err)
				s.Equal(first, s.leaf(got))
			},
		},
		{
			// A copy such as cp -p keeps the time of the file: the reloader
			// compares the content.
			name: "when a copy keeps the time of the file, it serves the copy",
			tls:  enabledServer,
			change: func(cert, key string) {
				other, otherKey := writeCert(s.T())
				for _, f := range [][2]string{{other, cert}, {otherKey, key}} {
					fi, err := os.Stat(f[1])
					s.Require().NoError(err)
					data, err := os.ReadFile(f[0])
					s.Require().NoError(err)
					s.Require().NoError(os.WriteFile(f[1], data, 0o600))
					s.Require().NoError(os.Chtimes(f[1], fi.ModTime(), fi.ModTime()))
				}
			},
			validateFunc: func(got *tls.Config, err error, first []byte) {
				s.Require().NoError(err)
				s.NotEqual(first, s.leaf(got))
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			cert, key := writeCert(s.T())
			got, err := tc.tls(cert, key).Config()
			first := s.leaf(got)
			if tc.change != nil {
				tc.change(cert, key)
			}
			tc.validateFunc(got, err, first)
		})
	}
}

func (s *TLSPublicTestSuite) TestNegotiation() {
	tests := []struct {
		name         string
		tls          config.ServerTLS
		validateFunc func(*tls.Config)
	}{
		{
			name: "when TLS is off, it negotiates nothing",
			validateFunc: func(got *tls.Config) {
				s.Nil(got)
			},
		},
		{
			name: "when TLS is on, it negotiates only approved suites and groups",
			tls:  config.ServerTLS{Enabled: true},
			validateFunc: func(got *tls.Config) {
				s.True(tlspolicy.Approved(got, true))
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.tls.Negotiation())
		})
	}
}

func (s *TLSPublicTestSuite) TestDial() {
	tests := []struct {
		name         string
		tls          func(f tlsFixture) config.ClientTLS
		host         string
		change       func(f tlsFixture)
		validateFunc func(got *tls.Config, err error, f tlsFixture)
	}{
		{
			name: "when TLS is off, it reads nothing",
			tls: func(tlsFixture) config.ClientTLS {
				return config.ClientTLS{CAFile: "/no/such/ca.crt"}
			},
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.Nil(got)
			},
		},
		{
			name: "when server_name is set, it names the server",
			tls: func(tlsFixture) config.ClientTLS {
				return config.ClientTLS{Enabled: true, ServerName: "hub.lab"}
			},
			host: "192.0.2.1",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.Equal("hub.lab", got.ServerName)
			},
		},
		{
			name: "when there is no ca_file, crypto/tls checks the system roots",
			tls: func(tlsFixture) config.ClientTLS {
				return config.ClientTLS{Enabled: true}
			},
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.Nil(got.VerifyConnection)
			},
		},
		{
			name: "when ca_file is missing, it fails",
			tls: func(tlsFixture) config.ClientTLS {
				return config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.crt"}
			},
			host: "hub.lab",
			validateFunc: func(_ *tls.Config, err error, _ tlsFixture) {
				s.ErrorContains(err, "read ca_file")
			},
		},
		{
			name: "when ca_file is missing with insecure_skip_verify, it fails",
			tls: func(tlsFixture) config.ClientTLS {
				return config.ClientTLS{
					Enabled:            true,
					CAFile:             "/no/such/ca.crt",
					InsecureSkipVerify: true,
				}
			},
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.ErrorContains(err, "read ca_file")
				s.Nil(got)
			},
		},
		{
			name: "when insecure_skip_verify is set, it checks nothing",
			tls: func(f tlsFixture) config.ClientTLS {
				return config.ClientTLS{Enabled: true, CAFile: f.ca, InsecureSkipVerify: true}
			},
			host: "localhost",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.Nil(got.VerifyConnection)
			},
		},
		{
			name: "when the certificate of the server is in ca_file, it trusts the server",
			tls:  caClient,
			host: "localhost",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name: "when the certificate does not name the host, it fails",
			tls:  caClient,
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.Error(handshake(f.server, got))
			},
		},
		{
			name: "when there is a fingerprint and a ca_file, the fingerprint wins, with no check of the name",
			tls: func(f tlsFixture) config.ClientTLS {
				return config.ClientTLS{
					Enabled: true, CAFile: f.ca, Fingerprint: fingerprint(s.T(), f.cert),
				}
			},
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name: "when ca_file has the certificate of the server and the fingerprint is of another, it fails",
			tls: func(f tlsFixture) config.ClientTLS {
				return config.ClientTLS{
					Enabled: true, CAFile: f.ca, Fingerprint: fingerprint(s.T(), f.next),
				}
			},
			host: "localhost",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.ErrorContains(handshake(f.server, got), "tls.fingerprint pins")
			},
		},
		{
			name: "when the server has a new certificate that ca_file does not have, it fails",
			tls:  caClient,
			host: "localhost",
			change: func(f tlsFixture) {
				s.replace(f.next, f.nextKey, f.cert, f.key)
			},
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.Error(handshake(f.server, got))
			},
		},
		{
			name: "when ca_file gains the new certificate, the same config trusts it",
			tls:  caClient,
			host: "localhost",
			change: func(f tlsFixture) {
				current, err := os.ReadFile(f.cert)
				s.Require().NoError(err)
				nextPEM, err := os.ReadFile(f.next)
				s.Require().NoError(err)
				s.replace(f.next, f.nextKey, f.cert, f.key)
				s.Require().NoError(os.WriteFile(f.ca, append(current, nextPEM...), 0o600))
			},
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.NoError(handshake(f.server, got))
			},
		},
		{
			// A rotation renames the new pair into place, and a client on the
			// host trusts the new file as its ca_file (osapi-io/osapi#2169).
			name: "when the certificate and ca_file are rotated together, the next handshake trusts the new one at once",
			tls:  caClient,
			host: "localhost",
			change: func(f tlsFixture) {
				s.replace(f.next, f.nextKey, f.cert, f.key)
				nextPEM, err := os.ReadFile(f.next)
				s.Require().NoError(err)
				s.Require().NoError(os.WriteFile(f.ca, nextPEM, 0o600))
			},
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name: "when the chain has an intermediate, it checks the intermediate too",
			tls:  caClient,
			host: "localhost",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				data, err := os.ReadFile(f.cert)
				s.Require().NoError(err)
				block, _ := pem.Decode(data)
				leaf, err := x509.ParseCertificate(block.Bytes)
				s.Require().NoError(err)
				s.NoError(got.VerifyConnection(tls.ConnectionState{
					PeerCertificates: []*x509.Certificate{leaf, leaf},
				}))
			},
		},
		{
			name: "when ca_file is not PEM at the handshake, it fails",
			tls:  caClient,
			host: "localhost",
			change: func(f tlsFixture) {
				s.Require().NoError(os.WriteFile(f.ca, []byte("not a certificate"), 0o600))
			},
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.ErrorContains(handshake(f.server, got), "no PEM certificate")
			},
		},
		{
			name: "when ca_file is gone at the handshake, it fails",
			tls:  caClient,
			host: "localhost",
			change: func(f tlsFixture) {
				s.Require().NoError(os.Remove(f.ca))
			},
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.ErrorContains(handshake(f.server, got), "read ca_file")
			},
		},
		{
			name: "when the connection dialed a host by name, it checks that name, not the list",
			tls:  caClient,
			host: "hub.lab",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				// nats.go names each server of a list in the handshake.
				got.ServerName = "localhost"
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name: "when the connection has no name and no host, it fails",
			tls:  caClient,
			host: "",
			validateFunc: func(got *tls.Config, err error, f tlsFixture) {
				s.Require().NoError(err)
				s.ErrorContains(
					handshake(f.server, got),
					"certificate is valid for localhost, not ",
				)
			},
		},
		{
			name: "when the server sends no certificate, it fails",
			tls:  caClient,
			host: "localhost",
			validateFunc: func(got *tls.Config, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.ErrorContains(got.VerifyConnection(tls.ConnectionState{}), "no certificate")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := s.fixture([]string{"localhost"}, []string{"localhost"}, nil)
			got, err := tc.tls(f).Dial(tc.host)
			if tc.change != nil {
				tc.change(f)
			}
			tc.validateFunc(got, err, f)
		})
	}
}

func (s *TLSPublicTestSuite) TestSelfClient() {
	tests := []struct {
		name         string
		server       func(f tlsFixture) *tls.Config
		change       func(f tlsFixture)
		validateFunc func(got *tls.Config, f tlsFixture)
	}{
		{
			name: "when there is no TLS, it is plain text",
			server: func(tlsFixture) *tls.Config {
				return nil
			},
			validateFunc: func(got *tls.Config, _ tlsFixture) {
				s.Nil(got)
			},
		},
		{
			name:   "when TLS is on, it offers only approved suites and groups",
			server: fixtureServer,
			validateFunc: func(got *tls.Config, _ tlsFixture) {
				s.True(tlspolicy.Approved(got, false))
			},
		},
		{
			name:   "when the server serves its own certificate, it trusts it",
			server: fixtureServer,
			validateFunc: func(got *tls.Config, f tlsFixture) {
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name:   "when the server loads a new certificate, it trusts the new one",
			server: fixtureServer,
			change: func(f tlsFixture) {
				s.replace(f.next, f.nextKey, f.cert, f.key)
			},
			validateFunc: func(got *tls.Config, f tlsFixture) {
				s.NoError(handshake(f.server, got))
			},
		},
		{
			name:   "when a different server answers, it fails",
			server: fixtureServer,
			validateFunc: func(got *tls.Config, _ tlsFixture) {
				stranger, strangerKey := writeCert(s.T())
				other, err := config.ServerTLS{
					Enabled:  true,
					CertFile: stranger,
					KeyFile:  strangerKey,
				}.Config()
				s.Require().NoError(err)
				s.ErrorContains(handshake(other, got), "not its own")
			},
		},
		{
			name:   "when the server sends no certificate, it fails",
			server: fixtureServer,
			validateFunc: func(got *tls.Config, _ tlsFixture) {
				s.ErrorContains(got.VerifyConnection(tls.ConnectionState{}), "not its own")
			},
		},
		{
			name: "when the server cannot load its certificate, it fails with that error",
			server: func(tlsFixture) *tls.Config {
				return &tls.Config{
					GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
						return nil, os.ErrNotExist
					},
				}
			},
			validateFunc: func(got *tls.Config, _ tlsFixture) {
				s.ErrorIs(got.VerifyConnection(tls.ConnectionState{}), os.ErrNotExist)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := s.fixture([]string{"hub.lab"}, nil, []net.IP{net.IPv4(10, 0, 0, 1)})
			got := config.SelfClient(tc.server(f))
			if tc.change != nil {
				tc.change(f)
			}
			tc.validateFunc(got, f)
		})
	}
}

// enabledServer is a server config with TLS on and the pair cert and key.
func enabledServer(
	cert string,
	key string,
) config.ServerTLS {
	return config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}
}

// caClient is a client config with TLS on that trusts the ca_file of f.
func caClient(
	f tlsFixture,
) config.ClientTLS {
	return config.ClientTLS{Enabled: true, CAFile: f.ca}
}

// fixtureServer is the server of f.
func fixtureServer(
	f tlsFixture,
) *tls.Config {
	return f.server
}

func (s *TLSPublicTestSuite) TestAddress() {
	tests := []struct {
		name string
		tls  bool
		want string
	}{
		{name: "when TLS is off, it is http", want: "http://0.0.0.0:9091"},
		{name: "when TLS is on, it is https", tls: true, want: "https://0.0.0.0:9091"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := config.MetricsServer{Host: "0.0.0.0", Port: 9091}
			m.TLS.Enabled = tc.tls
			s.Equal(tc.want, m.Address())
		})
	}
}

func TestTLSPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TLSPublicTestSuite))
}

// writeCert writes a self-signed certificate for localhost and its key, and
// returns their paths.
func writeCert(
	t *testing.T,
) (string, string) {
	return writeCertFor(t, []string{"localhost"}, nil)
}

// writeCertFor writes a self-signed certificate for names and ips and its
// key, and returns their paths.
func writeCertFor(
	t *testing.T,
	names []string,
	ips []net.IP,
) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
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
		DNSNames:              names,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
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

func (s *TLSPublicTestSuite) TestCACerts() {
	tests := []struct {
		name         string
		file         func(f tlsFixture) string
		validateFunc func(certs []*x509.Certificate, err error, f tlsFixture)
	}{
		{
			name: "when ca_file has certificates and a key, it is each certificate",
			file: func(f tlsFixture) string {
				cert, err := os.ReadFile(f.cert)
				s.Require().NoError(err)
				next, err := os.ReadFile(f.next)
				s.Require().NoError(err)
				key, err := os.ReadFile(f.key)
				s.Require().NoError(err)
				file := filepath.Join(s.T().TempDir(), "both.crt")
				s.Require().NoError(os.WriteFile(file, slices.Concat(cert, key, next), 0o600))

				return file
			},
			validateFunc: func(certs []*x509.Certificate, err error, _ tlsFixture) {
				s.Require().NoError(err)
				s.Len(certs, 2)
			},
		},
		{
			name: "when ca_file has no certificate, it fails",
			file: func(f tlsFixture) string {
				return f.key
			},
			validateFunc: func(_ []*x509.Certificate, err error, _ tlsFixture) {
				s.ErrorContains(err, "no PEM certificate")
			},
		},
		{
			name: "when ca_file is missing, it fails",
			file: func(tlsFixture) string {
				return "/no/such/ca.crt"
			},
			validateFunc: func(_ []*x509.Certificate, err error, _ tlsFixture) {
				s.ErrorContains(err, "read ca_file")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := s.fixture([]string{"localhost"}, []string{"localhost"}, nil)
			certs, err := config.ClientTLS{CAFile: tc.file(f)}.CACerts()
			tc.validateFunc(certs, err, f)
		})
	}
}
