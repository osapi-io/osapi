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

package updatepackages_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/updatepackages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type ZypperPublicTestSuite struct {
	suite.Suite
}

var zypperList = []string{"--non-interactive", "--no-refresh", "--xmlout", "list-updates"}

func (s *ZypperPublicTestSuite) TestUpdates() {
	tests := []struct {
		name    string
		out     string
		err     error
		want    []updatepackages.Available
		wantErr string
	}{
		{
			name: "when zypper lists a package and a patch, it gives the package",
			out: `<?xml version='1.0'?><stream><update-status version="0.6"><update-list>` +
				`<update kind="package" name="curl" edition="8.22.0-1.1" edition-old="8.14.1-9.1"/>` +
				`<update kind="patch" name="openSUSE-2026-1" edition="1"/>` +
				`</update-list></update-status></stream>`,
			want: []updatepackages.Available{
				{Name: "curl", CurrentVersion: "8.14.1-9.1", NewVersion: "8.22.0-1.1"},
			},
		},
		{
			name: "when zypper has no updates",
			out:  `<?xml version='1.0'?><stream><update-status version="0.6"><update-list/></update-status></stream>`,
			want: []updatepackages.Available{},
		},
		{
			name:    "when zypper fails",
			err:     errors.New("exit status 4"),
			wantErr: "list the updates: exit status 4",
		},
		{
			name:    "when the output is not XML",
			out:     "<stream>",
			wantErr: "read the updates of zypper",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunReadCmd(gomock.Any(), "zypper", zypperList).
				Return([]byte(tc.out), tc.err)
			p, err := updatepackages.ExportNewZypper(behavior.Host{Exec: exec, FS: memfs.New()})
			s.Require().NoError(err)

			got, err := p.Updates(context.Background())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *ZypperPublicTestSuite) TestRefresh() {
	const repomd = "/var/cache/zypp/raw/repo-oss/repodata/repomd.xml"
	tests := []struct {
		name    string
		before  string
		after   string
		code    int
		err     error
		want    bool
		wantErr string
	}{
		{
			name:   "when a repository publishes new data",
			before: "<revision>1</revision>",
			after:  "<revision>2</revision>",
			want:   true,
		},
		{
			name:   "when each repository is unchanged",
			before: "<revision>1</revision>",
			after:  "<revision>1</revision>",
		},
		{
			name:    "when zypper fails",
			before:  "<revision>1</revision>",
			after:   "<revision>1</revision>",
			err:     errors.New("exit status 4"),
			wantErr: "refresh the package index: exit status 4",
		},
		{
			name:    "when another process holds the lock of zypper",
			before:  "<revision>1</revision>",
			after:   "<revision>1</revision>",
			code:    7,
			wantErr: "zypper is busy: another process holds the lock of the package manager",
		},
		{
			name:    "when zypper exits with an error",
			before:  "<revision>1</revision>",
			after:   "<revision>1</revision>",
			code:    4,
			wantErr: "command zypper failed with exit code 4",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/var/cache/zypp/raw/repo-oss/repodata", 0o755))
			s.Require().NoError(fs.WriteFile(repomd, []byte(tc.before), 0o644))
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().
				RunPrivilegedCmdFull(gomock.Any(), "zypper", []string{"--non-interactive", "refresh"}, "").
				DoAndReturn(func(context.Context, string, []string, string) (string, string, int, error) {
					err := errors.Join(fs.WriteFile(repomd, []byte(tc.after), 0o644), tc.err)

					return "", "", tc.code, err
				})
			p, err := updatepackages.ExportNewZypper(behavior.Host{Exec: exec, FS: fs})
			s.Require().NoError(err)

			got, err := p.Refresh(context.Background())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func TestZypperPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ZypperPublicTestSuite))
}
