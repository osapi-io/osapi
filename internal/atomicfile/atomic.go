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

// Package atomicfile holds filesystem operations shared by providers that write
// files a running system depends on.
package atomicfile

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/avfs/avfs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tmpCounter distinguishes two temporary files written by the same process at
// the same instant. Together with the process ID it makes the name unique
// without needing the filesystem to generate one.
var tmpCounter atomic.Uint64

// Write writes content to path so that a reader never sees a partial
// file: the content goes to a temporary file beside the target, is given the
// requested mode, and is then renamed over it. A rename within one directory is
// atomic, so the target is either the old file or the new one, never half of
// either.
//
// The temporary file sits in the target's own directory because a rename across
// filesystems is not atomic, and /tmp is frequently its own filesystem. It is
// removed on every failure path, so a failed write leaves nothing behind.
//
// The mode is set on the temporary file rather than on the target, so the content
// is never briefly readable by someone the mode excludes. It is set twice, at
// creation and again explicitly, because the mode passed to open is masked by
// the process umask and chmod is not.
//
// Inside a trace, the write is a span, file.write, with the path, the mode and
// the size; the content stays out of it. A caller writes only a file whose
// content differs, so the span is a change. A write outside a trace, such as
// the keys at startup, makes no span.
func Write(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	content []byte,
	mode fs.FileMode,
) error {
	return traced(ctx, "file.write", false, func() error {
		return write(vfs, path, bytesOf(content), mode, nil)
	},
		attribute.String("file.path", path),
		attribute.String("file.mode", fmt.Sprintf("%04o", mode.Perm())),
		attribute.Int("file.size", len(content)),
	)
}

// Replace writes content over path, a regular file that is there, as Write
// does. The new file keeps the mode, the owner, the group and the SELinux
// label of the file that it replaces. A rename puts a new inode at path, and
// the kernel gives a new inode the default label of its directory, which can
// differ from the label that the old file had. Thus Replace copies the label
// to the temporary file before the rename. A file with no label, or a host
// with no SELinux, gives no label to copy.
//
// The owner change needs CAP_CHOWN when the owner is not the user that runs
// it. A change of the label needs no capability: SELinux decides it.
func Replace(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	content []byte,
) error {
	info, err := vfs.Lstat(path)
	if err != nil {
		return fmt.Errorf("stat %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", path)
	}
	label, err := readLabel(vfs, path)
	if err != nil {
		return err
	}
	sys := vfs.ToSysStat(info)
	mode := info.Mode().Perm()

	return traced(ctx, "file.write", false, func() error {
		return write(vfs, path, bytesOf(content), mode, func(tmp avfs.File) error {
			if err := tmp.Chown(sys.Uid(), sys.Gid()); err != nil {
				return fmt.Errorf("set owner: %w", err)
			}

			return setLabel(tmp, label)
		})
	},
		attribute.String("file.path", path),
		attribute.String("file.mode", fmt.Sprintf("%04o", mode)),
		attribute.Int("file.size", len(content)),
	)
}

// readLabelOf reads the SELinux label of an open file, labelOf of the
// platform.
var readLabelOf = labelOf

// readLabel is the SELinux label of path, or nil when it has none.
func readLabel(
	vfs avfs.VFS,
	path string,
) ([]byte, error) {
	f, err := vfs.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	label, err := readLabelOf(f)
	if err != nil {
		return nil, fmt.Errorf("read the label of %q: %w", path, err)
	}

	return label, nil
}

// Remove removes path. Inside a trace, it is a span, file.remove, with the
// path. A path that is not there is not an error of the span: the caller
// decides what it means.
func Remove(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
) error {
	return traced(ctx, "file.remove", true, func() error {
		return vfs.Remove(path)
	}, attribute.String("file.path", path))
}

// Chmod sets the mode of path. Inside a trace, it is a span, file.chmod,
// with the path and the mode.
func Chmod(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	mode fs.FileMode,
) error {
	return traced(ctx, "file.chmod", false, func() error {
		return vfs.Chmod(path, mode)
	},
		attribute.String("file.path", path),
		attribute.String("file.mode", fmt.Sprintf("%04o", mode.Perm())),
	)
}

// Chown sets the owner and the group of path. Inside a trace, it is a span,
// file.chown, with the path and the IDs.
func Chown(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	uid int,
	gid int,
) error {
	return traced(ctx, "file.chown", false, func() error {
		return vfs.Chown(path, uid, gid)
	},
		attribute.String("file.path", path),
		attribute.Int("file.uid", uid),
		attribute.Int("file.gid", gid),
	)
}

