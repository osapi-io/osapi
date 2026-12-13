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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type RenewPublicTestSuite struct {
	suite.Suite
}

func TestRenewPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RenewPublicTestSuite))
}

func (s *RenewPublicTestSuite) TestVerify() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	other, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	isTrue := func(got bool) { s.True(got) }
	isFalse := func(got bool) { s.False(got) }

	tests := []struct {
		name   string
		unsign bool
		key    ed25519.PublicKey
		// after changes the request after it is signed.
		after        func(r *pki.RenewRequest)
		validateFunc func(got bool)
	}{
		{
			name:         "when it is not signed, it does not verify",
			unsign:       true,
			key:          pub,
			validateFunc: isFalse,
		},
		{
			name:         "when its signer checks it, it verifies",
			key:          pub,
			validateFunc: isTrue,
		},
		{
			name:         "when another key checks it, it does not verify",
			key:          other,
			validateFunc: isFalse,
		},
		{
			name:         "when the key is of the wrong size, it does not verify",
			key:          pub[:10],
			validateFunc: isFalse,
		},
		{
			name:         "when the user key changes after the signature, it does not verify",
			key:          pub,
			after:        func(r *pki.RenewRequest) { r.NATSUserKey = "UA2" },
			validateFunc: isFalse,
		},
		{
			name:         "when the time changes after the signature, it does not verify",
			key:          pub,
			after:        func(r *pki.RenewRequest) { r.At++ },
			validateFunc: isFalse,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := pki.RenewRequest{MachineID: "m-1", NATSUserKey: "UA1", At: 1700000000}
			if !tt.unsign {
				r.Sign(priv)
			}
			if tt.after != nil {
				tt.after(&r)
			}
			tt.validateFunc(r.Verify(tt.key))
		})
	}
}
