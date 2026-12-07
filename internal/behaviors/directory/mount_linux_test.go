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

//go:build linux

package directory

import (
	"testing"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"
)

type MountLinuxTestSuite struct {
	suite.Suite
}

func (s *MountLinuxTestSuite) TestMountID() {
	tmp := s.T().TempDir()
	s.Require().NoError(unix.Mkdir(tmp+"/a", 0o755))
	top, err := mountID(tmp)
	s.Require().NoError(err)
	tests := []struct {
		name         string
		path         string
		validateFunc func(id uint64, err error)
	}{
		{
			name: "when the directory is on the same mount, the ID is the same",
			path: tmp + "/a",
			validateFunc: func(id uint64, err error) {
				s.Require().NoError(err)
				s.Equal(top, id)
			},
		},
		{
			name: "when the directory is a different mount, the ID is different",
			path: "/proc",
			validateFunc: func(id uint64, err error) {
				s.Require().NoError(err)
				s.NotEqual(top, id)
			},
		},
		{
			name: "when the path is not there, it is an error",
			path: tmp + "/nothing",
			validateFunc: func(_ uint64, err error) {
				s.ErrorIs(err, unix.ENOENT)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			id, err := mountID(tc.path)

			tc.validateFunc(id, err)
		})
	}
}

func (s *MountLinuxTestSuite) TestMountKey() {
	tests := []struct {
		name string
		st   unix.Statx_t
		want uint64
	}{
		{
			name: "when the kernel gives the mount ID, it is the key",
			st:   unix.Statx_t{Mask: unix.STATX_MNT_ID, Mnt_id: 42, Dev_major: 8, Dev_minor: 1},
			want: 42,
		},
		{
			name: "when the kernel gives no mount ID, the device is the key",
			st:   unix.Statx_t{Mnt_id: 42, Dev_major: 8, Dev_minor: 1},
			want: 8<<32 | 1,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, mountKey(tc.st))
		})
	}
}

func TestMountLinuxTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(MountLinuxTestSuite))
}
