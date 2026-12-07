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
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/avfs/avfs"
)

// ErrUnsafeEnabled is the error of an enabled list that a user other than
// root could have written.
var ErrUnsafeEnabled = errors.New("only root may own and write the enabled list")

// ErrNotLinux is the error of the broker on a host that is not Linux: the
// broker runs on Linux only.
var ErrNotLinux = errors.New("the root broker runs on Linux only")

// stat is os.Lstat; a test replaces it to give the owner of a file.
var stat = os.Lstat

// ReadEnabled reads the names of the enabled behaviors from path. It
// refuses a file, or a directory of it, that root does not own or that a
// group or others may write, and a file that is not a regular file. A file
// that does not exist enables nothing.
func ReadEnabled(
	path string,
) ([]string, error) {
	for _, p := range []string{filepath.Dir(path), path} {
		fi, err := stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := safe(p, fi); err != nil {
			return nil, err
		}
	}
	data, err := avfs.ReadFile(hostFS, path)
	if err != nil {
		return nil, err
	}

	return ParseEnabled(data), nil
}

// ParseEnabled are the names of an enabled list: each line that is not
// empty and is not a comment.
func ParseEnabled(
	data []byte,
) []string {
	var names []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		names = append(names, line)
	}

	return names
}

// safe reports a file or a directory that only root may change.
func safe(
	p string,
	fi fs.FileInfo,
) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok || st.Uid != 0:
		return fmt.Errorf("%s: %w: root does not own it", p, ErrUnsafeEnabled)
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("%s: %w: a group or others may write it", p, ErrUnsafeEnabled)
	case !fi.IsDir() && !fi.Mode().IsRegular():
		return fmt.Errorf("%s: %w: it is not a regular file", p, ErrUnsafeEnabled)
	}

	return nil
}

// FormatEnabled is the enabled list of names: a comment, then each name
// once, sorted, one on each line.
func FormatEnabled(
	names []string,
) []byte {
	names = slices.Clone(names)
	slices.Sort(names)
	names = slices.Compact(names)
	var sb strings.Builder
	sb.WriteString("# The behaviors that the root broker of osapi runs calls and steps\n")
	sb.WriteString("# for. Change it with osapi agent privileged enable and disable.\n")
	for _, n := range names {
		sb.WriteString(n + "\n")
	}

	return []byte(sb.String())
}
