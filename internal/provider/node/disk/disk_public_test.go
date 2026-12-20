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

package disk_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	"github.com/osapi-io/osapi/internal/provider/node/disk"
)

type DiskPublicTestSuite struct {
	suite.Suite
}

func TestDiskPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DiskPublicTestSuite))
}

func (s *DiskPublicTestSuite) TestGetLocalUsageStats() {
	const dfHead = "Filesystem 1024-blocks Used Available Capacity Mounted on\n"
	tests := []struct {
		name         string
		files        map[string]string
		commands     map[string]string
		validateFunc func(got []disk.Result, err error)
	}{
		{
			name: "when the host has local and network mounts, it returns the local ones with sizes",
			files: map[string]string{
				"/proc/mounts": "/dev/sda1 / ext4 rw 0 0\n" +
					"tmpfs /run tmpfs rw 0 0\n" +
					"/dev/sdb1 /data xfs rw 0 0\n" +
					"server:/export /mnt/nfs nfs rw 0 0\n",
			},
			commands: map[string]string{
				// gohai runs one df for the local mounts and one for each
				// network mount, so a hung network mount cannot stall the
				// local sizes.
				"df -akP -- / /run /data": dfHead +
					"/dev/sda1 100 40 60 40% /\n" +
					"tmpfs 10 1 9 10% /run\n",
				"df -akP -- /mnt/nfs": dfHead +
					"server:/export 1000 1 999 1% /mnt/nfs\n",
			},
			validateFunc: func(got []disk.Result, err error) {
				// tmpfs and nfs are not local, and /data has no sizes.
				s.Require().NoError(err)
				s.Equal(
					[]disk.Result{{Name: "/", Total: 100 * 1024, Used: 40 * 1024, Free: 60 * 1024}},
					got,
				)
			},
		},
		{
			name: "when the host has no mounts, it returns the error",
			validateFunc: func(_ []disk.Result, err error) {
				s.ErrorContains(err, "get disk usage")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			g := &disk.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, tt.commands)}
			tt.validateFunc(g.GetLocalUsageStats(context.Background()))
		})
	}
}

func (s *DiskPublicTestSuite) TestFree() {
	const dfHead = "Filesystem 1024-blocks Used Available Capacity Mounted on\n"
	mounts := map[string]string{
		"/proc/mounts": "/dev/sda1 / ext4 rw 0 0\n" +
			"/dev/sdb1 /var/lib xfs rw 0 0\n" +
			"/dev/sdc1 /var/lib/osapi/nats/x xfs rw 0 0\n",
	}
	sizes := map[string]string{
		"df -akP": dfHead +
			"/dev/sda1 100 40 60 40% /\n" +
			"/dev/sdb1 100 90 10 90% /var/lib\n" +
			"/dev/sdc1 100 0 100 0% /var/lib/osapi/nats/x\n",
	}
	tests := []struct {
		name         string
		files        map[string]string
		commands     map[string]string
		dir          string
		validateFunc func(got uint64, err error)
	}{
		{
			name:     "is the free bytes of the longest mount that holds the directory",
			files:    mounts,
			commands: sizes,
			dir:      "/var/lib/osapi/nats",
			validateFunc: func(got uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(10*1024), got)
			},
		},
		{
			name:     "a mountpoint is the directory itself",
			files:    mounts,
			commands: sizes,
			dir:      "/var/lib",
			validateFunc: func(got uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(10*1024), got)
			},
		},
		{
			name: "no mount with sizes is an error",
			files: map[string]string{
				"/proc/mounts": "/dev/sdb1 /data xfs rw 0 0\n",
			},
			commands: map[string]string{"df -akP": dfHead},
			dir:      "/data/nats",
			validateFunc: func(_ uint64, err error) {
				s.ErrorContains(err, "no mount with sizes holds /data/nats")
			},
		},
		{
			name: "a host with no mounts is an error",
			dir:  "/var/lib/osapi/nats",
			validateFunc: func(_ uint64, err error) {
				s.ErrorContains(err, "get disk usage")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			g := &disk.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, tt.commands)}

			got, err := g.Free(context.Background(), tt.dir)

			tt.validateFunc(got, err)
		})
	}
}

func (s *DiskPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		validateFunc func(got *disk.Gohai)
	}{
		{
			name: "when it is made, it returns a provider",
			validateFunc: func(got *disk.Gohai) {
				s.NotNil(got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(disk.New())
		})
	}
}