// traced runs op as the span name, with attrs, when ctx is inside a trace,
// and without a span when it is not. With missingOK, a path that is not there
// does not mark the span as failed.
func traced(
	ctx context.Context,
	name string,
	missingOK bool,
	op func() error,
	attrs ...attribute.KeyValue,
) error {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return op()
	}

	_, span := otel.Tracer("osapi-atomicfile").Start(ctx, name, trace.WithAttributes(attrs...))
	defer span.End()

	err := op()
	if err != nil && (!missingOK || !errors.Is(err, fs.ErrNotExist)) {
		span.SetStatus(codes.Error, err.Error())
	}

	return err
}

// Stream writes to path what fill writes, as Write does. fill gets the
// temporary file, and an error of fill removes it, so path keeps the file
// that it had. A copy that checks what it writes, such as the copy of a
// staged file, returns its error from fill. Inside a trace, it is the span
// file.write, with the path, the mode and size, the length that the caller
// gives.
func Stream(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	size int64,
	mode fs.FileMode,
	fill func(w io.Writer) error,
) error {
	return traced(ctx, "file.write", false, func() error {
		return write(vfs, path, fill, mode, nil)
	},
		attribute.String("file.path", path),
		attribute.String("file.mode", fmt.Sprintf("%04o", mode.Perm())),
		attribute.Int64("file.size", size),
	)
}

// bytesOf is a fill of write that writes content.
func bytesOf(
	content []byte,
) func(w io.Writer) error {
	return func(w io.Writer) error {
		_, err := w.Write(content)

		return err
	}
}

// write is Write without the span: fill writes the content to the
// temporary file.
func write(
	vfs avfs.VFS,
	path string,
	fill func(w io.Writer) error,
	mode fs.FileMode,
	prepare func(tmp avfs.File) error,
) error {
	var suffix [8]byte
	_, _ = rand.Read(suffix[:])
	tmpPath := fmt.Sprintf(
		"%s.osapi-%d-%d-%x",
		path,
		os.Getpid(),
		tmpCounter.Add(1),
		suffix,
	)

	// O_EXCL makes a new file, and does not follow a link that a different
	// user put at the name in a directory that it can write, such as the
	// directory of the NATS certificate. The random part of the name keeps
	// such a user from guessing it.
	tmp, err := vfs.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return fmt.Errorf("create temp file %q: %w", tmpPath, err)
	}

	cleanup := func() {
		_ = tmp.Close()
		_ = vfs.Remove(tmpPath)
	}

	if err := fill(tmp); err != nil {
		cleanup()

		return fmt.Errorf("write temp file %q: %w", tmpPath, err)
	}

	// The mode goes on the open file, not on the name, which a different
	// user could replace with a link.
	if err := tmp.Chmod(mode); err != nil {
		cleanup()

		return fmt.Errorf("set mode on %q: %w", tmpPath, err)
	}

	// The owner and the label go on the open file too, before the rename,
	// so the file at path never has others.
	if prepare != nil {
		if err := prepare(tmp); err != nil {
			cleanup()

			return fmt.Errorf("prepare %q: %w", tmpPath, err)
		}
	}

	// Sync before the rename, so that the name never points at data that a
	// power loss can still lose.
	if err := tmp.Sync(); err != nil {
		cleanup()

		return fmt.Errorf("sync temp file %q: %w", tmpPath, err)
	}

	if err := tmp.Close(); err != nil {
		_ = vfs.Remove(tmpPath)

		return fmt.Errorf("close temp file %q: %w", tmpPath, err)
	}

	if err := vfs.Rename(tmpPath, path); err != nil {
		_ = vfs.Remove(tmpPath)

		return fmt.Errorf("rename %q to %q: %w", tmpPath, path, err)
	}

	// Sync the directory, so that the rename itself survives a power loss.
	return syncDir(vfs, filepath.Dir(path))
}

// DirSyncer is a filesystem that syncs a directory itself, such as the guard
// of a privileged step, which opens no directory to read.
type DirSyncer interface {
	SyncDir(dir string) error
}

// syncDir syncs the entries of a directory to the disk.
func syncDir(
	vfs avfs.VFS,
	dir string,
) error {
	if s, ok := vfs.(DirSyncer); ok {
		if err := s.SyncDir(dir); err != nil {
			return fmt.Errorf("sync directory %q: %w", dir, err)
		}

		return nil
	}

	d, err := vfs.Open(dir)
	if err != nil {
		return fmt.Errorf("sync directory %q: %w", dir, err)
	}

	if err := d.Sync(); err != nil {
		_ = d.Close()

		return fmt.Errorf("sync directory %q: %w", dir, err)
	}

	return d.Close()
}
