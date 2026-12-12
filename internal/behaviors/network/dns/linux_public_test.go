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

package dns_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/network/dns"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	netconfigmocks "github.com/osapi-io/osapi/internal/behaviors/network/netconfig/mocks"
)

// LinuxPublicTestSuite covers what no example can: a container, where the
// runtime owns resolv.conf, a write of netconfig that fails, and a family
// that netconfig does not write.
type LinuxPublicTestSuite struct {
	suite.Suite
}

func (s *LinuxPublicTestSuite) build(
	h host.Host,
	nc netconfig.Provider,
) dns.Provider {
	if nc != nil {
		h.Required = map[string]any{netconfig.Behavior.Name: nc}
	}
	p, err := dns.ExportNewLinux(h)
	s.Require().NoError(err)

	return p
}

// container is a provider on a container, where the runtime owns
// resolv.conf.
func (s *LinuxPublicTestSuite) container() dns.Provider {
	return s.build(
		host.Host{Container: true},
		netconfigmocks.NewMockProvider(gomock.NewController(s.T())),
	)
}

// unwritten is the provider of a family that netconfig does not write.
func (s *LinuxPublicTestSuite) unwritten() dns.Provider {
	return s.build(host.Host{Platform: "fedora"}, nil)
}

func (s *LinuxPublicTestSuite) TestSet() {
	tests := []struct {
		name      string
		provider  func() dns.Provider
		in        dns.UpdateInput
		wantErrIs error
		wantErr   string
	}{
		{
			name:      "when the host is a container, it is unsupported",
			provider:  s.container,
			in:        dns.UpdateInput{InterfaceName: "eth0", Servers: []string{"192.0.2.53"}},
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			name: "when netconfig cannot write the part, it fails",
			provider: func() dns.Provider {
				nc := netconfigmocks.NewMockProvider(gomock.NewController(s.T()))
				nc.EXPECT().
					Set(gomock.Any(), netconfig.UpdateInput{
						Name: "eth0",
						DNS: &netconfig.DNS{
							Servers: []string{"192.0.2.53"}, SearchDomains: []string{"a.example"},
						},
						Metadata: map[string]string{"domain": "dns", "interface": "eth0"},
					}).
					Return(false, errors.New("boom"))
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll("/sys/class/net/eth0", 0o755))
				s.Require().NoError(fs.WriteFile("/sys/class/net/eth0/ifindex", []byte("2"), 0o644))

				return s.build(host.Host{Platform: behavior.PlatformDebian, FS: fs}, nc)
			},
			in: dns.UpdateInput{
				InterfaceName: "eth0",
				Servers:       []string{"192.0.2.53"},
				SearchDomains: []string{"a.example"},
			},
			wantErr: "boom",
		},
		{
			name:      "when netconfig does not write the family, it is unsupported",
			provider:  s.unwritten,
			wantErrIs: behavior.ErrUnsupported,
		},
		{
			// The API refuses an input with neither list; empty lists get past
			// its rule.
			name: "when the servers and the search domains are empty, nothing is set",
			provider: func() dns.Provider {
				return s.build(
					host.Host{},
					netconfigmocks.NewMockProvider(gomock.NewController(s.T())),
				)
			},
			in: dns.UpdateInput{
				InterfaceName: "eth0", Servers: []string{}, SearchDomains: []string{},
			},
			wantErr: "give servers or search domains: nothing to set",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Set(context.Background(), tc.in)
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
		provider func() dns.Provider
	}{
		{name: "when the host is a container, it is unsupported", provider: s.container},
		{
			name:     "when netconfig does not write the family, it is unsupported",
			provider: s.unwritten,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := tc.provider().Remove(context.Background(), "eth0")
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) { suite.Run(t, new(LinuxPublicTestSuite)) }
