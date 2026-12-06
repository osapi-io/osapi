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

package agentservice_test

import (
	"context"
	"errors"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/cli/commands/agentservice"
)

// noReadRemove is a file system that cannot remove a file.
type noReadRemove struct {
	avfs.VFS
}

func (noReadRemove) Remove(string) error { return errors.New("read-only") }

func (s *MethodsPublicTestSuite) TestPingRange() {
	tests := []struct {
		name    string
		proc    string
		noProc  bool
		fail    []string
		outFail string
		noWrite bool
		// want is the range that the file sets; empty is no file.
		want    string
		wantRan []string
		wantErr string
	}{
		{
			name:    "when the range holds no group, the file holds only the group of the agent",
			proc:    "1\t0\n",
			want:    "# Before: 1 0\nnet.ipv4.ping_group_range = 998 998\n",
			wantRan: []string{"sysctl -p /etc/sysctl.d/60-osapi-ping.conf"},
		},
		{
			name:    "when the range is below the group, the file widens it up to the group",
			proc:    "100\t200\n",
			want:    "# Before: 100 200\nnet.ipv4.ping_group_range = 100 998\n",
			wantRan: []string{"sysctl -p /etc/sysctl.d/60-osapi-ping.conf"},
		},
		{
			name:    "when the range is above the group, the file widens it down to the group",
			proc:    "1000\t2000\n",
			want:    "# Before: 1000 2000\nnet.ipv4.ping_group_range = 998 2000\n",
			wantRan: []string{"sysctl -p /etc/sysctl.d/60-osapi-ping.conf"},
		},
		{
			name: "when the range holds the group, install writes no file",
			proc: "0\t2147483647\n",
		},
		{
			name:    "when the group of the agent is not known, it is the error",
			proc:    "1\t0\n",
			outFail: "id -g",
			wantErr: "id -g osapi: failed",
		},
		{
			name:    "when the range cannot be read, it is the error",
			noProc:  true,
			wantErr: "read /proc/sys/net/ipv4/ping_group_range",
		},
		{
			name:    "when the range is not two numbers, it is the error",
			proc:    "0 x\n",
			wantErr: `/proc/sys/net/ipv4/ping_group_range: "0 x" is not a range of two group IDs`,
		},
		{
			name:    "when the range has one field, it is the error",
			proc:    "0\n",
			wantErr: `"0" is not a range of two group IDs`,
		},
		{
			name:    "when the file cannot be written, it is the error",
			proc:    "1\t0\n",
			noWrite: true,
			wantErr: "write /etc/sysctl.d/60-osapi-ping.conf: read-only",
		},
		{
			name:    "when sysctl fails, it is the error",
			proc:    "1\t0\n",
			fail:    []string{"sysctl -p"},
			wantErr: "sysctl -p /etc/sysctl.d/60-osapi-ping.conf: failed",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.noProc {
				s.Require().NoError(s.fs.Remove("/proc/sys/net/ipv4/ping_group_range"))
			} else {
				s.Require().NoError(avfs.WriteFile(s.fs, "/proc/sys/net/ipv4/ping_group_range",
					[]byte(tc.proc), 0o644))
			}
			s.fail, s.outFail = tc.fail, tc.outFail
			d := s.deps("linux", true)
			if tc.noWrite {
				d.FS = noWrite{s.fs, agentservice.PingFile}
			}

			err := agentservice.PingRange(context.Background(), d)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantRan, s.ran)
			if tc.want == "" {
				_, err := s.fs.Stat(agentservice.PingFile)
				s.Error(err)

				return
			}
			s.Contains(s.read(agentservice.PingFile), tc.want)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUnpingRange() {
	tests := []struct {
		name        string
		file        string
		noFile      bool
		noRemove    bool
		fail        []string
		wantRemoved string
		wantRan     []string
		wantErr     string
	}{
		{
			name:        "when install wrote the file, uninstall puts back the range and applies the files",
			file:        "# Before: 1 0\nnet.ipv4.ping_group_range = 998 998\n",
			wantRemoved: agentservice.PingFile,
			wantRan: []string{
				"sysctl -w net.ipv4.ping_group_range=1 0",
				"sysctl --system",
			},
		},
		{
			name:        "when the file has no range from before, uninstall only applies the files",
			file:        "# Before: x\nnet.ipv4.ping_group_range = 998 998\n",
			wantRemoved: agentservice.PingFile,
			wantRan:     []string{"sysctl --system"},
		},
		{
			name:   "when there is no file, uninstall does nothing",
			noFile: true,
		},
		{
			name:     "when the file cannot be removed, it is the error",
			file:     "# Before: 1 0\n",
			noRemove: true,
			wantErr:  "remove /etc/sysctl.d/60-osapi-ping.conf: read-only",
		},
		{
			name:        "when the range cannot be put back, it is the error",
			file:        "# Before: 1 0\n",
			fail:        []string{"sysctl -w"},
			wantRemoved: agentservice.PingFile,
			wantErr:     "sysctl -w net.ipv4.ping_group_range: failed",
		},
		{
			name:        "when the files cannot be applied, it is the error",
			file:        "# Before: 1 0\n",
			fail:        []string{"sysctl --system"},
			wantRemoved: agentservice.PingFile,
			wantErr:     "sysctl --system: failed",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if !tc.noFile {
				s.Require().NoError(s.fs.MkdirAll("/etc/sysctl.d", 0o755))
				s.Require().NoError(avfs.WriteFile(s.fs, agentservice.PingFile,
					[]byte(tc.file), 0o644))
			}
			s.fail = tc.fail
			d := s.deps("linux", true)
			if tc.noRemove {
				d.FS = noReadRemove{s.fs}
			}

			removed, err := agentservice.UnpingRange(context.Background(), d)

			s.Equal(tc.wantRemoved, removed)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantRan, s.ran)
		})
	}
}
