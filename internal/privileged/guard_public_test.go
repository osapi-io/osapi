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
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/privileged"
)

type GuardPublicTestSuite struct {
	suite.Suite
}

func TestGuardPublicTestSuite(t *testing.T) {
	suite.Run(t, new(GuardPublicTestSuite))
}

func (s *GuardPublicTestSuite) TearDownSubTest() {
	privileged.ResetSystemLinks()
	privileged.ResetSysErrs()
}

// errBoom is the error of a system call that a row makes fail.
var errBoom = errors.New("boom")

// The filesystems of a row: a memfs, a directory of the host, or both.
const (
	onMem  = "mem"
	onHost = "host"
)

// writes are the patterns of most rows.
var writes = []string{"/etc/app/*.conf", "/etc/lnk/*.conf", "/etc/app/d*", "/etc/lnk/d*"}

// sysErrs are the system calls of the host that a row makes fail.
type sysErrs struct {
	root     error
	stat     error
	readlink error
	truncate error
}

// systemLink is the answer of the lstat of the system link /sys0, which
// names /etc/app of the row. An empty to is that target.
type systemLink struct {
	uid uint32
	to  string
	err error
}

// env is what a row puts in place before its call.
type env struct {
	// on is onMem or onHost for one filesystem, else both.
	on string
	// writes are the patterns of the guard. Nil is writes.
	writes []string
	sys    sysErrs
	link   *systemLink
	// fail makes each call fn of the memfs fail with errBoom.
	fail avfs.FnVFS
	// prep changes the files of the fixture.
	prep func(base avfs.VFS, at func(string) string)
}

// fixture is the guard of e on kind, its filesystem with the files of
// /etc/app, and at, which gives the path of a row on that filesystem:
//
//	/etc/app/a.conf, other, two.conf and its second link hard, suid.conf
//	with a setuid bit, big.conf with one byte more than MaxRead, a link
//	link.conf to a.conf, the empty directory dir, the directory full with
//	a file, and a link /etc/lnk to /etc/app. On the host, fifo.conf is a
//	FIFO.
func (s *GuardPublicTestSuite) fixture(
	kind string,
	e env,
) (avfs.VFS, avfs.VFS, func(string) string) {
	var base avfs.VFS = memfs.New()
	d := ""
	if kind == onHost {
		base, d = osfs.New(), s.T().TempDir()
	}
	at := func(p string) string {
		if strings.HasPrefix(p, "/etc") {
			return d + p
		}

		return p
	}
	r := s.Require()
	r.NoError(base.MkdirAll(at("/etc/app/dir"), 0o755))
	r.NoError(base.MkdirAll(at("/etc/app/full"), 0o755))
	for name, data := range map[string]string{
		"a.conf": "a", "other": "b", "two.conf": "2", "suid.conf": "s", "big.conf": "",
		"full/x": "x",
	} {
		r.NoError(base.WriteFile(at("/etc/app/"+name), []byte(data), 0o644))
	}
	r.NoError(base.Truncate(at("/etc/app/big.conf"), privileged.MaxRead+1))
	r.NoError(base.Chmod(at("/etc/app/suid.conf"), fs.ModeSetuid|0o755))
	r.NoError(base.Link(at("/etc/app/two.conf"), at("/etc/app/hard")))
	r.NoError(base.Symlink(at("/etc/app/a.conf"), at("/etc/app/link.conf")))
	r.NoError(base.Symlink(at("/etc/app"), at("/etc/lnk")))
	if kind == onHost {
		r.NoError(syscall.Mkfifo(at("/etc/app/fifo.conf"), 0o644))
	}
	if e.prep != nil {
		e.prep(base, at)
	}

	return s.guard(kind, e, base, d, at), base, at
}

