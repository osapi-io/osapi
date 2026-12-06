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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/serviceinstall"
)

type MakedirPublicTestSuite struct {
	suite.Suite
}

func TestMakedirPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MakedirPublicTestSuite))
}

func (s *MakedirPublicTestSuite) TestMakeDir() {
	tests := []struct {
		name     string
		setup    func(parent string) string
		chown    func(fd int, uid int, gid int) error
		chmod    func(fd int, mode uint32) error
		wantMode os.FileMode
		wantErr  string
	}{
		{
			name:     "when the directory is not there it is made with the mode",
			setup:    func(parent string) string { return filepath.Join(parent, "pki") },
			wantMode: os.ModeDir | os.ModeSetgid | 0o750,
		},
		{
			name: "when the directory is there it gets the mode",
			setup: func(parent string) string {
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.Mkdir(dir, 0o777))

				return dir
			},
			wantMode: os.ModeDir | os.ModeSetgid | 0o750,
		},
		{
			name: "when the parent is not there it is an error",
			setup: func(parent string) string {
				return filepath.Join(parent, "gone", "pki")
			},
			wantErr: "open ",
		},
		{
			name: "when the directory is a link it is refused",
			setup: func(parent string) string {
				target := filepath.Join(parent, "target")
				s.Require().NoError(os.Mkdir(target, 0o700))
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.Symlink(target, dir))

				return dir
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the path is a file it is refused",
			setup: func(parent string) string {
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.WriteFile(dir, []byte("x"), 0o600))

				return dir
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the directory cannot be made it is an error",
			setup: func(parent string) string {
				return filepath.Join(parent, strings.Repeat("x", 300))
			},
			wantErr: "make ",
		},
		{
			name:    "when the owner cannot be set it is an error",
			setup:   func(parent string) string { return filepath.Join(parent, "pki") },
			chown:   func(int, int, int) error { return errors.New("denied") },
			wantErr: "set the owner of ",
		},
		{
			name:    "when the mode cannot be set it is an error",
			setup:   func(parent string) string { return filepath.Join(parent, "pki") },
			chmod:   func(int, uint32) error { return errors.New("denied") },
			wantErr: "set the mode of ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.chown != nil || tc.chmod != nil {
				chown, chmod := tc.chown, tc.chmod
				if chown == nil {
					chown = func(int, int, int) error { return nil }
				}
				if chmod == nil {
					chmod = func(int, uint32) error { return nil }
				}
				serviceinstall.SetDirCalls(chown, chmod)
				defer serviceinstall.ResetDirCalls()
			}
			dir := tc.setup(s.T().TempDir())

			err := serviceinstall.MakeDir(context.Background(), dir, 0o2750,
				os.Getuid(), os.Getgid())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			info, err := os.Lstat(dir)
			s.Require().NoError(err)
			s.Equal(tc.wantMode, info.Mode())
		})
	}
}

