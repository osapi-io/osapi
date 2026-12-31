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

package directory_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/users"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

const (
	dir    = "/var/lib/app"
	passwd = "root:x:0:0:root:/root:/bin/bash\napp:x:1000:1000::/var/lib/app:/usr/sbin/nologin\n"
	group  = "root:x:0:\napp:x:1000:\n"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

// hostOf is a host on vfs with the accounts of passwd and group.
func (s *StepsPublicTestSuite) hostOf(
	vfs avfs.VFS,
) behavior.Host {
	s.Require().NoError(vfs.MkdirAll("/etc", 0o755))
	s.Require().NoError(vfs.WriteFile("/etc/passwd", []byte(passwd), 0o644))
	s.Require().NoError(vfs.WriteFile("/etc/group", []byte(group), 0o644))

	return behavior.Host{Platform: behavior.PlatformDebian, FS: vfs}
}

// failing is memfs that fails each call of fn.
func failing(
	fn avfs.FnVFS,
) *failfs.FailFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("disk error")
		}

		return nil
	})

	return vfs
}

func (s *StepsPublicTestSuite) TestMakeStep() {
	tests := []struct {
		name         string
		vfs          func() avfs.VFS
		prep         func(vfs avfs.VFS)
		collect      func(context.Context, source.Sources) (*users.Info, error)
		in           directory.MakeInput
		validateFunc func(vfs avfs.VFS, changed bool, err error)
	}{
		{
			name: "when the accounts cannot be read, it is an error",
			vfs:  func() avfs.VFS { return memfs.New() },
			collect: func(context.Context, source.Sources) (*users.Info, error) {
				return nil, errors.New("no /etc/passwd")
			},
			in: directory.MakeInput{Path: dir, Mode: 0o755, Owner: "app"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNoAccount)
			},
		},
		{
			name: "when the owner and the group change, it sets them",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.MakeInput{Path: dir, Mode: 0o2750, Owner: "app", Group: "app"},
			validateFunc: func(vfs avfs.VFS, changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				info, err := vfs.Lstat(dir)
				s.Require().NoError(err)
				st := vfs.ToSysStat(info)
				s.Equal([]int{1000, 1000}, []int{st.Uid(), st.Gid()})
				s.Equal("2750", behavior.OctalMode(info.Mode()))
			},
		},
		{
			name: "when the path is not clean, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.MakeInput{Path: "/var/lib/../app", Mode: 0o755},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "is not an absolute, clean path")
			},
		},
		{
			name: "when the path is a file, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/var/lib", 0o755))
				s.Require().NoError(vfs.WriteFile(dir, []byte("x"), 0o644))
			},
			in: directory.MakeInput{Path: dir, Mode: 0o755},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNotDir)
			},
		},
		{
			name: "when the owner is not a user of the host, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.MakeInput{Path: dir, Mode: 0o755, Owner: "nobody"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNoAccount)
			},
		},
		{
			name: "when the group is not a group of the host, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.MakeInput{Path: dir, Mode: 0o755, Group: "nogroup"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNoAccount)
			},
		},
		{
			name: "when the owner cannot be set, it is an error",
			vfs:  func() avfs.VFS { return failing(avfs.FnChown) },
			in:   directory.MakeInput{Path: dir, Mode: 0o755, Owner: "app"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "set the owner of /var/lib/app")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.collect != nil {
				directory.SetCollectUsers(tc.collect)
			}
			vfs := tc.vfs()
			h := s.hostOf(vfs)
			if tc.prep != nil {
				tc.prep(vfs)
			}

			out, err := directory.MakeStep(context.Background(), h, tc.in)

			tc.validateFunc(vfs, out.Changed, err)
		})
	}
}

