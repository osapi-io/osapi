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
package privileged_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/privileged"
)

type EnabledPublicTestSuite struct {
	suite.Suite

	// fds is the socket pair of a row of TestPeerUID.
	fds [2]int
}

func (s *EnabledPublicTestSuite) SetupSubTest() {
	s.fds = [2]int{-1, -1}
}

func (s *EnabledPublicTestSuite) TearDownSubTest() {
	for _, fd := range s.fds {
		if fd >= 0 {
			_ = unix.Close(fd)
		}
	}
}

func TestEnabledPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EnabledPublicTestSuite))
}

func (s *EnabledPublicTestSuite) TestReadEnabled() {
	tests := []struct {
		name    string
		setup   func(dir string) string
		stat    func(string) (fs.FileInfo, error)
		want    []string
		wantErr string
	}{
		{
			name: "when root owns the list and only root writes it",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = os.WriteFile(p, privileged.FormatEnabled([]string{"b", "a", "a"}), 0o644)

				return p
			},
			stat: rootStat, want: []string{"a", "b"},
		},
		{
			name:  "when the list does not exist, it enables nothing",
			setup: func(dir string) string { return filepath.Join(dir, "enabled") },
			stat:  rootStat,
		},
		{
			name:  "when the directory does not exist, it enables nothing",
			setup: func(dir string) string { return filepath.Join(dir, "none", "enabled") },
			stat:  rootStat,
		},
		{
			name: "when a user that is not root owns it",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = os.WriteFile(p, nil, 0o644)

				return p
			},
			stat: os.Lstat, wantErr: "root does not own it",
		},
		{
			name: "when the owner is not known",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = os.WriteFile(p, nil, 0o644)

				return p
			},
			stat: func(p string) (fs.FileInfo, error) {
				fi, err := os.Lstat(p)

				return noSys{fi}, err
			},
			wantErr: "root does not own it",
		},
		{
			name: "when a group or others may write it",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = os.WriteFile(p, nil, 0o644)
				_ = os.Chmod(p, 0o664)

				return p
			},
			stat: rootStat, wantErr: "a group or others may write it",
		},
		{
			name: "when it is not a regular file",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = unix.Mkfifo(p, 0o644)

				return p
			},
			stat: rootStat, wantErr: "it is not a regular file",
		},
		{
			name: "when it is a directory, it does not read",
			setup: func(dir string) string {
				p := filepath.Join(dir, "enabled")
				_ = os.Mkdir(p, 0o755)

				return p
			},
			stat: rootStat, wantErr: "is a directory",
		},
		{
			name: "when its directory is a file",
			setup: func(dir string) string {
				p := filepath.Join(dir, "file")
				_ = os.WriteFile(p, nil, 0o644)

				return filepath.Join(p, "enabled")
			},
			stat: rootStat, wantErr: "not a directory",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			s.Require().NoError(os.Chmod(dir, 0o755))
			p := tc.setup(dir)
			defer privileged.SetStat(tc.stat)()
			got, err := privileged.ReadEnabled(p)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// noSys is a FileInfo with no owner.
type noSys struct {
	fs.FileInfo
}

func (noSys) Sys() any {
	return nil
}

func (s *EnabledPublicTestSuite) TestParseEnabled() {
	tests := []struct {
		name string
		data string
		want []string
	}{
		{
			name: "when the list has comments, blank lines and spaces",
			data: "# comment\n\n  a  \nb\n",
			want: []string{"a", "b"},
		},
		{
			name: "when the list is what FormatEnabled wrote",
			data: string(privileged.FormatEnabled([]string{"b", "a", "b"})),
			want: []string{"a", "b"},
		},
		{name: "when the list is empty", data: "", want: nil},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, privileged.ParseEnabled([]byte(tc.data)))
		})
	}
}