// guard is the guard of e on base, after the system calls and links of e
// are in place.
func (s *GuardPublicTestSuite) guard(
	kind string,
	e env,
	base avfs.VFS,
	d string,
	at func(string) string,
) avfs.VFS {
	privileged.SetSysErrs(e.sys.root, e.sys.stat, e.sys.readlink, e.sys.truncate)
	if e.link != nil {
		resolved, err := filepath.EvalSymlinks(d + "/etc/app")
		s.Require().NoError(err)
		target := strings.TrimPrefix(resolved, "/")
		to := e.link.to
		if to == "" {
			to = target
		}
		privileged.SetSystemLinks(
			[]privileged.SystemLink{privileged.NewSystemLink("/sys0", target)},
			func(string) (uint32, string, error) { return e.link.uid, to, e.link.err },
		)
	}
	vfs := base
	if e.fail != 0 && kind == onMem {
		failing := failfs.New(base)
		s.Require().NoError(failing.SetFailFunc(
			func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
				if fn == e.fail {
					return errBoom
				}

				return nil
			}))
		vfs = failing
	}
	w := e.writes
	if w == nil {
		w = writes
	}
	patterns := make([]string, 0, len(w))
	for _, p := range w {
		patterns = append(patterns, at(p))
	}

	return privileged.Guard(vfs, patterns)
}

// each runs fn for each filesystem of e, as a subtest of its own.
func (s *GuardPublicTestSuite) each(
	name string,
	e env,
	fn func(g avfs.VFS, base avfs.VFS, at func(string) string),
) {
	s.Run(name, func() {
		for _, kind := range []string{onMem, onHost} {
			if e.on != "" && e.on != kind {
				continue
			}
			s.Run(kind, func() {
				g, base, at := s.fixture(kind, e)
				fn(g, base, at)
			})
		}
	})
}

// done checks err against wantErr or wantAnyErr, and reports whether the
// call succeeded, so that the row checks its result.
func (s *GuardPublicTestSuite) done(
	err error,
	wantErr error,
	wantAnyErr bool,
) bool {
	switch {
	case wantErr != nil:
		s.ErrorIs(err, wantErr)
	case wantAnyErr:
		s.Error(err)
	default:
		s.Require().NoError(err)

		return true
	}

	return false
}

// content is the content of p on base.
func (s *GuardPublicTestSuite) content(
	base avfs.VFS,
	p string,
) string {
	data, err := base.ReadFile(p)
	s.Require().NoError(err)

	return string(data)
}

func (s *GuardPublicTestSuite) TestOpenFile() {
	tests := []struct {
		name         string
		env          env
		path         string
		flag         int
		perm         fs.FileMode
		wantErr      error
		wantAnyErr   bool
		validateFunc func(f avfs.File)
	}{
		{
			name: "when it reads a regular file",
			path: "/etc/app/a.conf",
			flag: os.O_RDONLY,
			validateFunc: func(f avfs.File) {
				buf := make([]byte, 1)
				_, err := f.Read(buf)
				s.NoError(err)
				s.Equal("a", string(buf))
			},
		},
		{
			name: "when it reads with O_NOFOLLOW",
			path: "/etc/app/a.conf",
			flag: os.O_RDONLY | syscall.O_NOFOLLOW,
		},
		{
			name: "when a path that no pattern matches is read",
			path: "/etc/app/other",
			flag: os.O_RDONLY,
		},
		{
			name:    "when it reads a link",
			path:    "/etc/app/link.conf",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when it reads through a link in a parent",
			path:    "/etc/lnk/a.conf",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when it reads a directory",
			path:    "/etc/app/dir",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it reads a FIFO",
			env:     env{on: onHost},
			path:    "/etc/app/fifo.conf",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it reads a file with two links",
			path:    "/etc/app/two.conf",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it reads a file larger than MaxRead",
			path:    "/etc/app/big.conf",
			flag:    os.O_RDONLY,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the stat of the open file fails",
			env:     env{on: onMem, fail: avfs.FnFileStat},
			path:    "/etc/app/a.conf",
			flag:    os.O_RDONLY,
			wantErr: errBoom,
		},
		{
			name:    "when it reads a file that is not there",
			path:    "/etc/app/none.conf",
			flag:    os.O_RDONLY,
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when it writes a path that no pattern matches",
			path:    "/etc/app/other",
			flag:    os.O_WRONLY,
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when it writes with a setuid bit",
			path:    "/etc/app/s.conf",
			flag:    os.O_WRONLY | os.O_CREATE,
			perm:    0o4755,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it writes a link",
			path:    "/etc/app/link.conf",
			flag:    os.O_WRONLY,
			wantErr: privileged.ErrLink,
		},
		{
			name:       "when it writes in a parent that is a file",
			path:       "/etc/app/a.conf/x.conf",
			flag:       os.O_WRONLY | os.O_CREATE,
			perm:       0o644,
			wantAnyErr: true,
		},
		{
			name:       "when it writes a directory",
			path:       "/etc/app/dir",
			flag:       os.O_WRONLY,
			wantAnyErr: true,
		},
		{
			name:    "when the parent is not there",
			env:     env{writes: []string{"*"}},
			path:    "/etc/app/none/x.conf",
			flag:    os.O_WRONLY | os.O_CREATE,
			perm:    0o644,
			wantErr: fs.ErrNotExist,
		},
		{
			name: "when it makes a declared file",
			path: "/etc/app/b.conf",
			flag: os.O_WRONLY | os.O_CREATE,
			perm: 0o644,
		},
		{
			name: "when it makes the temporary file of atomicfile",
			path: "/etc/app/b.conf.osapi-1-2",
			flag: os.O_WRONLY | os.O_CREATE,
			perm: 0o644,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			f, err := g.OpenFile(at(tc.path), tc.flag, tc.perm)
			if !s.done(err, tc.wantErr, tc.wantAnyErr) {
				return
			}
			if tc.validateFunc != nil {
				tc.validateFunc(f)
			}
			s.NoError(f.Close())
		})
	}
}

