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

	"github.com/osapi-io/osapi/internal/behaviors/network/dns"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type ReaderPublicTestSuite struct {
	suite.Suite
}

func TestReaderPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReaderPublicTestSuite))
}

// TestPartial: resolv.conf with a resolvectl that does not answer keeps the
// servers of resolv.conf, with the failure as a warning. A resolv.conf that
// does not read is an error.
func (s *ReaderPublicTestSuite) TestGet() {
	ctx := context.Background()
	reader := func(resolvConf bool) dns.Provider {
		ctrl := gomock.NewController(s.T())
		fs := memfs.New()
		s.Require().NoError(fs.MkdirAll("/run/systemd/resolve", 0o755))
		s.Require().NoError(fs.MkdirAll("/etc", 0o755))
		if resolvConf {
			s.Require().NoError(fs.WriteFile("/etc/resolv.conf",
				[]byte("nameserver 192.0.2.2\nsearch svc.local\n"), 0o644))
		} else {
			s.Require().NoError(fs.MkdirAll("/etc/resolv.conf", 0o755))
		}
		exec := hostmocks.NewMockExec(ctrl)
		extensiontest.ReadsThroughRunCmd(exec)
		exec.EXPECT().RunCmd(gomock.Any(), "resolvectl", gomock.Any()).
			Return("", errors.New("resolved does not answer")).AnyTimes()
		p, err := dns.ExportNewLinux(behavior.Host{FS: fs, Exec: exec, Platform: "linux"})
		s.Require().NoError(err)

		return p
	}
	get := func(resolvConf bool) func() (any, error) {
		return func() (any, error) {
			return dns.Get(ctx, reader(resolvConf), dns.GetInput{InterfaceName: "eth0"})
		}
	}
	tests := []struct {
		name    string
		call    func() (any, error)
		want    any
		wantErr string
	}{
		{
			name: "when resolved does not answer, the read of resolv.conf has a warning",
			call: get(true),
			want: dns.Entry{
				Servers: []string{"192.0.2.2"}, SearchDomains: []string{"svc.local"},
				Warnings: []string{"read resolvectl dns: resolved does not answer"},
			},
		},
		{
			name:    "when no source answers, it is the error",
			call:    get(false),
			wantErr: "read the resolvers: ",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := tc.call()
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
