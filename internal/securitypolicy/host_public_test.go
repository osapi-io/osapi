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

package securitypolicy_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/securitypolicy"
)

type HostPublicTestSuite struct {
	suite.Suite
}

func TestHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostPublicTestSuite))
}

// host is a file system with files, and with dirs as directories.
func (s *HostPublicTestSuite) host(
	files map[string]string,
	dirs ...string,
) avfs.VFS {
	fs := memfs.New()
	for path, body := range files {
		s.Require().NoError(fs.MkdirAll(filepath.Dir(path), 0o755))
		s.Require().NoError(avfs.WriteFile(fs, path, []byte(body), 0o644))
	}
	for _, dir := range dirs {
		s.Require().NoError(fs.MkdirAll(dir, 0o755))
	}

	return fs
}

// The files that gohai reads for SELinux and AppArmor.
const (
	enforce  = "/sys/fs/selinux/enforce"
	enabled  = "/sys/module/apparmor/parameters/enabled"
	profiles = "/sys/kernel/security/apparmor/profiles"
)

func (s *HostPublicTestSuite) TestMode() {
	tests := []struct {
		name  string
		files map[string]string
		dirs  []string
		want  string
	}{
		{name: "no selinuxfs", want: securitypolicy.Absent},
		{
			name:  "selinuxfs that enforces",
			files: map[string]string{enforce: "1"},
			want:  securitypolicy.Enforcing,
		},
		{
			name:  "selinuxfs that does not enforce",
			files: map[string]string{enforce: "0"},
			want:  securitypolicy.Permissive,
		},
		{
			name: "a mode that gohai cannot read",
			dirs: []string{enforce},
			want: securitypolicy.Absent,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(
				tc.want,
				securitypolicy.Mode(context.Background(), s.host(tc.files, tc.dirs...)),
			)
		})
	}
}

func (s *HostPublicTestSuite) TestLoaded() {
	tests := []struct {
		name    string
		files   map[string]string
		want    bool
		wantErr string
	}{
		{
			name: "the module in the store of the policy that the config names",
			files: map[string]string{
				enforce:               "1",
				"/etc/selinux/config": "SELINUX=enforcing\nSELINUXTYPE=mls\n",
				"/var/lib/selinux/mls/active/modules/400/osapi/cil": "x",
			},
			want: true,
		},
		{
			name: "a config with no type is the targeted policy",
			files: map[string]string{
				enforce:               "1",
				"/etc/selinux/config": "SELINUX=enforcing\n",
				"/var/lib/selinux/targeted/active/modules/400/osapi/cil": "x",
			},
			want: true,
		},
		{
			name: "the module in the store of a different policy",
			files: map[string]string{
				enforce:               "1",
				"/etc/selinux/config": "SELINUXTYPE=targeted\n",
				"/var/lib/selinux/mls/active/modules/400/osapi/cil": "x",
			},
		},
		{name: "no SELinux"},
		{
			name: "a store that gohai cannot read",
			files: map[string]string{
				enforce: "1",
				"/var/lib/selinux/targeted/active/modules": "a file",
			},
			wantErr: "read /var/lib/selinux/targeted/active/modules",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := securitypolicy.Loaded(context.Background(), s.host(tc.files))
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *HostPublicTestSuite) TestAppArmorEnabled() {
	tests := []struct {
		name  string
		files map[string]string
		dirs  []string
		want  bool
	}{
		{name: "no module of AppArmor"},
		{
			name:  "AppArmor enabled",
			files: map[string]string{enabled: "Y\n"},
			want:  true,
		},
		{
			name:  "AppArmor disabled",
			files: map[string]string{enabled: "N\n"},
		},
		{
			name: "a state that gohai cannot read",
			dirs: []string{enabled},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(
				tc.want,
				securitypolicy.AppArmorEnabled(context.Background(), s.host(tc.files, tc.dirs...)),
			)
		})
	}
}

func (s *HostPublicTestSuite) TestProfileLoaded() {
	tests := []struct {
		name    string
		files   map[string]string
		dirs    []string
		want    bool
		wantErr string
	}{
		{
			name: "the profile in complain mode",
			files: map[string]string{
				enabled:  "Y\n",
				profiles: "a (enforce)\nosapi-agent (complain)\n",
			},
			want: true,
		},
		{
			name:  "only a profile with a longer name",
			files: map[string]string{enabled: "Y\n", profiles: "osapi-agent-x (enforce)\n"},
		},
		{
			name:  "no list of profiles, as in a container",
			files: map[string]string{enabled: "Y\n"},
		},
		{
			name:    "a list that gohai cannot read",
			files:   map[string]string{enabled: "Y\n"},
			dirs:    []string{profiles},
			wantErr: "read " + profiles,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := securitypolicy.ProfileLoaded(
				context.Background(),
				s.host(tc.files, tc.dirs...),
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
