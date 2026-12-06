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

//go:build linux || darwin

package privileged

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"golang.org/x/sys/unix"
)

// dirFlags open a directory of a walk: never through a link, and never
// blocking on a FIFO that is in its place.
const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_NONBLOCK |
	unix.O_CLOEXEC

// fileFlags are added to each open of a file at the end of a walk.
const fileFlags = unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC

// The system calls that a test makes fail: the others fail on a real
// path that a test makes.
var (
	openRoot    = func() (int, error) { return unix.Open("/", dirFlags, 0) }
	fstat       = unix.Fstat
	readlinkat  = unix.Readlinkat
	ftruncateFd = unix.Ftruncate
)

// systemLink is a link of the system that a walk resolves from a table,
// and never by following it: the path of the link, and its target as the
// link holds it.
type systemLink struct {
	link   string
	target string
}

// linksFor are the system links of goos. macOS keeps /etc, /var and /tmp
// as links to private/; Linux has none that a write names.
func linksFor(
	goos string,
) []systemLink {
	if goos != "darwin" {
		return nil
	}

	return []systemLink{
		{link: "/etc", target: "private/etc"},
		{link: "/var", target: "private/var"},
		{link: "/tmp", target: "private/tmp"},
	}
}

// systemLinks are the system links of this host.
var systemLinks = linksFor(runtime.GOOS)

// lstatLink is the owner of p and, when p is a link, its target. A target
// of "" is a file that is not a link.
var lstatLink = func(
	p string,
) (uint32, string, error) {
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		return 0, "", err
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFLNK {
		return st.Uid, "", nil
	}
	buf := make([]byte, unix.PathMax)
	n, err := readlinkat(unix.AT_FDCWD, p, buf)
	if err != nil {
		return 0, "", err
	}

	return st.Uid, string(buf[:n]), nil
}

// resolve is p with a first component that is a system link replaced by
// the link's target, after a check that root owns the link and that it
// still names the target of the table. Each other path is p as it is.
func resolve(
	p string,
	comps []string,
) ([]string, error) {
	if len(comps) == 0 {
		return comps, nil
	}
	for _, l := range systemLinks {
		if "/"+comps[0] != l.link {
			continue
		}
		uid, to, err := lstatLink(l.link)
		if err != nil || uid != 0 || to != l.target {
			return nil, fmt.Errorf("%s: the system link %s is not root's link to %s: %w",
				p, l.link, l.target, ErrLink)
		}

		return append(strings.Split(l.target, "/"), comps[1:]...), nil
	}

	return comps, nil
}

// dirAt opens the directory p by a walk from /, one component at a time
// with O_NOFOLLOW. It follows no link: a system link of the table is
// resolved before the walk. With create, it makes each directory that is
// not there, with perm.
func dirAt(
	p string,
	create bool,
	perm fs.FileMode,
) (int, error) {
	comps, err := split(p)
	if err != nil {
		return -1, err
	}
	comps, err = resolve(p, comps)
	if err != nil {
		return -1, err
	}
	fd, err := openRoot()
	if err != nil {
		return -1, err
	}
	cur := "/"
	for _, c := range comps {
		next, err := unix.Openat(fd, c, dirFlags, 0)
		if errors.Is(err, unix.ENOENT) && create {
			err = unix.Mkdirat(fd, c, uint32(perm.Perm()))
			if err == nil || errors.Is(err, unix.EEXIST) {
				next, err = unix.Openat(fd, c, dirFlags, 0)
			}
		}
		if err != nil {
			err = linkErr(fd, c, err)
			_ = unix.Close(fd)

			return -1, &fs.PathError{Op: "open", Path: path.Join(cur, c), Err: err}
		}
		_ = unix.Close(fd)
		fd, cur = next, path.Join(cur, c)
	}

	return fd, nil
}

// linkErr is ErrLink when name in the directory dirfd is a link, and
// openErr, the error of the open of name, for anything else.
func linkErr(
	dirfd int,
	name string,
	openErr error,
) error {
	var st unix.Stat_t
	if unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil &&
		uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
		return ErrLink
	}

	return openErr
}

// parentAt opens the directory of p by the walk of dirAt, and gives the
// last component of p.
func parentAt(
	p string,
) (int, string, error) {
	if _, err := split(p); err != nil || p == "/" {
		return -1, "", errors.Join(err,
			fmt.Errorf("/ has no parent: %w", ErrRefused))
	}
	fd, err := dirAt(path.Dir(p), false, 0)

	return fd, path.Base(p), err
}

// openAt opens p, at the end of the walk, with flags and O_NOFOLLOW, and
// checks it with target. It never truncates a file before the check.
func openAt(
	p string,
	flags int,
	perm fs.FileMode,
	dirOK bool,
) (int, error) {
	dirfd, name, err := parentAt(p)
	if err != nil {
		return -1, err
	}
	fd, err := unix.Openat(dirfd, name, (flags&^unix.O_TRUNC)|fileFlags, uint32(perm.Perm()))
	_ = unix.Close(dirfd)
	if errors.Is(err, unix.ELOOP) {
		err = ErrLink
	}
	if err != nil {
		return -1, &fs.PathError{Op: "open", Path: p, Err: err}
	}
	if err := checkFd(p, fd, dirOK); err != nil {
		_ = unix.Close(fd)

		return -1, err
	}
	if flags&unix.O_TRUNC != 0 {
		if err := ftruncateFd(fd, 0); err != nil {
			_ = unix.Close(fd)

			return -1, &fs.PathError{Op: "truncate", Path: p, Err: err}
		}
	}

	return fd, nil
}

