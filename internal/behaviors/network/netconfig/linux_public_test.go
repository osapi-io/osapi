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
	"strings"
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

// LinuxPublicTestSuite covers what no example can: each field of a base
// profile and of a part in the keyfile, a base that osapi does not copy, a
// keyfile that NetworkManager refuses, and a keyfile that cannot be read.
type LinuxPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	fs    avfs.VFS
	exec  *hostmocks.MockExec
	files *managedfilemocks.MockProvider
	// wrote is the content of each keyfile that the provider wrote.
	wrote []string
}

// eth0 is the keyfile of eth0, and baseID the UUID of its base profile.
const (
	eth0   = netconfig.NetworkManagerDir + "/osapi-eth0.nmconnection"
	baseID = "0f6d5a3e-8b1c-4e2a-9d7f-3c5b1a2e4f60"
)

// fields are the fields of a base profile, as the provider reads them.
var fields = "connection.type,connection.master,802-1x.eap," +
	"ipv4.method,ipv4.addresses,ipv4.gateway,ipv4.dns,ipv4.dns-search,ipv4.ignore-auto-dns,ipv4.routes," +
	"ipv6.method,ipv6.addresses,ipv6.gateway,ipv6.dns,ipv6.dns-search,ipv6.ignore-auto-dns,ipv6.routes," +
	"802-3-ethernet.mtu,802-3-ethernet.cloned-mac-address"

func (s *LinuxPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll(netconfig.NetworkManagerDir, 0o755))
	s.exec = hostmocks.NewMockExec(s.ctrl)
	s.files = managedfilemocks.NewMockProvider(s.ctrl)
	s.wrote = nil
}

func (s *LinuxPublicTestSuite) provider() netconfig.Provider {
	p, err := netconfig.ExportNewLinux(host.Host{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		FS:       s.fs,
		Exec:     s.exec,
		Required: map[string]any{managedfile.Behavior.Name: s.files},
	})
	s.Require().NoError(err)

	return p
}

// base expects the read of the base profile of eth0, with values as nmcli
// prints them.
func (s *LinuxPublicTestSuite) base(
	values ...string,
) {
	s.exec.EXPECT().
		RunCmd(gomock.Any(), "nmcli", []string{"-g", "GENERAL.CON-UUID", "device", "show", "eth0"}).
		Return(baseID+"\n", nil)
	s.exec.EXPECT().
		RunCmd(gomock.Any(), "nmcli", []string{"-g", fields, "connection", "show", "uuid", baseID}).
		Return(netconfig.ExportNMValues(values...), nil)
}

// writes expects each write of a keyfile, and keeps its content.
func (s *LinuxPublicTestSuite) writes() {
	s.files.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, f managedfile.File) (bool, error) {
			s.wrote = append(s.wrote, string(f.Content))
			s.Require().NoError(s.fs.WriteFile(f.Path, f.Content, 0o600))

			return true, nil
		}).AnyTimes()
}

// applies expects the load and the activation of the profile of eth0.
func (s *LinuxPublicTestSuite) applies() {
	s.exec.EXPECT().
		RunPrivilegedCmd(gomock.Any(), "nmcli", []string{"connection", "load", eth0}).
		Return("", nil)
	s.exec.EXPECT().
		RunPrivilegedCmd(gomock.Any(), "nmcli", []string{"connection", "up", "id", "osapi-eth0"}).
		Return("", nil)
}

func (s *LinuxPublicTestSuite) TestNewLinux() {
	s.Run("when managedfile has no provider, it is unsupported", func() {
		p, err := netconfig.ExportNewLinux(host.Host{
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			FS:     s.fs,
		})
		s.ErrorIs(err, behavior.ErrUnsupported)
		s.Nil(p)
	})
}

