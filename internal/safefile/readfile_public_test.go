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

package safefile_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/safefile"
)

type ReadFilePublicTestSuite struct {
	suite.Suite
}

func TestReadFilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReadFilePublicTestSuite))
}

// base is a directory of the test that each user can write, as the
// directory of a different user is to root: a link in it is never
// followed, also when the test runs as root. Its path has no link of a
// user; /var on macOS is a link of root.
func base(
	t *testing.T,
) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}

	return dir
}

func (s *ReadFilePublicTestSuite) TestOpenDir() {
	errBoom := errors.New("boom")
	// asRoot makes the user of the test root to the walk, so a link in a
	// directory of the test that no other user can write is root's.
	asRoot := func() { safefile.SetRootUID(uint32(os.Getuid())) }
	// link is a link in dir, which only its owner can write, to target.
	link := func(dir string, target string) string {
		s.Require().NoError(os.Chmod(dir, 0o755))
		s.Require().NoError(os.Symlink(target, filepath.Join(dir, "link")))

		return filepath.Join(dir, "link")
	}
	tests := []struct {
		name    string
		set     func()
		setup   func(dir string) string
		wantErr string
	}{
		{
			name:  "when each directory of the path is a directory it is opened",
			setup: func(dir string) string { return dir },
		},
		{
			name: "when a link is in a directory of root it is followed",
			set:  asRoot,
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "target"), 0o700))

				return link(dir, filepath.Join(dir, "target"))
			},
		},
		{
			name: "when a link is in a directory that another user can write it is refused",
			set:  asRoot,
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "target"), 0o700))
				s.Require().NoError(os.Symlink(filepath.Join(dir, "target"),
					filepath.Join(dir, "link")))

				return filepath.Join(dir, "link")
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when a link is in a directory of a user that is not root it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "target"), 0o700))

				return link(dir, filepath.Join(dir, "target"))
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when a link of root points to nothing it is an error",
			set:  asRoot,
			setup: func(dir string) string {
				return link(dir, filepath.Join(dir, "nosuch"))
			},
			wantErr: "open ",
		},
		{
			name: "when the directory of a link cannot be read it is an error",
			set: func() {
				safefile.SetFstat(func(int, *unix.Stat_t) error { return errBoom })
			},
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "target"), 0o700))

				return link(dir, filepath.Join(dir, "target"))
			},
			wantErr: "stat ",
		},
		{
			name: "when / cannot be opened it is an error",
			set: func() {
				safefile.SetOpenRoot(func() (int, error) { return -1, errBoom })
			},
			setup:   func(dir string) string { return dir },
			wantErr: "open /",
		},
		{
			name:    "when the path is relative it is refused",
			setup:   func(string) string { return "tmp" },
			wantErr: "the path must be absolute",
		},
		{
			name: "when a part of the path is a file it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "file"), nil, 0o600))

				return filepath.Join(dir, "file", "tls")
			},
			wantErr: "it must be a directory",
		},
		{
			name: "when a part of the path is not there it is an error",
			setup: func(dir string) string {
				return filepath.Join(dir, "nosuch", "tls")
			},
			wantErr: "it must be a directory",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.set != nil {
				tc.set()
			}
			dir := tc.setup(base(s.T()))

			d, err := safefile.OpenDir(context.Background(), dir)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.NoError(d.Close())
		})
	}
}

func (s *ReadFilePublicTestSuite) TestRename() {
	tests := []struct {
		name         string
		setup        func(dir string) string
		validateFunc func(dir string, err error)
	}{
		{
			name: "when the file is there it is renamed",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "nats.next.key"),
					[]byte("next"), 0o600))

				return dir
			},
			validateFunc: func(dir string, err error) {
				s.Require().NoError(err)
				got, rerr := os.ReadFile(filepath.Join(dir, "nats.key"))
				s.Require().NoError(rerr)
				s.Equal("next", string(got))
			},
		},
		{
			name:  "when the file is not there it is an error of no file",
			setup: func(dir string) string { return dir },
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
		{
			name: "when a directory above dir is a link it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.MkdirAll(filepath.Join(dir, "target", "tls"), 0o700))
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "target", "tls",
					"nats.next.key"), []byte("next"), 0o600))
				s.Require().NoError(os.Symlink(filepath.Join(dir, "target"),
					filepath.Join(dir, "link")))

				return filepath.Join(dir, "link", "tls")
			},
			validateFunc: func(dir string, err error) {
				s.ErrorContains(err, "it must be a directory, not a link")
				_, serr := os.Lstat(filepath.Join(dir, "nats.next.key"))
				s.NoError(serr)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := tc.setup(base(s.T()))

			err := safefile.Rename(context.Background(), dir, "nats.next.key", "nats.key")

			tc.validateFunc(dir, err)
		})
	}
}

