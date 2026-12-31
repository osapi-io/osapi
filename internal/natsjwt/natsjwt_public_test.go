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

package natsjwt_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/natsjwt"
)

type NatsJWTPublicTestSuite struct {
	suite.Suite
	dir     string
	account string
	keyFile string
}

func TestNatsJWTPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NatsJWTPublicTestSuite))
}

func (s *NatsJWTPublicTestSuite) SetupTest() {
	s.dir = s.T().TempDir()
	acct, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	s.account, err = acct.PublicKey()
	s.Require().NoError(err)
	signing, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	seed, err := signing.Seed()
	s.Require().NoError(err)
	s.keyFile = filepath.Join(s.dir, "signing.nk")
	s.Require().NoError(os.WriteFile(s.keyFile, append(seed, '\n'), 0o600))
}

func (s *NatsJWTPublicTestSuite) TestMint() {
	signer, err := natsjwt.Load(s.keyFile, s.account)
	s.Require().NoError(err)
	seed, pub, err := natsjwt.NewUser()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the claims expire, the token has the subject, the name, the permissions with its own inbox and the expiry",
			validateFunc: func() {
				expires := time.Now().Add(time.Hour).Truncate(time.Second)
				token, err := signer.Mint(pub, "m-1", bus.Permissions{
					Publish:   []string{"osapi.join.request"},
					Subscribe: []string{"_INBOX_join_{{subject()}}.>"},
					Responses: true,
				}, expires)
				s.Require().NoError(err)

				uc, err := jwt.DecodeUserClaims(token)
				s.Require().NoError(err)
				s.Equal(pub, uc.Subject)
				s.Equal("m-1", uc.Name)
				s.Equal(s.account, uc.IssuerAccount)
				s.Equal(jwt.StringList{"osapi.join.request"}, uc.Pub.Allow)
				// The inbox of the user names its public key.
				s.Equal(jwt.StringList{"_INBOX_join_" + pub + ".>"}, uc.Sub.Allow)
				s.NotNil(uc.Resp)
				s.Equal(expires.Unix(), uc.Expires)
			},
		},
		{
			name: "when the claims do not expire, the token has no expiry and no permission, and a scoped key may sign it",
			validateFunc: func() {
				forever, err := signer.Mint(pub, "m-1", bus.Permissions{}, time.Time{})
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(forever)
				s.Require().NoError(err)
				s.Zero(uc.Expires)
				s.Nil(uc.Resp)
				s.True(
					uc.HasEmptyPermissions(),
					"a user of a scoped key has no permission or limit",
				)
				scope := jwt.NewUserScope()
				scope.Key = uc.Issuer
				s.NoError(scope.ValidateScopedSigner(uc), "a scoped key may sign it")
			},
		},
		{
			name: "when the key is not the public key of a user, it is an error",
			validateFunc: func() {
				_, err := signer.Mint("not-a-key", "m-1", bus.Permissions{}, time.Time{})
				s.ErrorContains(err, "is not a user public key")
			},
		},
		{
			name: "the creds have the token and the seed of the user",
			validateFunc: func() {
				token, err := signer.Mint(pub, "m-1", bus.Permissions{}, time.Time{})
				s.Require().NoError(err)
				s.True(strings.HasPrefix(string(seed), "SU"))
				creds, err := natsjwt.Creds(token, seed)
				s.Require().NoError(err)
				s.Contains(string(creds), token)
				s.Contains(string(creds), string(seed))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NatsJWTPublicTestSuite) TestNewCreds() {
	signer, err := natsjwt.Load(s.keyFile, s.account)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the creds have a token with the name",
			validateFunc: func() {
				creds, err := signer.NewCreds(
					"osapi-join",
					bus.Permissions{Publish: []string{"a"}},
					time.Time{},
				)
				s.Require().NoError(err)
				userJWT, err := jwt.ParseDecoratedJWT(creds)
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(userJWT)
				s.Require().NoError(err)
				s.Equal("osapi-join", uc.Name)
			},
		},
		{
			name: "when the key has no seed, it cannot sign",
			validateFunc: func() {
				broken, err := natsjwt.BrokenSigner(s.account)
				s.Require().NoError(err)
				_, err = broken.NewCreds("x", bus.Permissions{}, time.Time{})
				s.Error(err, "a key with no seed cannot sign")
			},
		},
		{
			name: "when no user key can be made, it is the error",
			validateFunc: func() {
				natsjwt.SetCreateUser(func() (nkeys.KeyPair, error) {
					return nil, errors.New("no entropy")
				})
				_, err := signer.NewCreds("x", bus.Permissions{}, time.Time{})
				s.ErrorContains(err, "no entropy")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NatsJWTPublicTestSuite) TestNewSigner() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a signer of a key signs for the account",
			validateFunc: func() {
				kp, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				signer := natsjwt.NewSigner(kp, s.account)
				_, pub, err := natsjwt.NewUser()
				s.Require().NoError(err)
				token, err := signer.Mint(pub, "m-1", bus.Permissions{}, time.Time{})
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(token)
				s.Require().NoError(err)
				s.Equal(s.account, uc.IssuerAccount)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NatsJWTPublicTestSuite) TestNewUser() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(seed []byte, public string, err error)
	}{
		{
			name: "when a key is made it returns its seed and its public key",
			validateFunc: func(seed []byte, public string, err error) {
				s.Require().NoError(err)
				kp, err := nkeys.FromSeed(seed)
				s.Require().NoError(err)
				got, err := kp.PublicKey()
				s.Require().NoError(err)
				s.Equal(public, got)
				s.True(nkeys.IsValidPublicUserKey(public))
			},
		},
		{
			name: "when the key cannot be made it is the error",
			setup: func() {
				natsjwt.SetCreateUser(func() (nkeys.KeyPair, error) {
					return nil, errors.New("no entropy")
				})
			},
			validateFunc: func(_ []byte, _ string, err error) {
				s.ErrorContains(err, "no entropy")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}

			seed, public, err := natsjwt.NewUser()

			tt.validateFunc(seed, public, err)
		})
	}
}

