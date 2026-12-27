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

package managedfile_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

func (s *StepsPublicTestSuite) TestStepsChecked() {
	tests := []struct {
		name    string
		check   func(managedfile.WriteInput) error
		wantErr string
	}{
		{name: "when the check passes, root writes the file"},
		{
			name:    "when the check fails, root writes nothing",
			check:   func(managedfile.WriteInput) error { return errors.New("not this content") },
			wantErr: "not this content",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			check := tc.check
			if check == nil {
				check = func(managedfile.WriteInput) error { return nil }
			}
			defer internalbehavior.Unregister("probe")
			b := internalbehavior.Lookup(behavior.Register(behavior.Define(
				"probe",
				"Probe",
				behavior.Options(
					managedfile.StepsChecked(false, check, "/etc/x/*.conf")...),
			)).Name())
			fs := memfs.New()
			out, err := b.PrivilegedStep("write").Run(context.Background(), behavior.Host{FS: fs},
				managedfile.WriteInput{Path: "/etc/x/a.conf", Content: []byte("on\n"), Mode: 0o644})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				_, statErr := fs.Stat("/etc/x/a.conf")
				s.Error(statErr)

				return
			}
			s.NoError(err)
			s.Equal(managedfile.StepResult{Changed: true}, out)
		})
	}
}

func (s *StepsPublicTestSuite) TestWriteStep() {
	accounts := func() *memfs.MemFS {
		fs := memfs.New()
		s.Require().NoError(fs.MkdirAll("/etc/x", 0o755))
		s.Require().NoError(fs.WriteFile("/etc/passwd",
			[]byte("root:x:0:0::/root:/bin/sh\napp:x:1000:1000::/home/app:/bin/sh\n"), 0o644))
		s.Require().NoError(fs.WriteFile("/etc/group", []byte("root:x:0:\napp:x:1000:\n"), 0o644))

		return fs
	}
	in := func(owner, group string) managedfile.WriteInput {
		return managedfile.WriteInput{
			Path: "/etc/x/a.conf", Content: []byte("on\n"), Mode: 0o644,
			Owner: owner, Group: group,
		}
	}
	tests := []struct {
		name string
		in   managedfile.WriteInput
		// onDisk is the file that is there before the step, with its mode;
		// "" is no file.
		onDisk     string
		onDiskMode uint32
		// fail is the filesystem call that fails, or "".
		fail avfs.FnVFS
		// users replaces gohai's read of the accounts, when it is set.
		users       func(context.Context, source.Sources) (*users.Info, error)
		wantChanged bool
		wantOwner   [2]int
		wantMode    uint32
		wantErr     error
		wantErrText string
	}{
		{
			name:        "when the file is not there, it is written with its mode",
			in:          in("", ""),
			wantChanged: true,
			wantMode:    0o644,
		},
		{
			name:       "when the file has the content and the mode, nothing changes",
			in:         in("", ""),
			onDisk:     "on\n",
			onDiskMode: 0o644,
			wantMode:   0o644,
		},
		{
			name:        "when the file has the content and another mode, the mode is set",
			in:          in("", ""),
			onDisk:      "on\n",
			onDiskMode:  0o600,
			wantChanged: true,
			wantMode:    0o644,
		},
		{
			name:        "when the owner and the group are set",
			in:          in("app", "app"),
			wantChanged: true,
			wantOwner:   [2]int{1000, 1000},
			wantMode:    0o644,
		},
		{
			name:        "when only the owner is set",
			in:          in("app", ""),
			wantChanged: true,
			wantOwner:   [2]int{1000, 0},
			wantMode:    0o644,
		},
		{
			name:        "when only the group is set",
			in:          in("", "app"),
			wantChanged: true,
			wantOwner:   [2]int{0, 1000},
			wantMode:    0o644,
		},
		{
			name:       "when the file has them already",
			in:         in("root", "root"),
			onDisk:     "on\n",
			onDiskMode: 0o644,
			wantMode:   0o644,
		},
		{
			name:    "when the owner is not a user",
			in:      in("nobody", ""),
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:    "when the group is not a group",
			in:      in("", "nobody"),
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:    "when the mode has a setuid bit",
			in:      managedfile.WriteInput{Path: "/etc/x/a.conf", Mode: 0o4755},
			wantErr: managedfile.ErrSpecialMode,
		},
		{
			name: "when the accounts cannot be read",
			in:   in("app", ""),
			users: func(context.Context, source.Sources) (*users.Info, error) {
				return nil, errors.New("boom")
			},
			wantErrText: "read the accounts: boom",
		},
		{
			name:    "when gohai gives no accounts",
			in:      in("app", ""),
			users:   func(context.Context, source.Sources) (*users.Info, error) { return nil, nil },
			wantErr: managedfile.ErrNoAccount,
		},
		{
			name:        "when the directory cannot be made",
			in:          in("", ""),
			fail:        avfs.FnMkdirAll,
			wantErrText: "create directory: refused",
		},
		{
			name:        "when the file cannot be written",
			in:          in("", ""),
			fail:        avfs.FnOpenFile,
			wantErrText: "write file:",
		},
		{
			name:        "when the file cannot be read after the write",
			in:          in("", ""),
			fail:        avfs.FnLstat,
			wantErrText: "stat file: refused",
		},
		{
			name:        "when the mode cannot be set",
			in:          in("", ""),
			onDisk:      "on\n",
			onDiskMode:  0o600,
			fail:        avfs.FnChmod,
			wantErrText: "set mode:",
		},
		{
			name:        "when the filesystem refuses the owner",
			in:          in("app", ""),
			fail:        avfs.FnChown,
			wantErrText: "set ownership: refused",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.users != nil {
				managedfile.SetCollectUsers(tc.users)
			}
			base := accounts()
			if tc.onDisk != "" {
				s.Require().NoError(base.WriteFile("/etc/x/a.conf", []byte(tc.onDisk), 0o644))
				s.Require().NoError(base.Chmod("/etc/x/a.conf", fs.FileMode(tc.onDiskMode)))
			}
			var vfs avfs.VFS = base
			if tc.fail != 0 {
				failing := failfs.New(base)
				s.Require().NoError(failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == tc.fail {
							return errors.New("refused")
						}

						return nil
					}))
				vfs = failing
			}

			got, err := managedfile.WriteStep(context.Background(),
				behavior.Host{Platform: behavior.PlatformDebian, FS: vfs}, tc.in)

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantErrText != "":
				s.ErrorContains(err, tc.wantErrText)
			default:
				s.Require().NoError(err)
				s.Equal(tc.wantChanged, got.Changed)
				data, err := base.ReadFile("/etc/x/a.conf")
				s.Require().NoError(err)
				s.Equal(string(tc.in.Content), string(data))
				info, err := base.Lstat("/etc/x/a.conf")
				s.Require().NoError(err)
				s.Equal(fs.FileMode(tc.wantMode), info.Mode().Perm())
				st := base.ToSysStat(info)
				s.Equal(tc.wantOwner, [2]int{st.Uid(), st.Gid()})
			}
		})
	}
}

