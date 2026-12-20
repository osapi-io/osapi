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

package route_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	netconfigmocks "github.com/osapi-io/osapi/internal/behaviors/network/netconfig/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/network/route"
)

// link is an eth0, as the host shows it and as osapi keeps it.
type link struct {
	// addrs and routes are what ip prints, and routesErr fails the second.
	addrs     string
	routes    string
	routesErr error
	// noLink is a host with no eth0, and noRead one whose interfaces do not
	// read.
	noLink bool
	noRead bool
	// config is the config that osapi keeps of eth0.
	config *netconfig.Config
	// writes is whether netconfig gets the write of the route.
	writes bool
}

// LinuxPublicTestSuite covers what no example can: a container, a family
// that netconfig does not write, a read of netconfig that fails, and the
// spellings of a destination.
type LinuxPublicTestSuite struct {
	suite.Suite
}

// build is a provider on h, with nc as its netconfig, or none when nc is
// nil.
func (s *LinuxPublicTestSuite) build(
	h host.Host,
	nc netconfig.Provider,
) route.Provider {
	if nc != nil {
		h.Required = map[string]any{netconfig.Behavior.Name: nc}
	}
	p, err := route.ExportNewLinux(h)
	s.Require().NoError(err)

	return p
}

// container is a provider on a container, which reads the routes and
// refuses each write.
func (s *LinuxPublicTestSuite) container() route.Provider {
	return s.build(host.Host{Container: true},
		netconfigmocks.NewMockProvider(gomock.NewController(s.T())))
}

// unwritten is the provider of a family that netconfig does not write.
func (s *LinuxPublicTestSuite) unwritten() route.Provider {
	return s.build(host.Host{Platform: "fedora"}, nil)
}

// keeping is a provider whose netconfig keeps routes of osapi0, or fails
// the read with err.
func (s *LinuxPublicTestSuite) keeping(
	routes []netconfig.Route,
	err error,
) (route.Provider, *netconfigmocks.MockProvider) {
	nc := netconfigmocks.NewMockProvider(gomock.NewController(s.T()))
	nc.EXPECT().Get(gomock.Any(), "osapi0").
		Return(netconfig.Entry{Name: "osapi0", Routes: routes}, err)

	return s.build(host.Host{}, nc), nc
}

// eth0 is a provider on a host with the eth0 of l.
func (s *LinuxPublicTestSuite) eth0(
	l link,
) func() route.Provider {
	return func() route.Provider {
		ctrl := gomock.NewController(s.T())
		fs := memfs.New()
		dir := "/sys/class/net/eth0"
		if l.noLink {
			dir = "/sys/class/net/eth1"
		}
		s.Require().NoError(fs.MkdirAll(dir, 0o755))
		if l.noRead {
			s.Require().NoError(fs.Mkdir(dir+"/ifindex", 0o755))
		} else {
			s.Require().NoError(fs.WriteFile(dir+"/ifindex", []byte("2"), 0o644))
		}
		s.Require().NoError(fs.WriteFile(dir+"/flags", []byte("0x1003"), 0o644))
		exec := hostmocks.NewMockExec(ctrl)
		behaviortest.ReadsThroughRunCmd(exec)
		exec.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, name string, args []string) (string, error) {
				switch strings.Join(append([]string{name}, args...), " ") {
				case "ip -o addr show":
					return l.addrs, nil
				case "ip -o -4 route show table main", "ip -o -6 route show table main":
					return l.routes, l.routesErr
				}

				return "", nil
			}).AnyTimes()
		nc := netconfigmocks.NewMockProvider(ctrl)
		nc.EXPECT().Get(gomock.Any(), "eth0").
			Return(netconfig.Entry{Name: "eth0", Config: l.config}, nil)
		if l.writes {
			nc.EXPECT().Set(gomock.Any(), gomock.Any()).Return(true, nil)
		}

		return s.build(host.Host{FS: fs, Exec: exec, Platform: "linux"}, nc)
	}
}

