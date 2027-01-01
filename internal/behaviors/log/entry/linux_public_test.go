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

package entry_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/log/entry"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

// TestEntries holds the parsing that the hand-written log provider's tests
// held: a malformed line is left out, and a timestamp or a priority that is
// not a number is kept as journald gave it.
func (s *LinuxPublicTestSuite) TestEntries() {
	tests := []struct {
		name    string
		out     string
		err     error
		want    []entry.Entry
		wantErr string
		// unit is the unit of the list, and version what systemctl
		// --version prints for gohai, or versionErr its error. A host with
		// no version has no cgroups, so gohai reads no version.
		unit       string
		version    string
		versionErr error
		// args are the arguments of the read, when they are not the
		// defaults.
		args []string
		// wantLog is in the warning that the agent logs, or empty for no
		// log.
		wantLog string
	}{
		{
			name:    "when the unit is of osapi on systemd 245 or later, the read has the namespace of osapi",
			unit:    "osapi-agent.service",
			version: "systemd 255 (255.4-1ubuntu8)\n+PAM +AUDIT\n",
			args: []string{
				"--namespace=+osapi", "--output=json", "--unit=osapi-agent.service",
				"--reverse", "-n", "1001",
			},
			want: []entry.Entry{},
		},
		{
			name:    "when the unit is of osapi on systemd 239, the read has no namespace",
			unit:    "osapi-agent.service",
			version: "systemd 239 (239-82.el8)\n",
			args: []string{
				"--output=json",
				"--unit=osapi-agent.service",
				"--reverse",
				"-n",
				"1001",
			},
			want: []entry.Entry{},
		},
		{
			name: "when the host has no cgroups, gohai reads no version of systemd, and the read " +
				"has no namespace",
			unit: "osapi-agent.service",
			args: []string{
				"--output=json",
				"--unit=osapi-agent.service",
				"--reverse",
				"-n",
				"1001",
			},
			want: []entry.Entry{},
		},
		{
			name:       "when the version of systemd does not read, the read has no namespace and a warning",
			unit:       "osapi-nats.service",
			versionErr: errors.New("exit 1"),
			args: []string{
				"--output=json",
				"--unit=osapi-nats.service",
				"--reverse",
				"-n",
				"1001",
			},
			want:    []entry.Entry{},
			wantLog: "read the systemd version: systemctl --version: exit 1",
		},
		{
			name:    "when the version of systemd is not a number, the read has no namespace and a warning",
			unit:    "osapi-nats.service",
			version: "systemd x\n",
			args: []string{
				"--output=json",
				"--unit=osapi-nats.service",
				"--reverse",
				"-n",
				"1001",
			},
			want:    []entry.Entry{},
			wantLog: "read the systemd version: systemctl --version: ",
		},
		{
			name: "when a line is not JSON it is left out",
			out:  "not json\n" + `{"MESSAGE":"ok","PRIORITY":"3"}` + "\n\n",
			want: []entry.Entry{{Message: "ok", Priority: "err"}},
		},
		{
			name: "when the time is not a number it stays as given, and a priority that is not one is left out",
			out:  `{"__REALTIME_TIMESTAMP":"yesterday","PRIORITY":"weird","MESSAGE":"m","_PID":"x"}`,
			want: []entry.Entry{{Timestamp: "yesterday", Message: "m"}},
		},
		{
			name: "when the priority is a number that journald does not have the entry has none",
			out:  `{"PRIORITY":"8","MESSAGE":"m"}` + "\n" + `{"PRIORITY":"-1","MESSAGE":"n"}`,
			want: []entry.Entry{{Message: "m"}, {Message: "n"}},
		},
		{
			name: "when an entry has no priority it has none, so the response keeps to the spec",
			out:  `{"MESSAGE":"audit: type=1400"}`,
			want: []entry.Entry{{Message: "audit: type=1400"}},
		},
		{
			name: "when a message is bytes, as journalctl writes one that is not UTF-8, it is read",
			out: `{"MESSAGE":[104,105,255,10],"PRIORITY":"6"}` + "\n" +
				`{"MESSAGE":null,"PRIORITY":"6"}` + "\n" + `{"MESSAGE":[300],"PRIORITY":"6"}`,
			want: []entry.Entry{
				{Message: "hi\uFFFD\n", Priority: "info"},
				{Priority: "info"},
			},
		},
		{
			name: "when the journal has no entries",
			want: []entry.Entry{},
		},
		{
			name:    "when journalctl fails",
			err:     errors.New("exit 1"),
			wantErr: "read the journal: exit 1",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			args := tc.args
			if args == nil {
				args = []string{"--output=json", "--reverse", "-n", "1001"}
			}
			fs := memfs.New()
			if tc.version != "" || tc.versionErr != nil {
				s.Require().NoError(fs.MkdirAll("/sys/fs/cgroup", 0o755))
				s.Require().NoError(
					fs.WriteFile("/sys/fs/cgroup/cgroup.controllers", []byte("cpu memory\n"), 0o644),
				)
				exec.EXPECT().RunReadCmd(gomock.Any(), "systemctl", []string{"--version"}).
					Return([]byte(tc.version), tc.versionErr)
			}
			exec.EXPECT().RunCmd(gomock.Any(), "journalctl", args).Return(tc.out, tc.err)
			var log bytes.Buffer
			p, err := entry.ExportNewLinux(behavior.Host{
				Exec:   exec,
				FS:     fs,
				Logger: slog.New(slog.NewTextHandler(&log, nil)),
			})
			s.Require().NoError(err)

			got, err := p.Entries(context.Background(), entry.ListInput{Unit: tc.unit})
			if tc.wantLog == "" {
				s.Empty(log.String())
			} else {
				s.Contains(log.String(), "level=WARN")
				s.Contains(log.String(), "subsystem=provider.log.entry")
				s.Contains(log.String(), tc.wantLog)
			}
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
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
			_, err := entry.ExportNewLinux(tc.h)
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
