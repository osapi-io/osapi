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

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/packages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type WriterPublicTestSuite struct {
	suite.Suite
}

// TestInstall: a version that is not the installed one installs,
// also when it is lower, and the installed one does not; an install that
// leaves no package of the name fails; the examples
// install the newest, which a live runner can. Each package manager takes a
// version in its own form: name=version for apt-get and zypper, and
// name-version for dnf. Each install reports each package that it
// changed, from what dpkg-query or rpm prints before and after it: an
// upgrade of a dependency, a new dependency, and a second version of a
// kernel beside the first.
func (s *WriterPublicTestSuite) TestInstall() {
	const (
		dpkg = "tree\t2.1.1-2\tamd64\tinstalled\ttree\t100\n"
		rpm  = "tree\t2.2.1-1\taarch64\ttree\t100\n"
		libc = "libc6\t2.39-0ubuntu8\tamd64\tinstalled\tGNU C Library\t100\n"
	)
	tests := []struct {
		name        string
		platform    behavior.PlatformName
		build       func(behavior.Host) (packages.Provider, error)
		query       string
		installed   string
		after       string
		pkg         string
		version     string
		wantProgram string
		wantArgs    []string
		wantChanged bool
		wantErr     string
		// wantPackages is each package that the install changed.
		wantPackages []packages.Change
	}{
		{
			name:        "when the version on the Debian family is not the installed one",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			after:       "tree\t2.1.1-3\tamd64\tinstalled\ttree\t100\n",
			version:     "2.1.1-3",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-3",
			},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "tree", Architecture: "amd64", OldVersion: "2.1.1-2", NewVersion: "2.1.1-3"},
			},
		},
		{
			name:      "when an upgrade on the Debian family upgrades a dependency too",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg + libc,
			after: "tree\t2.1.1-3\tamd64\tinstalled\ttree\t100\n" +
				"libc6\t2.39-0ubuntu8.1\tamd64\tinstalled\tGNU C Library\t100\n",
			version:     "2.1.1-3",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-3",
			},
			wantChanged: true,
			wantPackages: []packages.Change{
				{
					Name: "libc6", Architecture: "amd64",
					OldVersion: "2.39-0ubuntu8", NewVersion: "2.39-0ubuntu8.1",
				},
				{Name: "tree", Architecture: "amd64", OldVersion: "2.1.1-2", NewVersion: "2.1.1-3"},
			},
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
			name:      "when the family is SUSE, and the install adds a dependency",
			platform:  behavior.PlatformSUSE,
			build:     packages.ExportNewZypper,
			query:     "rpm",
			installed: rpm,
			after: "tree\t2.2.1-2.1\taarch64\ttree\t100\n" +
				"libtree1\t2.2.1-2.1\taarch64\tlibtree\t100\n",
			version:     "2.2.1-2.1",
			wantProgram: "zypper",
			wantArgs: []string{
				"--non-interactive", "install", "--oldpackage", "--name", "--", "tree=2.2.1-2.1",
			},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "libtree1", Architecture: "aarch64", NewVersion: "2.2.1-2.1"},
				{
					Name:         "tree",
					Architecture: "aarch64",
					OldVersion:   "2.2.1-1",
					NewVersion:   "2.2.1-2.1",
				},
			},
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
				"--non-interactive", "install", "--oldpackage", "--name", "--", "tree=2.2.0-1.1",
			},
			wantChanged: true,
		},
		{
			name:        "when the package manager installs a package of another name",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			after:       dpkg + "mawk\t1.3.4-2\tamd64\tinstalled\tmawk\t100\n",
			pkg:         "awk",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--", "awk",
			},
			wantChanged: true,
			wantErr:     `apt-get installed mawk, not the package "awk"`,
			wantPackages: []packages.Change{
				{Name: "mawk", Architecture: "amd64", NewVersion: "1.3.4-2"},
			},
		},
		{
			name:        "when the name has the architecture of apt-get",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			after:       dpkg + "libc6\t2.39-0ubuntu8\ti386\tinstalled\tlibc6\t100\n",
			pkg:         "libc6:i386",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--",
				"libc6:i386",
			},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "libc6", Architecture: "i386", NewVersion: "2.39-0ubuntu8"},
			},
		},
		{
			name:        "when the name has the architecture of dnf",
			platform:    "rhel",
			build:       packages.ExportNewDNF,
			query:       "rpm",
			installed:   rpm,
			after:       rpm + "bc\t1.08.1-2.fc42\tx86_64\tbc\t100\n",
			pkg:         "bc.x86_64",
			wantProgram: "dnf",
			wantArgs:    []string{"-y", "install", "bc.x86_64"},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "bc", Architecture: "x86_64", NewVersion: "1.08.1-2.fc42"},
			},
		},
		{
			name:        "when the package manager installs no package of the name",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg,
			pkg:         "awk",
			wantProgram: "apt-get",
			wantArgs: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--", "awk",
			},
			wantChanged: true,
			wantErr:     `apt-get installed no package, not the package "awk"`,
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
		{
			name:      "when dnf installs a second version of a kernel, the first stays",
			platform:  "rhel",
			build:     packages.ExportNewDNF,
			query:     "rpm",
			installed: "kernel\t6.11.4-301.fc41\tx86_64\tThe Linux kernel\t100\n",
			after: "kernel\t6.11.4-301.fc41\tx86_64\tThe Linux kernel\t100\n" +
				"kernel\t6.12.5-200.fc41\tx86_64\tThe Linux kernel\t100\n",
			pkg:         "kernel",
			version:     "6.12.5-200.fc41",
			wantProgram: "dnf",
			wantArgs:    []string{"-y", "install", "kernel-6.12.5-200.fc41"},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "kernel", Architecture: "x86_64", NewVersion: "6.12.5-200.fc41"},
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			extensiontest.ReadsThroughRunCmd(exec)
			if tc.after != "" {
				exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
					Return(tc.installed, nil)
				exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
					Return(tc.after, nil)
			}
			exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
				Return(tc.installed, nil).AnyTimes()
			if tc.wantProgram != "" {
				exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.wantProgram, tc.wantArgs, "").
					Return("", "", 0, nil)
			}
			p, err := tc.build(behavior.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			pkg := "tree"
			if tc.pkg != "" {
				pkg = tc.pkg
			}
			list, changed, err := p.Install(context.Background(), pkg, tc.version)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tc.wantChanged, changed)
			s.Equal(tc.wantPackages, list)
		})
	}
}