func (s *LinuxPublicTestSuite) TestSet() {
	const (
		v4 = "2: eth0    inet 192.0.2.5/24 brd 192.0.2.255 scope global eth0\n"
		v6 = "2: eth0    inet6 2001:db8::5/64 scope global\n" +
			"2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link\n"
		to4, to6 = "203.0.113.0/24", "2001:db8:1::/48"
		outside  = "invalid input: eth0 cannot reach the gateway "
	)
	in := route.Route{Name: "osapi0", Destination: "198.51.100.0/24", Via: "192.0.2.1"}
	tests := []struct {
		name      string
		provider  func() route.Provider
		in        route.Route
		create    bool
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			in:        in,
			create:    true,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when netconfig does not write the family, it is unsupported",
			provider:  s.unwritten,
			in:        in,
			create:    true,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name: "when the routes part cannot be read, it fails",
			provider: func() route.Provider {
				p, _ := s.keeping(nil, errors.New("boom"))

				return p
			},
			in:      in,
			create:  true,
			wantErr: "boom",
		},
		{
			name: "when osapi has a route to the destination, create refuses another gateway",
			provider: func() route.Provider {
				p, _ := s.keeping(
					[]netconfig.Route{{Destination: "198.51.100.0/24", Via: "192.0.2.9"}},
					nil,
				)

				return p
			},
			in:      in,
			create:  true,
			wantErr: "osapi has a route to 198.51.100.0/24 of osapi0 via 192.0.2.9: update changes it",
		},
		{
			name: "when osapi has no route to the destination, update is not found",
			provider: func() route.Provider {
				p, _ := s.keeping(nil, nil)

				return p
			},
			in:        in,
			wantErrIs: behavior.ErrNotFound,
		},
		{
			name: "when the route is a default route, it is refused",
			provider: func() route.Provider {
				return s.build(
					host.Host{},
					netconfigmocks.NewMockProvider(gomock.NewController(s.T())),
				)
			},
			in:      route.Route{Name: "osapi0", Destination: "0.0.0.0/0", Via: "192.0.2.1"},
			create:  true,
			wantErr: "0.0.0.0/0 is a default route, which osapi does not write",
		},
		{
			name:     "when an IPv4 gateway is in a network of the interface, the route is written",
			provider: s.eth0(link{addrs: v4 + v6, writes: true}),
			in:       route.Route{Name: "eth0", Destination: to4, Via: "192.0.2.1"},
			create:   true,
		},
		{
			name:      "when an IPv4 gateway is in no network, it is refused with the networks",
			provider:  s.eth0(link{addrs: v4 + v6}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "198.51.100.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr: outside + "198.51.100.1, which is in no network of it: " +
				"192.0.2.0/24, 2001:db8::/64, fe80::/64",
		},
		{
			name:     "when an IPv6 gateway is in a network of the interface, the route is written",
			provider: s.eth0(link{addrs: v4 + v6, writes: true}),
			in:       route.Route{Name: "eth0", Destination: to6, Via: "2001:db8::1"},
			create:   true,
		},
		{
			name:      "when an IPv6 gateway is in no network, it is refused with the networks",
			provider:  s.eth0(link{addrs: v4 + v6}),
			in:        route.Route{Name: "eth0", Destination: to6, Via: "2001:db8:2::1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr: outside + "2001:db8:2::1, which is in no network of it: " +
				"192.0.2.0/24, 2001:db8::/64, fe80::/64",
		},
		{
			name:     "when the gateway is IPv6 link-local, it is on the link of each interface",
			provider: s.eth0(link{addrs: v4, writes: true}),
			in:       route.Route{Name: "eth0", Destination: to6, Via: "fe80::1"},
			create:   true,
		},
		{
			name:      "when the gateway is IPv4 link-local, the interface needs its network",
			provider:  s.eth0(link{addrs: v4}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "169.254.0.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr:   outside + "169.254.0.1, which is in no network of it: 192.0.2.0/24",
		},
		{
			name: "when osapi gave the interface its address, the route is written",
			provider: s.eth0(link{
				addrs:  v4,
				config: &netconfig.Config{Addresses: []string{"192.0.2.5/24"}},
				writes: true,
			}),
			in:     route.Route{Name: "eth0", Destination: to4, Via: "192.0.2.1"},
			create: true,
		},
		{
			name: "when the interface does not have the address of osapi yet, it is written too",
			provider: s.eth0(link{
				config: &netconfig.Config{Addresses: []string{"198.51.100.5/24"}},
				writes: true,
			}),
			in:     route.Route{Name: "eth0", Destination: to4, Via: "198.51.100.1"},
			create: true,
		},
		{
			name: "when osapi gave an address of a different network, it is refused",
			provider: s.eth0(link{
				addrs:  v4,
				config: &netconfig.Config{Addresses: []string{"192.0.2.5/24", "198.51.100.5/24"}},
			}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "203.0.113.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr: outside + "203.0.113.1, which is in no network of it: " +
				"192.0.2.0/24, 198.51.100.0/24",
		},
		{
			name: "when a route to the gateway is on the link of a /32 address, it is written",
			provider: s.eth0(link{
				addrs: "2: eth0    inet 192.0.2.5/32 scope global eth0\n",
				routes: "default via 198.51.100.1 dev eth0 proto dhcp\n" +
					"198.51.100.1 dev eth0 proto dhcp scope link\n",
				writes: true,
			}),
			in:     route.Route{Name: "eth0", Destination: to4, Via: "198.51.100.1"},
			create: true,
		},
		{
			name: "when a route to the gateway is on the link of a /128 address, it is written",
			provider: s.eth0(link{
				addrs:  "2: eth0    inet6 2001:db8::5/128 scope global\n",
				routes: "2001:db8:2::1 dev eth0 proto ra metric 100\n",
				writes: true,
			}),
			in:     route.Route{Name: "eth0", Destination: to6, Via: "2001:db8:2::1"},
			create: true,
		},
		{
			name: "when only a route through a gateway has the gateway, it is refused",
			provider: s.eth0(link{
				addrs:  v4,
				routes: "default dev eth0 scope link\n198.51.100.0/24 via 192.0.2.1 dev eth0\n",
			}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "198.51.100.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr:   outside + "198.51.100.1, which is in no network of it: 192.0.2.0/24",
		},
		{
			name:      "when the interface has no network, it is refused",
			provider:  s.eth0(link{}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "192.0.2.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr:   outside + "192.0.2.1, which is in no network of it: none",
		},
		{
			name:      "when the routes do not read, the refusal has the cause",
			provider:  s.eth0(link{addrs: v4, routesErr: errors.New("permission denied")}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "198.51.100.1"},
			create:    true,
			wantErrIs: behavior.ErrInvalid,
			wantErr: outside + "198.51.100.1, which is in no network of it: 192.0.2.0/24 " +
				"(a part of the read failed: ip -o -4 route show: permission denied)",
		},
		{
			name:      "when the host does not have the interface, it is not found",
			provider:  s.eth0(link{noLink: true}),
			in:        route.Route{Name: "eth0", Destination: to4, Via: "192.0.2.1"},
			create:    true,
			wantErrIs: behavior.ErrNotFound,
			wantErr:   `interface "eth0": not found`,
		},
		{
			name:     "when the interfaces do not read, it fails",
			provider: s.eth0(link{noRead: true}),
			in:       route.Route{Name: "eth0", Destination: to4, Via: "192.0.2.1"},
			create:   true,
			wantErr:  "read the routes: ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			changed, err := tc.provider().Set(context.Background(), tc.in, tc.create)
			if tc.wantErrIs == nil && tc.wantErr == "" {
				s.NoError(err)
				s.True(changed)

				return
			}
			s.False(changed)
			s.ErrorContains(err, tc.wantErr)
			if tc.wantErrIs != nil {
				s.ErrorIs(err, tc.wantErrIs)
			}
			s.Equal(tc.wantErrIs == behavior.ErrInvalid, errors.Is(err, behavior.ErrInvalid))
		})
	}
}

func (s *LinuxPublicTestSuite) TestRemove() {
	tests := []struct {
		name        string
		provider    func() route.Provider
		destination string
		wantChanged bool
		wantErrIs   error
		wantErr     string
	}{
		{
			name:        "when the host is a container, it is unsupported",
			provider:    s.container,
			destination: "198.51.100.0/24",
			wantErrIs:   behavior.ErrUnsupported,
		},
		{
			name:        "when netconfig does not write the family, it is unsupported",
			provider:    s.unwritten,
			destination: "198.51.100.0/24",
			wantErrIs:   behavior.ErrUnsupported,
		},
		{
			name: "when the routes part cannot be read, it fails",
			provider: func() route.Provider {
				p, _ := s.keeping(nil, errors.New("boom"))

				return p
			},
			destination: "198.51.100.0/24",
			wantErr:     "boom",
		},
		{
			name: "when the destination is a host address in the network, the route goes",
			provider: func() route.Provider {
				p, nc := s.keeping(
					[]netconfig.Route{{Destination: "198.51.100.0/24", Via: "192.0.2.1"}},
					nil,
				)
				nc.EXPECT().Remove(gomock.Any(), "osapi0", netconfig.PartRoutes).Return(true, nil)

				return p
			},
			destination: "198.51.100.7/24",
			wantChanged: true,
		},
		{
			name: "when the part has a host address, the route of its network goes",
			provider: func() route.Provider {
				p, nc := s.keeping(
					[]netconfig.Route{{Destination: "198.51.100.7/24", Via: "192.0.2.1"}},
					nil,
				)
				nc.EXPECT().Remove(gomock.Any(), "osapi0", netconfig.PartRoutes).Return(true, nil)

				return p
			},
			destination: "198.51.100.0/24",
			wantChanged: true,
		},
		{
			name: "when the destination is IPv6 in upper case, the route goes",
			provider: func() route.Provider {
				p, nc := s.keeping(
					[]netconfig.Route{{Destination: "2001:db8:1::/48", Via: "2001:db8::1"}},
					nil,
				)
				nc.EXPECT().Remove(gomock.Any(), "osapi0", netconfig.PartRoutes).Return(true, nil)

				return p
			},
			destination: "2001:DB8:1::/48",
			wantChanged: true,
		},
		{
			name: "when the destination does not parse, nothing changes",
			provider: func() route.Provider {
				p, _ := s.keeping(
					[]netconfig.Route{{Destination: "198.51.100.0/24", Via: "192.0.2.1"}},
					nil,
				)

				return p
			},
			destination: "198.51.100.0",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			changed, err := tc.provider().Remove(context.Background(), "osapi0", tc.destination)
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

func (s *LinuxPublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		to      string
		via     string
		wantErr string
	}{
		{
			name: "when the route is a network with a gateway of its family",
			to:   "203.0.113.0/24",
			via:  "192.0.2.1",
		},
		{
			name: "when the route is a default route",
			to:   "0.0.0.0/0",
			via:  "192.0.2.1",
			wantErr: "0.0.0.0/0 is a default route, which osapi does not write: " +
				"give the interface a gateway with osapi client node interface",
		},
		{
			name:    "when the gateway is of the other family",
			to:      "2001:db8::/32",
			via:     "192.0.2.1",
			wantErr: "the gateway 192.0.2.1 is not an address of the family of 2001:db8::/32",
		},
		{
			name:    "when the destination does not parse",
			to:      "203.0.113.0",
			via:     "192.0.2.1",
			wantErr: "203.0.113.0 is not a network in CIDR notation: invalid CIDR address: 203.0.113.0",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := route.ExportCheck(tc.to, tc.via)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *LinuxPublicTestSuite) TestNotDefault() {
	tests := []struct {
		name string
		to   string
		want bool
	}{
		{
			name: "when the destination is a network, it is not a default route",
			to:   "203.0.113.0/24",
			want: true,
		},
		{name: "when the destination is the IPv4 default route, it is one", to: "0.0.0.0/0"},
		{name: "when the destination is the IPv6 default route, it is one", to: "::/0"},
		{
			name: "when the destination does not parse, the cidr rule refuses it",
			to:   "default",
			want: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, route.ExportNotDefault(tc.to))
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) { suite.Run(t, new(LinuxPublicTestSuite)) }
