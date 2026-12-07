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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"testing"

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

func (s *CertRecordPublicTestSuite) TestSignedWith() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	other, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	verify := func(key ed25519.PublicKey) func([]byte, []byte) bool {
		return func(data, sig []byte) bool { return ed25519.Verify(key, data, sig) }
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
		key          ed25519.PublicKey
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
