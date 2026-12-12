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

package user_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/user"
)

type ReaderPublicTestSuite struct {
	suite.Suite
}

func (s *ReaderPublicTestSuite) TestList() {
	tests := []struct {
		name       string
		escalate   error
		wantLocked bool
		wantWarn   string
	}{
		{
			name:       "when the step reads the lock",
			wantLocked: true,
		},
		{
			name:     "when the step fails",
			escalate: errors.New("the broker does not answer"),
			wantWarn: "read whether each user is locked: the broker does not answer",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc", 0o755))
			s.Require().NoError(fs.WriteFile("/etc/passwd",
				[]byte("alice:x:1001:1001::/home/alice:/bin/sh\n"), 0o644))
			exec := hostmocks.NewMockExec(ctrl)
			exec.EXPECT().RunReadCmd(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, errors.New("no command")).AnyTimes()
			esc := hostmocks.NewMockEscalator(ctrl)
			esc.EXPECT().Escalate(gomock.Any(), "user", "locked", user.LockedInput{}).
				Return([]byte(`{"users":[{"name":"alice","locked":true}]}`), tc.escalate)
			p, err := user.NewLinux(host.Host{
				FS: fs, Exec: exec, Platform: behavior.PlatformLinux, Escalator: esc,
			})
			s.Require().NoError(err)

			list, err := p.List(context.Background())
			s.Require().NoError(err)
			s.Require().Len(list, 1)
			s.Equal(tc.wantLocked, list[0].Locked)
			if tc.wantWarn != "" {
				s.Contains(list[0].Warnings, tc.wantWarn)
			}
		})
	}
}

func (s *ReaderPublicTestSuite) TestHashCreate() {
	tests := []struct {
		name     string
		in       user.CreateInput
		hashFn   func(string) (string, error)
		wantHash bool
		wantErr  string
	}{
		{
			name:     "a password becomes its hash, and the password goes",
			in:       user.CreateInput{Name: "alice", Password: "pw"},
			wantHash: true,
		},
		{name: "no password, no hash", in: user.CreateInput{Name: "alice"}},
		{
			name:    "when the hash fails, it fails",
			in:      user.CreateInput{Name: "alice", Password: "pw"},
			hashFn:  func(string) (string, error) { return "", errors.New("no salt") },
			wantErr: "no salt",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.hashFn != nil {
				user.SetHashFn(tc.hashFn)
			}
			got, err := user.HashCreate(context.Background(), tc.in)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Empty(got.Password)
			s.Equal(tc.wantHash, strings.HasPrefix(got.PasswordHash, "$6$"))
			if !tc.wantHash {
				s.Empty(got.PasswordHash)
			}
		})
	}
}

func TestReaderPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReaderPublicTestSuite))
}

func (s *ReaderPublicTestSuite) TearDownSubTest() {
	user.ResetHashFn()
}
