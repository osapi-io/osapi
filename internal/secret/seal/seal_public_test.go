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

package seal_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hpke"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/seal"
)

type SealPublicTestSuite struct {
	suite.Suite

	agent    pki.EncryptionKey
	other    pki.EncryptionKey
	agentPub string
}

func (s *SealPublicTestSuite) SetupTest() {
	var err error
	s.agent, err = pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	s.other, err = pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	s.agentPub, err = s.agent.Public()
	s.Require().NoError(err)
}

func (s *SealPublicTestSuite) TearDownSubTest() {
	seal.ResetNewSender()
	seal.ResetSealAEAD()
}

// noSender is a NewSender that fails.
func noSender(
	hpke.PublicKey,
	hpke.KDF,
	hpke.AEAD,
	[]byte,
) ([]byte, *hpke.Sender, error) {
	return nil, nil, errors.New("no sender")
}

// noAEAD is a SealAEAD that fails.
func noAEAD(
	*pki.Suite,
	[]byte,
) (cipher.AEAD, error) {
	return nil, errors.New("no AEAD")
}

// sealed is a value sealed for the job jobID, and the job key sealed to
// s.agent.
func (s *SealPublicTestSuite) sealed(
	jobID string,
	value secret.Value,
) (string, string) {
	sealer, err := seal.New(jobID)
	s.Require().NoError(err)
	key, err := sealer.KeyFor(s.agentPub)
	s.Require().NoError(err)

	return sealer.Value(value), key
}

// decoded is text in the text form of the seal, with the prefix of a sealed
// value cut.
func (s *SealPublicTestSuite) decoded(
	text string,
) []byte {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(text, seal.Prefix))
	s.Require().NoError(err)

	return raw
}

// encoded is raw in the text form of the seal.
func encoded(
	raw []byte,
) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

// gcmOf is AES-256-GCM with key, as the seal uses it: the 12-byte nonce in
// front of the ciphertext.
func gcmOf(
	key []byte,
) cipher.AEAD {
	//nolint:errcheck // the tests give a valid key
	block, _ := aes.NewCipher(key)
	//nolint:errcheck // AES has a 16-byte block
	aead, _ := cipher.NewGCMWithRandomNonce(block)

	return aead
}

