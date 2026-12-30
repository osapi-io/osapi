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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type SuitePublicTestSuite struct {
	suite.Suite

	pub  pki.PublicKey
	priv pki.PrivateKey
	data []byte
	sig  []byte
}

func TestSuitePublicTestSuite(t *testing.T) {
	suite.Run(t, new(SuitePublicTestSuite))
}

func (s *SuitePublicTestSuite) SetupTest() {
	var err error
	s.pub, s.priv, err = pki.GenerateKey()
	s.Require().NoError(err)
	s.data = []byte("osapi-job-v1 payload")
	s.sig = pki.Sign(s.priv, s.data)
}

func (s *SuitePublicTestSuite) TearDownSubTest() {
	s.Require().NoError(pki.UseSuite("hybrid"))
}

func (s *SuitePublicTestSuite) TearDownTest() {
	pki.ResetSuites()
}

// with is sig with b at offset i.
func with(
	sig []byte,
	i int,
	b byte,
) []byte {
	out := append([]byte(nil), sig...)
	out[i] = b

	return out
}

func (s *SuitePublicTestSuite) TestSuiteByID() {
	tests := []struct {
		name         string
		id           byte
		wantName     string
		wantContains string
	}{
		{name: "the ID of the hybrid suite", id: 1, wantName: "hybrid"},
		{
			name:         "an ID that the table does not have names the ID",
			id:           7,
			wantContains: "unknown suite ID 7",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := pki.SuiteByID(tt.id)
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantName, got.Name)
		})
	}
}

func (s *SuitePublicTestSuite) TestSuiteByName() {
	tests := []struct {
		name         string
		suite        string
		wantID       byte
		wantContains string
	}{
		{name: "the hybrid suite", suite: "hybrid", wantID: 1},
		{
			name:         "a name that the table does not have",
			suite:        "rsa",
			wantContains: `unknown suite "rsa", not one of hybrid`,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := pki.SuiteByName(tt.suite)
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantID, got.ID)
			s.Equal("hybrid", got.Name)
			s.Equal("Ed25519 and ML-DSA-65", got.SignName())
			s.Equal("FIPS 186-5, FIPS 204", got.SignStandard())
			s.Equal("HPKE MLKEM768-P256, then AES-256-GCM", got.SealName)
			s.Equal(1985, got.PublicKeySize())
			s.Equal(3374, got.SignatureSize())
		})
	}
}

func (s *SuitePublicTestSuite) TestUseSuite() {
	pki.AddSuite(pki.MLDSAOnly(2))

	tests := []struct {
		name         string
		suite        string
		wantID       byte
		wantContains string
	}{
		{name: "the name of a row makes the keys of the process in it", suite: "hybrid", wantID: 1},
		{
			name:         "an empty name is no suite",
			wantContains: `unknown suite ""`,
		},
		{name: "a new row makes the keys of the process in it", suite: "mldsa", wantID: 2},
		{
			name:         "a name that the table does not have",
			suite:        "rsa",
			wantContains: `unknown suite "rsa"`,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := pki.UseSuite(tt.suite)
			if tt.wantContains != "" {
				s.ErrorContains(err, tt.wantContains)
				s.Equal(byte(1), pki.CurrentSuite().ID)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantID, pki.CurrentSuite().ID)
			pub, priv, err := pki.GenerateKey()
			s.Require().NoError(err)
			s.Equal(tt.wantID, pub[0])
			s.Equal(tt.wantID, priv[0])
			s.NoError(pki.Verify(pub, s.data, pki.Sign(priv, s.data)))
		})
	}
}

