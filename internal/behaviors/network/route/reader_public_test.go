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

	"github.com/osapi-io/osapi/internal/behaviors/network/route"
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

// TestPartial: a read in part keeps the routes that it read, each with the
// parts that failed as warnings. With no route to carry them, or with no
// interface read, the read fails.
func (s *ReaderPublicTestSuite) TestPartial() {
	tests := []struct {
		name    string
		routes  string
		ifindex bool
		want    []route.Entry
		wantErr string
	}{
		{
			name:    "when the routes read and a later read fails",
			routes:  "192.0.2.0/24 dev eth0 proto kernel scope link src 192.0.2.5\n",
			ifindex: true,
			want: []route.Entry{{
				Destination: "192.0.2.0/24", Interface: "eth0", Family: "inet",
				Proto: "kernel", Scope: "link",
				Warnings: []string{"ip neigh show: permission denied"},
			}},
		},
		{
			name:    "when no route reads and a later read fails",
			ifindex: true,
			wantErr: "read the routes: ip neigh show: permission denied",
		},
		{
			name:    "when the interfaces do not read",
			wantErr: "read the routes: ",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			if tc.ifindex {
				s.Require().NoError(fs.MkdirAll("/sys/class/net/eth0", 0o755))
				s.Require().NoError(fs.WriteFile("/sys/class/net/eth0/ifindex", []byte("2"), 0o644))
			} else {
				s.Require().NoError(fs.MkdirAll("/sys/class/net/eth0/ifindex", 0o755))
			}
			s.Require().NoError(fs.WriteFile("/sys/class/net/eth0/flags", []byte("0x1003"), 0o644))
			exec := hostmocks.NewMockExec(ctrl)
			extensiontest.ReadsThroughRunCmd(exec)
			exec.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, name string, args []string) (string, error) {
					switch line := strings.Join(append([]string{name}, args...), " "); line {
					case "ip neigh show":
						return "", errors.New("permission denied")
					case "ip -o -4 route show table main":
						return tc.routes, nil
					}

					return "", nil
				}).AnyTimes()
			p, err := route.ExportNewLinux(behavior.Host{FS: fs, Exec: exec, Platform: "linux"})
			s.Require().NoError(err)

			got, err := route.List(context.Background(), p, route.ListInput{Name: "eth0"})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