func (s *SealPublicTestSuite) TestRoundTrip() {
	value, key := s.sealed("job-1", "hunter2")

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the sealed value has the prefix, and not the value",
			validateFunc: func() {
				s.True(strings.HasPrefix(value, seal.Prefix))
				s.NotContains(value, "hunter2")
			},
		},
		{
			name: "the opener of the job opens the value",
			validateFunc: func() {
				o, err := seal.Open("job-1", key, s.agent)
				s.Require().NoError(err)
				got, err := o.Value(secret.Value(value))
				s.Require().NoError(err)
				s.Equal(secret.Value("hunter2"), got)
			},
		},
		{
			name: "each seal has its own nonce and encapsulation",
			validateFunc: func() {
				again, againKey := s.sealed("job-1", "hunter2")
				s.NotEqual(value, again)
				s.NotEqual(key, againKey)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestWireFormat opens a sealed key and a sealed value with the steps that
// the package documentation gives, and no code of the package.
func (s *SealPublicTestSuite) TestWireFormat() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the steps of the package documentation open a sealed key and a sealed value",
			validateFunc: func() {
				value, key := s.sealed("job-1", "hunter2")

				raw := s.decoded(key)
				s.Len(
					raw,
					1214,
					"the suite ID, the encapsulation, the nonce, the job key and the tag",
				)
				s.Equal(byte(1), raw[0])
				priv, err := hpke.MLKEM768P256().NewPrivateKey(s.agent[1:])
				s.Require().NoError(err)
				r, err := hpke.NewRecipient(raw[1:1154], priv, hpke.HKDFSHA256(), hpke.ExportOnly(),
					[]byte("osapi-seal-v2"))
				s.Require().NoError(err)
				kek, err := r.Export("job-1", 32)
				s.Require().NoError(err)
				jobKey, err := gcmOf(kek).Open(nil, nil, raw[1154:], []byte("\x01job-1"))
				s.Require().NoError(err)
				s.Len(jobKey, 32)

				sealedValue := s.decoded(value)
				s.Equal(byte(1), sealedValue[0])
				plain, err := gcmOf(jobKey).Open(nil, nil, sealedValue[1:], []byte("\x01job-1"))
				s.Require().NoError(err)
				s.Equal("hunter2", string(plain))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SealPublicTestSuite) TestOpen() {
	value, key := s.sealed("job-1", "hunter2")
	otherValue, _ := s.sealed("job-2", "hunter2")
	rawKey := s.decoded(key)
	tampered := append([]byte(nil), rawKey...)
	tampered[len(tampered)-1] ^= 1
	// The P-256 point of the encapsulation, after the ML-KEM-768 ciphertext,
	// starts with 4; with 0 it is not a point.
	notPoint := append([]byte(nil), rawKey...)
	notPoint[1+1088] = 0
	rawValue := s.decoded(value)
	open := func() (*seal.Opener, error) { return seal.Open("job-1", key, s.agent) }

	tests := []struct {
		name    string
		open    func() (*seal.Opener, error)
		value   string
		wantErr string
	}{
		{
			name:    "when the job key is not base64, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", "!", s.agent) },
			wantErr: "open the job key: illegal base64",
		},
		{
			name:    "when the job key is empty, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", "", s.agent) },
			wantErr: "open the job key: it is empty",
		},
		{
			name: "when the job key has a suite ID that is not the suite of the agent, the error names it",
			open: func() (*seal.Opener, error) {
				return seal.Open("job-1", encoded(append([]byte{7}, rawKey[1:]...)), s.agent)
			},
			wantErr: "open the job key: suite ID 7 is not suite ID 1 of the key of this agent",
		},
		{
			name:    "when the encapsulation is not a key of the KEM, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", encoded(notPoint), s.agent) },
			wantErr: "open the job key: crypto/ecdh: invalid public key",
		},
		{
			name: "when the AEAD of the job key is not made, it does not open",
			open: func() (*seal.Opener, error) {
				seal.SetSealAEAD(noAEAD)

				return seal.Open("job-1", key, s.agent)
			},
			wantErr: "open the job key: no AEAD",
		},
		{
			name: "when the key of the agent is not a key, it does not open",
			open: func() (*seal.Opener, error) {
				return seal.Open("job-1", key, pki.EncryptionKey{7})
			},
			wantErr: "open the job key: encryption key: unknown suite ID 7",
		},
		{
			name:    "when the key of a different agent opens it, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", key, s.other) },
			wantErr: "it is not sealed to this agent for this job",
		},
		{
			name:    "when the job key was sealed for a different job, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-2", key, s.agent) },
			wantErr: "it is not sealed to this agent for this job",
		},
		{
			name:    "when the sealed job key was changed, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", encoded(tampered), s.agent) },
			wantErr: "it is not sealed to this agent for this job",
		},
		{
			name:    "when the sealed job key is shorter than an encapsulation, it does not open",
			open:    func() (*seal.Opener, error) { return seal.Open("job-1", encoded(rawKey[:100]), s.agent) },
			wantErr: "open the job key: it is too short",
		},
		{
			name: "when the job key has the wrong size, it does not open",
			open: func() (*seal.Opener, error) {
				pub, err := hpke.MLKEM768P256().NewPublicKey(s.decoded(s.agentPub)[1:])
				s.Require().NoError(err)
				enc, sender, err := hpke.NewSender(pub, hpke.HKDFSHA256(), hpke.ExportOnly(),
					[]byte("osapi-seal-v2"))
				s.Require().NoError(err)
				kek, err := sender.Export("job-1", 32)
				s.Require().NoError(err)
				short := gcmOf(kek).Seal(append([]byte{1}, enc...), nil, []byte("short"),
					[]byte("\x01job-1"))

				return seal.Open("job-1", encoded(short), s.agent)
			},
			wantErr: "it is not sealed to this agent for this job",
		},
		{
			name:    "when the value is of a different job, it does not open",
			open:    open,
			value:   otherValue,
			wantErr: "a sealed secret of the job does not open",
		},
		{
			name: "when the AEAD of the value is not made, it does not open",
			open: func() (*seal.Opener, error) {
				o, err := open()
				seal.SetSealAEAD(noAEAD)

				return o, err
			},
			value:   value,
			wantErr: "a sealed secret of the job: no AEAD",
		},
		{
			name:    "when the value is not sealed, it is refused",
			open:    open,
			value:   "hunter2",
			wantErr: "a secret of the job is not sealed",
		},
		{
			name:    "when the sealed value is not base64, it is refused",
			open:    open,
			value:   seal.Prefix + "!",
			wantErr: "a sealed secret of the job is not valid",
		},
		{
			name:    "when the sealed value is empty, it is refused",
			open:    open,
			value:   seal.Prefix,
			wantErr: "a sealed secret of the job is not valid",
		},
		{
			name:    "when the sealed value has a suite ID that the table does not have, the error names it",
			open:    open,
			value:   seal.Prefix + encoded(append([]byte{7}, rawValue[1:]...)),
			wantErr: "a sealed secret of the job: unknown suite ID 7",
		},
		{
			name:    "when the sealed value is shorter than a nonce, it does not open",
			open:    open,
			value:   seal.Prefix + "AQAA",
			wantErr: "a sealed secret of the job does not open",
		},
		{
			name:    "when the sealed value was changed, it does not open",
			open:    open,
			value:   value[:len(value)-2] + "AA",
			wantErr: "a sealed secret of the job does not open",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			o, err := tc.open()
			if tc.value == "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			got, err := o.Value(secret.Value(tc.value))
			s.EqualError(err, tc.wantErr)
			s.Empty(got)
		})
	}
}

