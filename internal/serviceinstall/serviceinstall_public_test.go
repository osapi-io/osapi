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

package serviceinstall_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/serviceinstall"
)

type ServiceinstallPublicTestSuite struct {
	suite.Suite
}

func TestServiceinstallPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceinstallPublicTestSuite))
}

// runner records each command, and fails each that holds one of fail.
func runner(
	ran *[]string,
	fail ...string,
) serviceinstall.Run {
	return func(_ context.Context, name string, args ...string) error {
		c := strings.Join(append([]string{name}, args...), " ")
		*ran = append(*ran, c)
		for _, f := range fail {
			if strings.Contains(c, f) {
				return errors.New("failed")
			}
		}

		return nil
	}
}

// output prints out for each command that holds its key, and fails each
// that holds fail.
func output(
	out map[string]string,
	fail string,
) serviceinstall.Output {
	return func(_ context.Context, name string, args ...string) (string, error) {
		c := strings.Join(append([]string{name}, args...), " ")
		if fail != "" && strings.Contains(c, fail) {
			return "", errors.New("failed")
		}
		for k, v := range out {
			if strings.Contains(c, k) {
				return v, nil
			}
		}

		return "", nil
	}
}

func (s *ServiceinstallPublicTestSuite) TestCheck() {
	tests := []struct {
		name   string
		euid   int
		goos   string
		wantIs error
	}{
		{name: "when root runs on Linux it passes", euid: 0, goos: "linux"},
		{
			name:   "when a user that is not root runs it is refused",
			euid:   1000,
			goos:   "linux",
			wantIs: serviceinstall.ErrNotRoot,
		},
		{
			name:   "when the platform is not Linux it is refused",
			euid:   0,
			goos:   "darwin",
			wantIs: serviceinstall.ErrPlatform,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := serviceinstall.Check(tc.euid, tc.goos)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *ServiceinstallPublicTestSuite) TestAccounts() {
	tests := []struct {
		name    string
		fail    []string
		want    []string
		wantErr string
	}{
		{
			name: "when the accounts are there nothing is made",
			want: []string{
				"getent group osapi-nats", "getent passwd osapi-nats", "getent group osapi-admin",
			},
		},
		{
			name: "when the accounts are not there each is made",
			fail: []string{"getent"},
			want: []string{
				"getent group osapi-nats",
				"groupadd --system osapi-nats",
				"getent passwd osapi-nats",
				"useradd --system --gid osapi-nats --home-dir /var/lib/osapi/nats " +
					"--no-create-home --shell /usr/sbin/nologin osapi-nats",
				"getent group osapi-admin",
				"groupadd --system osapi-admin",
			},
		},
		{
			name:    "when an account cannot be made it is an error",
			fail:    []string{"getent", "useradd"},
			wantErr: "useradd --system --gid osapi-nats",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var ran []string
			err := serviceinstall.Accounts(context.Background(), runner(&ran, tc.fail...),
				"osapi-nats", "/var/lib/osapi/nats")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, ran)
		})
	}
}

func (s *ServiceinstallPublicTestSuite) TestIDs() {
	tests := []struct {
		name    string
		out     map[string]string
		fail    string
		wantUID int
		wantGID int
		wantErr string
	}{
		{
			name:    "when id prints the numbers they are the IDs",
			out:     map[string]string{"id -u": "999\n", "id -g": "998\n"},
			wantUID: 999,
			wantGID: 998,
		},
		{
			name:    "when id -u fails it is an error",
			fail:    "id -u",
			wantErr: "id -u alice: failed",
		},
		{
			name:    "when id -g fails it is an error",
			out:     map[string]string{"id -u": "999\n"},
			fail:    "id -g",
			wantErr: "id -g alice: failed",
		},
		{
			name:    "when id prints no number it is an error",
			out:     map[string]string{"id -u": "alice\n"},
			wantErr: `id -u alice printed "alice", not a number`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			uid, gid, err := serviceinstall.IDs(
				context.Background(),
				output(tc.out, tc.fail),
				"alice",
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantUID, uid)
			s.Equal(tc.wantGID, gid)
		})
	}
}

func (s *ServiceinstallPublicTestSuite) TestGID() {
	tests := []struct {
		name    string
		out     map[string]string
		fail    string
		want    int
		wantErr string
	}{
		{
			name: "when id -g prints the number it is the GID",
			out:  map[string]string{"id -g": "998\n"},
			want: 998,
		},
		{name: "when id -g fails it is an error", fail: "id -g", wantErr: "id -g alice: failed"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := serviceinstall.GID(context.Background(), output(tc.out, tc.fail), "alice")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *ServiceinstallPublicTestSuite) TestGroupID() {
	tests := []struct {
		name    string
		out     map[string]string
		fail    string
		want    int
		wantErr string
	}{
		{
			name: "when getent prints the group its GID is the third field",
			out:  map[string]string{"getent group": "osapi-admin:x:997:alice\n"},
			want: 997,
		},
		{
			name:    "when getent fails it is an error",
			fail:    "getent",
			wantErr: "getent group osapi-admin: failed",
		},
		{
			name:    "when getent prints too few fields it is an error",
			out:     map[string]string{"getent group": "osapi-admin\n"},
			wantErr: `getent group osapi-admin printed "osapi-admin"`,
		},
		{
			name:    "when the GID is not a number it is an error",
			out:     map[string]string{"getent group": "osapi-admin:x:abc:\n"},
			wantErr: `getent group osapi-admin printed "osapi-admin:x:abc:"`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := serviceinstall.GroupID(
				context.Background(),
				output(tc.out, tc.fail),
				serviceinstall.Admin,
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// noMkdir is a file system that cannot make a directory.
type noMkdir struct {
	avfs.VFS
}

func (noMkdir) MkdirAll(string, fs.FileMode) error { return errors.New("read-only") }

// noWrite is a file system that cannot write a file.
type noWrite struct {
	avfs.VFS
}

func (noWrite) WriteFile(string, []byte, fs.FileMode) error { return errors.New("read-only") }

func (s *ServiceinstallPublicTestSuite) TestWrite() {
	tests := []struct {
		name         string
		fs           func() avfs.VFS
		wantErr      string
		validateFunc func(fs avfs.VFS)
	}{
		{
			name: "when the directory is not there it is made and the file is written with the mode",
			fs:   func() avfs.VFS { return memfs.New() },
			validateFunc: func(vfs avfs.VFS) {
				data, err := avfs.ReadFile(vfs, "/etc/osapi/nats.yaml")
				s.Require().NoError(err)
				s.Equal("a: b\n", string(data))
				info, err := vfs.Stat("/etc/osapi/nats.yaml")
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o600), info.Mode().Perm())
			},
		},
		{
			name:    "when the directory cannot be made it is an error",
			fs:      func() avfs.VFS { return noMkdir{memfs.New()} },
			wantErr: "make the directory of /etc/osapi/nats.yaml",
		},
		{
			name:    "when the file cannot be written it is an error",
			fs:      func() avfs.VFS { return noWrite{memfs.New()} },
			wantErr: "write /etc/osapi/nats.yaml",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := tc.fs()
			err := serviceinstall.Write(vfs, "/etc/osapi/nats.yaml", []byte("a: b\n"), 0o600)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(vfs)
		})
	}
}
