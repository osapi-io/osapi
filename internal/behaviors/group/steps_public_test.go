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

package group_test

import (
	"context"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/group"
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

// TestRootGroups: the steps refuse the same groups as behavior.RootGroups.
func (s *StepsPublicTestSuite) TestRootGroups() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "when the steps refuse groups, they are the groups that give root",
			want: behavior.RootGroups(),
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, group.RootGroups)
		})
	}
}

// TestCheckGID: the ID 0 gives root, and so does the ID of a group that
// gives root. Another ID does not.
func (s *StepsPublicTestSuite) TestCheckGID() {
	info := &users.Info{Group: map[string]users.GroupEntry{
		"sudo":       {GID: 27},
		"developers": {GID: 1500},
	}}
	tests := []struct {
		name   string
		gid    int
		wantIs error
	}{
		{name: "when the GID is root's", gid: 0, wantIs: group.ErrRootGroup},
		{name: "when the GID is of a group that gives root", gid: 27, wantIs: group.ErrRootGroup},
		{name: "when the GID is of another group", gid: 1500},
		{name: "when no group has the GID", gid: 1999},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := group.CheckGID(info, tc.gid)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)

				return
			}
			s.NoError(err)
		})
	}
}

// TestRefusals: root refuses a group whose ID is 0, and a step fails when
// it cannot read the accounts of the host.
func (s *StepsPublicTestSuite) TestRefusals() {
	tests := []struct {
		name    string
		step    string
		group   string
		in      any
		wantErr string
	}{
		{
			name:    "when add names a group with the ID 0",
			step:    "add",
			group:   "toor:x:0:\n",
			in:      group.AddInput{Name: "toor"},
			wantErr: "gives root",
		},
		{
			name:    "when add cannot read the accounts",
			step:    "add",
			in:      group.AddInput{Name: "osapitest"},
			wantErr: "read the accounts",
		},
		{
			name:    "when members cannot read the accounts",
			step:    "members",
			in:      group.MembersInput{Name: "osapitest"},
			wantErr: "read the accounts",
		},
		{
			name:    "when remove cannot read the accounts",
			step:    "remove",
			in:      group.RemoveInput{Name: "osapitest"},
			wantErr: "read the accounts",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			if tc.group != "" {
				s.Require().NoError(fs.MkdirAll("/etc", 0o755))
				s.Require().NoError(fs.WriteFile("/etc/passwd",
					[]byte("root:x:0:0:root:/root:/bin/sh\n"), 0o644))
				s.Require().NoError(fs.WriteFile("/etc/group", []byte(tc.group), 0o644))
			}
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			extensiontest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
				Return("", nil).AnyTimes()

			_, err := internalbehavior.Lookup(group.Behavior.Name()).
				PrivilegedStep(tc.step).
				Run(context.Background(),
					behavior.Host{FS: fs, Exec: exec, Platform: behavior.PlatformLinux}, tc.in)

			s.ErrorContains(err, tc.wantErr)
		})
	}
}