// TestRemove: a removal of a package that is installed reports each
// package that it changed, from what dpkg-query or rpm prints before and
// after it, also a dependency that the package manager removes with it. A
// package that is not installed runs nothing.
func (s *WriterPublicTestSuite) TestRemove() {
	const (
		dpkg = "tree\t2.1.1-2\tamd64\tinstalled\ttree\t100\n"
		curl = "curl\t8.5.0-2ubuntu10\tamd64\tinstalled\tcurl\t500\n"
		rpm  = "tree\t2.2.1-1.fc42\tx86_64\ttree\t100\n" +
			"libtree1\t2.2.1-1.fc42\tx86_64\tlibtree\t100\n"
		bash = "bash\t5.2.37-1.fc42\tx86_64\tbash\t100\n"
	)
	tests := []struct {
		name         string
		platform     behavior.PlatformName
		build        func(behavior.Host) (packages.Provider, error)
		query        string
		installed    string
		after        string
		afterErr     error
		wantProgram  string
		wantArgs     []string
		wantChanged  bool
		wantErr      string
		wantPackages []packages.Change
	}{
		{
			name:        "when the package is installed on the Debian family, it reports it removed",
			platform:    behavior.PlatformDebian,
			build:       packages.ExportNewDebian,
			query:       "dpkg-query",
			installed:   dpkg + curl,
			after:       curl,
			wantProgram: "apt-get",
			wantArgs:    []string{"remove", "-y", "-o", "DPkg::Lock::Timeout=300", "--", "tree"},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "tree", Architecture: "amd64", OldVersion: "2.1.1-2"},
			},
		},
		{
			name:        "when dnf removes a dependency with the package, it reports both",
			platform:    "rhel",
			build:       packages.ExportNewDNF,
			query:       "rpm",
			installed:   rpm + bash,
			after:       bash,
			wantProgram: "dnf",
			wantArgs:    []string{"-y", "remove", "tree"},
			wantChanged: true,
			wantPackages: []packages.Change{
				{Name: "libtree1", Architecture: "x86_64", OldVersion: "2.2.1-1.fc42"},
				{Name: "tree", Architecture: "x86_64", OldVersion: "2.2.1-1.fc42"},
			},
		},
		{
			name:      "when the package is not installed, nothing runs",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: curl,
		},
		{
			name:        "when the read after the removal fails, it changed and says so",
			platform:    behavior.PlatformSUSE,
			build:       packages.ExportNewZypper,
			query:       "rpm",
			installed:   rpm,
			afterErr:    errors.New("rpm: database is locked"),
			wantProgram: "zypper",
			wantArgs:    []string{"--non-interactive", "remove", "--", "tree"},
			wantChanged: true,
			wantErr:     "read the packages after the removal of tree",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			extensiontest.ReadsThroughRunCmd(exec)
			first := exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
				Return(tc.installed, nil)
			if tc.wantProgram != "" {
				exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.wantProgram, tc.wantArgs, "").
					Return("", "", 0, nil)
				exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
					Return(tc.after, tc.afterErr).After(first)
			}
			p, err := tc.build(behavior.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			list, changed, err := p.Remove(context.Background(), "tree")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tc.wantChanged, changed)
			s.Equal(tc.wantPackages, list)
		})
	}
}

func TestWriterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WriterPublicTestSuite))
}
