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

	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type ControllerKeyTakePublicTestSuite struct {
	suite.Suite
}

func TestControllerKeyTakePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControllerKeyTakePublicTestSuite))
}

func (s *ControllerKeyTakePublicTestSuite) TestSignedBy() {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userPub, err := user.PublicKey()
	s.Require().NoError(err)
	other, err := nkeys.CreateUser()
	s.Require().NoError(err)
	otherPub, err := other.PublicKey()
	s.Require().NoError(err)

	tests := []struct {
		name   string
		mutate func(*pki.ControllerKeyRequest)
		signer string
		want   bool
	}{
		{
			name:   "when the user of the credential signed it, it is signed",
			signer: userPub,
			want:   true,
		},
		{name: "when another user checks it, it is not", signer: otherPub},
		{name: "when the signer is not a user key, it is not", signer: "not a key"},
		{
			name:   "when its key changed, it is not",
			mutate: func(r *pki.ControllerKeyRequest) { r.Key = []byte("another key") },
			signer: userPub,
		},
		{
			name:   "when its machine ID changed, it is not",
			mutate: func(r *pki.ControllerKeyRequest) { r.MachineID = "m-2" },
			signer: userPub,
		},
		{
			name:   "when its JWT changed, it is not",
			mutate: func(r *pki.ControllerKeyRequest) { r.JWT = "another.jwt" },
			signer: userPub,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := pki.ControllerKeyRequest{Key: []byte("key"), MachineID: "m-1", JWT: "a.jwt"}
			s.Require().NoError(r.Sign(user))
			if tc.mutate != nil {
				tc.mutate(&r)
			}
			s.Equal(tc.want, r.SignedBy(tc.signer))
		})
	}
}

func (s *ControllerKeyTakePublicTestSuite) TestSign() {
	tests := []struct {
		name string
		key  func() nkeys.KeyPair
	}{
		{
			name: "when the key has no seed, it signs nothing",
			key: func() nkeys.KeyPair {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				pub, err := user.PublicKey()
				s.Require().NoError(err)
				only, err := nkeys.FromPublicKey(pub)
				s.Require().NoError(err)

				return only
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := pki.ControllerKeyRequest{Key: []byte("key")}
			s.Error(r.Sign(tc.key()))
			s.Empty(r.Signature)
		})
	}
}

func (s *ControllerKeyTakePublicTestSuite) TestControllerKeyInbox() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the inbox of a user is its key under _INBOX_ck_",
			validateFunc: func() {
				s.Equal("_INBOX_ck_UABC", pki.ControllerKeyInbox("UABC"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}
