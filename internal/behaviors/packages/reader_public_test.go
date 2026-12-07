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
	"testing"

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
			p, err := packages.ExportNewDNF(host.Host{Platform: tc.platform})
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

// TestInstallAVersionByFamily: each package manager takes a version in its
// own form: name=version for zypper, and name-version for dnf.
func (s *ReaderPublicTestSuite) TestInstallAVersionByFamily() {
	tests := []struct {
		name     string
		platform behavior.PlatformName
		build    func(host.Host) (packages.Provider, error)
		program  string
		args     []string
	}{
		{
			name:     "when the family is SUSE",
			platform: behavior.PlatformSUSE,
			build:    packages.ExportNewZypper,
			program:  "zypper",
			args:     []string{"--non-interactive", "install", "--", "tree=2.2.1-2.1"},
		},
		{
			name:     "when the family is the RHEL family",
			platform: "rhel",
			build:    packages.ExportNewDNF,
			program:  "dnf",
			args:     []string{"-y", "install", "tree-2.2.1-2.fc42"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			behaviortest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), "rpm", gomock.Any()).
				Return("tree\t2.2.1-1\taarch64\ttree\t100\n", nil).AnyTimes()
			exec.EXPECT().RunPrivilegedCmd(gomock.Any(), tc.program, tc.args).Return("", nil)
			p, err := tc.build(host.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			version := tc.args[len(tc.args)-1][len("tree")+1:]
			changed, err := p.Install(context.Background(), "tree", version)
			s.NoError(err)
			s.True(changed)
		})
	}
}

func TestReaderPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ReaderPublicTestSuite))
}
