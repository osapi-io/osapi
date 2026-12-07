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

// TestInstallAVersion: a version that is not the installed one installs,
// also when it is lower, and the installed one does not; the examples
// install the newest, which a live runner can. Each package manager takes a
// version in its own form: name=version for apt-get and zypper, and
// name-version for dnf.
func (s *ReaderPublicTestSuite) TestInstallAVersion() {
	const (
		dpkg = "tree\t2.1.1-2\tamd64\tinstalled\ttree\t100\n"
		rpm  = "tree\t2.2.1-1\taarch64\ttree\t100\n"
	)
	tests := []struct {
		name        string
		platform    behavior.PlatformName
		build       func(host.Host) (packages.Provider, error)
		query       string
		installed   string
		version     string
		wantProgram string
		wantArgs    []string
		wantChanged bool
	}{
		{
			name:        "when the version on the Debian family is not the installed one",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			version:     "2.1.1-3",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-3",
			},
			wantChanged: true,
		},
		{
			name:        "when the version on the Debian family is below the installed one",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			version:     "2.1.1-1",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-1",
			},
			wantChanged: true,
		},
		{
			name:      "when the version on the Debian family is the installed one",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			version:   "2.1.1-2",
		},
		{
			name:        "when the family is SUSE",
			platform:    behavior.PlatformSUSE,
			build:       packages.ExportNewZypper,
			query:       "rpm",
			installed:   rpm,
			version:     "2.2.1-2.1",
			wantProgram: "zypper",
			wantArgs: []string{
				"--non-interactive", "install", "--oldpackage", "--", "tree=2.2.1-2.1",
			},
			wantChanged: true,
		},
		{
			name:        "when the version on SUSE is below the installed one",
			platform:    behavior.PlatformSUSE,
			build:       packages.ExportNewZypper,
			query:       "rpm",
			installed:   rpm,
			version:     "2.2.0-1.1",
			wantProgram: "zypper",
			wantArgs: []string{
				"--non-interactive", "install", "--oldpackage", "--", "tree=2.2.0-1.1",
			},
			wantChanged: true,
		},
		{
			name:        "when the family is the RHEL family",
			platform:    "rhel",
			build:       packages.ExportNewDNF,
			query:       "rpm",
			installed:   rpm,
			version:     "2.2.1-2.fc42",
			wantProgram: "dnf",
			wantArgs:    []string{"-y", "install", "tree-2.2.1-2.fc42"},
			wantChanged: true,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			behaviortest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
				Return(tc.installed, nil).AnyTimes()
			if tc.wantProgram != "" {
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), tc.wantProgram, tc.wantArgs).
					Return("", nil)
			}
			p, err := tc.build(host.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			changed, err := p.Install(context.Background(), "tree", tc.version)
			s.NoError(err)
			s.Equal(tc.wantChanged, changed)
		})
	}
}

func TestReaderPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ReaderPublicTestSuite))
}
