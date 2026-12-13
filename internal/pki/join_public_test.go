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
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type JoinPublicTestSuite struct {
	suite.Suite
}

func (s *JoinPublicTestSuite) TestJoinPasswordID() {
	tests := []struct {
		name      string
		machineID string
		want      string
	}{
		{name: "the ID names the machine", machineID: "m-1", want: "join:m-1"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pki.JoinPasswordID(tt.machineID))
		})
	}
}

func (s *JoinPublicTestSuite) TestVerify() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	other, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	// signed is a request that priv signed, after change.
	signed := func(change func(r *pki.JoinRequest)) func() pki.JoinRequest {
		return func() pki.JoinRequest {
			r := pki.JoinRequest{
				Token:         "osapi_jt_a.b",
				MachineID:     "m1",
				Hostname:      "web-01",
				PublicKey:     pub,
				EncryptionKey: "X1",
			}
			change(&r)
			r.Sign(priv)

			return r
		}
	}
	none := func(*pki.JoinRequest) {}
	// rawSigned is a request that priv signed over its fields and then
	// tail, to check the bytes that a request with no user key signs.
	rawSigned := func(tail []byte) func() pki.JoinRequest {
		return func() pki.JoinRequest {
			r := signed(none)()
			var b bytes.Buffer
			for _, f := range [][]byte{
				[]byte("osapi-join-v1"), []byte(r.Token), []byte(r.MachineID),
				[]byte(r.Hostname), r.PublicKey, []byte(r.EncryptionKey),
			} {
				b.Write(f)
				b.WriteByte(0)
			}
			r.Signature = ed25519.Sign(priv, append(b.Bytes(), tail...))

			return r
		}
	}

	isTrue := func(got bool) { s.True(got) }
	isFalse := func(got bool) { s.False(got) }

	tests := []struct {
		name    string
		request func() pki.JoinRequest
		// after changes the request after it is signed.
		after        func(r *pki.JoinRequest)
		validateFunc func(got bool)
	}{
		{
			name: "when it is not signed, it does not verify",
			request: func() pki.JoinRequest {
				return pki.JoinRequest{Token: "osapi_jt_a.b", MachineID: "m1", PublicKey: pub}
			},
			validateFunc: isFalse,
		},
		{
			name:         "when it is signed, it verifies",
			request:      signed(none),
			validateFunc: isTrue,
		},
		{
			name:         "when a field changes after the signature, it does not verify",
			request:      signed(none),
			after:        func(r *pki.JoinRequest) { r.Hostname = "web-02" },
			validateFunc: isFalse,
		},
		{
			name:         "when it has another key, it does not verify",
			request:      signed(none),
			after:        func(r *pki.JoinRequest) { r.PublicKey = other },
			validateFunc: isFalse,
		},
		{
			name:         "when its key is of the wrong size, it does not verify",
			request:      signed(none),
			after:        func(r *pki.JoinRequest) { r.PublicKey = pub[:10] },
			validateFunc: isFalse,
		},
		{
			name:         "when a user key is added after the signature, it does not verify",
			request:      signed(none),
			after:        func(r *pki.JoinRequest) { r.NATSUserKey = "UA1" },
			validateFunc: isFalse,
		},
		{
			name:         "when the user key is signed, it verifies",
			request:      signed(func(r *pki.JoinRequest) { r.NATSUserKey = "UA1" }),
			validateFunc: isTrue,
		},
		{
			name:         "when the user key changes after the signature, it does not verify",
			request:      signed(func(r *pki.JoinRequest) { r.NATSUserKey = "UA1" }),
			after:        func(r *pki.JoinRequest) { r.NATSUserKey = "UA2" },
			validateFunc: isFalse,
		},
		{
			name:         "when it has no user key and its bytes end with no user key field, it does not verify",
			request:      rawSigned(nil),
			validateFunc: isFalse,
		},
		{
			// The bytes of a request with no user key end with the empty
			// field of the user key, as each other request.
			name:         "when it has no user key and its bytes end with the empty user key field, it verifies",
			request:      rawSigned([]byte{0}),
			validateFunc: isTrue,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := tt.request()
			if tt.after != nil {
				tt.after(&r)
			}
			tt.validateFunc(r.Verify())
		})
	}
}

func TestJoinPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JoinPublicTestSuite))
}
