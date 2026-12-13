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

package privileged

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/pattern"
)

// ErrNotDeclared is the error of a write that a step does not declare.
var ErrNotDeclared = errors.New("the step does not declare this path with Writes")

// ErrLink is the error of a path with a symbolic link that the guard does
// not follow.
var ErrLink = errors.New("is a symbolic link, which root does not follow")

// ErrRefused is the error of a change that the guard never makes: a
// setuid or sticky bit, a setgid bit on a file that is not a directory, a
// file with more than one link, a file that is not a regular file, a link,
// a temporary file or a tree.
var ErrRefused = errors.New("the guard of the step refuses it")

// writeFlags are the flags of OpenFile that change a file.
const writeFlags = os.O_WRONLY | os.O_RDWR | os.O_CREATE | os.O_TRUNC | os.O_APPEND

// maxRead is the most bytes of a file that a step reads: the most output
// that the broker gives back.
const maxRead = 1 << 20

// specialBits are the setuid, setgid and sticky bits, as fs.FileMode and
// as the bits of chmod(2).
const specialBits = fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky | 0o7000

// guard is the filesystem of a step. It refuses each change to a path that
// no pattern of writes matches, a directory that is not a pattern or a
// parent of one, a setuid, setgid or sticky bit, and a link at each
// component of a path. On the filesystem of the host, each change and each
// read goes through a descriptor that it opens from / one component at a
// time, with O_NOFOLLOW, so a link that the agent made cannot move it to a
// different file. A read opens only a regular file of at most maxRead
// bytes, and a directory to list.
type guard struct {
	avfs.VFS
	writes []string
	// host is true when VFS is the filesystem of the host.
	host bool
}

// Guard is fs, held to the paths of writes. A parent directory of a path
// may be made without a pattern that matches it.
func Guard(
	vfs avfs.VFS,
	writes []string,
) avfs.VFS {
	_, onHost := vfs.(*osfs.OsFS)

	return &guard{VFS: vfs, writes: writes, host: onHost}
}

// tempFile is the suffix that atomicfile gives the temporary file beside
// the path that it writes.
var tempFile = pattern.New(`\.osapi-\d+-\d+-[0-9a-f]{16}$`)

// declared reports whether a pattern of writes matches p, without the
// suffix of a temporary file of atomicfile.
func declared(
	writes []string,
	p string,
) bool {
	p = tempFile.ReplaceAllString(p, "")
	for _, w := range writes {
		// "*" is each path, as behavior.Writes reads it.
		//nolint:errcheck // a bad pattern gives false, so the path is refused
		if ok, _ := path.Match(w, p); ok || w == "*" {
			return true
		}
	}

	return false
}

// declaredDir reports whether a pattern of writes, or a parent directory
// of a pattern, matches the directory p.
func declaredDir(
	writes []string,
	p string,
) bool {
	for _, w := range writes {
		for ; ; w = path.Dir(w) {
			//nolint:errcheck // a bad pattern gives false, so the path is refused
			if ok, _ := path.Match(w, p); ok || w == "*" {
				return true
			}
			if w == "/" || w == "." {
				break
			}
		}
	}

	return false
}

// checkDirs refuses each of dirs that declaredDir does not match.
func (g *guard) checkDirs(
	dirs ...string,
) error {
	for _, d := range dirs {
		if !declaredDir(g.writes, d) {
			return fmt.Errorf("%s: %w", d, ErrNotDeclared)
		}
	}

	return nil
}

// parents is p and each parent directory of p, without / and ".".
func parents(
	p string,
) []string {
	var out []string
	for ; p != "/" && p != "."; p = path.Dir(p) {
		out = append(out, p)
	}

	return out
}

// check refuses each of paths that no pattern of writes matches.
func (g *guard) check(
	paths ...string,
) error {
	for _, p := range paths {
		if !declared(g.writes, p) {
			return fmt.Errorf("%s: %w", p, ErrNotDeclared)
		}
	}

	return nil
}

