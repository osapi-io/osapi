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
		name         string
		platform     behavior.PlatformName
		build        func(behavior.Host) (packages.Provider, error)
		query        string
		installed    string
		after        string
		pkg          string
		version      string
		program      string
		args         []string
		validateFunc func(list []packages.Change, changed bool, err error)
	}{
		{
			name:      "when the version on the Debian family is not the installed one",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			after:     "tree\t2.1.1-3\tamd64\tinstalled\ttree\t100\n",
			version:   "2.1.1-3",
			program:   "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-3",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{
						Name:         "tree",
						Architecture: "amd64",
						OldVersion:   "2.1.1-2",
						NewVersion:   "2.1.1-3",
					},
				}, list)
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
			version: "2.1.1-3",
			program: "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-3",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{
						Name: "libc6", Architecture: "amd64",
						OldVersion: "2.39-0ubuntu8", NewVersion: "2.39-0ubuntu8.1",
					},
					{
						Name:         "tree",
						Architecture: "amd64",
						OldVersion:   "2.1.1-2",
						NewVersion:   "2.1.1-3",
					},
				}, list)
			},
		},
		{
			name:      "when the version on the Debian family is below the installed one",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			version:   "2.1.1-1",
			program:   "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades",
				"--", "tree=2.1.1-1",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when the version on the Debian family is the installed one",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			version:   "2.1.1-2",
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.False(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when the family is SUSE, and the install adds a dependency",
			platform:  behavior.PlatformSUSE,
			build:     packages.ExportNewZypper,
			query:     "rpm",
			installed: rpm,
			after: "tree\t2.2.1-2.1\taarch64\ttree\t100\n" +
				"libtree1\t2.2.1-2.1\taarch64\tlibtree\t100\n",
			version: "2.2.1-2.1",
			program: "zypper",
			args: []string{
				"--non-interactive", "install", "--oldpackage", "--name", "--", "tree=2.2.1-2.1",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "libtree1", Architecture: "aarch64", NewVersion: "2.2.1-2.1"},
					{
						Name:         "tree",
						Architecture: "aarch64",
						OldVersion:   "2.2.1-1",
						NewVersion:   "2.2.1-2.1",
					},
				}, list)
			},
		},
		{
			name:      "when the version on SUSE is below the installed one",
			platform:  behavior.PlatformSUSE,
			build:     packages.ExportNewZypper,
			query:     "rpm",
			installed: rpm,
			version:   "2.2.0-1.1",
			program:   "zypper",
			args: []string{
				"--non-interactive", "install", "--oldpackage", "--name", "--", "tree=2.2.0-1.1",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when the package manager installs a package of another name",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			after:     dpkg + "mawk\t1.3.4-2\tamd64\tinstalled\tmawk\t100\n",
			pkg:       "awk",
			program:   "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--", "awk",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.ErrorContains(err, `apt-get installed mawk, not the package "awk"`)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "mawk", Architecture: "amd64", NewVersion: "1.3.4-2"},
				}, list)
			},
		},
		{
			name:      "when the name has the architecture of apt-get",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			after:     dpkg + "libc6\t2.39-0ubuntu8\ti386\tinstalled\tlibc6\t100\n",
			pkg:       "libc6:i386",
			program:   "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--",
				"libc6:i386",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "libc6", Architecture: "i386", NewVersion: "2.39-0ubuntu8"},
				}, list)
			},
		},
		{
			name:      "when the name has the architecture of dnf",
			platform:  "rhel",
			build:     packages.ExportNewDNF,
			query:     "rpm",
			installed: rpm,
			after:     rpm + "bc\t1.08.1-2.fc42\tx86_64\tbc\t100\n",
			pkg:       "bc.x86_64",
			program:   "dnf",
			args:      []string{"-y", "install", "bc.x86_64"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "bc", Architecture: "x86_64", NewVersion: "1.08.1-2.fc42"},
				}, list)
			},
		},
		{
			name:      "when the package manager installs no package of the name",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg,
			pkg:       "awk",
			program:   "apt-get",
			args: []string{
				"install", "-y", "-o", "DPkg::Lock::Timeout=300", "--allow-downgrades", "--", "awk",
			},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.ErrorContains(err, `apt-get installed no package, not the package "awk"`)
				s.True(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when the family is the RHEL family",
			platform:  "rhel",
			build:     packages.ExportNewDNF,
			query:     "rpm",
			installed: rpm,
			version:   "2.2.1-2.fc42",
			program:   "dnf",
			args:      []string{"-y", "install", "tree-2.2.1-2.fc42"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when dnf installs a second version of a kernel, the first stays",
			platform:  "rhel",
			build:     packages.ExportNewDNF,
			query:     "rpm",
			installed: "kernel\t6.11.4-301.fc41\tx86_64\tThe Linux kernel\t100\n",
			after: "kernel\t6.11.4-301.fc41\tx86_64\tThe Linux kernel\t100\n" +
				"kernel\t6.12.5-200.fc41\tx86_64\tThe Linux kernel\t100\n",
			pkg:     "kernel",
			version: "6.12.5-200.fc41",
			program: "dnf",
			args:    []string{"-y", "install", "kernel-6.12.5-200.fc41"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "kernel", Architecture: "x86_64", NewVersion: "6.12.5-200.fc41"},
				}, list)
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
			if tc.program != "" {
				exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.program, tc.args, "").
					Return("", "", 0, nil)
			}
			p, err := tc.build(behavior.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			pkg := "tree"
			if tc.pkg != "" {
				pkg = tc.pkg
			}
			list, changed, err := p.Install(context.Background(), pkg, tc.version)
			tc.validateFunc(list, changed, err)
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
		program      string
		args         []string
		validateFunc func(list []packages.Change, changed bool, err error)
	}{
		{
			name:      "when the package is installed on the Debian family, it reports it removed",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: dpkg + curl,
			after:     curl,
			program:   "apt-get",
			args:      []string{"remove", "-y", "-o", "DPkg::Lock::Timeout=300", "--", "tree"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "tree", Architecture: "amd64", OldVersion: "2.1.1-2"},
				}, list)
			},
		},
		{
			name:      "when dnf removes a dependency with the package, it reports both",
			platform:  "rhel",
			build:     packages.ExportNewDNF,
			query:     "rpm",
			installed: rpm + bash,
			after:     bash,
			program:   "dnf",
			args:      []string{"-y", "remove", "tree"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.True(changed)
				s.Equal([]packages.Change{
					{Name: "libtree1", Architecture: "x86_64", OldVersion: "2.2.1-1.fc42"},
					{Name: "tree", Architecture: "x86_64", OldVersion: "2.2.1-1.fc42"},
				}, list)
			},
		},
		{
			name:      "when the package is not installed, nothing runs",
			platform:  behavior.PlatformDebian,
			build:     packages.ExportNewDebian,
			query:     "dpkg-query",
			installed: curl,
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.NoError(err)
				s.False(changed)
				s.Empty(list)
			},
		},
		{
			name:      "when the read after the removal fails, it changed and says so",
			platform:  behavior.PlatformSUSE,
			build:     packages.ExportNewZypper,
			query:     "rpm",
			installed: rpm,
			afterErr:  errors.New("rpm: database is locked"),
			program:   "zypper",
			args:      []string{"--non-interactive", "remove", "--", "tree"},
			validateFunc: func(list []packages.Change, changed bool, err error) {
				s.ErrorContains(err, "read the packages after the removal of tree")
				s.True(changed)
				s.Empty(list)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			extensiontest.ReadsThroughRunCmd(exec)
			first := exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
				Return(tc.installed, nil)
			if tc.program != "" {
				exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.program, tc.args, "").
					Return("", "", 0, nil)
				exec.EXPECT().RunCmd(gomock.Any(), tc.query, gomock.Any()).
					Return(tc.after, tc.afterErr).After(first)
			}
			p, err := tc.build(behavior.Host{Platform: tc.platform, Exec: exec})
			s.Require().NoError(err)

			list, changed, err := p.Remove(context.Background(), "tree")
			tc.validateFunc(list, changed, err)
		})
	}
}

func TestWriterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WriterPublicTestSuite))
}