func (s *ReadFilePublicTestSuite) TestReadFile() {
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
			name: "when a directory above dir is a link it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.MkdirAll(filepath.Join(dir, "target", "tls"), 0o700))
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "target", "tls",
					"controller.creds"), []byte("secret"), 0o600))
				s.Require().NoError(os.Symlink(filepath.Join(dir, "target"),
					filepath.Join(dir, "link")))

				return filepath.Join(dir, "link", "tls")
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when a directory above dir can be searched but not read the file is read",
			setup: func(dir string) string {
				state := filepath.Join(dir, "state")
				s.Require().NoError(os.MkdirAll(filepath.Join(state, "tls"), 0o700))
				s.Require().NoError(os.WriteFile(filepath.Join(state, "tls",
					"controller.creds"), []byte("creds"), 0o600))
				s.Require().NoError(os.Chmod(state, 0o311))
				//nolint:errcheck // best effort, so that the temp dir can go
				s.T().Cleanup(func() { _ = os.Chmod(state, 0o700) })

				return filepath.Join(state, "tls")
			},
			want: "creds",
		},
		{
			name: "when the file is larger than MaxRead it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					make([]byte, safefile.MaxRead+1), 0o600))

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
				safefile.SetReadAll(tc.read)
			}
			dir := tc.setup(base(s.T()))

			got, err := safefile.ReadFile(context.Background(), dir, "controller.creds")

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, string(got))
		})
	}
}

func (s *ReadFilePublicTestSuite) TestWriteFile() {
	tests := []struct {
		name         string
		set          func()
		setup        func(dir string) string
		validateFunc func(dir string, err error)
	}{
		{
			name:  "when the file is new it is written with its mode",
			setup: func(dir string) string { return dir },
			validateFunc: func(dir string, err error) {
				s.Require().NoError(err)
				info, serr := os.Stat(filepath.Join(dir, "nats.key"))
				s.Require().NoError(serr)
				s.Equal(os.FileMode(0o640), info.Mode().Perm())
				got, rerr := os.ReadFile(filepath.Join(dir, "nats.key"))
				s.Require().NoError(rerr)
				s.Equal("key", string(got))
			},
		},
		{
			name: "when a link is in the place of the file it is replaced, not followed",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.WriteFile(target, []byte("secret"), 0o600))
				s.Require().NoError(os.Symlink(target, filepath.Join(dir, "nats.key")))

				return dir
			},
			validateFunc: func(dir string, err error) {
				s.Require().NoError(err)
				got, rerr := os.ReadFile(filepath.Join(dir, "target"))
				s.Require().NoError(rerr)
				s.Equal("secret", string(got))
				info, lerr := os.Lstat(filepath.Join(dir, "nats.key"))
				s.Require().NoError(lerr)
				s.True(info.Mode().IsRegular())
			},
		},
		{
			name: "when a directory above dir is a link it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.MkdirAll(filepath.Join(dir, "target", "tls"), 0o700))
				s.Require().NoError(os.Symlink(filepath.Join(dir, "target"),
					filepath.Join(dir, "link")))

				return filepath.Join(dir, "link", "tls")
			},
			validateFunc: func(dir string, err error) {
				s.ErrorContains(err, "it must be a directory, not a link")
				_, serr := os.Lstat(filepath.Join(dir, "nats.key"))
				s.ErrorIs(serr, os.ErrNotExist)
			},
		},
		{
			name: "when the file cannot be renamed into place it is an error",
			setup: func(dir string) string {
				s.Require().NoError(os.MkdirAll(filepath.Join(dir, "nats.key", "busy"), 0o700))

				return dir
			},
			validateFunc: func(dir string, err error) {
				s.ErrorContains(err, "write ")
				_, serr := os.Lstat(filepath.Join(dir, ".nats.key.tmp"))
				s.ErrorIs(serr, os.ErrNotExist)
			},
		},
		{
			name: "when the mode cannot be set it is an error",
			set: func() {
				safefile.SetWrites(
					func(*os.File, os.FileMode) error { return errors.New("boom") }, nil)
			},
			setup: func(dir string) string { return dir },
			validateFunc: func(dir string, err error) {
				s.ErrorContains(err, "boom")
				_, serr := os.Lstat(filepath.Join(dir, ".nats.key.tmp"))
				s.ErrorIs(serr, os.ErrNotExist)
			},
		},
		{
			name: "when the data cannot be written it is an error",
			set: func() {
				safefile.SetWrites(nil,
					func(*os.File, []byte) (int, error) { return 0, errors.New("boom") })
			},
			setup: func(dir string) string { return dir },
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "boom")
			},
		},
		{
			name: "when the directory cannot be written it is an error",
			setup: func(dir string) string {
				ro := filepath.Join(dir, "ro")
				s.Require().NoError(os.Mkdir(ro, 0o500))

				return ro
			},
			validateFunc: func(_ string, err error) {
				if os.Geteuid() == 0 {
					return
				}
				s.ErrorContains(err, "write ")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.set != nil {
				tc.set()
			}
			dir := tc.setup(base(s.T()))

			err := safefile.WriteFile(context.Background(), dir, "nats.key", []byte("key"), 0o640)

			tc.validateFunc(dir, err)
		})
	}
}

func (s *ReadFilePublicTestSuite) TearDownSubTest() {
	safefile.ResetFstat()
	safefile.ResetOpenRoot()
	safefile.ResetReadAll()
	safefile.ResetRootUID()
	safefile.ResetWrites()
}
