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

package rescue

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// readNoFollow reads the file name of the snapshot on the file system of the
// host, which the agent owns, so that no link in it can send root elsewhere.
// It opens the pending root, then the directory of the job, then each
// component below it, each relative to the descriptor of the one before and
// with O_NOFOLLOW, so a link that the agent swaps in after a step is refused,
// and a directory that the agent swaps out is not the one that root reads.
// Each directory is owned by root or by the owner of the pending root, which
// is the agent. The file is checked on its open descriptor.
func (s *Store) readNoFollow(
	name string,
) ([]byte, error) {
	rel := strings.TrimPrefix(name, s.dir+string(filepath.Separator))
	parts := strings.Split(rel, string(filepath.Separator))

	s.step("")
	fd, err := unix.Open(s.dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", s.dir, err)
	}
	var st unix.Stat_t
	// A stat that fails leaves the owner as root, so only root-owned entries
	// pass the owner check below: it fails closed.
	//nolint:errcheck // see above
	_ = unix.Fstat(fd, &st)
	rootUID := st.Uid

	for i, part := range parts {
		s.step(part)
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		} else {
			// The open of a FIFO that nobody writes to waits for a writer, and
			// the agent could plant one. With O_NONBLOCK it opens at once, and
			// the check of the file type below refuses it.
			flags |= unix.O_NONBLOCK
		}
		next, err := unix.Openat(fd, part, flags, 0)
		//nolint:errcheck // a close of a directory that was only opened has nothing to tell
		_ = unix.Close(fd)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", name, err)
		}
		fd = next
		if err := unix.Fstat(fd, &st); err != nil || !s.trustedOwner(st.Uid, rootUID) {
			//nolint:errcheck // best effort: the refusal of the owner is returned
			_ = unix.Close(fd)

			return nil, fmt.Errorf("refuse %s: owned by user %d", name, st.Uid)
		}
	}

	f := os.NewFile(uintptr(fd), name)
	//nolint:errcheck // a close of a file that was only read has nothing to tell
	defer func() { _ = f.Close() }()
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size > maxFile {
		return nil, fmt.Errorf("refuse %s: not a regular file of a size that a snapshot has", name)
	}

	return io.ReadAll(io.LimitReader(f, maxFile))
}

// ownerOK is whether root may read what the user uid owns in a pending root
// that rootUID owns: the agent that owns the root, or root.
func ownerOK(
	uid uint32,
	rootUID uint32,
) bool {
	return uid == 0 || uid == rootUID
}

// trustedOwner is the owner check of a store.
func (s *Store) trustedOwner(
	uid uint32,
	rootUID uint32,
) bool {
	if s.owner != nil {
		return s.owner(uid, rootUID)
	}

	return ownerOK(uid, rootUID)
}

// step tells the hook of a test which component the walk opens next.
func (s *Store) step(
	part string,
) {
	if s.onStep != nil {
		s.onStep(part)
	}
}