func (s *LinuxPublicTestSuite) TestGet() {
	tests := []struct {
		name    string
		keyfile string
		dir     bool
		want    netconfig.Entry
		wantErr string
	}{
		{
			name: "when the keyfile has each part, each is read from the user data",
			keyfile: "[ipv4]\nosapi.dns=x\n\n[user]\nother.key=1\nosapi.base={\"type\":\"dummy\"}\n" +
				`osapi.config={"type":"dummy","dhcp4":true}` + "\n" +
				`osapi.dns={"servers":["192.0.2.53"]}` + "\n" +
				`osapi.routes=[{"destination":"203.0.113.0/24","via":"192.0.2.1"}]` + "\n",
			want: netconfig.Entry{
				Name:   "eth0",
				Config: &netconfig.Config{Type: types.InterfaceDummy, DHCP4: true},
				DNS:    &netconfig.DNS{Servers: []string{"192.0.2.53"}},
				Routes: []netconfig.Route{{Destination: "203.0.113.0/24", Via: "192.0.2.1"}},
			},
		},
		{
			name: "when the interface has no keyfile, it has no part",
			want: netconfig.Entry{Name: "eth0"},
		},
		{
			name:    "when a part in the user data is not JSON, it fails",
			keyfile: "[user]\nosapi.dns={\n",
			wantErr: "read " + eth0 + ": osapi.dns",
		},
		{
			// A directory where the keyfile goes fails the read, as
			// permission denied does, and is not "does not exist".
			name:    "when the keyfile cannot be read, it fails",
			dir:     true,
			wantErr: "read " + eth0,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.keyfile != "" {
				s.Require().NoError(s.fs.WriteFile(eth0, []byte(tc.keyfile), 0o600))
			}
			if tc.dir {
				s.Require().NoError(s.fs.MkdirAll(eth0, 0o755))
			}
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

func (s *LinuxPublicTestSuite) TestSet() {
	tests := []struct {
		name  string
		in    netconfig.UpdateInput
		setup func()
		// wantLines are lines of the keyfile that the provider writes.
		wantLines []string
		wantErrIs error
		wantErr   string
	}{
		{
			name: "when the base has each field, the keyfile has each, with the routes part after its own",
			in: netconfig.UpdateInput{Name: "eth0", Routes: []netconfig.Route{
				{Destination: "198.18.0.0/15", Via: "192.0.2.254"},
				{Destination: "2001:db8:2::/48", Via: "2001:db8::1", Metric: 5},
			}},
			setup: func() {
				s.base("802-3-ethernet", "", "",
					"manual", "192.0.2.10/24, 192.0.2.11/24", "192.0.2.1", "192.0.2.53,192.0.2.54",
					"a.example,b.example", "yes",
					"203.0.113.0/24 192.0.2.1 100, 198.51.100.0/24 192.0.2.1, 192.0.2.128/25",
					"manual", `2001\:db8\:\:10/64`, `2001\:db8\:\:1`, `2001\:db8\:\:53`, "", "no",
					`2001\:db8\:1\:\:/48 2001\:db8\:\:1`,
					"1400", `02\:00\:00\:00\:00\:01`)
				s.writes()
				s.applies()
			},
			wantLines: []string{
				"[ethernet]\ncloned-mac-address=02:00:00:00:00:01\nmtu=1400\n",
				"[ipv4]\nmethod=manual\naddress1=192.0.2.10/24\naddress2=192.0.2.11/24\ngateway=192.0.2.1\n" +
					"dns=192.0.2.53;192.0.2.54;\ndns-search=a.example;b.example;\nignore-auto-dns=true\n" +
					"route1=203.0.113.0/24,192.0.2.1,100\nroute2=198.51.100.0/24,192.0.2.1\n" +
					"route3=192.0.2.128/25,0.0.0.0\nroute4=198.18.0.0/15,192.0.2.254\n",
				"[ipv6]\nmethod=manual\naddress1=2001:db8::10/64\ngateway=2001:db8::1\ndns=2001:db8::53;\n" +
					"route1=2001:db8:1::/48,2001:db8::1\nroute2=2001:db8:2::/48,2001:db8::1,5\n",
				`osapi.routes=[{"destination":"198.18.0.0/15","via":"192.0.2.254"},`,
			},
		},
		{
			name: "when the base is not one that osapi copies, a config part sets each field",
			in: netconfig.UpdateInput{Name: "eth0", Config: &netconfig.Config{
				DHCP6: true, Addresses: []string{"192.0.2.5/24", "2001:db8::5/64"},
				Gateway4: "192.0.2.1", Gateway6: "2001:db8::1",
				MTU: 9000, MACAddress: "52:54:00:aa:bb:cc", WakeOnLAN: true,
			}},
			setup: func() {
				s.base("bond")
				s.writes()
				s.applies()
			},
			wantLines: []string{
				"type=ethernet\n",
				"[ethernet]\ncloned-mac-address=52:54:00:aa:bb:cc\nmtu=9000\nwake-on-lan=64\n",
				"[ipv4]\nmethod=manual\naddress1=192.0.2.5/24\ngateway=192.0.2.1\n\n",
				"[ipv6]\nmethod=auto\naddress1=2001:db8::5/64\ngateway=2001:db8::1\n\n",
				`osapi.base={"type":"ethernet","ipv4":{"method":"disabled"},"ipv6":{"method":"ignore"}}`,
			},
		},
		{
			name: "when the interface has a keyfile, a dns part goes over its parts, with no read of a base",
			in: netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{
				SearchDomains: []string{"corp.example"}, OverrideDHCP: true,
			}},
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(eth0, []byte(netconfig.DummyKeyfile("eth0",
					&netconfig.Config{DHCP4: true}, nil, nil)), 0o600))
				s.writes()
				s.applies()
			},
			wantLines: []string{
				"[ipv4]\nmethod=auto\ndns-search=corp.example;\nignore-auto-dns=true\n\n",
				"[ipv6]\nmethod=ignore\nignore-auto-dns=true\n\n",
			},
		},
		{
			name: "when IPv4 has no config, the search domains go on IPv6",
			in: netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{
				Servers: []string{"2001:db8::53"}, SearchDomains: []string{"corp.example"},
			}},
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(eth0, []byte(netconfig.DummyKeyfile("eth0",
					&netconfig.Config{DHCP6: true}, nil, nil)), 0o600))
				s.writes()
				s.applies()
			},
			wantLines: []string{
				"[ipv4]\nmethod=disabled\n\n",
				"[ipv6]\nmethod=auto\ndns=2001:db8::53;\ndns-search=corp.example;\n",
			},
		},
		{
			name: "when IPv4 has no config, an IPv4 server is refused",
			in: netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{
				Servers: []string{"192.0.2.53"},
			}},
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(eth0, []byte(netconfig.DummyKeyfile("eth0",
					&netconfig.Config{DHCP6: true}, nil, nil)), 0o600))
			},
			wantErr: `interface "eth0" has DNS of IPv4, and its profile has ipv4.method disabled, ` +
				"which takes none: give the interface an IPv4 address or DHCP first",
		},
		{
			name:      "when the input has no part, it is invalid",
			in:        netconfig.UpdateInput{Name: "eth0"},
			setup:     func() {},
			wantErrIs: behavior.ErrInvalid,
		},
		{
			name:    "when the keyfile cannot be read, it fails",
			in:      netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup:   func() { s.Require().NoError(s.fs.MkdirAll(eth0, 0o755)) },
			wantErr: "read " + eth0,
		},
		{
			name: "when the device has no active profile, a dns part is refused",
			in:   netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup: func() {
				s.exec.EXPECT().RunCmd(gomock.Any(), "nmcli", gomock.Any()).
					Return("", errors.New("exit status 10"))
			},
			wantErr: `interface "eth0" has no active profile of NetworkManager: give the interface a config of osapi first`,
		},
		{
			name:    "when the base is a bond, a dns part is refused",
			in:      netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup:   func() { s.base("bond") },
			wantErr: "has a profile of type bond, which osapi does not copy",
		},
		{
			name:    "when the base has 802.1X, a dns part is refused",
			in:      netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup:   func() { s.base("802-3-ethernet", "", "peap") },
			wantErr: "has a profile with 802.1X, which osapi does not copy",
		},
		{
			name: "when the base has a route with an attribute, a dns part is refused",
			in:   netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup: func() {
				s.base(
					"802-3-ethernet",
					"",
					"",
					"auto",
					"",
					"",
					"",
					"",
					"no",
					"203.0.113.0/24 192.0.2.1 100 table=10",
				)
			},
			wantErr: "has the route 203.0.113.0/24 192.0.2.1 100 table=10, which osapi does not copy",
		},
		{
			name: "when the base profile cannot be read, it fails",
			in:   netconfig.UpdateInput{Name: "eth0", DNS: &netconfig.DNS{}},
			setup: func() {
				s.exec.EXPECT().
					RunCmd(gomock.Any(), "nmcli", []string{"-g", "GENERAL.CON-UUID", "device", "show", "eth0"}).
					Return(baseID+"\n", nil)
				s.exec.EXPECT().
					RunCmd(gomock.Any(), "nmcli", gomock.Any()).
					Return("", errors.New("exit status 8"))
			},
			wantErr: `read the profile of interface "eth0": exit status 8`,
		},
		{
			name: "when NetworkManager refuses a new keyfile, it is removed",
			in:   netconfig.UpdateInput{Name: "eth0", Config: &netconfig.Config{DHCP4: true}},
			setup: func() {
				s.base("802-3-ethernet")
				s.writes()
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "nmcli", []string{"connection", "load", eth0}).
					Return("Could not load file '"+eth0+"'\n", nil)
				s.files.EXPECT().Remove(gomock.Any(), eth0).Return(true, nil)
			},
			wantErr: "nmcli connection load refused " + eth0 + ", so it was removed: " +
				"NetworkManager did not load it: Could not load file",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			_, err := s.provider().Set(context.Background(), tc.in)
			switch {
			case tc.wantErrIs != nil:
				s.ErrorIs(err, tc.wantErrIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				s.Require().Len(s.wrote, 1)
				for _, line := range tc.wantLines {
					s.Contains(s.wrote[0], line)
				}
			}
		})
	}
}

