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

package netconfig_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	managedfilemocks "github.com/osapi-io/osapi/internal/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// DebianPublicTestSuite covers what no example can: a file of a part that
// cannot be read or parsed, a netplan that refuses a key, and the link of a
// dummy that cannot be deleted.
type DebianPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	fs    avfs.VFS
	exec  *hostmocks.MockExec
	files *managedfilemocks.MockProvider
}

func (s *DebianPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll(netconfig.NetplanDir, 0o755))
	s.exec = hostmocks.NewMockExec(s.ctrl)
	s.files = managedfilemocks.NewMockProvider(s.ctrl)
}

func (s *DebianPublicTestSuite) provider() netconfig.Provider {
	p, err := netconfig.ExportNewDebian(host.Host{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		FS:       s.fs,
		Exec:     s.exec,
		Required: map[string]any{managedfile.Behavior.Name: s.files},
	})
	s.Require().NoError(err)

	return p
}

func (s *DebianPublicTestSuite) TestNewDebian() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when managedfile has no provider, it is unsupported",
			validateFunc: func() {
				p, err := netconfig.ExportNewDebian(host.Host{
					Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
					FS:     s.fs,
				})
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Nil(p)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *DebianPublicTestSuite) TestGet() {
	tests := []struct {
		name    string
		setup   func()
		want    netconfig.Entry
		wantErr string
	}{
		{
			name: "when a file has no definition, its part is empty",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(netconfig.NetplanDir+"/osapi-dns-eth0.yaml",
					[]byte("network:\n  version: 2\n"), 0o600))
			},
			want: netconfig.Entry{Name: "eth0", DNS: &netconfig.DNS{}},
		},
		{
			name: "when the config part has a route that is not a default route, it is no gateway",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(netconfig.NetplanDir+"/osapi-eth0.yaml",
					[]byte("network:\n  version: 2\n  ethernets:\n    eth0:\n      dhcp4: true\n"+
						"      routes:\n        - to: 203.0.113.0/24\n          via: 192.0.2.1\n"), 0o600))
			},
			want: netconfig.Entry{Name: "eth0", Config: &netconfig.Config{DHCP4: true}},
		},
		{
			// A directory where the file goes fails the read, as permission
			// denied does, and is not "does not exist".
			name: "when the file of a part cannot be read, it fails",
			setup: func() {
				s.Require().
					NoError(s.fs.MkdirAll(netconfig.NetplanDir+"/osapi-dns-eth0.yaml", 0o755))
			},
			wantErr: "read /etc/netplan/osapi-dns-eth0.yaml",
		},
		{
			name: "when the file of a part is not YAML, it fails",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(netconfig.NetplanDir+"/osapi-eth0-routes.yaml",
					[]byte("network: ["), 0o600))
			},
			wantErr: "read /etc/netplan/osapi-eth0-routes.yaml",
		},
		{
			name: "when the file of a part has the wrong shape, it fails",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(netconfig.NetplanDir+"/osapi-eth0.yaml",
					[]byte("network:\n  ethernets: [eth0]\n"), 0o600))
			},
			wantErr: "read /etc/netplan/osapi-eth0.yaml",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			got, err := s.provider().Get(context.Background(), "eth0")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *DebianPublicTestSuite) TestSet() {
	tests := []struct {
		name      string
		in        netconfig.UpdateInput
		setup     func()
		wantErrIs error
		wantErr   []string
	}{
		{
			name:      "when the input has no part, it is invalid",
			in:        netconfig.UpdateInput{Name: "eth0"},
			setup:     func() {},
			wantErrIs: behavior.ErrInvalid,
		},
		{
			name: "when the name leaves the directory, it is refused",
			in:   netconfig.UpdateInput{Name: "../x", DNS: &netconfig.DNS{}},
			setup: func() {
				s.exec.EXPECT().
					RunCmd(gomock.Any(), "netplan", []string{"status", "--format", "json"}).
					Return(`{"../x":{"type":"ethernet","id":"../x"}}`, nil)
			},
			wantErr: []string{"not one of osapi's netplan files"},
		},
		{
			name: "when netplan is older than dummy-devices, it says so",
			in: netconfig.UpdateInput{Name: "osapi0", Config: &netconfig.Config{
				Type: types.InterfaceDummy,
			}},
			setup: func() {
				s.exec.EXPECT().
					RunCmd(gomock.Any(), "netplan", []string{"status", "--format", "json"}).
					Return(`{"osapi0":{"type":"ethernet","id":"osapi0"}}`, nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				s.files.EXPECT().Remove(gomock.Any(), netconfig.NetplanDir+"/osapi-osapi0.yaml").
					Return(true, nil)
				s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"}).
					Return("Error in network definition: unknown key 'dummy-devices'\n",
						errors.New("exit status 1"))
			},
			wantErr: []string{
				"does not have dummy-devices, which netplan 0.107 added",
				"unknown key 'dummy-devices'",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			_, err := s.provider().Set(context.Background(), tc.in)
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

func (s *DebianPublicTestSuite) TestRemove() {
	const dummy = netconfig.NetplanDir + "/osapi-osapi0.yaml"
	tests := []struct {
		name        string
		iface       string
		setup       func()
		wantChanged bool
		wantErr     string
	}{
		{
			name:    "when the name leaves the directory, it is refused",
			iface:   "../x",
			setup:   func() {},
			wantErr: "not one of osapi's netplan files",
		},
		{
			name: "when the link of a dummy cannot be deleted, the file is gone and it fails",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/sys/class/net/osapi0", 0o755))
				s.files.EXPECT().Remove(gomock.Any(), dummy).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "ip", []string{"link", "delete", "osapi0"}).
					Return("", errors.New("exit status 1"))
			},
			wantChanged: true,
			wantErr:     `delete the link of dummy interface "osapi0"`,
		},
		{
			name: "when the file of the dummy cannot be read, it fails and removes nothing",
			setup: func() {
				// A file that is a directory does not read.
				s.Require().NoError(s.fs.Remove(dummy))
				s.Require().NoError(s.fs.MkdirAll(dummy, 0o755))
			},
			wantErr: "read " + dummy,
		},
		{
			name: "when a dummy has no link, only its file goes",
			setup: func() {
				s.files.EXPECT().Remove(gomock.Any(), dummy).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", nil)
			},
			wantChanged: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Require().NoError(s.fs.WriteFile(dummy,
				[]byte("network:\n  version: 2\n  dummy-devices:\n    osapi0:\n"), 0o600))
			tc.setup()
			name := "osapi0"
			if tc.iface != "" {
				name = tc.iface
			}
			changed, err := s.provider().Remove(context.Background(), name, netconfig.PartConfig)
			s.Equal(tc.wantChanged, changed)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func TestDebianPublicTestSuite(t *testing.T) { suite.Run(t, new(DebianPublicTestSuite)) }