func (s *GuardPublicTestSuite) TestCreate() {
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name: "when it creates a declared file",
			path: "/etc/app/c.conf",
		},
		{
			name:    "when no pattern matches",
			path:    "/etc/app/c",
			wantErr: privileged.ErrNotDeclared,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			f, err := g.Create(at(tc.path))
			if s.done(err, tc.wantErr, false) {
				s.NoError(f.Close())
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestWriteFile() {
	tests := []struct {
		name         string
		env          env
		path         string
		perm         fs.FileMode
		wantErr      error
		wantAnyErr   bool
		validateFunc func(base avfs.VFS, at func(string) string)
	}{
		{
			name: "when it writes a declared file",
			path: "/etc/app/a.conf",
			perm: 0o640,
			validateFunc: func(base avfs.VFS, at func(string) string) {
				s.Equal("data", s.content(base, at("/etc/app/a.conf")))
			},
		},
		{
			name:    "when the file has two links",
			path:    "/etc/app/two.conf",
			perm:    0o644,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the mode has a sticky bit",
			path:    "/etc/app/s.conf",
			perm:    fs.ModeSticky | 0o644,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it writes a link",
			path:    "/etc/app/link.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when a parent is a link",
			path:    "/etc/lnk/x.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the path is relative",
			path:    "etc/app/r.conf",
			perm:    0o644,
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when the path is relative and each path is declared",
			env:     env{writes: []string{"*"}},
			path:    "a",
			perm:    0o644,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the path is not clean",
			env:     env{writes: []string{"*"}},
			path:    "/etc/app/x/../r.conf",
			perm:    0o644,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the path is /",
			env:     env{on: onHost, writes: []string{"*"}},
			path:    "/",
			perm:    0o644,
			wantErr: privileged.ErrRefused,
		},
		{
			name: "when * declares each path",
			env:  env{writes: []string{"*"}},
			path: "/etc/app/anything",
			perm: 0o644,
		},
		{
			name:    "when the open of / fails",
			env:     env{on: onHost, sys: sysErrs{root: errBoom}},
			path:    "/etc/app/a.conf",
			perm:    0o644,
			wantErr: errBoom,
		},
		{
			name:    "when the stat of the file fails",
			env:     env{on: onHost, sys: sysErrs{stat: errBoom}},
			path:    "/etc/app/a.conf",
			perm:    0o644,
			wantErr: errBoom,
		},
		{
			name:    "when a link comes before the stat of the file",
			env:     env{on: onHost, sys: sysErrs{stat: errBoom}},
			path:    "/etc/lnk/a.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the truncate fails",
			env:     env{on: onHost, sys: sysErrs{truncate: errBoom}},
			path:    "/etc/app/a.conf",
			perm:    0o644,
			wantErr: errBoom,
		},
		{
			name:    "when the lstat of a component fails",
			env:     env{on: onMem, fail: avfs.FnLstat},
			path:    "/etc/app/a.conf",
			perm:    0o644,
			wantErr: errBoom,
		},
		{
			name: "when root owns the system link to its target",
			env:  env{on: onHost, writes: []string{"*"}, link: &systemLink{}},
			path: "/sys0/x.conf",
			perm: 0o644,
			validateFunc: func(base avfs.VFS, at func(string) string) {
				s.Equal("data", s.content(base, at("/etc/app/x.conf")))
			},
		},
		{
			name:    "when another user owns the system link",
			env:     env{on: onHost, writes: []string{"*"}, link: &systemLink{uid: 501}},
			path:    "/sys0/x.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
		{
			name: "when the system link names another target",
			env: env{
				on:     onHost,
				writes: []string{"*"},
				link:   &systemLink{to: "private/x"},
			},
			path:    "/sys0/x.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
		{
			name: "when the system link is not there",
			env: env{
				on:     onHost,
				writes: []string{"*"},
				link:   &systemLink{err: fs.ErrNotExist},
			},
			path:    "/sys0/x.conf",
			perm:    0o644,
			wantErr: privileged.ErrLink,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			err := g.WriteFile(at(tc.path), []byte("data"), tc.perm)
			if s.done(err, tc.wantErr, tc.wantAnyErr) && tc.validateFunc != nil {
				tc.validateFunc(base, at)
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestOpen() {
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name: "when it opens a regular file",
			path: "/etc/app/a.conf",
		},
		{
			name:    "when it opens a link",
			path:    "/etc/app/link.conf",
			wantErr: privileged.ErrLink,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			f, err := g.Open(at(tc.path))
			if s.done(err, tc.wantErr, false) {
				s.NoError(f.Close())
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestReadFile() {
	tests := []struct {
		name    string
		env     env
		path    string
		want    string
		wantErr error
	}{
		{
			name: "when it reads a regular file",
			path: "/etc/app/a.conf",
			want: "a",
		},
		{
			name:    "when it reads a link",
			path:    "/etc/app/link.conf",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when it reads a directory",
			path:    "/etc/app/dir",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it reads a FIFO",
			env:     env{on: onHost},
			path:    "/etc/app/fifo.conf",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it reads a file larger than MaxRead",
			path:    "/etc/app/big.conf",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the path does not start with a system link",
			env:     env{on: onHost, link: &systemLink{}},
			path:    "/usr/osapi-guard-none",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when the read fails",
			env:     env{on: onMem, fail: avfs.FnFileRead},
			path:    "/etc/app/a.conf",
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			got, err := g.ReadFile(at(tc.path))
			if s.done(err, tc.wantErr, false) {
				s.Equal(tc.want, string(got))
			}
		})
	}
}

// TestOpenStream: a stream opens a regular file of each size, and refuses a
// link and a directory as a read does.
func (s *GuardPublicTestSuite) TestOpenStream() {
	tests := []struct {
		name     string
		env      env
		path     string
		wantSize int64
		wantErr  error
	}{
		{
			name:     "when it opens a file larger than MaxRead",
			path:     "/etc/app/big.conf",
			wantSize: privileged.MaxRead + 1,
		},
		{
			name:    "when it opens a link",
			path:    "/etc/app/link.conf",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the path is not there",
			path:    "/etc/app/none.conf",
			wantErr: fs.ErrNotExist,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			f, err := g.(interface {
				OpenStream(name string) (avfs.File, error)
			}).OpenStream(at(tc.path))
			if s.done(err, tc.wantErr, false) {
				info, err := f.Stat()
				s.Require().NoError(err)
				s.Equal(tc.wantSize, info.Size())
				s.NoError(f.Close())
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestReadDir() {
	tests := []struct {
		name       string
		env        env
		path       string
		want       []string
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it lists a directory",
			path: "/etc/app/full",
			want: []string{"x"},
		},
		{
			name: "when it lists a directory by name",
			env: env{prep: func(base avfs.VFS, at func(string) string) {
				s.Require().NoError(base.WriteFile(at("/etc/app/full/a"), nil, 0o644))
			}},
			path: "/etc/app/full",
			want: []string{"a", "x"},
		},
		{
			name:    "when a parent is a link",
			path:    "/etc/lnk/full",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when it is not there",
			path:    "/etc/app/none",
			wantErr: fs.ErrNotExist,
		},
		{
			name:       "when it is a file",
			path:       "/etc/app/a.conf",
			wantAnyErr: true,
		},
		{
			name:       "when it is a FIFO",
			env:        env{on: onHost},
			path:       "/etc/app/fifo.conf",
			wantAnyErr: true,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			entries, err := g.ReadDir(at(tc.path))
			if !s.done(err, tc.wantErr, tc.wantAnyErr) {
				return
			}
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			s.Equal(tc.want, names)
		})
	}
}

func (s *GuardPublicTestSuite) TestChmod() {
	tests := []struct {
		name     string
		env      env
		path     string
		mode     fs.FileMode
		wantErr  error
		wantMode fs.FileMode
	}{
		{
			name:     "when it sets the mode of a declared file",
			path:     "/etc/app/a.conf",
			mode:     0o600,
			wantMode: 0o600,
		},
		{
			name:     "when it sets the mode of a directory",
			path:     "/etc/app/dir",
			mode:     0o700,
			wantMode: 0o700,
		},
		{
			name:    "when the mode has a setgid bit",
			path:    "/etc/app/a.conf",
			mode:    fs.ModeSetgid | 0o755,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when no pattern matches",
			path:    "/etc/app/other",
			mode:    0o600,
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when it is a link",
			path:    "/etc/app/link.conf",
			mode:    0o600,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the file has a setuid bit",
			path:    "/etc/app/suid.conf",
			mode:    0o600,
			wantErr: privileged.ErrRefused,
		},
		{
			name: "when the directory has a setgid bit",
			env: env{prep: func(base avfs.VFS, at func(string) string) {
				s.Require().NoError(base.Chmod(at("/etc/app/dir"), fs.ModeSetgid|0o755))
			}},
			path:    "/etc/app/dir",
			mode:    0o755,
			wantErr: privileged.ErrRefused,
		},
		{
			name: "when the directory has a sticky bit",
			env: env{prep: func(base avfs.VFS, at func(string) string) {
				s.Require().NoError(base.Chmod(at("/etc/app/dir"), fs.ModeSticky|0o755))
			}},
			path:    "/etc/app/dir",
			mode:    0o755,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it is not there",
			path:    "/etc/app/none.conf",
			mode:    0o600,
			wantErr: fs.ErrNotExist,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if !s.done(g.Chmod(at(tc.path), tc.mode), tc.wantErr, false) {
				return
			}
			info, err := base.Stat(at(tc.path))
			s.Require().NoError(err)
			s.Equal(tc.wantMode, info.Mode().Perm())
		})
	}
}

// ids are the owner and the group that a row of kind may set: its own.
func ids(
	g avfs.VFS,
) (int, int) {
	if _, ok := g.(interface{ Idm() avfs.IdentityMgr }); ok && os.Getuid() != 0 {
		return os.Getuid(), os.Getgid()
	}

	return 0, 0
}

func (s *GuardPublicTestSuite) TestChown() {
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name: "when it sets the owner of a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name:    "when the file has a setuid bit",
			path:    "/etc/app/suid.conf",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when it is not there",
			path:    "/etc/app/none.conf",
			wantErr: fs.ErrNotExist,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			uid, gid := ids(g)
			s.done(g.Chown(at(tc.path), uid, gid), tc.wantErr, false)
		})
	}
}

func (s *GuardPublicTestSuite) TestLchown() {
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name: "when it sets the owner of a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name:    "when it is a link",
			path:    "/etc/app/link.conf",
			wantErr: privileged.ErrLink,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, _ avfs.VFS, at func(string) string) {
			uid, gid := ids(g)
			s.done(g.Lchown(at(tc.path), uid, gid), tc.wantErr, false)
		})
	}
}

func (s *GuardPublicTestSuite) TestTruncate() {
	tests := []struct {
		name       string
		path       string
		size       int64
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it sets the size of a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name:       "when the size is negative",
			path:       "/etc/app/a.conf",
			size:       -1,
			wantAnyErr: true,
		},
		{
			name:       "when it is a directory",
			path:       "/etc/app/dir",
			wantAnyErr: true,
		},
		{
			name:    "when no pattern matches",
			path:    "/etc/app/other",
			wantErr: privileged.ErrNotDeclared,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if s.done(g.Truncate(at(tc.path), tc.size), tc.wantErr, tc.wantAnyErr) {
				s.Empty(s.content(base, at(tc.path)))
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestChtimes() {
	when := time.Unix(1700000000, 0)
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name: "when it sets the times of a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name:    "when it is a link",
			path:    "/etc/app/link.conf",
			wantErr: privileged.ErrLink,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, env{}, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if !s.done(g.Chtimes(at(tc.path), when, when), tc.wantErr, false) {
				return
			}
			info, err := base.Stat(at(tc.path))
			s.Require().NoError(err)
			s.True(info.ModTime().Equal(when))
		})
	}
}

func (s *GuardPublicTestSuite) TestRemove() {
	tests := []struct {
		name       string
		env        env
		path       string
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it removes a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name: "when it removes an empty directory",
			path: "/etc/app/dir",
		},
		{
			name: "when it removes a link itself",
			path: "/etc/app/link.conf",
		},
		{
			name:       "when the directory has files",
			env:        env{writes: []string{"*"}},
			path:       "/etc/app/full",
			wantAnyErr: true,
		},
		{
			name:    "when no pattern matches",
			path:    "/etc/app/other",
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when a parent is a link",
			path:    "/etc/lnk/a.conf",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when it is not there",
			path:    "/etc/app/none.conf",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when the parent is not there",
			env:     env{writes: []string{"*"}},
			path:    "/etc/app/no/b.conf",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when the parent is /",
			env:     env{writes: []string{"*"}},
			path:    "/osapi-guard-test-none",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when it is /",
			env:     env{on: onHost, writes: []string{"*"}},
			path:    "/",
			wantErr: privileged.ErrRefused,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if s.done(g.Remove(at(tc.path)), tc.wantErr, tc.wantAnyErr) {
				_, err := base.Lstat(at(tc.path))
				s.ErrorIs(err, fs.ErrNotExist)
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestRemoveAll() {
	tests := []struct {
		name       string
		env        env
		path       string
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it removes a declared file",
			path: "/etc/app/a.conf",
		},
		{
			name: "when it is not there",
			path: "/etc/app/none.conf",
		},
		{
			name:    "when it is a directory",
			path:    "/etc/app/dir",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when no pattern matches",
			path:    "/etc/app/other",
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:       "when a parent is a file",
			path:       "/etc/app/a.conf/x.conf",
			wantAnyErr: true,
		},
		{
			name:    "when the lstat fails",
			env:     env{on: onMem, fail: avfs.FnLstat},
			path:    "/etc/app/a.conf",
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if s.done(g.RemoveAll(at(tc.path)), tc.wantErr, tc.wantAnyErr) {
				_, err := base.Lstat(at(tc.path))
				s.ErrorIs(err, fs.ErrNotExist)
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestRename() {
	tests := []struct {
		name       string
		env        env
		from       string
		to         string
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it moves a declared file",
			from: "/etc/app/a.conf",
			to:   "/etc/app/d.conf",
		},
		{
			name:    "when the source has no pattern",
			from:    "/etc/app/other",
			to:      "/etc/app/c.conf",
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when the target has no pattern",
			from:    "/etc/app/a.conf",
			to:      "/elsewhere",
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when the source is a link",
			from:    "/etc/app/link.conf",
			to:      "/etc/app/d.conf",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the parent of the target is a link",
			from:    "/etc/app/a.conf",
			to:      "/etc/lnk/d.conf",
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the source has two links",
			from:    "/etc/app/two.conf",
			to:      "/etc/app/d.conf",
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when the source is not there",
			from:    "/etc/app/none.conf",
			to:      "/etc/app/d.conf",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when the parent of the target is not there",
			env:     env{on: onHost, writes: []string{"*"}},
			from:    "/etc/app/a.conf",
			to:      "/etc/app/no/x.conf",
			wantErr: fs.ErrNotExist,
		},
		{
			name:       "when the target is a directory with files",
			env:        env{writes: []string{"*"}},
			from:       "/etc/app/a.conf",
			to:         "/etc/app/full",
			wantAnyErr: true,
		},
		{
			name:    "when the source is /",
			env:     env{on: onHost, writes: []string{"*"}},
			from:    "/",
			to:      "/x",
			wantErr: privileged.ErrRefused,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if s.done(g.Rename(at(tc.from), at(tc.to)), tc.wantErr, tc.wantAnyErr) {
				s.Equal("a", s.content(base, at(tc.to)))
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestMkdir() {
	tests := []struct {
		name       string
		env        env
		path       string
		perm       fs.FileMode
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when a pattern matches the directory",
			path: "/etc/app/dnew",
			perm: 0o755,
		},
		{
			name: "when it is the parent of a pattern",
			env:  env{writes: []string{"/etc/app/new/*.conf"}},
			path: "/etc/app/new",
			perm: 0o755,
		},
		{
			name:    "when no pattern or parent of one matches",
			path:    "/etc/app/new",
			perm:    0o755,
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:       "when it is there",
			path:       "/etc/app/dir",
			perm:       0o755,
			wantAnyErr: true,
		},
		{
			name:    "when the mode has a setgid bit",
			path:    "/etc/app/dnew",
			perm:    0o2755,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when a parent is a link",
			path:    "/etc/lnk/dnew",
			perm:    0o755,
			wantErr: privileged.ErrLink,
		},
		{
			name:    "when the parent is not there",
			env:     env{writes: []string{"*"}},
			path:    "/etc/app/no/e",
			perm:    0o755,
			wantErr: fs.ErrNotExist,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if s.done(g.Mkdir(at(tc.path), tc.perm), tc.wantErr, tc.wantAnyErr) {
				info, err := base.Stat(at(tc.path))
				s.Require().NoError(err)
				s.True(info.IsDir())
			}
		})
	}
}

func (s *GuardPublicTestSuite) TestMkdirAll() {
	tests := []struct {
		name       string
		env        env
		path       string
		perm       fs.FileMode
		wantErr    error
		wantAnyErr bool
	}{
		{
			name: "when it makes a directory and its parents",
			env:  env{writes: []string{"/etc/app/m/n/*.conf"}},
			path: "/etc/app/m/n",
			perm: 0o755,
		},
		{
			name: "when it is there",
			path: "/etc/app/dir",
			perm: 0o755,
		},
		{
			name:    "when a directory under a pattern's parent is not declared",
			env:     env{writes: []string{"/etc/app/m/*.conf"}},
			path:    "/etc/app/m/n",
			perm:    0o755,
			wantErr: privileged.ErrNotDeclared,
		},
		{
			name:    "when the mode has a sticky bit",
			path:    "/etc/app/deep",
			perm:    0o1755,
			wantErr: privileged.ErrRefused,
		},
		{
			name:    "when a parent is a link",
			path:    "/etc/lnk/deep",
			perm:    0o755,
			wantErr: privileged.ErrLink,
		},
		{
			name:       "when a parent is a file",
			env:        env{writes: []string{"*"}},
			path:       "/etc/app/a.conf/x",
			perm:       0o755,
			wantAnyErr: true,
		},
		{
			name:    "when the path is relative",
			env:     env{writes: []string{"*"}},
			path:    "m",
			perm:    0o755,
			wantErr: privileged.ErrRefused,
		},
		{
			name: "when it cannot write the parent",
			env: env{
				on:     onHost,
				writes: []string{"*"},
				prep: func(base avfs.VFS, at func(string) string) {
					if os.Getuid() == 0 {
						s.T().Skip("root writes each directory")
					}
					s.Require().NoError(base.Mkdir(at("/etc/app/ro"), 0o500))
				},
			},
			path:       "/etc/app/ro/x",
			perm:       0o755,
			wantAnyErr: true,
		},
		{
			name: "when the path is the system link itself",
			env:  env{on: onHost, writes: []string{"*"}, link: &systemLink{}},
			path: "/sys0",
			perm: 0o755,
		},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, base avfs.VFS, at func(string) string) {
			if !s.done(g.MkdirAll(at(tc.path), tc.perm), tc.wantErr, tc.wantAnyErr) ||
				tc.env.link != nil {
				return
			}
			info, err := base.Stat(at(tc.path))
			s.Require().NoError(err)
			s.True(info.IsDir())
		})
	}
}

func (s *GuardPublicTestSuite) TestCreateTemp() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			_, err := g.CreateTemp("/tmp", "x")
			s.ErrorIs(err, privileged.ErrRefused)
		})
	}
}

func (s *GuardPublicTestSuite) TestMkdirTemp() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			_, err := g.MkdirTemp("/tmp", "x")
			s.ErrorIs(err, privileged.ErrRefused)
		})
	}
}

func (s *GuardPublicTestSuite) TestSymlink() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			s.ErrorIs(g.Symlink("/a", "/b"), privileged.ErrRefused)
		})
	}
}

