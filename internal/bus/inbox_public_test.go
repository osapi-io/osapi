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

package bus_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
)

type InboxPublicTestSuite struct {
	suite.Suite
}

func TestInboxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(InboxPublicTestSuite))
}

func (s *InboxPublicTestSuite) TestSetInbox() {
	dir := s.T().TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		s.Require().NoError(os.WriteFile(path, data, 0o600))

		return path
	}
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userKey, err := user.PublicKey()
	s.Require().NoError(err)
	seed, err := user.Seed()
	s.Require().NoError(err)
	account, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	token, err := jwt.NewUserClaims(userKey).Encode(account)
	s.Require().NoError(err)
	creds, err := jwt.FormatUserConfig(token, seed)
	s.Require().NoError(err)
	accountKey, err := account.PublicKey()
	s.Require().NoError(err)
	accountJWT, err := jwt.NewAccountClaims(accountKey).Encode(account)
	s.Require().NoError(err)
	// FormatUserConfig takes no account JWT, so these creds are written by
	// hand.
	accountCreds := []byte("-----BEGIN NATS USER JWT-----\n" + accountJWT +
		"\n------END NATS USER JWT------\n")

	tests := []struct {
		name    string
		role    bus.Role
		auth    natsclient.AuthOptions
		want    string
		wantErr string
	}{
		{
			name: "a user with a password has the inbox of its username",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{AuthType: natsclient.UserPassAuth, Username: "agent-1"},
			want: "_INBOX_agent_agent-1",
		},
		{
			name: "an nkey has the inbox of its public key",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.NKeyAuth, NKeyFile: write("user.nk", seed),
			},
			want: "_INBOX_agent_" + userKey,
		},
		{
			name: "creds have the inbox of the public key of their JWT",
			role: bus.RoleJoin,
			auth: natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: creds},
			want: "_INBOX_join_" + userKey,
		},
		{
			name: "a creds file has the inbox of the public key of its JWT",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.CredsAuth, CredsFile: write("user.creds", creds),
			},
			want: "_INBOX_agent_" + userKey,
		},
		{
			name: "a join token has the inbox of its ID",
			role: bus.RoleJoin,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.TokenAuth,
				Token:    "osapi_jt_t1.c2VjcmV0",
			},
			want: "_INBOX_join_t1",
		},
		{
			name: "with no auth the inbox has no ID",
			role: bus.RoleAgent,
			want: "_INBOX_agent_",
		},
		{
			name: "the controller keeps the inbox of nats.go",
			role: bus.RoleController,
			auth: natsclient.AuthOptions{AuthType: natsclient.UserPassAuth, Username: "controller"},
		},
		{
			name: "an nkey file that is not there is an error",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.NKeyAuth, NKeyFile: filepath.Join(dir, "none.nk"),
			},
			wantErr: "the ID of the NATS user",
		},
		{
			name: "an nkey file with no seed is an error",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.NKeyAuth, NKeyFile: write("bad.nk", []byte("not a seed")),
			},
			wantErr: "the ID of the NATS user",
		},
		{
			name: "a creds file that is not there is an error",
			role: bus.RoleAgent,
			auth: natsclient.AuthOptions{
				AuthType: natsclient.CredsAuth, CredsFile: filepath.Join(dir, "none.creds"),
			},
			wantErr: "the ID of the NATS user",
		},
		{
			name:    "creds with no JWT are an error",
			role:    bus.RoleAgent,
			auth:    natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: []byte("x")},
			wantErr: "the ID of the NATS user",
		},
		{
			name:    "creds with the JWT of an account are an error",
			role:    bus.RoleAgent,
			auth:    natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: accountCreds},
			wantErr: "the ID of the NATS user",
		},
		{
			name:    "creds that are only a seed are an error",
			role:    bus.RoleAgent,
			auth:    natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: seed},
			wantErr: "read the JWT of the creds: input contains an NKey seed rather than a JWT",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			opts := &natsclient.Options{Auth: tc.auth}

			err := bus.SetInbox(nil, opts, tc.role)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, opts.InboxPrefix)
		})
	}
}

func (s *InboxPublicTestSuite) TestForUser() {
	tests := []struct {
		name string
		p    bus.Permissions
		want bus.Permissions
	}{
		{
			name: "the ID of the user takes the place of the template",
			p: bus.Permissions{
				Publish:   []string{"a.{{subject()}}"},
				Subscribe: []string{"_INBOX_agent_{{subject()}}.>", "b"},
				Responses: true,
			},
			want: bus.Permissions{
				Publish:   []string{"a.U1"},
				Subscribe: []string{"_INBOX_agent_U1.>", "b"},
				Responses: true,
			},
		},
		{
			name: "permissions with no subject stay empty",
			p:    bus.Permissions{},
			want: bus.Permissions{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.p.ForUser("U1"))
		})
	}
}