func (s *EnabledPublicTestSuite) TestFormatEnabled() {
	tests := []struct {
		name         string
		names        []string
		validateFunc func(got string)
	}{
		{
			name:  "when the names repeat, each is written once, in order, after a comment",
			names: []string{"b", "a", "b"},
			validateFunc: func(got string) {
				s.True(strings.HasPrefix(got, "# "))
				s.True(strings.HasSuffix(got, "\na\nb\n"))
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(string(privileged.FormatEnabled(tc.names)))
		})
	}
}

func (s *EnabledPublicTestSuite) TestRunCommand() {
	tests := []struct {
		name         string
		argv         []string
		stdin        string
		grace        time.Duration
		pair         func(n *int) func(int, int, int) ([2]int, error)
		validateFunc func(out privileged.Output, err error)
	}{
		{
			name: "when the command runs, it runs in / with no environment",
			argv: []string{"/bin/sh", "-c", `pwd; env | grep -v '^PWD=' | grep -v '^SHLVL=' |` +
				` grep -v '^_=' | grep -c . ; cat; echo e >&2; exit 3`},
			stdin: "in",
			validateFunc: func(out privileged.Output, err error) {
				s.NoError(err)
				s.Equal(privileged.Output{Stdout: "/\n0\nin", Stderr: "e\n", Exit: 3}, out)
			},
		},
		{
			name: "when the output is longer than the limit, the two streams share it",
			argv: []string{
				"/bin/sh", "-c",
				"head -c 700000 /dev/zero; head -c 700000 /dev/zero >&2",
			},
			validateFunc: func(out privileged.Output, err error) {
				s.NoError(err)
				s.Equal(0, out.Exit)
				s.Equal(privileged.MaxOutput, len(out.Stdout)+len(out.Stderr))
				s.True(out.Truncated)
			},
		},
		{
			name: "when the program does not exist",
			argv: []string{"/nonexistent/x"},
			validateFunc: func(_ privileged.Output, err error) {
				s.Error(err)
			},
		},
		{
			name:  "when a process that the command started holds its output, the broker stops reading",
			argv:  []string{"/bin/sh", "-c", "sleep 30 & echo hi"},
			grace: 100 * time.Millisecond,
			validateFunc: func(out privileged.Output, err error) {
				s.NoError(err)
				s.Equal("hi\n", out.Stdout)
			},
		},
		{
			name: "when a stream cannot be made",
			argv: []string{"/bin/true"},
			pair: func(n *int) func(int, int, int) ([2]int, error) {
				return func(domain, typ, proto int) ([2]int, error) {
					*n++
					if *n == 2 {
						return [2]int{}, errors.New("no sockets")
					}

					return unix.Socketpair(domain, typ, proto)
				}
			},
			validateFunc: func(_ privileged.Output, err error) {
				s.EqualError(err, "no sockets")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var pair func(int, int, int) ([2]int, error)
			if tc.pair != nil {
				pair = tc.pair(new(int))
			}
			grace := tc.grace
			if grace == 0 {
				grace = 2 * time.Second
			}
			defer privileged.SetStreams(pair, grace)()
			tc.validateFunc(privileged.RunCommand(context.Background(), tc.argv, tc.stdin))
		})
	}
}

func (s *EnabledPublicTestSuite) TestPeerUID() {
	tests := []struct {
		name string
		// fd gives the descriptor to read, from the two ends of a pair.
		fd           func(fds [2]int) int
		validateFunc func(uid uint32, err error)
	}{
		{
			name: "when the peer is this process",
			fd:   func(fds [2]int) int { return fds[0] },
			validateFunc: func(uid uint32, err error) {
				s.NoError(err)
				s.Equal(uint32(os.Getuid()), uid)
			},
		},
		{
			name: "when the descriptor is not open",
			fd:   func([2]int) int { return -1 },
			validateFunc: func(_ uint32, err error) {
				s.ErrorIs(err, syscall.EBADF)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
			s.Require().NoError(err)
			s.fds = fds

			tc.validateFunc(privileged.PeerUID(tc.fd(fds)))
		})
	}
}