func (s *GuardPublicTestSuite) TestLink() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			s.ErrorIs(g.Link("/a", "/b"), privileged.ErrRefused)
		})
	}
}

func (s *GuardPublicTestSuite) TestSub() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			_, err := g.Sub("/etc")
			s.ErrorIs(err, privileged.ErrRefused)
		})
	}
}

func (s *GuardPublicTestSuite) TestIdm() {
	tests := []struct {
		name string
		env  env
	}{
		{name: "when the filesystem is a memfs", env: env{on: onMem}},
		{name: "when the filesystem is the host's", env: env{on: onHost}},
	}

	for _, tc := range tests {
		s.each(tc.name, tc.env, func(g avfs.VFS, _ avfs.VFS, _ func(string) string) {
			s.Equal(avfs.NotImplementedIdm, g.Idm())
		})
	}
}

// fakeInfo is a FileInfo with no count of links.
type fakeInfo struct{ fs.FileInfo }

func (s *GuardPublicTestSuite) TestNlinkOf() {
	tests := []struct {
		name string
		info fs.FileInfo
		want uint64
	}{
		{
			name: "when the filesystem does not say",
			info: fakeInfo{},
			want: 1,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, privileged.NlinkOf(tc.info))
		})
	}
}

func (s *GuardPublicTestSuite) TestLinksFor() {
	tests := []struct {
		name string
		goos string
		want int
	}{
		{name: "when it is macOS", goos: "darwin", want: 3},
		{name: "when it is Linux", goos: "linux", want: 0},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Len(privileged.LinksFor(tc.goos), tc.want)
		})
	}
}

func (s *GuardPublicTestSuite) TestLstatLink() {
	tests := []struct {
		name     string
		path     string
		readlink error
		wantUID  bool
		wantTo   string
		wantErr  error
	}{
		{
			name:    "when it is not there",
			path:    "none",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "when it is a file",
			path:    "f",
			wantUID: true,
		},
		{
			name:    "when it is a link",
			path:    "l",
			wantUID: true,
			wantTo:  "f",
		},
		{
			name:     "when the readlink fails",
			path:     "l",
			readlink: errBoom,
			wantErr:  errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			s.Require().NoError(os.WriteFile(dir+"/f", nil, 0o644))
			s.Require().NoError(os.Symlink("f", dir+"/l"))
			privileged.SetSysErrs(nil, nil, tc.readlink, nil)

			uid, to, err := privileged.LstatLink(dir + "/" + tc.path)
			if !s.done(err, tc.wantErr, false) {
				return
			}
			s.Equal(uint32(os.Getuid()), uid)
			s.Equal(tc.wantTo, to)
		})
	}
}