func (s *StepsPublicTestSuite) TestRemoveStep() {
	onHost := s.T().TempDir()
	// onMount is a mount reader that puts each path under
	// /var/lib/app/srv/data on a different mount.
	onMount := func(_ avfs.VFS, p string) (uint64, error) {
		if strings.HasPrefix(p, dir+"/srv/data") {
			return 2, nil
		}

		return 1, nil
	}
	tests := []struct {
		name         string
		vfs          func() avfs.VFS
		prep         func(vfs avfs.VFS)
		mountOf      func(avfs.VFS, string) (uint64, error)
		in           directory.RemoveInput
		validateFunc func(vfs avfs.VFS, changed bool, err error)
	}{
		{
			name: "when the directory is on the file system of the host, recursive removes it",
			vfs:  func() avfs.VFS { return osfs.NewWithNoIdm() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(onHost+"/a/b", 0o755))
				s.Require().NoError(vfs.WriteFile(onHost+"/a/b/c.conf", []byte("x"), 0o644))
			},
			in: directory.RemoveInput{Path: onHost + "/a", Recursive: true},
			validateFunc: func(vfs avfs.VFS, changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				_, err = vfs.Lstat(onHost + "/a")
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the tree has a different mount in it, it is refused and nothing is removed",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/a", 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/a/b.conf", []byte("x"), 0o644))
				s.Require().NoError(vfs.MkdirAll(dir+"/srv/data/db", 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/srv/data/db/c.db", []byte("x"), 0o644))
			},
			mountOf: onMount,
			in:      directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(vfs avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrMount)
				s.ErrorContains(err, dir+"/srv/data ")
				_, err = vfs.Lstat(dir + "/a/b.conf")
				s.NoError(err)
				_, err = vfs.Lstat(dir + "/srv/data/db/c.db")
				s.NoError(err)
			},
		},
		{
			name: "when the mount of the directory cannot be read, it is an error",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
			},
			mountOf: func(avfs.VFS, string) (uint64, error) { return 0, errors.New("no statx") },
			in:      directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "read the mount of /var/lib/app: no statx")
			},
		},
		{
			name: "when the mount of a directory in the tree cannot be read, it is an error",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/a", 0o755))
			},
			mountOf: func(_ avfs.VFS, p string) (uint64, error) {
				if p == dir || p == "/var/lib" {
					return 1, nil
				}

				return 0, errors.New("no statx")
			},
			in: directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "read the mount of /var/lib/app/a: no statx")
			},
		},
		{
			name: "when the directory is a mount point, it is refused and nothing is removed",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/a.db", []byte("x"), 0o644))
			},
			mountOf: func(_ avfs.VFS, p string) (uint64, error) {
				if p == dir {
					return 2, nil
				}

				return 1, nil
			},
			in: directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(vfs avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrMount)
				s.ErrorContains(err, dir+" ")
				_, err = vfs.Lstat(dir + "/a.db")
				s.NoError(err)
			},
		},
		{
			name: "when the mount of the parent cannot be read, it is an error",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
			},
			mountOf: func(_ avfs.VFS, p string) (uint64, error) {
				if p == dir {
					return 1, nil
				}

				return 0, errors.New("no statx")
			},
			in: directory.RemoveInput{Path: dir},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "read the mount of /var/lib: no statx")
			},
		},
		{
			name: "when the path is under a tree of the system, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/usr/lib", 0o755))
			},
			in: directory.RemoveInput{Path: "/usr/lib", Recursive: true},
			validateFunc: func(vfs avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrSystem)
				_, err = vfs.Lstat("/usr/lib")
				s.NoError(err)
			},
		},
		{
			name: "when the path is the database of a package manager, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.RemoveInput{Path: "/var/lib/dpkg", Recursive: true},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrSystem)
			},
		},
		{
			name: "when the path is a directory of the system, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.RemoveInput{Path: "/var/lib"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrSystem)
			},
		},
		{
			name: "when the directory holds a tree, recursive removes it",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/a/b", 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/a/b/c.conf", []byte("x"), 0o644))
				s.Require().NoError(vfs.Symlink("/etc/passwd", dir+"/a/link"))
			},
			in: directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(vfs avfs.VFS, changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				_, err = vfs.Lstat(dir)
				s.ErrorIs(err, fs.ErrNotExist)
				_, err = vfs.Lstat("/etc/passwd")
				// The link is removed, not the file that it names.
				s.NoError(err)
			},
		},
		{
			name: "when the directory holds something, it is refused without recursive",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/a.conf", []byte("x"), 0o644))
			},
			in: directory.RemoveInput{Path: dir},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNotEmpty)
			},
		},
		{
			name: "when the path is a file, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/var/lib", 0o755))
				s.Require().NoError(vfs.WriteFile(dir, []byte("x"), 0o644))
			},
			in: directory.RemoveInput{Path: dir},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorIs(err, directory.ErrNotDir)
			},
		},
		{
			name: "when the path is not clean, it is refused",
			vfs:  func() avfs.VFS { return memfs.New() },
			in:   directory.RemoveInput{Path: "/var/lib/"},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "is not an absolute, clean path")
			},
		},
		{
			name: "when a directory in the tree cannot be read, it is an error",
			vfs:  func() avfs.VFS { return failing(avfs.FnReadDir) },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/a", 0o755))
			},
			in: directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "read /var/lib/app")
			},
		},
		{
			name: "when an entry in a directory of the tree cannot be removed, it is an error",
			vfs:  func() avfs.VFS { return failing(avfs.FnRemove) },
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir+"/a", 0o755))
				s.Require().NoError(vfs.WriteFile(dir+"/a/b.conf", []byte("x"), 0o644))
			},
			in: directory.RemoveInput{Path: dir, Recursive: true},
			validateFunc: func(_ avfs.VFS, _ bool, err error) {
				s.ErrorContains(err, "remove /var/lib/app/a/b.conf")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := tc.vfs()
			// The file system of the host gets no accounts: the remove step
			// reads none.
			h := behavior.Host{Platform: behavior.PlatformDebian, FS: vfs}
			if !vfs.HasFeature(avfs.FeatRealFS) {
				h = s.hostOf(vfs)
			}
			if tc.prep != nil {
				tc.prep(vfs)
			}
			if tc.mountOf != nil {
				directory.SetMountOf(tc.mountOf)
			}

			out, err := directory.RemoveStep(context.Background(), h, tc.in)

			tc.validateFunc(vfs, out.Changed, err)
		})
	}
}

