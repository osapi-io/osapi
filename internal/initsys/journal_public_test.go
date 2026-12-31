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

package initsys_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type JournalPublicTestSuite struct {
	suite.Suite
}

func TestJournalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JournalPublicTestSuite))
}

func (s *JournalPublicTestSuite) TestJournalNamespace() {
	tests := []struct {
		name string
		// cgroups is whether the host has cgroups, version what systemctl
		// --version prints for gohai on it, versionErr its error, and
		// pressure what /proc/pressure/cpu has.
		cgroups      bool
		version      string
		versionErr   error
		pressure     string
		validateFunc func([]string, error)
	}{
		{
			name:    "when the systemd of the host is 245 or later, the read has the namespace of osapi",
			cgroups: true,
			version: "systemd 255 (255.4-1ubuntu8)\n+PAM +AUDIT\n",
			validateFunc: func(got []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"--namespace=+osapi"}, got)
			},
		},
		{
			name:     "when a read after the version fails, the version keeps the namespace of osapi with the error",
			cgroups:  true,
			version:  "systemd 255 (255.4-1ubuntu8)\n",
			pressure: "some avg10=bad\n",
			validateFunc: func(got []string, err error) {
				s.ErrorContains(err, "read the systemd version: ")
				s.ErrorContains(err, "pressure")
				s.Equal([]string{"--namespace=+osapi"}, got)
			},
		},
		{
			name:    "when the systemd of the host is older than 245, the read has no namespace",
			cgroups: true,
			version: "systemd 239 (239-82.el8)\n",
			validateFunc: func(got []string, err error) {
				s.Require().NoError(err)
				s.Empty(got)
			},
		},
		{
			name:       "when the version of systemd does not read, the read has no namespace and the error",
			cgroups:    true,
			versionErr: errors.New("exit 1"),
			validateFunc: func(got []string, err error) {
				s.EqualError(err, "read the systemd version: systemctl --version: exit 1")
				s.Empty(got)
			},
		},
		{
			name: "when the host has no cgroups, gohai reads no version, and the read has no namespace",
			validateFunc: func(got []string, err error) {
				s.Require().NoError(err)
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			if tc.cgroups {
				s.Require().NoError(fs.MkdirAll("/sys/fs/cgroup", 0o755))
				s.Require().NoError(
					fs.WriteFile("/sys/fs/cgroup/cgroup.controllers", []byte("cpu memory\n"), 0o644),
				)
				if tc.pressure != "" {
					s.Require().NoError(fs.MkdirAll("/proc/pressure", 0o755))
					s.Require().NoError(
						fs.WriteFile("/proc/pressure/cpu", []byte(tc.pressure), 0o644),
					)
				}
				exec.EXPECT().RunReadCmd(gomock.Any(), "systemctl", []string{"--version"}).
					Return([]byte(tc.version), tc.versionErr)
			}

			tc.validateFunc(initsys.JournalNamespace(context.Background(),
				behavior.Host{FS: fs, Exec: exec}.Sources()))
		})
	}
}