// checkMode refuses a mode with a setuid, setgid or sticky bit.
func checkMode(
	p string,
	mode fs.FileMode,
) error {
	if mode&specialBits != 0 {
		return fmt.Errorf("%s: the mode %o has a setuid, setgid or sticky bit: %w",
			p, mode, ErrRefused)
	}

	return nil
}

// target refuses a file that a change must not touch: one with a setuid,
// setgid or sticky bit, one with more than one link, and one that is not
// a regular file, or a directory where dirOK. A directory may have the
// setgid bit, which gives each new file in it the group of the directory.
func target(
	p string,
	mode fs.FileMode,
	nlink uint64,
	dirOK bool,
) error {
	switch {
	case mode.IsDir() && dirOK && mode&(fs.ModeSetuid|fs.ModeSticky) != 0:
		return fmt.Errorf("%s has a setuid or sticky bit: %w", p, ErrRefused)
	case mode.IsDir() && dirOK:
		return nil
	case mode&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky) != 0:
		return fmt.Errorf("%s has a setuid, setgid or sticky bit: %w", p, ErrRefused)
	case !mode.IsRegular():
		return fmt.Errorf("%s is not a regular file: %w", p, ErrRefused)
	case nlink > 1:
		return fmt.Errorf("%s has %d links: %w", p, nlink, ErrRefused)
	}

	return nil
}

// split is the components of the absolute, clean path p.
func split(
	p string,
) ([]string, error) {
	if !path.IsAbs(p) || path.Clean(p) != p {
		return nil, fmt.Errorf("%q is not an absolute, clean path: %w", p, ErrRefused)
	}
	if p == "/" {
		return nil, nil
	}

	return strings.Split(p[1:], "/"), nil
}

// nlinkOf is the number of links of info, or 1 when the filesystem does
// not say.
func nlinkOf(
	info fs.FileInfo,
) uint64 {
	if s, ok := info.(interface{ Nlink() uint64 }); ok {
		return s.Nlink()
	}

	return 1
}

// lstatPath refuses a link at each component of p on a filesystem that is
// not the host's, and, with last, checks p itself with target when it is
// there.
func (g *guard) lstatPath(
	p string,
	dirOK bool,
	last bool,
) error {
	comps, err := split(p)
	if err != nil {
		return err
	}
	cur := ""
	for i, c := range comps {
		cur += "/" + c
		info, err := g.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case info.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s %w", cur, ErrLink)
		case i == len(comps)-1 && last:
			return target(cur, info.Mode(), nlinkOf(info), dirOK)
		}
	}

	return nil
}

// OpenFile opens name, a regular file, by a walk with no link. A write is
// checked against writes; a read opens at most maxRead bytes.
func (g *guard) OpenFile(
	name string,
	flag int,
	perm fs.FileMode,
) (avfs.File, error) {
	write := flag&writeFlags != 0
	if write {
		if err := errors.Join(g.check(name), checkMode(name, perm)); err != nil {
			return nil, err
		}
	}
	var f avfs.File
	var err error
	if g.host {
		f, err = openHost(name, flag, perm)
	} else if err = g.lstatPath(name, false, true); err == nil {
		f, err = g.VFS.OpenFile(name, flag&^unix.O_NOFOLLOW, perm)
	}
	if err != nil || write {
		return f, err
	}

	return checkSize(name, f)
}

// SyncDir syncs the entries of the directory dir, as atomicfile does after it
// renames a file into dir. dir must be a declared directory or a parent of
// one. On the host it opens dir by the walk, with no link, as each change
// does, because a read of the guard opens no directory.
func (g *guard) SyncDir(
	dir string,
) error {
	if err := g.checkDirs(dir); err != nil {
		return err
	}
	if g.host {
		return changeHost(dir, os.O_RDONLY, true, unix.Fsync)
	}
	if err := g.lstatPath(dir, true, true); err != nil {
		return err
	}
	d, err := g.VFS.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()

	return d.Sync()
}

