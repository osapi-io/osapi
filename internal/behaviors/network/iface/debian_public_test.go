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

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/netplan"
	netplanmocks "github.com/osapi-io/osapi/internal/behaviors/netplan/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/network/iface"
)

// DebianPublicTestSuite covers what no example can: a container, where the
// runtime owns the interfaces, and a platform with no writer.
type DebianPublicTestSuite struct {
	suite.Suite
}

// debian is a provider of debian on fs, with np as its netplan and ex as
// its exec.
func (s *DebianPublicTestSuite) debian(
	fs avfs.VFS,
	np netplan.Provider,
	ex host.Exec,
) iface.Provider {
	p, err := iface.ExportNewDebian(host.Host{
		Platform: behavior.PlatformDebian,
		FS:       fs,
		Exec:     ex,
		Required: map[string]any{netplan.Behavior.Name: np},
	})
	s.Require().NoError(err)

	return p
}

// container is a provider on a container, where the runtime owns the
// interfaces.
func (s *DebianPublicTestSuite) container() iface.Provider {
	p, err := iface.ExportNewDebian(host.Host{
		Container: true,
		Required: map[string]any{
			netplan.Behavior.Name: netplanmocks.NewMockProvider(gomock.NewController(s.T())),
		},
	})
	s.Require().NoError(err)

	return p
}

// reader is the provider of a platform with no writer.
func (s *DebianPublicTestSuite) reader() iface.Provider {
	p, err := iface.ExportNewReader(host.Host{Platform: "fedora"})
	s.Require().NoError(err)

	return p
}

// withDummy is a filesystem with osapi's file of the dummy interface osapi0,
// and its link when link is true.
func (s *DebianPublicTestSuite) withDummy(
	link bool,
) *memfs.MemFS {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll(netplan.Dir, 0o755))
	if link {
		s.Require().NoError(fs.MkdirAll("/sys/class/net/osapi0", 0o755))
	}
	s.Require().NoError(fs.WriteFile(netplan.Dir+"/osapi-osapi0.yaml",
		[]byte("network:\n  version: 2\n  dummy-devices:\n    osapi0:\n"), 0o600))

	return fs
}

func (s *DebianPublicTestSuite) TestCreate() {
	tests := []struct {
		name      string
		provider  func() iface.Provider
		in        iface.Config
		wantErrIs error
		wantErr   []string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			in:        iface.Config{Name: "eth1"},
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when the platform has no writer, it is unsupported",
			provider:  s.reader,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name: "when netplan cannot be read, it fails",
			provider: func() iface.Provider {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/sys/class/net/osapi0", 0o755))
				s.Require().
					NoError(fs.WriteFile("/sys/class/net/osapi0/ifindex", []byte("3"), 0o644))
				np := netplanmocks.NewMockProvider(gomock.NewController(s.T()))
				np.EXPECT().
					Interface(gomock.Any(), "osapi0").
					Return(netplan.Interface{}, errors.New("boom"))

				return s.debian(fs, np, nil)
			},
			in:      iface.Config{Name: "osapi0", DHCP4: true},
			wantErr: []string{"boom"},
		},
		{
			name: "when netplan is older than dummy-devices, it says so",
			provider: func() iface.Provider {
				np := netplanmocks.NewMockProvider(gomock.NewController(s.T()))
				np.EXPECT().Interface(gomock.Any(), "osapi0").
					Return(netplan.Interface{Name: "osapi0", Section: "ethernets", ID: "osapi0"}, nil)
				np.EXPECT().Apply(gomock.Any(), gomock.Any()).Return(false, errors.New(
					"netplan generate refused /etc/netplan/osapi-osapi0.yaml, so it was removed: "+
						"exit status 1: Error in network definition: unknown key 'dummy-devices'"))

				return s.debian(memfs.New(), np, nil)
			},
			in: iface.Config{Name: "osapi0", Type: "dummy"},
			wantErr: []string{
				"does not have dummy-devices, which netplan 0.107 added",
				"unknown key 'dummy-devices'",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Create(context.Background(), tc.in)
			if tc.wantErrIs != nil {
				s.ErrorIs(err, tc.wantErrIs)

				return
			}
			for _, want := range tc.wantErr {
				s.ErrorContains(err, want)
			}
		})
	}
}

func (s *DebianPublicTestSuite) TestUpdate() {
	tests := []struct {
		name     string
		provider func() iface.Provider
		in       iface.Config
	}{
		{
			name:     "when the host is a container, it is unsupported",
			provider: s.container,
			in:       iface.Config{Name: "eth1"},
		},
		{name: "when the platform has no writer, it is unsupported", provider: s.reader},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Update(context.Background(), tc.in)
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func (s *DebianPublicTestSuite) TestRemove() {
	tests := []struct {
		name        string
		provider    func() iface.Provider
		iface       string
		wantChanged bool
		wantErrIs   error
		wantErr     string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			iface:     "eth1",
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when the platform has no writer, it is unsupported",
			provider:  s.reader,
			iface:     "en0",
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name: "when the link of a dummy interface cannot be deleted, the file is gone and it fails",
			provider: func() iface.Provider {
				ctrl := gomock.NewController(s.T())
				np := netplanmocks.NewMockProvider(ctrl)
				np.EXPECT().Remove(gomock.Any(), netplan.Dir+"/osapi-osapi0.yaml").Return(true, nil)
				ex := hostmocks.NewMockExec(ctrl)
				ex.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "ip", []string{"link", "delete", "osapi0"}).
					Return("", errors.New("exit status 1"))

				return s.debian(s.withDummy(true), np, ex)
			},
			iface:       "osapi0",
			wantChanged: true,
			wantErr:     `delete the link of dummy interface "osapi0"`,
		},
		{
			name: "when a dummy interface has no link, only its file goes",
			provider: func() iface.Provider {
				np := netplanmocks.NewMockProvider(gomock.NewController(s.T()))
				np.EXPECT().Remove(gomock.Any(), netplan.Dir+"/osapi-osapi0.yaml").Return(true, nil)

				return s.debian(s.withDummy(false), np, nil)
			},
			iface:       "osapi0",
			wantChanged: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			changed, err := tc.provider().Remove(context.Background(), tc.iface)
			s.Equal(tc.wantChanged, changed)
			switch {
			case tc.wantErrIs != nil:
				s.ErrorIs(err, tc.wantErrIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.NoError(err)
			}
		})
	}
}

func (s *DebianPublicTestSuite) TestYAML() {
	tests := []struct {
		name string
		in   iface.Config
		want string
	}{
		{
			name: "when the interface has gateways, each is a default route",
			in:   iface.Config{Name: "eth1", Gateway4: "198.51.100.1", Gateway6: "2001:db8::1"},
			want: "network:\n  version: 2\n  ethernets:\n    eth1:\n" +
				"      dhcp4: false\n      dhcp6: false\n" +
				"      routes:\n" +
				"        - to: default\n          via: 198.51.100.1\n" +
				"        - to: default\n          via: 2001:db8::1\n",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, iface.ExportYAML("eth1", "ethernets", tc.in))
		})
	}
}

func TestDebianPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(DebianPublicTestSuite))
}
