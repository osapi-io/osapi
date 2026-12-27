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
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/network/iface"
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

// reader is the reader of a host with the interfaces names, whose ip neigh
// show fails, and whose interfaces do not read when broken.
func (s *ReaderPublicTestSuite) reader(
	broken bool,
	names ...string,
) iface.Provider {
	ctrl := gomock.NewController(s.T())
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/sys/class/net", 0o755))
	for i, n := range names {
		dir := "/sys/class/net/" + n
		s.Require().NoError(fs.MkdirAll(dir, 0o755))
		s.Require().NoError(fs.WriteFile(dir+"/ifindex", []byte{byte('1' + i)}, 0o644))
		s.Require().NoError(fs.WriteFile(dir+"/flags", []byte("0x1003"), 0o644))
	}
	if broken {
		s.Require().NoError(fs.MkdirAll("/sys/class/net/eth9/mtu", 0o755))
	}
	exec := hostmocks.NewMockExec(ctrl)
	extensiontest.ReadsThroughRunCmd(exec)
	exec.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, name string, args []string) (string, error) {
			if strings.Join(append([]string{name}, args...), " ") == "ip neigh show" {
				return "", errors.New("permission denied")
			}

			return "", nil
		}).AnyTimes()
	p, err := iface.ExportNewLinux(behavior.Host{FS: fs, Exec: exec, Platform: "linux"})
	s.Require().NoError(err)

	return p
}

// TestPartial: a read in part keeps the interfaces that it read, each with
// the parts that failed as warnings. With no interface to carry them, or
// with no interface read, the read fails.
func (s *ReaderPublicTestSuite) TestPartial() {
	ctx := context.Background()
	warnings := []string{"ip neigh show: permission denied"}
	list := func(failed bool, name string) func() (any, error) {
		return func() (any, error) {
			got, err := iface.List(ctx, s.reader(failed, name), iface.ListInput{})
			if err != nil {
				return nil, err
			}
			out := make([][]string, 0, len(got))
			for _, e := range got {
				out = append(out, append([]string{e.Name}, e.Warnings...))
			}

			return out, nil
		}
	}
	get := func(failed bool) func() (any, error) {
		return func() (any, error) {
			one, err := iface.Get(ctx, s.reader(failed, "eth0"), iface.GetInput{Name: "eth0"})

			return one.Warnings, err
		}
	}
	tests := []struct {
		name    string
		call    func() (any, error)
		want    any
		wantErr string
	}{
		{
			name: "when a list reads in part, each row has the warnings",
			call: list(false, "eth0"),
			want: [][]string{append([]string{"eth0"}, warnings...)},
		},
		{
			name: "when a get reads in part, the row has the warnings",
			call: get(false),
			want: warnings,
		},
		{
			name:    "when the read gives no interface, the part that failed is the error",
			call:    list(false, "lo"),
			wantErr: "read the interfaces: ip neigh show: permission denied",
		},
		{
			name:    "when a list fails, it is the error",
			call:    list(true, "eth0"),
			wantErr: "read the interfaces: ",
		},
		{
			name:    "when a get fails, it is the error",
			call:    get(true),
			wantErr: "read the interfaces: ",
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