// OpenStream opens name to read, as OpenFile does, with no limit on its
// size. A step that returns a digest of a file, not its content, such as
// the sum step of file, reads the file through it.
func (g *guard) OpenStream(
	name string,
) (avfs.File, error) {
	if g.host {
		return openHost(name, os.O_RDONLY, 0)
	}
	if err := g.lstatPath(name, false, true); err != nil {
		return nil, err
	}

	return g.VFS.OpenFile(name, os.O_RDONLY, 0)
}

// checkSize refuses the file f of a read when it has more than maxRead
// bytes, and closes it.
func checkSize(
	name string,
	f avfs.File,
) (avfs.File, error) {
	info, err := f.Stat()
	if err == nil && info.Size() > maxRead {
		err = fmt.Errorf("%s has %d bytes, more than the %d that a step reads: %w",
			name, info.Size(), maxRead, ErrRefused)
	}
	if err != nil {
		_ = f.Close()

		return nil, err
	}

	return f, nil
}

// Open opens name to read, as OpenFile does.
func (g *guard) Open(
	name string,
) (avfs.File, error) {
	return g.OpenFile(name, os.O_RDONLY, 0)
}

// ReadFile reads name, as OpenFile opens it, and at most maxRead bytes of
// it, when it grows after the open.
func (g *guard) ReadFile(
	name string,
) ([]byte, error) {
	f, err := g.Open(name)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRead))
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, err
	}

	return data, nil
}

// ReadDir lists the directory name, which it opens by a walk with no link.
func (g *guard) ReadDir(
	name string,
) ([]fs.DirEntry, error) {
	if g.host {
		return readDirHost(name)
	}
	if err := g.lstatPath(name, true, true); err != nil {
		return nil, err
	}

	return g.VFS.ReadDir(name)
}

// Create creates or truncates name.
func (g *guard) Create(
	name string,
) (avfs.File, error) {
	return g.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
}

// WriteFile writes data to name.
func (g *guard) WriteFile(
	name string,
	data []byte,
	perm fs.FileMode,
) error {
	f, err := g.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)

	return errors.Join(err, f.Close())
}

// change checks name, and makes the change onHost on the descriptor that
// it opens with flags, or delegates it to other.
func (g *guard) change(
	name string,
	flags int,
	dirOK bool,
	onHost func(fd int) error,
	other func() error,
) error {
	if err := g.check(name); err != nil {
		return err
	}
	if g.host {
		return changeHost(name, flags, dirOK, onHost)
	}
	if err := g.lstatPath(name, dirOK, true); err != nil {
		return err
	}

	return other()
}

// ErrSetgidFile is the error of a setgid bit on a file that is not a
// directory.
var ErrSetgidFile = fmt.Errorf("the setgid bit goes only on a directory: %w", ErrRefused)

// Chmod sets the mode of name, which has no setuid or sticky bit. The mode
// of a directory may have the setgid bit.
func (g *guard) Chmod(
	name string,
	mode fs.FileMode,
) error {
	setgid := mode&fs.ModeSetgid != 0
	if err := checkMode(name, mode&^fs.ModeSetgid); err != nil {
		return err
	}

	return g.change(name, os.O_RDONLY, true,
		func(fd int) error {
			if setgid {
				if !isDirFd(fd) {
					return ErrSetgidFile
				}
			}

			return fchmod(fd, mode)
		},
		func() error {
			if setgid {
				if info, err := g.Lstat(name); err != nil || !info.IsDir() {
					return errors.Join(err, fmt.Errorf("%s: %w", name, ErrSetgidFile))
				}
			}

			return g.VFS.Chmod(name, mode)
		})
}

// Chown sets the owner of name, which is never a link.
func (g *guard) Chown(
	name string,
	uid int,
	gid int,
) error {
	return g.change(name, os.O_RDONLY, true,
		func(fd int) error { return fchown(fd, uid, gid) },
		func() error { return g.VFS.Chown(name, uid, gid) })
}

// Lchown is Chown: the guard never changes a link.
func (g *guard) Lchown(
	name string,
	uid int,
	gid int,
) error {
	return g.Chown(name, uid, gid)
}

// Truncate sets the size of name.
func (g *guard) Truncate(
	name string,
	size int64,
) error {
	return g.change(name, os.O_WRONLY, false,
		func(fd int) error { return ftruncate(fd, size) },
		func() error { return g.VFS.Truncate(name, size) })
}