// checkFd checks the file of fd with target.
func checkFd(
	p string,
	fd int,
	dirOK bool,
) error {
	var st unix.Stat_t
	if err := fstat(fd, &st); err != nil {
		return &fs.PathError{Op: "stat", Path: p, Err: err}
	}

	return target(
		p,
		modeOf(uint32(st.Mode)),
		uint64(st.Nlink),
		dirOK,
	) //nolint:unconvert // its type differs by platform
}

// modeOf is the fs.FileMode of the mode of stat(2).
func modeOf(
	m uint32,
) fs.FileMode {
	mode := fs.FileMode(m & 0o777)
	switch m & unix.S_IFMT {
	case unix.S_IFDIR:
		mode |= fs.ModeDir
	case unix.S_IFREG:
	default:
		mode |= fs.ModeIrregular
	}
	if m&unix.S_ISUID != 0 {
		mode |= fs.ModeSetuid
	}
	if m&unix.S_ISGID != 0 {
		mode |= fs.ModeSetgid
	}
	if m&unix.S_ISVTX != 0 {
		mode |= fs.ModeSticky
	}

	return mode
}

// openHost opens p, a regular file, on the host by the walk.
func openHost(
	p string,
	flag int,
	perm fs.FileMode,
) (avfs.File, error) {
	fd, err := openAt(p, flag, perm, false)
	if err != nil {
		return nil, err
	}
	// A regular file does not block; the file of Go is a plain one.
	_ = unix.SetNonblock(fd, false)

	return os.NewFile(uintptr(fd), p), nil
}

// changeHost opens p by the walk with flags, checks it, and makes the change fn on
// its descriptor.
func changeHost(
	p string,
	flags int,
	dirOK bool,
	fn func(fd int) error,
) error {
	fd, err := openAt(p, flags, 0, dirOK)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := fn(fd); err != nil {
		return &fs.PathError{Op: "change", Path: p, Err: err}
	}

	return nil
}

// fchmod sets the permission bits of fd.
func fchmod(
	fd int,
	mode fs.FileMode,
) error {
	return unix.Fchmod(fd, uint32(mode.Perm()))
}

// fchown sets the owner of fd.
func fchown(
	fd int,
	uid int,
	gid int,
) error {
	return unix.Fchown(fd, uid, gid)
}

// ftruncate sets the size of fd.
func ftruncate(
	fd int,
	size int64,
) error {
	return ftruncateFd(fd, size)
}

// futimes sets the times of fd.
func futimes(
	fd int,
	atime time.Time,
	mtime time.Time,
) error {
	return unix.Futimes(fd, []unix.Timeval{
		unix.NsecToTimeval(atime.UnixNano()),
		unix.NsecToTimeval(mtime.UnixNano()),
	})
}

// removeHost removes p, a file, a link or an empty directory, in the
// directory that the walk opens.
func removeHost(
	p string,
) error {
	dirfd, name, err := parentAt(p)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirfd) }()
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &fs.PathError{Op: "remove", Path: p, Err: err}
	}
	flags := 0
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR {
		flags = unix.AT_REMOVEDIR
	}
	if err := unix.Unlinkat(dirfd, name, flags); err != nil {
		return &fs.PathError{Op: "remove", Path: p, Err: err}
	}

	return nil
}

// renameHost moves the regular file oldpath to newpath, in the
// directories that the walk opens.
func renameHost(
	oldpath string,
	newpath string,
) error {
	oldfd, oldname, err := parentAt(oldpath)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(oldfd) }()
	var st unix.Stat_t
	if err := unix.Fstatat(oldfd, oldname, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &fs.PathError{Op: "rename", Path: oldpath, Err: err}
	}
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
		return fmt.Errorf("%s %w", oldpath, ErrLink)
	}
	if err := target(
		oldpath,
		modeOf(uint32(st.Mode)),
		uint64(st.Nlink),
		false,
	); err != nil { //nolint:unconvert // its type differs by platform
		return err
	}
	newfd, newname, err := parentAt(newpath)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(newfd) }()
	if err := unix.Renameat(oldfd, oldname, newfd, newname); err != nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
	}

	return nil
}

// mkdirHost makes the directory p in the directory that the walk opens.
func mkdirHost(
	p string,
	perm fs.FileMode,
) error {
	dirfd, name, err := parentAt(p)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirfd) }()
	if err := unix.Mkdirat(dirfd, name, uint32(perm.Perm())); err != nil {
		return &fs.PathError{Op: "mkdir", Path: p, Err: err}
	}

	return nil
}

// mkdirAllHost makes p and each parent that is not there, by the walk.
func mkdirAllHost(
	p string,
	perm fs.FileMode,
) error {
	fd, err := dirAt(p, true, perm)
	if err != nil {
		return err
	}

	return unix.Close(fd)
}

// readDirHost lists the directory p, which the walk opens, by name.
func readDirHost(
	p string,
) ([]fs.DirEntry, error) {
	fd, err := dirAt(p, false, 0)
	if err != nil {
		return nil, err
	}
	_ = unix.SetNonblock(fd, false)
	f := os.NewFile(uintptr(fd), p)
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(-1)
	slices.SortFunc(
		entries,
		func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) },
	)

	return entries, err
}