func (s *SuitePublicTestSuite) TestGenerateKey() {
	bad := pki.BadSeed(3)
	pki.AddSuite(bad)

	tests := []struct {
		name         string
		generate     func() (pki.PublicKey, pki.PrivateKey, error)
		validateFunc func(pub pki.PublicKey, priv pki.PrivateKey, err error)
	}{
		{
			name:     "a key of the suite of the process signs",
			generate: pki.GenerateKey,
			validateFunc: func(pub pki.PublicKey, priv pki.PrivateKey, err error) {
				s.Require().NoError(err)
				s.Equal(byte(1), priv[0])
				s.NoError(pki.Verify(pub, s.data, pki.Sign(priv, s.data)))
			},
		},
		{
			name:     "when a part of the suite refuses its seed, there is no key",
			generate: bad.GenerateKey,
			validateFunc: func(pub pki.PublicKey, priv pki.PrivateKey, err error) {
				s.EqualError(err, "private key: ML-DSA-65: mldsa: invalid seed length")
				s.Nil(pub)
				s.Nil(priv)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.generate())
		})
	}
}

func (s *SuitePublicTestSuite) TestPublic() {
	pki.AddSuite(pki.BadSeed(3))

	tests := []struct {
		name         string
		priv         pki.PrivateKey
		wantContains string
	}{
		{name: "the public key of the seeds"},
		{name: "an empty key", priv: pki.PrivateKey{}, wantContains: "private key: empty"},
		{
			name:         "a key of a suite that the table does not have",
			priv:         pki.PrivateKey{7},
			wantContains: "private key: unknown suite ID 7",
		},
		{
			name:         "a key that is not the size of its suite",
			priv:         pki.PrivateKey{1, 2},
			wantContains: "private key: 2 bytes, suite hybrid has 65",
		},
		{
			name:         "a key whose part refuses its seed",
			priv:         append(pki.PrivateKey{3}, make([]byte, 16)...),
			wantContains: "private key: ML-DSA-65: mldsa: invalid seed length",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			priv := tt.priv
			if priv == nil {
				priv = s.priv
			}
			got, err := priv.Public()
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)
				s.Nil(pki.Sign(priv, s.data))

				return
			}
			s.Require().NoError(err)
			s.Equal(s.pub, got)
		})
	}
}

func (s *SuitePublicTestSuite) TestSign() {
	tests := []struct {
		name         string
		validateFunc func(sig []byte)
	}{
		{
			name: "the suite ID, the Ed25519 signature, then the ML-DSA-65 signature",
			validateFunc: func(sig []byte) {
				s.Len(sig, 1+64+3309)
				s.Equal(byte(1), sig[0])
				s.NoError(pki.Verify(s.pub, s.data, sig))
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pki.Sign(s.priv, s.data))
		})
	}
}

