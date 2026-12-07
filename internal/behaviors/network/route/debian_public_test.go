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
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/netplan"
	netplanmocks "github.com/osapi-io/osapi/internal/behaviors/netplan/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/network/route"
)

type DebianPublicTestSuite struct {
	suite.Suite
}

// routesFile is osapi's file of the routes of osapi0.
const routesFile = netplan.Dir + "/osapi-osapi0-routes.yaml"

// onFile is a provider on a filesystem whose routes file holds content, with
// np as its netplan when it is not nil.
func (s *DebianPublicTestSuite) onFile(
	content string,
	np netplan.Provider,
) route.Provider {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll(netplan.Dir, 0o755))
	s.Require().NoError(fs.WriteFile(routesFile, []byte(content), 0o600))
	h := host.Host{FS: fs}
	if np != nil {
		h.Required = map[string]any{netplan.Behavior.Name: np}
	}
	p, err := route.ExportNewDebian(h)
	s.Require().NoError(err)

	return p
}

// unreadable is a provider whose routes file cannot be read: a directory
// where the file goes fails the read, as permission denied does, and is not
// "does not exist".
func (s *DebianPublicTestSuite) unreadable() route.Provider {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll(routesFile, 0o755))
	p, err := route.ExportNewDebian(host.Host{FS: fs})
	s.Require().NoError(err)

	return p
}

// container is a provider on a container, which reads the routes and
// refuses each write.
func (s *DebianPublicTestSuite) container() route.Provider {
	p, err := route.ExportNewDebian(host.Host{Container: true})
	s.Require().NoError(err)

	return p
}

// reader is the provider of a platform with no writer.
func (s *DebianPublicTestSuite) reader() route.Provider {
	p, err := route.ExportNewReader(host.Host{})
	s.Require().NoError(err)

	return p
}

// withRoute is a routes file with one route of osapi0 to dest.
func withRoute(
	dest string,
) string {
	return "network:\n  version: 2\n  ethernets:\n" +
		"    osapi0:\n      routes:\n        - to: " + dest + "\n          via: 192.0.2.1\n"
}

func (s *DebianPublicTestSuite) TestCreate() {
	in := route.CreateInput{Name: "osapi0", Destination: "198.51.100.0/24", Via: "192.0.2.1"}
	tests := []struct {
		name      string
		provider  func() route.Provider
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when the platform has no writer, it is unsupported",
			provider:  s.reader,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name: "when netplan fails, it fails",
			provider: func() route.Provider {
				ctrl := gomock.NewController(s.T())
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/sys/class/net/osapi0", 0o755))
				s.Require().
					NoError(fs.WriteFile("/sys/class/net/osapi0/ifindex", []byte("3"), 0o644))
				s.Require().
					NoError(fs.WriteFile("/sys/class/net/osapi0/flags", []byte("0x82"), 0o644))
				exec := hostmocks.NewMockExec(ctrl)
				behaviortest.ReadsThroughRunCmd(exec)
				exec.EXPECT().
					RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
					Return("", nil).
					AnyTimes()
				np := netplanmocks.NewMockProvider(ctrl)
				np.EXPECT().
					Interface(gomock.Any(), "osapi0").
					Return(netplan.Interface{}, errors.New("netplan broke"))
				p, err := route.ExportNewDebian(host.Host{
					FS: fs, Exec: exec, Platform: "debian",
					Required: map[string]any{netplan.Behavior.Name: np},
				})
				s.Require().NoError(err)

				return p
			},
			wantErr: "netplan broke",
		},
		{
			name:     "when the routes file cannot be read, it fails",
			provider: s.unreadable,
			wantErr:  "read " + routesFile,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := route.Create(context.Background(), tc.provider(), in)
			if tc.wantErrIs != nil {
				s.ErrorIs(err, tc.wantErrIs)

				return
			}
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func (s *DebianPublicTestSuite) TestUpdate() {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "when the routes file is not YAML, it fails",
			content: "network: [",
			wantErr: "read " + routesFile,
		},
		{
			name:    "when the routes file has the wrong shape, it fails",
			content: "network:\n  ethernets: 5\n",
			wantErr: "read " + routesFile,
		},
		{
			name:    "when the routes file has no route of the interface, it is not found",
			content: "network:\n  version: 2\n",
			wantErr: "not found",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := route.Update(context.Background(), s.onFile(tc.content, nil),
				route.UpdateInput{Name: "osapi0", Destination: "198.51.100.0/24", Via: "192.0.2.1"})
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func (s *DebianPublicTestSuite) TestDelete() {
	removes := func() netplan.Provider {
		np := netplanmocks.NewMockProvider(gomock.NewController(s.T()))
		np.EXPECT().Remove(gomock.Any(), routesFile).Return(true, nil)

		return np
	}
	tests := []struct {
		name        string
		provider    func() route.Provider
		destination string
		wantChanged bool
		wantErrIs   error
		wantErr     string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:      "when the platform has no writer, it is unsupported",
			provider:  s.reader,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name:     "when the routes file is not YAML, it fails",
			provider: func() route.Provider { return s.onFile("network: [", nil) },
			wantErr:  "read " + routesFile,
		},
		{
			name:     "when the routes file has the wrong shape, it fails",
			provider: func() route.Provider { return s.onFile("network:\n  ethernets: 5\n", nil) },
			wantErr:  "read " + routesFile,
		},
		{
			name:     "when the routes file cannot be read, it fails",
			provider: s.unreadable,
			wantErr:  "read " + routesFile,
		},
		{
			name:        "when the destination is a host address in the network, the route goes",
			provider:    func() route.Provider { return s.onFile(withRoute("198.51.100.0/24"), removes()) },
			destination: "198.51.100.7/24",
			wantChanged: true,
		},
		{
			name:        "when the file has a host address, the route of its network goes",
			provider:    func() route.Provider { return s.onFile(withRoute("198.51.100.7/24"), removes()) },
			destination: "198.51.100.0/24",
			wantChanged: true,
		},
		{
			name:        "when the destination is IPv6 in upper case, the route goes",
			provider:    func() route.Provider { return s.onFile(withRoute("2001:db8::/32"), removes()) },
			destination: "2001:DB8:0::/32",
			wantChanged: true,
		},
		{
			name:        "when the destination does not parse, nothing changes",
			provider:    func() route.Provider { return s.onFile(withRoute("198.51.100.0/24"), nil) },
			destination: "not-a-network",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dest := tc.destination
			if dest == "" {
				dest = "198.51.100.0/24"
			}
			result, err := route.Delete(context.Background(), tc.provider(),
				route.DeleteInput{Name: "osapi0", Destination: dest})
			switch {
			case tc.wantErrIs != nil:
				s.ErrorIs(err, tc.wantErrIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				s.Equal(tc.wantChanged, result.Changed)
			}
		})
	}
}

func TestDebianPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(DebianPublicTestSuite))
}
