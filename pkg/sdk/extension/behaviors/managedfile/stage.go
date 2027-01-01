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

package managedfile

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/avfs/avfs"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

// ErrStaging is the error of a file that the agent cannot stage: it is
// larger than max_size, the staging directory has max_staged files, or
// the disk does not have free_disk after it.
var ErrStaging = errors.New("the agent cannot stage the file")

// Spool is the content of a write as its caller makes it. It holds the
// first MaxContent bytes in memory, and a longer content in a staged file
// in the staging directory, which the copy step copies as root. It counts
// and hashes each byte. The caller writes the content, closes the spool,
// and removes the staged file with Remove when the write ends.
type Spool struct {
	vfs  avfs.VFS
	size int64
	now  func() time.Time
	buf  bytes.Buffer
	sum  hash.Hash
	n    int64
	f    avfs.File
	name string
	path string
}

// NewSpool is a spool that stages on vfs, the filesystem of the agent.
// size is the length of the content when the caller knows it, or 0, for
// the check of the free disk.
func NewSpool(
	vfs avfs.VFS,
	size int64,
	now func() time.Time,
) *Spool {
	return &Spool{vfs: vfs, size: size, now: now, sum: sha256.New()}
}

// Write adds p to the content. It stages the content when it becomes
// longer than MaxContent, and fails past max_size.
func (s *Spool) Write(
	p []byte,
) (int, error) {
	cfg := settings()
	if s.n+int64(len(p)) > cfg.MaxSize {
		return 0, fmt.Errorf(
			"%w: the file is larger than %d bytes, max_size",
			ErrStaging,
			cfg.MaxSize,
		)
	}
	if s.f == nil && s.n+int64(len(p)) > MaxContent {
		if err := s.stage(cfg); err != nil {
			return 0, err
		}
	}
	var err error
	if s.f != nil {
		_, err = s.f.Write(p)
	} else {
		_, err = s.buf.Write(p)
	}
	if err != nil {
		return 0, fmt.Errorf("stage the file: %w", err)
	}
	s.sum.Write(p)
	s.n += int64(len(p))

	return len(p), nil
}

// stage makes the staged file, with a random name of 32 hex characters,
// and moves the content in memory to it. It first removes the stale
// files, and refuses a file when the directory has max_staged files or
// the disk would keep less than free_disk.
func (s *Spool) stage(
	cfg Settings,
) error {
	if err := s.vfs.MkdirAll(cfg.Staging, 0o700); err != nil {
		return fmt.Errorf("make the staging directory: %w", err)
	}
	staged, err := sweep(s.vfs, cfg, s.now())
	if err != nil {
		return err
	}
	if staged >= cfg.MaxStaged {
		return fmt.Errorf("%w: the staging directory has %d files, max_staged", ErrStaging, staged)
	}
	if err := keepsFree(s.vfs, cfg.Staging, max(s.size, MaxContent), cfg.FreeDisk); err != nil {
		return err
	}
	var id [16]byte
	// Since Go 1.24, rand.Read stops the process instead of an error.
	_, _ = rand.Read(id[:])
	name := hex.EncodeToString(id[:])
	path := filepath.Join(cfg.Staging, name)
	f, err := s.vfs.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("make the staged file: %w", err)
	}
	s.f, s.name, s.path = f, name, path
	if _, err := f.Write(s.buf.Bytes()); err != nil {
		return fmt.Errorf("stage the file: %w", err)
	}
	s.buf = bytes.Buffer{}

	return nil
}

// Close closes the staged file, after a sync, so that the copy step reads
// each byte.
func (s *Spool) Close() error {
	if s.f == nil {
		return nil
	}
	if err := errors.Join(s.f.Sync(), s.f.Close()); err != nil {
		return fmt.Errorf("close the staged file: %w", err)
	}

	return nil
}

// Remove removes the staged file, when the spool has one.
func (s *Spool) Remove(
	ctx context.Context,
) error {
	if s.path == "" {
		return nil
	}
	// Close closed it already when the write got that far.
	_ = s.f.Close()

	return atomicfile.Remove(ctx, s.vfs, s.path)
}

// Content is the content in memory, or empty when the spool staged it.
func (s *Spool) Content() string {
	return s.buf.String()
}

// Staged is the name of the staged file, or empty.
func (s *Spool) Staged() string {
	return s.name
}

// Size is the length of the content.
func (s *Spool) Size() int64 {
	return s.n
}

// SHA256 is the SHA-256 of the content, in hex.
func (s *Spool) SHA256() string {
	return hex.EncodeToString(s.sum.Sum(nil))
}

// Sweep removes each staged file that is older than stale_after, as the
// agent does when it starts.
func Sweep(
	vfs avfs.VFS,
	now time.Time,
) error {
	_, err := sweep(vfs, settings(), now)

	return err
}

// sweep removes each staged file of the staging directory of cfg that is
// older than its stale_after, and returns how many staged files stay. A
// directory that is not there has no file. It keeps each other entry: an
// admin names the directory, so it can hold files that are not staged.
func sweep(
	vfs avfs.VFS,
	cfg Settings,
	now time.Time,
) (int, error) {
	entries, err := vfs.ReadDir(cfg.Staging)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the staging directory: %w", err)
	}
	stale, err := time.ParseDuration(cfg.StaleAfter)
	if err != nil {
		return 0, fmt.Errorf("the stale_after of the staged files: %w", err)
	}
	staged := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !stagedName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < stale {
			staged++

			continue
		}
		if err := vfs.Remove(filepath.Join(cfg.Staging, e.Name())); err != nil {
			return 0, fmt.Errorf("remove a stale staged file: %w", err)
		}
	}

	return staged, nil
}

// keepsFree refuses a write of size bytes to the filesystem of dir on vfs
// when it would keep less than free bytes free.
func keepsFree(
	vfs avfs.VFS,
	dir string,
	size int64,
	free int64,
) error {
	avail, err := freeSpace(vfs, dir)
	if err != nil {
		return fmt.Errorf("read the free disk of %s: %w", dir, err)
	}
	if need := uint64(size) + uint64(free); avail < need {
		return fmt.Errorf("%w: %s has %d bytes free, and %d bytes need %d more free, free_disk",
			ErrStaging, dir, avail, size, free)
	}

	return nil
}

// freeSpace is the free disk of the filesystem of path that a user who is
// not root can write, as statfs(2) gives it. An emulated file system has no
// limit. A test replaces it.
var freeSpace = func(
	vfs avfs.VFS,
	path string,
) (uint64, error) {
	if !vfs.HasFeature(avfs.FeatRealFS) {
		return math.MaxUint64, nil
	}
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}

	// The block size is signed on Linux and unsigned on macOS.
	bsize := max(st.Bsize, 0)

	return st.Bavail * uint64(bsize), nil
}
