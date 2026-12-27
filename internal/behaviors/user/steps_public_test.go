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
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// The account files of the tests of the steps: root, alice, and toor, whose
// ID is 0.
const (
	stepPasswd = "root:x:0:0:root:/root:/bin/sh\n" +
		"alice:x:1000:1000::/home/alice:/bin/sh\n" +
		"toor:x:0:0::/root:/bin/sh\n"
	stepGroup  = "root:x:0:\nalice:x:1000:\ntoor:x:0:\n"
	stepShadow = "root:*:19000:0:99999:7:::\nalice:$6$s$h:19000:0:99999:7:::\n"
)

// stepHost is a host with the account files that files names, and a
// command runner that answers id and each program of the steps.
func (s *StepsPublicTestSuite) stepHost(
	ctrl *gomock.Controller,
	files map[string]string,
) (behavior.Host, *hostmocks.MockExec) {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/etc", 0o755))
	for p, content := range files {
		s.Require().NoError(fs.WriteFile(p, []byte(content), 0o600))
	}
	exec := hostmocks.NewMockExec(ctrl)
	extensiontest.ReadsThroughRunCmd(exec)
	exec.EXPECT().RunCmd(gomock.Any(), "id", gomock.Any()).Return("0", nil).AnyTimes()

	return behavior.Host{FS: fs, Exec: exec, Platform: behavior.PlatformLinux}, exec
}

// accountFiles are the account files of a host with root, alice and toor.
var accountFiles = map[string]string{
	"/etc/passwd": stepPasswd,
	"/etc/group":  stepGroup,
	"/etc/shadow": stepShadow,
}

// TestSteps: root refuses the user root and each user whose ID is 0, a
// hash that is not a crypt hash, and a host whose accounts it cannot read.
// Each step reports the failure of its program, and the password step gives
// the hash to chpasswd on its standard input, never in an argument.
func (s *StepsPublicTestSuite) TestSteps() {
	fails := func(program string) func(e *hostmocks.MockExec) {
		return func(e *hostmocks.MockExec) {
			e.EXPECT().RunCmd(gomock.Any(), program, gomock.Any()).
				Return("", errors.New("exit status 1"))
		}
	}
	tests := []struct {
		name         string
		step         string
		files        map[string]string
		in           any
		exec         func(e *hostmocks.MockExec)
		wantErr      string
		validateFunc func(out any)
	}{
		{
			name:    "when add cannot read a group",
			step:    "add",
			in:      user.AddInput{Name: "osapitest"},
			wantErr: "no group",
		},
		{
			name:    "when add cannot read a user",
			step:    "add",
			files:   map[string]string{"/etc/group": stepGroup},
			in:      user.AddInput{Name: "osapitest"},
			wantErr: "no user",
		},
		{
			name:    "when add has a hash that is not a crypt hash",
			step:    "add",
			files:   accountFiles,
			in:      user.AddInput{Name: "osapitest", PasswordHash: "plain"},
			wantErr: "not a crypt hash",
		},
		{
			name:    "when add names a user whose ID is 0",
			step:    "add",
			files:   accountFiles,
			in:      user.AddInput{Name: "toor"},
			wantErr: "ID is 0",
		},
		{
			name:    "when change joins a group whose ID is 0",
			step:    "change",
			files:   accountFiles,
			in:      user.ChangeInput{Name: "alice", Groups: []string{"toor"}},
			wantErr: "gives root",
		},
		{
			name:    "when change cannot read the accounts",
			step:    "change",
			in:      user.ChangeInput{Name: "alice", Shell: "/bin/sh"},
			wantErr: "no group",
		},
		{
			name:    "when remove cannot read the accounts",
			step:    "remove",
			in:      user.RemoveInput{Name: "alice"},
			wantErr: "no group",
		},
		{
			name:    "when password cannot read the accounts",
			step:    "password",
			in:      user.PasswordInput{Name: "alice", PasswordHash: "$6$salt$hash"},
			wantErr: "no group",
		},
		{
			name:    "when password names root",
			step:    "password",
			files:   accountFiles,
			in:      user.PasswordInput{Name: "root", PasswordHash: "$6$salt$hash"},
			wantErr: "refuses root",
		},
		{
			name:    "when password names a user whose ID is 0",
			step:    "password",
			files:   accountFiles,
			in:      user.PasswordInput{Name: "toor", PasswordHash: "$6$salt$hash"},
			wantErr: "ID is 0",
		},
		{
			name:    "when password has a hash that is not a crypt hash",
			step:    "password",
			files:   accountFiles,
			in:      user.PasswordInput{Name: "alice", PasswordHash: "plain"},
			wantErr: "not a crypt hash",
		},
		{
			name:    "when locked cannot read the accounts",
			step:    "locked",
			in:      user.LockedInput{},
			wantErr: "no group",
		},
		{
			name:    "when add runs useradd and it fails",
			step:    "add",
			files:   accountFiles,
			in:      user.AddInput{Name: "osapitest"},
			exec:    fails("useradd"),
			wantErr: "add user osapitest",
		},
		{
			name:    "when change runs usermod and it fails",
			step:    "change",
			files:   accountFiles,
			in:      user.ChangeInput{Name: "alice", Lock: "locked"},
			exec:    fails("usermod"),
			wantErr: "change user alice",
		},
		{
			name:  "when change has no field, it runs no usermod",
			step:  "change",
			files: accountFiles,
			in:    user.ChangeInput{Name: "alice"},
		},
		{
			name:  "when password sets a hash, chpasswd reads it on its standard input",
			step:  "password",
			files: accountFiles,
			in:    user.PasswordInput{Name: "alice", PasswordHash: "$6$salt$hash"},
			exec: func(e *hostmocks.MockExec) {
				e.EXPECT().
					RunPrivilegedCmdWithStdin(gomock.Any(), "chpasswd", []string{"-e"},
						"alice:$6$salt$hash\n").
					Return("", nil)
			},
		},
		{
			name:  "when locked reads the accounts, it gives no password and no hash",
			step:  "locked",
			files: accountFiles,
			in:    user.LockedInput{},
			validateFunc: func(out any) {
				s.ElementsMatch([]user.LockedUser{
					{Name: "root", Locked: true},
					{Name: "alice"},
				}, out.(user.LockedResult).Users)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			h, exec := s.stepHost(gomock.NewController(s.T()), tc.files)
			if tc.exec != nil {
				tc.exec(exec)
			}

			out, err := internalbehavior.Lookup(user.Behavior.Name()).
				PrivilegedStep(tc.step).
				Run(context.Background(), h, tc.in)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			if tc.validateFunc != nil {
				tc.validateFunc(out)
			}
		})
	}
}