func (s *NatsJWTPublicTestSuite) TestLoad() {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userSeed, err := user.Seed()
	s.Require().NoError(err)
	userFile := filepath.Join(s.dir, "user.nk")
	s.Require().NoError(os.WriteFile(userFile, userSeed, 0o600))
	badFile := filepath.Join(s.dir, "bad.nk")
	s.Require().NoError(os.WriteFile(badFile, []byte("nope"), 0o600))

	tests := []struct {
		name    string
		file    string
		account string
		wantErr string
	}{
		{
			name:    "a file that is not there",
			file:    filepath.Join(s.dir, "none"),
			account: s.account,
			wantErr: "read the signing key",
		},
		{
			name:    "a file that holds no seed",
			file:    badFile,
			account: s.account,
			wantErr: "holds no account seed",
		},
		{
			name:    "a seed that is not an account's",
			file:    userFile,
			account: s.account,
			wantErr: "holds no account seed",
		},
		{
			name:    "an account that is not a key",
			file:    s.keyFile,
			account: "x",
			wantErr: "is not an account public key",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := natsjwt.Load(tt.file, tt.account)
			s.ErrorContains(err, tt.wantErr)
		})
	}

	// With no account, Load reads account.pub beside the
	// signing key, which osapi's NATS server writes at its first start.
	acct, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	seed, err := acct.Seed()
	s.Require().NoError(err)
	pub, err := acct.PublicKey()
	s.Require().NoError(err)
	dir := s.T().TempDir()
	file := filepath.Join(dir, "agent-signing.nk")
	s.Require().NoError(os.WriteFile(file, seed, 0o600))

	_, err = natsjwt.Load(file, "")
	s.ErrorContains(err, "no account.pub beside the signing key")

	s.Require().NoError(os.WriteFile(filepath.Join(dir, "account.pub"), []byte(pub+"\n"), 0o600))
	signer, err := natsjwt.Load(file, "")
	s.Require().NoError(err)
	s.NotNil(signer)
}

func (s *NatsJWTPublicTestSuite) TearDownSubTest() {
	natsjwt.ResetCreateUser()
}

func (s *NatsJWTPublicTestSuite) TearDownTest() {
	natsjwt.ResetCreateUser()
}
