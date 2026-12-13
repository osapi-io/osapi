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

package pki_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/fips140"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type CertPublicTestSuite struct {
	suite.Suite
}

func TestCertPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CertPublicTestSuite))
}

// certNotBefore is when the certificates of certPEM start to be valid.
var certNotBefore = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// certPEM is a self-signed certificate of key, signed with alg, valid for
// a day from now, for web-01 and 192.0.2.1. FIPS 140-3 mode does not make a
// certificate with an algorithm that it does not approve, so a test that
// runs with GODEBUG=fips140=only makes it without the enforcement.
func (s *CertPublicTestSuite) certPEM(
	key crypto.Signer,
	alg x509.SignatureAlgorithm,
) []byte {
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(49 * time.Hour),
		NotBefore:          certNotBefore,
		Subject:            pkix.Name{CommonName: "web-01"},
		SignatureAlgorithm: alg, DNSNames: []string{"web-01"},
		IPAddresses: []net.IP{net.ParseIP("192.0.2.1")},
	}
	var der []byte
	var err error
	fips140.WithoutEnforcement(func() {
		der, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	})
	s.Require().NoError(err)

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func (s *CertPublicTestSuite) TestReadCert() {
	p256, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	p224, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	s.Require().NoError(err)
	var rsa1024 *rsa.PrivateKey
	fips140.WithoutEnforcement(func() { rsa1024, err = rsa.GenerateKey(rand.Reader, 1024) })
	s.Require().NoError(err)
	rsa2048, err := rsa.GenerateKey(rand.Reader, 2048)
	s.Require().NoError(err)
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	tests := []struct {
		name string
		key  crypto.Signer
		alg  x509.SignatureAlgorithm
		want string
		fips bool
	}{
		{"ECDSA P-256", p256, x509.ECDSAWithSHA256, "ECDSA P-256", true},
		{"ECDSA P-224", p224, x509.ECDSAWithSHA256, "ECDSA P-224", false},
		{"RSA 2048", rsa2048, x509.SHA256WithRSA, "RSA 2048", true},
		{"RSA of less than 2048 bits", rsa1024, x509.SHA256WithRSA, "RSA 1024", false},
		{"a signature with SHA-1", rsa2048, x509.SHA1WithRSA, "RSA 2048", false},
		{"Ed25519", ed, x509.PureEd25519, "Ed25519", true},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fsys := memfs.New()
			s.Require().NoError(fsys.WriteFile("/api.crt", s.certPEM(tt.key, tt.alg), 0o644))
			got, err := pki.ReadCert(fsys, pki.CertSource{
				Name: "api", Component: "controller", CertFile: "/api.crt", SelfSigned: true,
			}, time.Now())
			s.Require().NoError(err)
			s.Equal(pki.CertOK, got.State)
			s.Equal(tt.want, got.Key)
			s.Equal(tt.fips, *got.FIPS)
			s.Equal("self-signed", got.Source)
			s.Equal([]string{"web-01", "192.0.2.1"}, got.Names)
			s.Equal("CN=web-01", got.Subject)
			s.Equal("CN=web-01", got.Issuer)
			s.Equal(certNotBefore, got.NotBefore)
			s.Equal(2, *got.DaysLeft)
			s.Contains(got.Fingerprint, "SHA256:")
		})
	}
}

func (s *CertPublicTestSuite) TestReadCerts() {
	p256, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	fsys := memfs.New()
	s.Require().NoError(fsys.WriteFile("/api.crt", s.certPEM(p256, x509.ECDSAWithSHA256), 0o644))
	s.Require().NoError(fsys.WriteFile("/bad.crt", []byte("not a certificate"), 0o644))
	s.Require().NoError(fsys.WriteFile("/junk.crt",
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("junk")}), 0o644))

	tests := []struct {
		name         string
		source       pki.CertSource
		validateFunc func(got pki.Cert)
	}{
		{
			name:   "when cert_file has a certificate, it is read from cert_file",
			source: pki.CertSource{Name: "api", Component: "controller", CertFile: "/api.crt"},
			validateFunc: func(got pki.Cert) {
				s.Equal(pki.CertOK, got.State)
				s.Equal("cert_file", got.Source)
			},
		},
		{
			name: "when a self-signed certificate is missing, it is not made",
			source: pki.CertSource{
				Name: "nats", Component: "nats", CertFile: "/nats.crt", SelfSigned: true,
			},
			validateFunc: func(got pki.Cert) {
				s.Equal(pki.CertNotMade, got.State)
				s.Equal("self-signed", got.Source)
			},
		},
		{
			name:   "when the file has no PEM certificate, it is unreadable",
			source: pki.CertSource{Name: "bad", Component: "agent", CertFile: "/bad.crt"},
			validateFunc: func(got pki.Cert) {
				s.Equal("unreadable: /bad.crt: no PEM certificate", got.State)
			},
		},
		{
			name:   "when the PEM block is not a certificate, it is unreadable",
			source: pki.CertSource{Name: "junk", Component: "agent", CertFile: "/junk.crt"},
			validateFunc: func(got pki.Cert) {
				s.Contains(got.State, "unreadable: /junk.crt: ")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := pki.ReadCerts(fsys, []pki.CertSource{tt.source}, time.Now())
			s.Require().Len(got, 1)
			tt.validateFunc(got[0])
		})
	}
}