func (s *StepsPublicTestSuite) TestThrough() {
	tests := []struct {
		name string
		// own is true for a provider that host.Build made for managedfile.
		own bool
	}{
		{name: "when the provider is managedfile's own, a write goes through the step", own: true},
		{name: "when the provider is not managedfile's own, it stays as it is"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			esc := hostmocks.NewMockEscalator(ctrl)
			state := providermocks.NewMockFileState(ctrl)
			h := behavior.Host{
				Platform:  "debian",
				FS:        memfs.New(),
				FileState: state,
				Escalator: esc,
			}
			if !tc.own {
				other := mocks.NewMockProvider(ctrl)
				s.Equal(other, managedfile.Through(other, h, "sysctl"))

				return
			}
			p, err := behavior.Build(managedfile.Behavior, h)
			s.Require().NoError(err)
			esc.EXPECT().
				Escalate(gomock.Any(), "sysctl", "write", gomock.Any()).
				Return([]byte(`{"changed":true}`), nil)
			state.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, jetstream.ErrKeyNotFound)
			// The record before the file, and the record after it.
			state.EXPECT().KVPut(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(uint64(1), nil).Times(2)
			bound := managedfile.Through(p.(managedfile.Provider), h, "sysctl")
			changed, err := bound.Write(context.Background(),
				managedfile.File{Path: "/etc/sysctl.d/osapi-a.conf", Content: []byte("a = 1\n")})
			s.NoError(err)
			s.True(changed)
		})
	}
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	managedfile.ResetCollectUsers()
}