func (s *StepsPublicTestSuite) TestStatStep() {
	tests := []struct {
		name         string
		prep         func(vfs avfs.VFS)
		path         string
		validateFunc func(e directory.Entry, err error)
	}{
		{
			name: "when the owner has no account, it shows the ID",
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
				s.Require().NoError(vfs.Chown(dir, 2000, 2000))
			},
			path: dir,
			validateFunc: func(e directory.Entry, err error) {
				s.Require().NoError(err)
				s.Equal(directory.Entry{
					Path: dir, Exists: true, Mode: "0755", Owner: "2000", Group: "2000",
				}, e)
			},
		},
		{
			name: "when the accounts do not read, it is the error",
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
				directory.SetCollectUsers(
					func(context.Context, source.Sources) (*users.Info, error) {
						return nil, errors.New("no passwd")
					},
				)
				s.T().Cleanup(directory.ResetCollectUsers)
			},
			path: dir,
			validateFunc: func(_ directory.Entry, err error) {
				s.ErrorIs(err, directory.ErrNoAccount)
			},
		},
		{
			name: "when the path is a file, it is refused",
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/var/lib", 0o755))
				s.Require().NoError(vfs.WriteFile(dir, []byte("x"), 0o644))
			},
			path: dir,
			validateFunc: func(_ directory.Entry, err error) {
				s.ErrorIs(err, directory.ErrNotDir)
			},
		},
		{
			name: "when the path is not clean, it is refused",
			prep: func(avfs.VFS) {},
			path: "var/lib",
			validateFunc: func(_ directory.Entry, err error) {
				s.ErrorContains(err, "is not an absolute, clean path")
			},
		},
		{
			name: "when only root can read the directory, it gives its mode and owner",
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/root/.ssh", 0o700))
			},
			path: "/root/.ssh",
			validateFunc: func(e directory.Entry, err error) {
				s.Require().NoError(err)
				s.Equal(directory.Entry{
					Path: "/root/.ssh", Exists: true, Mode: "0700", Owner: "root", Group: "root",
				}, e)
			},
		},
		{
			name: "when a path that only root can read is not clean, it is refused",
			prep: func(vfs avfs.VFS) {
				s.Require().NoError(vfs.MkdirAll("/root/.ssh", 0o700))
			},
			path: "/root//.ssh",
			validateFunc: func(e directory.Entry, err error) {
				s.ErrorContains(err, "is not an absolute, clean path")
				s.Zero(e)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := memfs.New()
			h := s.hostOf(vfs)
			tc.prep(vfs)

			e, err := directory.StatStep(
				context.Background(),
				h,
				directory.StatInput{Path: tc.path},
			)

			tc.validateFunc(e, err)
		})
	}
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	directory.ResetCollectUsers()
	directory.ResetMountOf()
}
