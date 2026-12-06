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

package packages_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/packages"
)

type ReaderPublicTestSuite struct {
	suite.Suite
}

// TestWritesAreUnsupported covers the reader's writes, which no host calls:
// install and remove run on the Debian family only.
func (s *ReaderPublicTestSuite) TestWritesAreUnsupported() {
	p, err := packages.ExportNewReader(host.Host{Platform: behavior.PlatformLinux})
	s.Require().NoError(err)

	_, err = p.Install(context.Background(), "curl", "")
	s.ErrorIs(err, behavior.ErrUnsupported)
	_, err = p.Remove(context.Background(), "curl")
	s.ErrorIs(err, behavior.ErrUnsupported)
}

func (s *ReaderPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		platform     behavior.PlatformName
		validateFunc func(list []packages.Installed, err error)
	}{
		{
			name:     "when the family has neither dpkg nor rpm, the list is skipped",
			platform: "arch",
			validateFunc: func(list []packages.Installed, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Empty(list)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := packages.ExportNewReader(host.Host{Platform: tc.platform})
			s.Require().NoError(err)

			tc.validateFunc(p.List(context.Background()))
		})
	}
}

// TestInstallAVersion covers a version that is not the installed one, and
// one that is: the examples install the newest, which a live runner can.
func (s *ReaderPublicTestSuite) TestInstallAVersion() {
	ctrl := gomock.NewController(s.T())
	exec := hostmocks.NewMockExec(ctrl)
	behaviortest.ReadsThroughRunCmd(exec)
	exec.EXPECT().RunCmd(gomock.Any(), "dpkg-query", gomock.Any()).
		Return("tree\t2.1.1-2\tamd64\tinstalled\ttree\t100\n", nil).AnyTimes()
	exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "apt-get",
		[]string{
			"install",
			"-y",
			"-o",
			"DPkg::Lock::Timeout=300",
			"--",
			"tree=2.1.1-3",
		}).
		Return("", nil)
	p, err := packages.ExportNewDebian(host.Host{Platform: behavior.PlatformDebian, Exec: exec})
	s.Require().NoError(err)

	changed, err := p.Install(context.Background(), "tree", "2.1.1-3")
	s.NoError(err)
	s.True(changed, "another version installs")

	changed, err = p.Install(context.Background(), "tree", "2.1.1-2")
	s.NoError(err)
	s.False(changed, "the installed version does not")
}

func TestReaderPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ReaderPublicTestSuite))
}

// TestBrewInPart: a brew that lists the formulae and refuses the casks
// keeps the formulae, each with the failure as a warning, and get finds
// one. With no formula to carry the warning, the read fails.
func (s *ReaderPublicTestSuite) TestBrewInPart() {
	ctx := context.Background()
	reader := func(formulae string) packages.Provider {
		exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
		behaviortest.ReadsThroughRunCmd(exec)
		exec.EXPECT().RunCmd(gomock.Any(), "brew", []string{"list", "--formula", "--versions"}).
			Return(formulae, nil).AnyTimes()
		exec.EXPECT().RunCmd(gomock.Any(), "brew", []string{"list", "--cask", "--versions"}).
			Return("", errors.New("cask refused")).AnyTimes()
		p, err := packages.ExportNewReader(host.Host{
			FS: memfs.New(), Exec: exec, Platform: behavior.PlatformDarwin,
		})
		s.Require().NoError(err)

		return p
	}
	warnings := []string{"brew list --cask: cask refused"}
	list := func(formulae string) func() (any, error) {
		return func() (any, error) {
			return packages.List(ctx, reader(formulae), packages.ListInput{})
		}
	}
	tests := []struct {
		name    string
		call    func() (any, error)
		want    any
		wantErr string
	}{
		{
			name: "when the casks fail, each formula has the warning",
			call: list("jq 1.7.1\n"),
			want: []packages.Installed{
				{Name: "jq", Version: "1.7.1", Manager: "brew", Warnings: warnings},
			},
		},
		{
			name: "when the casks fail, a get has the warning",
			call: func() (any, error) {
				one, err := packages.Get(ctx, reader("jq 1.7.1\n"), packages.GetInput{Name: "jq"})

				return one.Warnings, err
			},
			want: warnings,
		},
		{
			name:    "when the casks fail and there is no formula, it is the error",
			call:    list(""),
			wantErr: "cask refused",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := tc.call()
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
