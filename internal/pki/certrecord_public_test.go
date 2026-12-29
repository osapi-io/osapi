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
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type CertRecordPublicTestSuite struct {
	suite.Suite
}

func certPEM(
	der string,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(der)})
}

// twoCerts is PEM data with a certificate of first, then one of second.
func twoCerts(
	first string,
	second string,
) []byte {
	return append(certPEM(first), certPEM(second)...)
}

func (s *CertRecordPublicTestSuite) TestSignedWith() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	other, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	verify := func(key pki.PublicKey) func([]byte, []byte) bool {
		return func(data, sig []byte) bool { return pki.Verified(key, data, sig) }
	}

	rec := pki.CertRecord{
		Serial: 1, Name: "nats", Current: certPEM("a"), Next: certPEM("b"),
		StartedAt: "2026-11-26T00:00:00Z",
	}
	unsigned := rec
	rec.Sign(priv)

	isTrue := func(got bool) { s.True(got) }
	isFalse := func(got bool) { s.False(got) }

	tests := []struct {
		name         string
		unsigned     bool
		mutate       func(*pki.CertRecord)
		key          pki.PublicKey
		validateFunc func(got bool)
	}{
		{
			name:         "when it has no signature, it is not signed",
			unsigned:     true,
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its signer checks it, it is signed",
			key:          pub,
			validateFunc: isTrue,
		},
		{
			name:         "when another key checks it, it is not",
			key:          other,
			validateFunc: isFalse,
		},
		{
			name:         "when its next certificate changed, it is not",
			mutate:       func(r *pki.CertRecord) { r.Next = certPEM("c") },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its serial changed, it is not",
			mutate:       func(r *pki.CertRecord) { r.Serial = 2 },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its switch changed, it is not",
			mutate:       func(r *pki.CertRecord) { r.Switch = pki.SwitchGrace },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its requested_at changed, it is not",
			mutate:       func(r *pki.CertRecord) { r.RequestedAt = "2026-12-12T00:00:00Z" },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its refused changed, it is not",
			mutate:       func(r *pki.CertRecord) { r.Refused = "the cert_file of the operator" },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name: "when its signer signed it with no next certificate, it is signed",
			mutate: func(r *pki.CertRecord) {
				r.Next = nil
				r.Sign(priv)
			},
			key:          pub,
			validateFunc: isTrue,
		},
		{
			name: "when its signer signed a next certificate that is not PEM, it is not",
			mutate: func(r *pki.CertRecord) {
				r.Next = []byte("b")
				r.Sign(priv)
			},
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its current certificate has a second block, it is not",
			mutate:       func(r *pki.CertRecord) { r.Current = twoCerts("a", "c") },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its next certificate has a second block, it is not",
			mutate:       func(r *pki.CertRecord) { r.Next = twoCerts("b", "c") },
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name: "when its next certificate has other data before it, it is not",
			mutate: func(r *pki.CertRecord) {
				r.Next = append([]byte("data\n"), r.Next...)
			},
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name: "when its next certificate has a PEM header, it is not",
			mutate: func(r *pki.CertRecord) {
				r.Next = pem.EncodeToMemory(&pem.Block{
					Type: "CERTIFICATE", Headers: map[string]string{"a": "b"}, Bytes: []byte("b"),
				})
			},
			key:          pub,
			validateFunc: isFalse,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := rec
			if tc.unsigned {
				r = unsigned
			}
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			tc.validateFunc(r.SignedWith(verify(tc.key)))
		})
	}
}

func (s *CertRecordPublicTestSuite) TestRotating() {
	isTrue := func(got bool) { s.True(got) }
	isFalse := func(got bool) { s.False(got) }

	tests := []struct {
		name         string
		rec          pki.CertRecord
		validateFunc func(got bool)
	}{
		{
			name:         "when there is no next certificate, it is not rotating",
			rec:          pki.CertRecord{Current: certPEM("a")},
			validateFunc: isFalse,
		},
		{
			name:         "when the next certificate is the current one, it is not rotating",
			rec:          pki.CertRecord{Current: certPEM("a"), Next: certPEM("a")},
			validateFunc: isFalse,
		},
		{
			name:         "when the next certificate is new, it is rotating",
			rec:          pki.CertRecord{Current: certPEM("a"), Next: certPEM("b")},
			validateFunc: isTrue,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.rec.Rotating())
		})
	}
}

func (s *CertRecordPublicTestSuite) TestRequested() {
	tests := []struct {
		name         string
		rec          pki.CertRecord
		validateFunc func(got bool)
	}{
		{
			name:         "when it asks for a rotation and has no next, it is a request",
			rec:          pki.CertRecord{Current: certPEM("a"), RequestedAt: "t"},
			validateFunc: func(got bool) { s.True(got) },
		},
		{
			name: "when NATS offered the next certificate, it is not",
			rec: pki.CertRecord{
				Current: certPEM("a"), Next: certPEM("b"), RequestedAt: "t",
			},
			validateFunc: func(got bool) { s.False(got) },
		},
		{
			name:         "when no one asked, it is not",
			rec:          pki.CertRecord{Current: certPEM("a")},
			validateFunc: func(got bool) { s.False(got) },
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.rec.Requested())
		})
	}
}

