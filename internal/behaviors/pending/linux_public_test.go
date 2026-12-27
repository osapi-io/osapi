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

package pending_test

import (
	"context"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	// The rescue reads the declarations of netconfig and sysctl, so the
	// tests of a rescue register them.
	"github.com/osapi-io/osapi/internal/behaviors/pending"
	_ "github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	_ "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

func (s *LinuxPublicTestSuite) TestNow() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the host gives no clock, the provider reads the real one",
			validateFunc: func() {
				p, err := pending.ExportNewLinux(behavior.Host{FS: memfs.New()})
				s.Require().NoError(err)
				s.WithinDuration(time.Now(), p.Now(), time.Minute)
				changes, err := p.List(context.Background())
				s.Require().NoError(err)
				s.Empty(changes)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LinuxPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		job          string
		validateFunc func(err error)
	}{
		{
			name: "when the job has no pending change, the read finds none",
			job:  "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35",
			validateFunc: func(err error) {
				s.ErrorIs(err, behavior.ErrNotFound)
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := pending.ExportNewLinux(behavior.Host{FS: memfs.New()})
			s.Require().NoError(err)
			_, err = p.Get(context.Background(), tc.job)

			tc.validateFunc(err)
		})
	}
}

func (s *LinuxPublicTestSuite) TestReapply() {
	tests := []struct {
		name     string
		platform behavior.PlatformName
		want     []string
	}{
		{
			name:     "when the host is of the Debian family, netconfig runs netplan apply",
			platform: behavior.PlatformDebian,
			want:     []string{"netplan", "apply", "--state", "/s"},
		},
		{
			name:     "when the family has no rescue of netconfig, it runs nothing",
			platform: "fedora",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := pending.ExportNewLinux(behavior.Host{FS: memfs.New(), Platform: tc.platform})
			s.Require().NoError(err)
			s.Equal(tc.want, p.Reapply("netconfig", "/s"))
		})
	}
}

func (s *LinuxPublicTestSuite) TestSetBack() {
	tests := []struct {
		name     string
		behavior string
		want     []string
	}{
		{
			name:     "when the change is of sysctl, sysctl sets the key of the file back",
			behavior: "sysctl",
			want:     []string{"sysctl", "-e", "-w", "net.ipv4.ip_forward=0"},
		},
		{
			name:     "when the change is of netconfig, it sets no key back",
			behavior: "netconfig",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := pending.ExportNewLinux(
				behavior.Host{FS: memfs.New(), Platform: behavior.PlatformDebian},
			)
			s.Require().NoError(err)
			s.Equal(
				tc.want,
				p.SetBack(tc.behavior, "/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf", "0"),
			)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