func (s *SealPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(sealer *seal.Sealer, err error)
	}{
		{
			name: "it is a sealer with a job key of its own",
			validateFunc: func(sealer *seal.Sealer, err error) {
				s.Require().NoError(err)
				other, err := seal.New("job-1")
				s.Require().NoError(err)
				_, key := s.sealed("job-1", "x")
				o, err := seal.Open("job-1", key, s.agent)
				s.Require().NoError(err)
				_, err = o.Value(secret.Value(sealer.Value("x")))
				s.EqualError(err, "a sealed secret of the job does not open")
				_, err = o.Value(secret.Value(other.Value("x")))
				s.EqualError(err, "a sealed secret of the job does not open")
			},
		},
		{
			name:  "when the AEAD of the job key is not made, there is no sealer",
			setup: func() { seal.SetSealAEAD(noAEAD) },
			validateFunc: func(sealer *seal.Sealer, err error) {
				s.EqualError(err, "make the job key: no AEAD")
				s.Nil(sealer)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			tc.validateFunc(seal.New("job-1"))
		})
	}
}

func (s *SealPublicTestSuite) TestKeyFor() {
	tests := []struct {
		name         string
		recipient    string
		own          pki.EncryptionKey
		setup        func()
		wantErr      string
		validateFunc func(key string)
	}{
		{
			name:      "it seals the job key in the suite of the key of the agent",
			recipient: s.agentPub,
			own:       s.agent,
			validateFunc: func(key string) {
				s.Equal(byte(1), s.decoded(key)[0])
			},
		},
		{
			name:      "when the key of the agent is not a key it is the error",
			recipient: "junk!",
			wantErr:   "seal the job key: encryption key",
		},
		{
			name:      "when the key of the agent has a suite ID that the table does not have",
			recipient: encoded(append([]byte{7}, s.decoded(s.agentPub)[1:]...)),
			wantErr:   "seal the job key: encryption key: unknown suite ID 7",
		},
		{
			name:      "when the HPKE sender is not made, it is the error",
			recipient: s.agentPub,
			setup:     func() { seal.SetNewSender(noSender) },
			wantErr:   "seal the job key: no sender",
		},
		{
			name:      "when the AEAD of the key-encryption key is not made, it is the error",
			recipient: s.agentPub,
			setup:     func() { seal.SetSealAEAD(noAEAD) },
			wantErr:   "seal the job key: no AEAD",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sealer, err := seal.New("job-1")
			s.Require().NoError(err)
			if tc.setup != nil {
				tc.setup()
			}
			key, err := sealer.KeyFor(tc.recipient)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(key)
			o, err := seal.Open("job-1", key, tc.own)
			s.Require().NoError(err)
			got, err := o.Value(secret.Value(sealer.Value("hunter2")))
			s.Require().NoError(err)
			s.Equal(secret.Value("hunter2"), got)
		})
	}
}

func (s *SealPublicTestSuite) TestOne() {
	tests := []struct {
		name      string
		recipient string
		setup     func()
		wantErr   string
	}{
		{name: "when the value is sealed, OpenOne opens it for the id only", recipient: s.agentPub},
		{
			name:      "when the AEAD of the job key is not made, it is the error",
			recipient: s.agentPub,
			setup:     func() { seal.SetSealAEAD(noAEAD) },
			wantErr:   "make the job key: no AEAD",
		},
		{
			name:      "when the recipient is not a key it is the error",
			recipient: "junk!",
			wantErr:   "seal the job key",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			value, key, err := seal.One("join:m-1", tc.recipient, secret.Value("hunter2"))
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Empty(value)
				s.Empty(key)

				return
			}
			s.Require().NoError(err)
			s.NotContains(value, "hunter2")
			got, err := seal.OpenOne("join:m-1", value, key, s.agent)
			s.Require().NoError(err)
			s.Equal(secret.Value("hunter2"), got)
			_, err = seal.OpenOne("join:m-2", value, key, s.agent)
			s.Error(err)
		})
	}
}

func (s *SealPublicTestSuite) TestOpenOne() {
	value, key, err := seal.One("join:m-1", s.agentPub, secret.Value("pw"))
	s.Require().NoError(err)

	tests := []struct {
		name    string
		value   string
		key     string
		wantErr string
	}{
		{name: "when the value is sealed it opens", value: value, key: key},
		{
			name:    "when the value is not sealed it is the error",
			value:   "pw",
			key:     key,
			wantErr: "is not sealed",
		},
		{
			name:    "when the key does not open it is the error",
			value:   value,
			key:     "!",
			wantErr: "open the job key",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := seal.OpenOne("join:m-1", tc.value, tc.key, s.agent)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(secret.Value("pw"), got)
		})
	}
}

func (s *SealPublicTestSuite) TestOpenerContext() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the context has no opener, it is nil",
			validateFunc: func() {
				s.Nil(seal.OpenerFrom(context.Background()))
			},
		},
		{
			name: "when the context has an opener, it is that opener",
			validateFunc: func() {
				_, key := s.sealed("job-1", "x")
				o, err := seal.Open("job-1", key, s.agent)
				s.Require().NoError(err)
				s.Same(o, seal.OpenerFrom(seal.WithOpener(context.Background(), o)))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestSealPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SealPublicTestSuite))
}