// selfSigned is a PEM certificate of the public key of key.
func (s *CertRecordPublicTestSuite) selfSigned(
	key crypto.Signer,
) []byte {
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "nats.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	s.Require().NoError(err)

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func (s *CertRecordPublicTestSuite) TestOffer() {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	s.Require().NoError(err)
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	ecCert, rsaCert, edCert := s.selfSigned(ecKey), s.selfSigned(rsaKey), s.selfSigned(edKey)
	offer := pki.CertOffer{Serial: 3, Next: certPEM("next")}

	tests := []struct {
		name string
		// key signs the offer, and cert checks it.
		key          crypto.Signer
		cert         []byte
		mutate       func(*pki.CertOffer)
		validateFunc func(signErr error, got bool)
	}{
		{
			name: "when the key of an ECDSA certificate signed it, the certificate checks it",
			key:  ecKey, cert: ecCert,
			validateFunc: func(err error, got bool) {
				s.Require().NoError(err)
				s.True(got)
			},
		},
		{
			name: "when the key of an RSA certificate signed it, the certificate checks it",
			key:  rsaKey, cert: rsaCert,
			validateFunc: func(err error, got bool) {
				s.Require().NoError(err)
				s.True(got)
			},
		},
		{
			name: "when the key of another certificate signed it, it is not signed",
			key:  rsaKey, cert: ecCert,
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when its serial changed, it is not signed",
			key:  ecKey, cert: ecCert,
			mutate:       func(o *pki.CertOffer) { o.Serial = 4 },
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			// A next certificate that is not the signed one would make the
			// controller sign a certificate of someone else.
			name: "when its next certificate changed, it is not signed",
			key:  ecKey, cert: ecCert,
			mutate:       func(o *pki.CertOffer) { o.Next = certPEM("other") },
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when its next certificate has a second block, it is not signed",
			key:  ecKey, cert: ecCert,
			mutate:       func(o *pki.CertOffer) { o.Next = twoCerts("next", "other") },
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when its next certificate has other data after it, it is not signed",
			key:  ecKey, cert: ecCert,
			mutate:       func(o *pki.CertOffer) { o.Next = append(certPEM("next"), "data"...) },
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when its refused changed, it is not signed",
			key:  ecKey, cert: ecCert,
			mutate:       func(o *pki.CertOffer) { o.Refused = "the cert_file of the operator" },
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when the certificate is not PEM, it checks nothing",
			key:  ecKey, cert: []byte("no PEM"),
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when the certificate does not parse, it checks nothing",
			key:  ecKey, cert: certPEM("no DER"),
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when the certificate has an Ed25519 key, it checks nothing",
			key:  ecKey, cert: edCert,
			validateFunc: func(_ error, got bool) { s.False(got) },
		},
		{
			name: "when the key cannot sign a digest, the sign is an error",
			key:  edKey, cert: edCert,
			validateFunc: func(err error, _ bool) { s.Error(err) },
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			o := offer
			err := o.Sign(tt.key)
			if tt.mutate != nil {
				tt.mutate(&o)
			}
			tt.validateFunc(err, o.SignedBy(tt.cert))
		})
	}
}

func (s *CertRecordPublicTestSuite) TestCertFingerprint() {
	tests := []struct {
		name         string
		pem          []byte
		validateFunc func(got string)
	}{
		{
			name: "when it is a certificate, it is the SHA-256 of its DER",
			pem:  certPEM("a"),
			validateFunc: func(got string) {
				s.Equal(
					"SHA256:ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb",
					got,
				)
			},
		},
		{
			name: "when there is no PEM, it is empty",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when the PEM block is not a certificate, it is empty",
			pem:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY"}),
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pki.CertFingerprint(tt.pem))
		})
	}
}

func TestCertRecordPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CertRecordPublicTestSuite))
}

func (s *CertRecordPublicTestSuite) TestSignWith() {
	tests := []struct {
		name         string
		down         bool
		validateFunc func(rec pki.CertRecord, keys *pki.Manager, err error)
	}{
		{
			name: "when the signer signs the record, the key of the manager verifies it",
			validateFunc: func(rec pki.CertRecord, keys *pki.Manager, err error) {
				s.Require().NoError(err)
				s.True(rec.SignedWith(func(data []byte, sig []byte) bool {
					return pki.Verified(keys.PublicKey(), data, sig)
				}))
			},
		},
		{
			name: "when the signer does not answer, the record has no signature",
			down: true,
			validateFunc: func(rec pki.CertRecord, _ *pki.Manager, err error) {
				s.ErrorContains(err, "reach the signer")
				s.Empty(rec.Signature)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keys := heldKeys(s.T(), "controller", tc.down)
			rec := pki.CertRecord{Serial: 1, Name: "nats", Current: certPEM("a")}

			err := rec.SignWith(context.Background(), keys)

			tc.validateFunc(rec, keys, err)
		})
	}
}