func (s *LinuxPublicTestSuite) TestRemove() {
	route := []netconfig.Route{{Destination: "203.0.113.0/24", Via: "192.0.2.1"}}
	tests := []struct {
		name    string
		part    netconfig.Part
		keyfile string
		dir     bool
		setup   func()
		want    bool
		// wantParts is what the keyfile keeps, when it stays.
		wantParts netconfig.Entry
		wantErr   string
	}{
		{name: "when the interface has no keyfile, nothing changes", part: netconfig.PartDNS},
		{
			name:    "when the keyfile does not have the part, nothing changes",
			part:    netconfig.PartRoutes,
			keyfile: netconfig.DummyKeyfile("eth0", &netconfig.Config{DHCP4: true}, nil, nil),
		},
		{
			name:    "when the config part goes and the routes stay, the keyfile keeps the routes",
			part:    netconfig.PartConfig,
			keyfile: netconfig.DummyKeyfile("eth0", &netconfig.Config{DHCP4: true}, nil, route),
			setup: func() {
				s.writes()
				s.applies()
			},
			want:      true,
			wantParts: netconfig.Entry{Name: "eth0", Routes: route},
		},
		{
			name: "when the config part goes and the dns part needs it, it is refused",
			part: netconfig.PartConfig,
			keyfile: netconfig.DummyKeyfile("eth0", &netconfig.Config{DHCP4: true},
				&netconfig.DNS{Servers: []string{"192.0.2.53"}}, nil),
			wantErr: "has DNS of IPv4, and its profile has ipv4.method disabled",
		},
		{
			name:    "when the last part goes, the keyfile goes and its path loads again",
			part:    netconfig.PartRoutes,
			keyfile: netconfig.DummyKeyfile("eth0", nil, nil, route),
			setup: func() {
				s.files.EXPECT().Remove(gomock.Any(), eth0).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "nmcli", []string{"connection", "load", eth0}).
					Return("", nil)
			},
			want: true,
		},
		{
			name:    "when the keyfile cannot be read, it fails",
			part:    netconfig.PartDNS,
			dir:     true,
			wantErr: "read " + eth0,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.keyfile != "" {
				s.Require().NoError(s.fs.WriteFile(eth0, []byte(tc.keyfile), 0o600))
			}
			if tc.dir {
				s.Require().NoError(s.fs.MkdirAll(eth0, 0o755))
			}
			if tc.setup != nil {
				tc.setup()
			}
			p := s.provider()
			changed, err := p.Remove(context.Background(), "eth0", tc.part)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, changed)
			if tc.wantParts.Name != "" {
				got, err := p.Get(context.Background(), "eth0")
				s.Require().NoError(err)
				s.Equal(tc.wantParts, got)
				s.False(strings.Contains(s.wrote[0], "osapi.config="))
			}
		})
	}
}

func TestLinuxPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
