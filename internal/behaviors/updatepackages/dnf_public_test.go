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

type DNFPublicTestSuite struct {
	suite.Suite
}

func dnfQuery(
	which string,
) []string {
	return []string{"-q", "-C", "repoquery", which, "--qf", `%{name} %{arch} %{evr}\n`}
}

func (s *DNFPublicTestSuite) TestUpdates() {
	tests := []struct {
		name         string
		upgrades     string
		upgradesErr  error
		installed    string
		installedErr error
		want         []updatepackages.Available
		wantErr      string
	}{
		{
			name:     "when a package has an update for each of two architectures",
			upgrades: "glibc x86_64 2.41-9.fc42\nglibc i686 2.41-9.fc42\n",
			installed: "glibc x86_64 2.41-5.fc42\nglibc i686 2.41-4.fc42\n" +
				"a line that is not a package\n",
			want: []updatepackages.Available{
				{Name: "glibc", CurrentVersion: "2.41-5.fc42", NewVersion: "2.41-9.fc42"},
				{Name: "glibc", CurrentVersion: "2.41-4.fc42", NewVersion: "2.41-9.fc42"},
			},
		},
		{
			name: "when dnf has no updates",
			want: []updatepackages.Available{},
		},
		{
			name:        "when the query of the updates fails",
			upgradesErr: errors.New("exit status 1"),
			wantErr:     "list the updates: exit status 1",
		},
		{
			name:         "when the query of the installed packages fails",
			installedErr: errors.New("exit status 1"),
			wantErr:      "list the installed packages: exit status 1",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunReadCmd(gomock.Any(), "dnf", dnfQuery("--upgrades")).
				Return([]byte(tc.upgrades), tc.upgradesErr)
			if tc.upgradesErr == nil {
				exec.EXPECT().RunReadCmd(gomock.Any(), "dnf", dnfQuery("--installed")).
					Return([]byte(tc.installed), tc.installedErr)
			}
			p, err := updatepackages.ExportNewDNF(behavior.Host{Exec: exec, FS: memfs.New()})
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

func (s *DNFPublicTestSuite) TestRefresh() {
	const repomd = "/var/cache/libdnf5/updates-0123/repodata/repomd.xml"
	tests := []struct {
		name    string
		before  string
		after   string
		code    int
		stderr  string
		want    bool
		wantErr string
	}{
		{
			name:   "when a repository publishes new data",
			before: "<revision>1</revision>",
			after:  "<revision>2</revision>",
			want:   true,
		},
		{name: "when a repository is first fetched", after: "<revision>2</revision>", want: true},
		{
			name:   "when each repository is unchanged",
			before: "<revision>1</revision>",
			after:  "<revision>1</revision>",
		},
		{
			name:    "when another process holds the rpm transaction lock",
			before:  "<revision>1</revision>",
			after:   "<revision>1</revision>",
			code:    1,
			stderr:  "Failed to obtain rpm transaction lock. Another transaction is in progress.\n",
			wantErr: "dnf is busy: another process holds the lock of the package manager",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/var/cache/libdnf5/updates-0123/repodata", 0o755))
			if tc.before != "" {
				s.Require().NoError(fs.WriteFile(repomd, []byte(tc.before), 0o644))
			}
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().
				RunPrivilegedCmdFull(gomock.Any(), "dnf", []string{"makecache", "--refresh"}, "").
				DoAndReturn(func(context.Context, string, []string, string) (string, string, int, error) {
					// dnf prints the same line when nothing changed.
					err := fs.WriteFile(repomd, []byte(tc.after), 0o644)

					return "Metadata cache created.\n", tc.stderr, tc.code, err
				})
			p, err := updatepackages.ExportNewDNF(behavior.Host{Exec: exec, FS: fs})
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

func TestDNFPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DNFPublicTestSuite))
}
