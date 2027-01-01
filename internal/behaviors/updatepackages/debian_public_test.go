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
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/updatepackages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type DebianPublicTestSuite struct {
	suite.Suite
}

func (s *DebianPublicTestSuite) TestRefresh() {
	const release = "/var/lib/apt/lists/archive.ubuntu.com_ubuntu_dists_noble_InRelease"
	// write puts text at release, and dir puts a directory there, which the
	// agent cannot read as a file.
	write := func(text string) func(*memfs.MemFS) error {
		return func(fs *memfs.MemFS) error {
			if err := fs.RemoveAll(release); err != nil {
				return err
			}

			return fs.WriteFile(release, []byte(text), 0o644)
		}
	}
	dir := func(fs *memfs.MemFS) error {
		if err := fs.RemoveAll(release); err != nil {
			return err
		}

		return fs.Mkdir(release, 0o755)
	}
	tests := []struct {
		name string
		// before is the index before the refresh; nil is none.
		before func(*memfs.MemFS) error
		// after is what apt-get update writes.
		after        func(*memfs.MemFS) error
		validateFunc func(got bool, err error)
	}{
		{
			name:   "when a repository publishes new data",
			before: write("Date: Mon\n"),
			after:  write("Date: Tue\n"),
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.True(got)
			},
		},
		{
			name:  "when a repository is first fetched",
			after: write("Date: Tue\n"),
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.True(got)
			},
		},
		{
			name:   "when each repository is unchanged",
			before: write("Date: Mon\n"),
			after:  write("Date: Mon\n"),
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.False(got)
			},
		},
		{
			name:   "when a file of the index cannot be read before the refresh",
			before: dir,
			after:  write("Date: Tue\n"),
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, release)
			},
		},
		{
			name:   "when a file of the index cannot be read after the refresh",
			before: write("Date: Mon\n"),
			after:  dir,
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, release)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/var/lib/apt/lists", 0o755))
			if tc.before != nil {
				s.Require().NoError(tc.before(fs))
			}
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), "apt-get", []string{"update"}, "").
				DoAndReturn(func(context.Context, string, []string, string) (string, string, int, error) {
					// apt-get prints Get: on each run; only the file tells.
					return "Get:1 http://archive.ubuntu.com/ubuntu noble InRelease\n", "", 0,
						tc.after(fs)
				})
			p, err := updatepackages.ExportNewDebian(behavior.Host{Exec: exec, FS: fs})
			s.Require().NoError(err)

			got, err := p.Refresh(context.Background())
			tc.validateFunc(got, err)
		})
	}
}

// TestUpdates: apt list runs as a read command, which sets LC_ALL=C,
// so its "upgradable from" is the English that parse reads in each locale.
// A run as a plain command took the host's locale, and a translated apt
// shifted the fields, so the updates were left out.
func (s *DebianPublicTestSuite) TestUpdates() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "apt's list in the C locale is the updates",
			validateFunc: func() {
				exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
				exec.EXPECT().RunReadCmd(gomock.Any(), "apt", []string{"list", "--upgradable"}).
					Return([]byte("curl/noble-updates 8.5.0-2ubuntu10.6 amd64 [upgradable from: 8.5.0-2ubuntu10.5]\n"), nil)
				p, err := updatepackages.ExportNewDebian(behavior.Host{Exec: exec, FS: memfs.New()})
				s.Require().NoError(err)

				got, err := p.Updates(context.Background())
				s.Require().NoError(err)
				s.Equal([]updatepackages.Available{
					{
						Name:           "curl",
						CurrentVersion: "8.5.0-2ubuntu10.5",
						NewVersion:     "8.5.0-2ubuntu10.6",
					},
				}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestDebianPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DebianPublicTestSuite))
}