func (s *MakedirPublicTestSuite) TestWriteFile() {
	tests := []struct {
		name         string
		setup        func(dir string) string
		chown        func(fd int, uid int, gid int) error
		chmod        func(fd int, mode uint32) error
		write        func(f *os.File, data []byte) error
		wantErr      string
		validateFunc func(dir string)
	}{
		{
			name:  "when the file is not there it is made with the data and the mode",
			setup: func(dir string) string { return dir },
			validateFunc: func(dir string) {
				data, err := os.ReadFile(filepath.Join(dir, "controller.creds"))
				s.Require().NoError(err)
				s.Equal("creds", string(data))
				info, err := os.Stat(filepath.Join(dir, "controller.creds"))
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
			},
		},
		{
			name: "when a link is in the place of the file it is replaced and its target stays",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.WriteFile(target, []byte("keep"), 0o644))
				s.Require().NoError(os.Symlink(target, filepath.Join(dir, "controller.creds")))

				return dir
			},
			validateFunc: func(dir string) {
				data, err := os.ReadFile(filepath.Join(dir, "target"))
				s.Require().NoError(err)
				s.Equal("keep", string(data))
				info, err := os.Lstat(filepath.Join(dir, "controller.creds"))
				s.Require().NoError(err)
				s.True(info.Mode().IsRegular())
			},
		},
		{
			name: "when a hard link is in the place of the file the other name keeps its data",
			setup: func(dir string) string {
				other := filepath.Join(dir, "other")
				s.Require().NoError(os.WriteFile(other, []byte("keep"), 0o644))
				s.Require().NoError(os.Link(other, filepath.Join(dir, "controller.creds")))

				return dir
			},
			validateFunc: func(dir string) {
				data, err := os.ReadFile(filepath.Join(dir, "other"))
				s.Require().NoError(err)
				s.Equal("keep", string(data))
			},
		},
		{
			name: "when the directory is a link it is refused",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.Mkdir(target, 0o700))
				link := filepath.Join(dir, "link")
				s.Require().NoError(os.Symlink(target, link))

				return link
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when a directory is in the place of the file it is an error",
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "controller.creds"), 0o700))

				return dir
			},
			wantErr: "remove ",
		},
		{
			name: "when the file cannot be made it is an error",
			setup: func(dir string) string {
				s.Require().NoError(os.Chmod(dir, 0o500))
				s.T().Cleanup(func() { _ = os.Chmod(dir, 0o700) })

				return dir
			},
			wantErr: "make ",
		},
		{
			name:    "when the owner cannot be set it is an error",
			setup:   func(dir string) string { return dir },
			chown:   func(int, int, int) error { return errors.New("denied") },
			wantErr: "set the owner of ",
		},
		{
			name:    "when the mode cannot be set it is an error",
			setup:   func(dir string) string { return dir },
			chmod:   func(int, uint32) error { return errors.New("denied") },
			wantErr: "set the mode of ",
		},
		{
			name:    "when the data cannot be written it is an error",
			setup:   func(dir string) string { return dir },
			write:   func(*os.File, []byte) error { return errors.New("no space") },
			wantErr: "write ",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.write != nil {
				serviceinstall.SetIOCalls(
					tc.write,
					func(*os.File) ([]byte, error) { return nil, nil },
				)
				defer serviceinstall.ResetDirCalls()
			}
			if tc.chown != nil || tc.chmod != nil {
				chown, chmod := tc.chown, tc.chmod
				if chown == nil {
					chown = func(int, int, int) error { return nil }
				}
				if chmod == nil {
					chmod = func(int, uint32) error { return nil }
				}
				serviceinstall.SetDirCalls(chown, chmod)
				defer serviceinstall.ResetDirCalls()
			}
			dir := tc.setup(s.T().TempDir())

			err := serviceinstall.WriteFile(context.Background(), dir, "controller.creds",
				[]byte("creds"), 0o600, os.Getuid(), os.Getgid())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(dir)
		})
	}
}

func (s *MakedirPublicTestSuite) TestReadFile() {
	tests := []struct {
		name    string
		setup   func(dir string) string
		read    func(f *os.File) ([]byte, error)
		want    string
		wantErr string
	}{
		{
			name: "when the file is there it is read",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					[]byte("creds"), 0o600))

				return dir
			},
			want: "creds",
		},
		{
			name: "when the file is a link it is refused",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.WriteFile(target, []byte("secret"), 0o600))
				s.Require().NoError(os.Symlink(target, filepath.Join(dir, "controller.creds")))

				return dir
			},
			wantErr: "it must be a file, not a link",
		},
		{
			name: "when the file is a FIFO it is refused",
			setup: func(dir string) string {
				s.Require().NoError(unix.Mkfifo(filepath.Join(dir, "controller.creds"), 0o600))

				return dir
			},
			wantErr: "it must be a regular file",
		},
		{
			name: "when the directory is a link it is refused",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.Mkdir(target, 0o700))
				link := filepath.Join(dir, "link")
				s.Require().NoError(os.Symlink(target, link))

				return link
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the file is larger than MaxRead it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					make([]byte, serviceinstall.MaxRead+1), 0o600))

				return dir
			},
			wantErr: "it is larger than",
		},
		{
			name: "when the file is a directory it cannot be read",
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "controller.creds"), 0o700))

				return dir
			},
			wantErr: "it must be a regular file",
		},
		{
			name: "when the file cannot be read it is an error",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					[]byte("creds"), 0o600))

				return dir
			},
			read:    func(*os.File) ([]byte, error) { return nil, errors.New("io error") },
			wantErr: "read ",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.read != nil {
				serviceinstall.SetIOCalls(func(*os.File, []byte) error { return nil }, tc.read)
				defer serviceinstall.ResetDirCalls()
			}
			dir := tc.setup(s.T().TempDir())

			got, err := serviceinstall.ReadFile(context.Background(), dir, "controller.creds")

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, string(got))
		})
	}
}
