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

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

// accountFiles writes an /etc/passwd, an /etc/group and an /etc/shadow
// with root to fs, and with the lines of passwd.
func (s *LinuxPublicTestSuite) accountFiles(
	fs avfs.VFS,
	passwd string,
) {
	s.Require().NoError(fs.MkdirAll("/etc", 0o755))
	s.Require().NoError(fs.WriteFile("/etc/passwd",
		[]byte("root:x:0:0:root:/root:/bin/sh\n"+passwd), 0o644))
	s.Require().NoError(fs.WriteFile("/etc/group", []byte("root:x:0:\n"), 0o644))
	s.Require().NoError(fs.WriteFile("/etc/shadow",
		[]byte("root:*:19000:0:99999:7:::\nosapitest:!:19000:0:99999:7:::\n"), 0o600))
}

// TestAddWhenThePasswordFails: when chpasswd fails after useradd, the add
// step removes the user again, so that a second run adds it with its
// password instead of finding it and reporting changed: false.
func (s *LinuxPublicTestSuite) TestAddWhenThePasswordFails() {
	chpasswdErr := errors.New("chpasswd: PAM failure")
	tests := []struct {
		name        string
		home        string
		noHome      bool
		homeExists  bool
		statFails   bool
		userdelErr  error
		wantUseradd []string
		wantUserdel []string
	}{
		{
			name:        "the user is removed with the home that useradd made",
			wantUseradd: []string{"--create-home", "--", "osapitest"},
			wantUserdel: []string{"-r", "--", "osapitest"},
		},
		{
			name:        "when userdel fails too, both errors return",
			userdelErr:  errors.New("userdel: user is logged in"),
			wantUseradd: []string{"--create-home", "--", "osapitest"},
			wantUserdel: []string{"-r", "--", "osapitest"},
		},
		{
			name:        "a home that was there before useradd stays",
			home:        "/home/svc",
			homeExists:  true,
			wantUseradd: []string{"--create-home", "-d", "/home/svc", "--", "osapitest"},
			wantUserdel: []string{"--", "osapitest"},
		},
		{
			name:        "a home that cannot be read stays, as one that was there does",
			home:        "/home/svc",
			statFails:   true,
			wantUseradd: []string{"--create-home", "-d", "/home/svc", "--", "osapitest"},
			wantUserdel: []string{"--", "osapitest"},
		},
		{
			name:        "a user with no home goes with no -r, so no home goes with it",
			home:        "/home/svc",
			noHome:      true,
			wantUseradd: []string{"--no-create-home", "-d", "/home/svc", "--", "osapitest"},
			wantUserdel: []string{"--", "osapitest"},
		},
		{
			name:        "a home that useradd makes goes with the user",
			home:        "/home/svc",
			wantUseradd: []string{"--create-home", "-d", "/home/svc", "--", "osapitest"},
			wantUserdel: []string{"-r", "--", "osapitest"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := failfs.New(memfs.New())
			s.Require().NoError(fs.SetFailFunc(func(
				_ avfs.VFSBase,
				fn avfs.FnVFS,
				param *failfs.FailParam,
			) error {
				if tc.statFails && fn == avfs.FnStat && param.Path == tc.home {
					return errors.New("permission denied")
				}

				return nil
			}))
			s.accountFiles(fs, "")
			if tc.homeExists {
				s.Require().NoError(fs.MkdirAll(tc.home, 0o755))
			}
			exec := hostmocks.NewMockExec(ctrl)
			extensiontest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), "id", gomock.Any()).Return("0", nil).AnyTimes()
			gomock.InOrder(
				exec.EXPECT().
					RunCmd(gomock.Any(), "useradd", tc.wantUseradd).
					Return("", nil),
				exec.EXPECT().
					RunPrivilegedCmdWithStdin(gomock.Any(), "chpasswd", []string{"-e"},
						"osapitest:$6$salt$hash\n").
					Return("", chpasswdErr),
				exec.EXPECT().
					RunCmd(gomock.Any(), "userdel", tc.wantUserdel).
					Return("", tc.userdelErr),
			)

			_, err := internalbehavior.Lookup(user.Behavior.Name()).
				PrivilegedStep("add").
				Run(context.Background(),
					behavior.Host{FS: fs, Exec: exec, Platform: "linux"}, user.AddInput{
						Name:         "osapitest",
						Home:         tc.home,
						NoHome:       tc.noHome,
						PasswordHash: "$6$salt$hash",
					})

			s.ErrorIs(err, chpasswdErr)
			if tc.userdelErr != nil {
				s.ErrorIs(err, tc.userdelErr)
			}
		})
	}
}

// TestCreate: when the add step fails, changed says
// whether the step left the user on the host.
func (s *LinuxPublicTestSuite) TestCreate() {
	stepErr := errors.New("add: chpasswd failed")
	tests := []struct {
		name        string
		stays       bool
		wantChanged bool
	}{
		{name: "when the user went again, nothing changed"},
		{name: "when the user stays, the host changed", stays: true, wantChanged: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			s.accountFiles(fs, "")
			exec := hostmocks.NewMockExec(ctrl)
			extensiontest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), "id", gomock.Any()).Return("1000", nil).AnyTimes()
			esc := hostmocks.NewMockEscalator(ctrl)
			esc.EXPECT().
				Escalate(gomock.Any(), "user", "add", gomock.Any()).
				DoAndReturn(func(context.Context, string, string, any) ([]byte, error) {
					if tc.stays {
						s.accountFiles(fs, "osapitest:x:1001:1001::/home/osapitest:/bin/sh\n")
					}

					return nil, stepErr
				})
			p, err := user.NewLinux(behavior.Host{
				FS: fs, Exec: exec, Platform: "linux", Escalator: esc,
			})
			s.Require().NoError(err)

			changed, err := p.Create(context.Background(), user.CreateInput{Name: "osapitest"})

			s.ErrorIs(err, stepErr)
			s.Equal(tc.wantChanged, changed)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
