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

package iface_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/network/iface"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	netconfigmocks "github.com/osapi-io/osapi/internal/behaviors/network/netconfig/mocks"
)

// LinuxPublicTestSuite covers what no example can: a container, where the
// runtime owns the interfaces, a family that netconfig does not write, and
// a read of netconfig that fails.
type LinuxPublicTestSuite struct {
	suite.Suite
}

// build is a provider on h, with nc as its netconfig, or none when nc is
// nil.
func (s *LinuxPublicTestSuite) build(
	h host.Host,
	nc netconfig.Provider,
) iface.Provider {
	if nc != nil {
		h.Required = map[string]any{netconfig.Behavior.Name: nc}
	}
	p, err := iface.ExportNewLinux(h)
	s.Require().NoError(err)

	return p
}

// container is a provider on a container, where the runtime owns the
// interfaces.
func (s *LinuxPublicTestSuite) container() iface.Provider {
	return s.build(host.Host{Container: true},
		netconfigmocks.NewMockProvider(gomock.NewController(s.T())))
}

// unwritten is the provider of a family that netconfig does not write.
func (s *LinuxPublicTestSuite) unwritten() iface.Provider {
	return s.build(host.Host{Platform: "fedora"}, nil)
}

// failing is a provider whose netconfig cannot read the parts of osapi0.
func (s *LinuxPublicTestSuite) failing() iface.Provider {
	nc := netconfigmocks.NewMockProvider(gomock.NewController(s.T()))
	nc.EXPECT().Get(gomock.Any(), "osapi0").Return(netconfig.Entry{}, errors.New("boom"))

	return s.build(host.Host{Platform: behavior.PlatformDebian, FS: memfs.New()}, nc)
}

func (s *LinuxPublicTestSuite) TestCreate() {
	tests := []struct {
		name      string
		provider  func() iface.Provider
		in        iface.Config
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			in:        iface.Config{Name: "eth1"},
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when netconfig does not write the family, it is unsupported",
			provider:  s.unwritten,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:     "when the parts of the interface cannot be read, it fails",
			provider: s.failing,
			in:       iface.Config{Name: "osapi0", DHCP4: true},
			wantErr:  "boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Create(context.Background(), tc.in)
			if tc.wantErrIs != nil {
				s.ErrorIs(err, tc.wantErrIs)

				return
			}
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func (s *LinuxPublicTestSuite) TestUpdate() {
	tests := []struct {
		name      string
		provider  func() iface.Provider
		in        iface.Config
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			in:        iface.Config{Name: "eth1"},
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when netconfig does not write the family, it is unsupported",
			provider:  s.unwritten,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:     "when the parts of the interface cannot be read, it fails",
			provider: s.failing,
			in:       iface.Config{Name: "osapi0", DHCP4: true},
			wantErr:  "boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Update(context.Background(), tc.in)
			if tc.wantErrIs != nil {
				s.ErrorIs(err, tc.wantErrIs)

				return
			}
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func (s *LinuxPublicTestSuite) TestRemove() {
	tests := []struct {
		name     string
		provider func() iface.Provider
	}{
		{name: "when the host is a container, it is unsupported", provider: s.container},
		{
			name:     "when netconfig does not write the family, it is unsupported",
			provider: s.unwritten,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Remove(context.Background(), "eth1")
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) { suite.Run(t, new(LinuxPublicTestSuite)) }
