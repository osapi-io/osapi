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

package sshkey_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/ssh"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/sshkey"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	usermocks "github.com/osapi-io/osapi/internal/behaviors/user/mocks"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

// TestKeys: the provider reads a user in /home through the
// step keys, and each other user through gohai as the agent.
func (s *LinuxPublicTestSuite) TestKeys() {
	key := sshkey.Key{Type: "ssh-ed25519", Fingerprint: fp1}
	// A key that the agent reads through gohai says what it cannot see.
	seen := key
	seen.Warnings = []string{"the agent does not run as root, so the default " +
		"AuthorizedKeysFile, and only the authorized_keys files that the user can read"}
	tests := []struct {
		name     string
		account  user.Account
		userErr  error
		escalate func(e *hostmocks.MockEscalator)
		wantKeys []sshkey.Key
		wantErr  string
	}{
		{
			name:    "when the user is in /home",
			account: user.Account{Name: "osapitest", UID: 1001, Home: "/home/osapitest"},
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "sshkey", "keys",
					sshkey.KeysInput{User: "osapitest"}).
					Return([]byte(`{"keys":[{"type":"ssh-ed25519","fingerprint":"`+fp1+`"}]}`), nil)
			},
			wantKeys: []sshkey.Key{key},
		},
		{
			name:    "when the step gives no keys",
			account: user.Account{Name: "osapitest", UID: 1001, Home: "/home/osapitest"},
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "sshkey", "keys", gomock.Any()).
					Return([]byte(`{"keys":null}`), nil)
			},
			wantKeys: []sshkey.Key{},
		},
		{
			name:    "when the step fails",
			account: user.Account{Name: "osapitest", UID: 1001, Home: "/home/osapitest"},
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "sshkey", "keys", gomock.Any()).
					Return(nil, errors.New("boom"))
			},
			wantErr: "boom",
		},
		{
			name:     "when the home is not in /home",
			account:  user.Account{Name: "osapitest", UID: 1001, Home: "/srv/osapitest"},
			wantKeys: []sshkey.Key{seen},
		},
		{
			name:     "when the user has uid 0",
			account:  user.Account{Name: "osapitest", UID: 0, Home: "/home/osapitest"},
			wantKeys: []sshkey.Key{seen},
		},
		{
			name:    "when the user behavior fails",
			userErr: errors.New("no user"),
			wantErr: "no user",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			users := usermocks.NewMockProvider(ctrl)
			users.EXPECT().Get(gomock.Any(), "osapitest").Return(tc.account, tc.userErr)
			escalator := hostmocks.NewMockEscalator(ctrl)
			if tc.escalate != nil {
				tc.escalate(escalator)
			}
			sshkey.SetCollectSSH(func(context.Context, source.Sources) (*ssh.Info, error) {
				return &ssh.Info{AuthorizedKeys: map[string][]ssh.AuthorizedKey{
					"osapitest": {{Type: "ssh-ed25519", FingerprintSHA256: fp1}},
				}}, nil
			})
			p, err := sshkey.NewLinux(host.Host{
				Platform:  behavior.PlatformLinux,
				FS:        memfs.New(),
				Escalator: escalator,
				Required:  map[string]any{user.Behavior.Name: users},
			})
			s.Require().NoError(err)
			keys, err := p.Keys(context.Background(), "osapitest")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantKeys, keys)
		})
	}
}

// TestRemove: a user that the user behavior cannot read is the error, not
// a key that is not there, and a user that the list does not have has no
// key to remove. A user outside /home, whose file the steps do not write,
// has nothing to remove when it has no such key, and an error when it has
// one.
func (s *LinuxPublicTestSuite) TestRemove() {
	tests := []struct {
		name       string
		account    user.Account
		userErr    error
		collectErr error
		keys       []ssh.AuthorizedKey
		wantErr    string
	}{
		{name: "when the user behavior fails", userErr: errors.New("boom"), wantErr: "boom"},
		{
			name:    "when the host does not have the user, nothing is removed",
			account: user.Account{Name: "alice", UID: 1000, Home: "/home/alice"},
		},
		{
			name:    "when a user outside /home has no such key",
			account: user.Account{Name: "osapitest", UID: 999, Home: "/nonexistent"},
			keys:    []ssh.AuthorizedKey{{Type: "ssh-ed25519", FingerprintSHA256: "SHA256:other"}},
		},
		{
			name:    "when a user outside /home has the key",
			account: user.Account{Name: "osapitest", UID: 999, Home: "/nonexistent"},
			keys:    []ssh.AuthorizedKey{{Type: "ssh-ed25519", FingerprintSHA256: fp1}},
			wantErr: "osapitest: osapi changes only the authorized_keys of a user in /home",
		},
		{
			name:       "when the keys of a user outside /home cannot be read",
			account:    user.Account{Name: "osapitest", UID: 0, Home: "/root"},
			collectErr: errors.New("boom"),
			wantErr:    "boom",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			users := usermocks.NewMockProvider(ctrl)
			users.EXPECT().List(gomock.Any()).Return([]user.Account{tc.account}, tc.userErr)
			sshkey.SetCollectSSH(func(context.Context, source.Sources) (*ssh.Info, error) {
				if tc.collectErr != nil {
					return nil, tc.collectErr
				}

				return &ssh.Info{AuthorizedKeys: map[string][]ssh.AuthorizedKey{
					"osapitest": tc.keys,
				}}, nil
			})
			p, err := sshkey.NewLinux(host.Host{
				Platform:  behavior.PlatformLinux,
				FS:        memfs.New(),
				Escalator: hostmocks.NewMockEscalator(ctrl),
				Required:  map[string]any{user.Behavior.Name: users},
			})
			s.Require().NoError(err)
			changed, err := p.Remove(context.Background(), "osapitest", fp1)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.False(changed)
		})
	}
}

func (s *LinuxPublicTestSuite) TearDownSubTest() {
	sshkey.ResetCollectSSH()
}
