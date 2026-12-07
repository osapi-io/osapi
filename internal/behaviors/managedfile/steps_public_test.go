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
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile/mocks"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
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
			b := behavior.Define("probe", "Probe",
				behavior.Options(managedfile.StepsChecked(false, check, "/etc/x/*.conf")...))
			fs := memfs.New()
			out, err := b.PrivilegedStep("write").Run(context.Background(), host.Host{FS: fs},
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

func (s *StepsPublicTestSuite) TestWriteStepOwner() {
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
	owner := func(fs *memfs.MemFS) (int, int) {
		info, err := fs.Lstat("/etc/x/a.conf")
		s.Require().NoError(err)
		st := fs.ToSysStat(info)

		return st.Uid(), st.Gid()
	}
	tests := []struct {
		name    string
		in      managedfile.WriteInput
		want    [2]int
		wantErr error
	}{
		{
			name: "when the owner and the group are set",
			in:   in("app", "app"),
			want: [2]int{1000, 1000},
		},
		{name: "when only the owner is set", in: in("app", ""), want: [2]int{1000, 0}},
		{name: "when only the group is set", in: in("", "app"), want: [2]int{0, 1000}},
		{name: "when the file has them already", in: in("root", "root")},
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
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := accounts()
			_, err := managedfile.WriteStep(context.Background(),
				host.Host{Platform: behavior.PlatformDebian, FS: fs}, tc.in)
			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			uid, gid := owner(fs)
			s.Equal(tc.want, [2]int{uid, gid})
		})
	}

	s.Run("when the accounts cannot be read", func() {
		defer managedfile.SetCollectUsers(func(context.Context, source.Sources) (any, error) {
			return nil, errors.New("boom")
		})()
		_, err := managedfile.WriteStep(context.Background(),
			host.Host{Platform: behavior.PlatformDebian, FS: accounts()}, in("app", ""))
		s.ErrorContains(err, "read the accounts: boom")
	})
	s.Run("when gohai gives no accounts", func() {
		defer managedfile.SetCollectUsers(func(context.Context, source.Sources) (any, error) {
			return nil, nil
		})()
		_, err := managedfile.WriteStep(context.Background(),
			host.Host{Platform: behavior.PlatformDebian, FS: accounts()}, in("app", ""))
		s.ErrorIs(err, managedfile.ErrNoAccount)
	})
	s.Run("when the filesystem refuses the owner", func() {
		fs := failfs.New(accounts())
		s.Require().NoError(fs.SetFailFunc(
			func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
				if fn == avfs.FnChown {
					return errors.New("refused")
				}

				return nil
			}))
		_, err := managedfile.WriteStep(context.Background(),
			host.Host{Platform: behavior.PlatformDebian, FS: fs}, in("app", ""))
		s.ErrorContains(err, "set ownership: refused")
	})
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
			h := host.Host{Platform: "debian", FS: memfs.New(), FileState: state, Escalator: esc}
			if !tc.own {
				other := mocks.NewMockProvider(ctrl)
				s.Equal(other, managedfile.Through(other, h, "sysctl"))

				return
			}
			p, err := host.Build(managedfile.Behavior, h)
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
