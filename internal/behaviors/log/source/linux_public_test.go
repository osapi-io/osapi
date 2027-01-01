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

package source_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/log/source"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

func (s *LinuxPublicTestSuite) TestSources() {
	tests := []struct {
		name string
		// version is what systemctl --version prints for gohai on a host
		// with cgroups, or none for a host with no cgroups, and versionErr
		// its error. log is what the agent logs.
		version      string
		versionErr   error
		args         []string
		out          string
		err          error
		validateFunc func([]string, error, string)
	}{
		{
			name:    "when the systemd of the host is 245 or later, the read has the namespace of osapi",
			version: "systemd 255 (255.4-1ubuntu8)\n",
			args:    []string{"--namespace=+osapi", "--field=SYSLOG_IDENTIFIER"},
			out:     "sshd\nosapi\n\n",
			validateFunc: func(got []string, err error, log string) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi", "sshd"}, got)
				s.Empty(log)
			},
		},
		{
			name:       "when the version of systemd does not read, the read continues with no namespace and a warning",
			versionErr: errors.New("exit 1"),
			args:       []string{"--field=SYSLOG_IDENTIFIER"},
			out:        "sshd\n",
			validateFunc: func(got []string, err error, log string) {
				s.Require().NoError(err)
				s.Equal([]string{"sshd"}, got)
				s.Contains(log, "level=WARN")
				s.Contains(log, "subsystem=provider.log.source")
				s.Contains(log, "read the systemd version: systemctl --version: exit 1")
			},
		},
		{
			name:    "when the systemd of the host is 239, the read has no namespace",
			version: "systemd 239 (239-82.el8)\n",
			args:    []string{"--field=SYSLOG_IDENTIFIER"},
			out:     "sshd\n",
			validateFunc: func(got []string, err error, _ string) {
				s.Require().NoError(err)
				s.Equal([]string{"sshd"}, got)
			},
		},
		{
			name: "when the journal cannot be read, it fails",
			args: []string{"--field=SYSLOG_IDENTIFIER"},
			err:  errors.New("exit 1"),
			validateFunc: func(_ []string, err error, _ string) {
				s.EqualError(err, "read the journal's sources: exit 1")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			if tc.version != "" || tc.versionErr != nil {
				s.Require().NoError(fs.MkdirAll("/sys/fs/cgroup", 0o755))
				s.Require().NoError(
					fs.WriteFile("/sys/fs/cgroup/cgroup.controllers", []byte("cpu memory\n"), 0o644),
				)
				exec.EXPECT().RunReadCmd(gomock.Any(), "systemctl", []string{"--version"}).
					Return([]byte(tc.version), tc.versionErr)
			}
			exec.EXPECT().RunCmd(gomock.Any(), "journalctl", tc.args).Return(tc.out, tc.err)
			var log bytes.Buffer
			p, err := source.ExportNewLinux(behavior.Host{
				Exec:   exec,
				FS:     fs,
				Logger: slog.New(slog.NewTextHandler(&log, nil)),
			})
			s.Require().NoError(err)

			got, err := p.Sources(context.Background())
			tc.validateFunc(got, err, log.String())
		})
	}
}

func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name string
		h    behavior.Host
	}{
		{name: "a container has no journald of its own", h: behavior.Host{Container: true}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := source.ExportNewLinux(tc.h)
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