func (s *SuitePublicTestSuite) TestVerify() {
	pki.AddSuite(pki.MLDSAOnly(2))
	otherPub, otherPriv, err := pki.GenerateKey()
	s.Require().NoError(err)
	other := pki.MLDSAOnly(2)
	mlPub, mlPriv, err := other.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		pub          pki.PublicKey
		data         []byte
		sig          []byte
		wantContains string
	}{
		{name: "a signature of both parts verifies", pub: s.pub, data: s.data, sig: s.sig},
		{
			name:         "a signature of other data",
			pub:          s.pub,
			data:         []byte("other"),
			sig:          s.sig,
			wantContains: "signature: the Ed25519 part does not verify",
		},
		{
			name:         "a signature with the Ed25519 part wrong",
			pub:          s.pub,
			data:         s.data,
			sig:          with(s.sig, 1, s.sig[1]^0xff),
			wantContains: "signature: the Ed25519 part does not verify",
		},
		{
			name:         "a signature with the ML-DSA-65 part wrong",
			pub:          s.pub,
			data:         s.data,
			sig:          with(s.sig, 100, s.sig[100]^0xff),
			wantContains: "signature: the ML-DSA-65 part does not verify",
		},
		{
			name: "a signature with the ML-DSA-65 part of a different key",
			pub:  s.pub,
			data: s.data,
			sig: append(append([]byte(nil), s.sig[:65]...),
				pki.Sign(otherPriv, s.data)[65:]...),
			wantContains: "signature: the ML-DSA-65 part does not verify",
		},
		{
			name:         "a signature with the ML-DSA-65 part missing",
			pub:          s.pub,
			data:         s.data,
			sig:          s.sig[:65],
			wantContains: "signature: 65 bytes, suite hybrid has 3374",
		},
		{
			name:         "a signature with the Ed25519 part missing",
			pub:          s.pub,
			data:         s.data,
			sig:          append([]byte{1}, s.sig[65:]...),
			wantContains: "signature: 3310 bytes, suite hybrid has 3374",
		},
		{
			name:         "a signature of a suite that the table does not have",
			pub:          s.pub,
			data:         s.data,
			sig:          with(s.sig, 0, 7),
			wantContains: "signature: unknown suite ID 7",
		},
		{
			name:         "a signature of a different suite than the key",
			pub:          s.pub,
			data:         s.data,
			sig:          pki.Sign(mlPriv, s.data),
			wantContains: "signature: suite ID 2 is not suite ID 1 of the key",
		},
		{
			name:         "a signature of a different key",
			pub:          otherPub,
			data:         s.data,
			sig:          s.sig,
			wantContains: "signature: the Ed25519 part does not verify",
		},
		{
			name: "a signature of a new row verifies with a key of that row",
			pub:  mlPub,
			data: s.data,
			sig:  pki.Sign(mlPriv, s.data),
		},
		{
			name:         "an empty signature",
			pub:          s.pub,
			data:         s.data,
			wantContains: "signature: empty",
		},
		{
			name:         "a key of a suite that the table does not have",
			pub:          append(pki.PublicKey{7}, s.pub[1:]...),
			data:         s.data,
			sig:          s.sig,
			wantContains: "public key: unknown suite ID 7",
		},
		{
			name:         "an empty key",
			data:         s.data,
			sig:          s.sig,
			wantContains: "public key: empty",
		},
		{
			name:         "a key that is not the size of its suite",
			pub:          s.pub[:33],
			data:         s.data,
			sig:          s.sig,
			wantContains: "public key: 33 bytes, suite hybrid has 1985",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := pki.Verify(tt.pub, tt.data, tt.sig)
			s.Equal(tt.wantContains == "", pki.Verified(tt.pub, tt.data, tt.sig))
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SuitePublicTestSuite) TestCheckPublicKey() {
	tests := []struct {
		name         string
		key          []byte
		wantContains string
	}{
		{name: "a key of the hybrid suite", key: s.pub},
		{
			name:         "a key of an unknown suite",
			key:          []byte{9, 1},
			wantContains: "public key: unknown suite ID 9",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := pki.CheckPublicKey(tt.key)
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SuitePublicTestSuite) TestCheckSignature() {
	tests := []struct {
		name         string
		sig          []byte
		wantContains string
	}{
		{name: "a signature of the hybrid suite", sig: s.sig},
		{
			name:         "a signature of an unknown suite",
			sig:          []byte{9},
			wantContains: "signature: unknown suite ID 9",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := pki.CheckSignature(tt.sig)
			if tt.wantContains != "" {
				s.EqualError(err, tt.wantContains)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SuitePublicTestSuite) TestSealAEAD() {
	tests := []struct {
		name         string
		key          []byte
		wantContains string
	}{
		{name: "a key of SealKeySize bytes", key: make([]byte, 32)},
		{
			name:         "a key of a size that AES does not take",
			key:          make([]byte, 5),
			wantContains: "invalid key size 5",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			hybrid := pki.Hybrid()
			s.Equal(32, hybrid.SealKeySize())
			aead, err := hybrid.SealAEAD(tt.key)
			if tt.wantContains != "" {
				s.ErrorContains(err, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			sealed := aead.Seal(nil, nil, []byte("x"), nil)
			s.Len(sealed, 12+1+16)
		})
	}
}