// Chtimes sets the times of name.
func (g *guard) Chtimes(
	name string,
	atime time.Time,
	mtime time.Time,
) error {
	return g.change(name, os.O_RDONLY, true,
		func(fd int) error { return futimes(fd, atime, mtime) },
		func() error { return g.VFS.Chtimes(name, atime, mtime) })
}

// Remove removes name, a file or an empty directory.
func (g *guard) Remove(
	name string,
) error {
	if err := g.check(name); err != nil {
		return err
	}
	if g.host {
		return removeHost(name)
	}
	if err := g.lstatPath(path.Dir(name), true, false); err != nil {
		return err
	}

	return g.VFS.Remove(name)
}

// RemoveAll removes name when it is not a directory. The guard removes no
// tree.
func (g *guard) RemoveAll(
	name string,
) error {
	if err := g.check(name); err != nil {
		return err
	}
	info, err := g.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.IsDir():
		return fmt.Errorf("%s is a directory, and the guard removes no tree: %w",
			name, ErrRefused)
	}

	return g.Remove(name)
}

// Rename moves the regular file oldpath to newpath.
func (g *guard) Rename(
	oldpath string,
	newpath string,
) error {
	if err := g.check(oldpath, newpath); err != nil {
		return err
	}
	if g.host {
		return renameHost(oldpath, newpath)
	}
	err := errors.Join(g.lstatPath(oldpath, false, true),
		g.lstatPath(path.Dir(newpath), true, false))
	if err != nil {
		return err
	}

	return g.VFS.Rename(oldpath, newpath)
}

// Mkdir makes the directory name, which a pattern of writes or a parent
// of one matches.
func (g *guard) Mkdir(
	name string,
	perm fs.FileMode,
) error {
	if err := errors.Join(g.checkDirs(name), checkMode(name, perm)); err != nil {
		return err
	}
	if g.host {
		return mkdirHost(name, perm)
	}
	if err := g.lstatPath(name, true, false); err != nil {
		return err
	}

	return g.VFS.Mkdir(name, perm)
}

// MkdirAll makes the directory name and each parent that is not there.
// Each of them is a pattern of writes or a parent of one.
func (g *guard) MkdirAll(
	name string,
	perm fs.FileMode,
) error {
	if err := errors.Join(g.checkDirs(parents(name)...), checkMode(name, perm)); err != nil {
		return err
	}
	if g.host {
		return mkdirAllHost(name, perm)
	}
	if err := g.lstatPath(name, true, false); err != nil {
		return err
	}

	return g.VFS.MkdirAll(name, perm)
}

// errNoTemp is the error of a temporary file or directory, which a step
// makes beside its path, as atomicfile does.
var errNoTemp = fmt.Errorf("a step makes no temporary file of the system: %w", ErrRefused)

// CreateTemp refuses: a step writes beside its path.
func (g *guard) CreateTemp(
	string,
	string,
) (avfs.File, error) {
	return nil, errNoTemp
}

// MkdirTemp refuses: a step writes beside its path.
func (g *guard) MkdirTemp(
	string,
	string,
) (string, error) {
	return "", errNoTemp
}

// errNoLink is the error of a link, which a step never makes.
var errNoLink = fmt.Errorf("a step makes no link: %w", ErrRefused)

// Symlink refuses: a step makes no link.
func (g *guard) Symlink(
	string,
	string,
) error {
	return errNoLink
}

// Link refuses: a step makes no link.
func (g *guard) Link(
	string,
	string,
) error {
	return errNoLink
}

// Sub refuses: a filesystem of a part of the guard would not be guarded.
func (g *guard) Sub(
	string,
) (avfs.VFS, error) {
	return nil, fmt.Errorf("the guard has no sub filesystem: %w", ErrRefused)
}

// Idm is no identity manager: a step changes no user through the
// filesystem.
func (g *guard) Idm() avfs.IdentityMgr {
	return avfs.NotImplementedIdm
}
