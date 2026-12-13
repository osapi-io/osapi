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

package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// SumInput is the input of the sum step: the path of a file, and the
// SHA-256 to match its content with.
type SumInput struct {
	Path string `json:"path"`
	// Match is the SHA-256, in hex, that the content should have, or empty.
	// A path of behavior.RootOnlyReads needs it.
	Match string `json:"match"`
}

// SumResult is the output of the sum step. It has no content of the file:
// only whether it is there, whether it is a directory, its checksum, its
// mode and its owner.
type SumResult struct {
	// Exists is false when the host has no such file.
	Exists bool `json:"exists"`
	// Dir is true when the path is a directory.
	Dir bool `json:"dir"`
	// SHA256 is the SHA-256 of the content, in hex, for a file that is
	// not at a path of behavior.RootOnlyReads.
	SHA256 string `json:"sha256,omitempty"`
	// Matches is true when the content has the SHA-256 of Match.
	Matches bool `json:"matches"`
	// Mode is the permissions of a file, in octal, such as 0600.
	Mode string `json:"mode,omitempty"`
	// UID and GID own a file.
	UID int `json:"uid"`
	GID int `json:"gid"`
}

// sumPattern is an absolute path, as the write step of managedfile takes it.
const sumPattern = "/[A-Za-z0-9@%+=:,._/-]{0,1000}"

// matchPattern is a SHA-256 in hex, or none.
const matchPattern = "([0-9a-f]{64})?"

// ErrRootOnly is the error of the sum step for a path that only root can
// read, with no SHA-256 to match.
var ErrRootOnly = errors.New(
	"only root can read the path: the step gives only whether it matches a SHA-256",
)

// sumStep is the read step of file. A deployed file can be one that only
// root reads, so get compares it with its record as root.
func sumStep() behavior.Option {
	return behavior.Privileged("sum", SumStep).
		Describe("Read whether a file is there, the SHA-256 of its content, its mode and its owner").
		Arg("path", sumPattern).
		Arg("match", matchPattern).
		Needs("CAP_DAC_READ_SEARCH").
		Read()
}

// SumStep reads whether the file at in.Path is there, its checksum, its mode
// and its owner, as root.
func SumStep(
	_ context.Context,
	h host.Host,
	in SumInput,
) (SumResult, error) {
	return sum(h, in.Path, in.Match)
}

// writes are the paths that file writes, as path.Match patterns. The sum
// step reads only these paths, as the write step writes only these.
var writes = []string{"*"}

// sum is what SumStep reads, from the filesystem of h: only a clean path that
// writes holds, with no link in it, and a directory or a regular file. Of a path of
// behavior.RootOnlyReads, it gives only whether the content matches match,
// and never the SHA-256, so the hash of such a file does not leave root.
func sum(
	h host.Host,
	path string,
	match string,
) (SumResult, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return SumResult{}, fmt.Errorf("%q is not an absolute, clean path", path)
	}
	// With no link in a directory of the path, the path is the file that
	// the step reads, so RootOnly checks the file itself.
	if err := noLink(h.FS, filepath.Dir(path)); err != nil {
		return SumResult{}, err
	}
	rootOnly := behavior.RootOnly(path)
	if rootOnly && match == "" {
		return SumResult{}, fmt.Errorf("%s: %w", path, ErrRootOnly)
	}
	if !inWrites(path) {
		return SumResult{}, fmt.Errorf("%s: not a path that file writes", path)
	}
	info, err := h.FS.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return SumResult{}, nil
	}
	if err != nil {
		return SumResult{}, err
	}
	if info.IsDir() {
		return SumResult{Exists: true, Dir: true}, nil
	}
	if !info.Mode().IsRegular() {
		return SumResult{}, fmt.Errorf("%s: not a regular file", path)
	}
	digest, err := hashFile(h.FS, path)
	if err != nil {
		return SumResult{}, err
	}

	st := h.FS.ToSysStat(info)
	out := SumResult{
		Exists:  true,
		Matches: match != "" && digest == match,
		Mode:    fmt.Sprintf("%04o", info.Mode().Perm()),
		UID:     st.Uid(),
		GID:     st.Gid(),
	}
	if !rootOnly {
		out.SHA256 = digest
	}

	return out, nil
}

// ErrLink is the error of the sum step for a path with a link in it.
var ErrLink = errors.New("a link: the step reads no path through a link")

// noLink refuses dir when it, or a directory above it, is a link. A part
// that is not there, or that the step cannot stat, is no link: the read of
// the file under it then finds nothing or fails.
func noLink(
	vfs avfs.VFS,
	dir string,
) error {
	for p := dir; p != "/"; p = filepath.Dir(p) {
		if info, err := vfs.Lstat(p); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s: %w", p, ErrLink)
		}
	}

	return nil
}

// streamer is the filesystem of a root step, which opens a file to read
// with no limit on its size. The step returns only the digest.
type streamer interface {
	OpenStream(name string) (avfs.File, error)
}

// hashFile is the SHA-256 of the file at path, in hex. It streams the file,
// so a file of each size has a digest.
func hashFile(
	vfs avfs.VFS,
	path string,
) (string, error) {
	var f avfs.File
	var err error
	if s, ok := vfs.(streamer); ok {
		f, err = s.OpenStream(path)
	} else {
		f, err = vfs.Open(path)
	}
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

// read is what the sum step reads of path, with the SHA-256 to match:
// through the root broker when the host has one, else as the agent.
func (l *linux) read(
	ctx context.Context,
	path string,
	match string,
) (SumResult, error) {
	if l.h.Escalator == nil {
		return sum(l.h, path, match)
	}

	return host.Escalate[SumResult](ctx, l.h, Behavior.Name, "sum",
		SumInput{Path: path, Match: match})
}

// inWrites reports whether path matches a pattern of writes.
func inWrites(
	path string,
) bool {
	for _, p := range writes {
		if p == "*" {
			return true
		}
		//nolint:errcheck // a bad pattern matches nothing
		if ok, _ := filepath.Match(p, path); ok {
			return true
		}
	}

	return false
}
