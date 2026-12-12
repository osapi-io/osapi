// Copyright (c) 2026 John Dewey
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

// Command prose fails on an em dash, and on the word must in capital
// letters, in the prose of the repository: the comments of a Go file, and a
// Markdown page out of its fenced code blocks. It also fails an em dash in the
// source of the UI. Code style in CONTRIBUTING.md gives the rule. It reads the
// paths from stdin, one on each line; just prose-check gives it the files that
// git tracks.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
)

// exit ends the process, in is where the paths come from, out is where the
// findings go, and hostFS is what the files are read from. A test replaces
// them.
var (
	exit             = os.Exit
	in     io.Reader = os.Stdin
	out    io.Writer = os.Stderr
	hostFS avfs.VFS  = osfs.NewWithNoIdm()
)

func main() {
	exit(run(hostFS, in, out))
}

// run checks the files that r names, one on each line, and writes each
// finding to w. It returns 0 when it finds nothing, 1 when it finds a line,
// and 2 when it cannot read the paths or a file.
func run(
	vfs avfs.VFS,
	r io.Reader,
	w io.Writer,
) int {
	var paths []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if p := strings.TrimSpace(sc.Text()); p != "" {
			paths = append(paths, p)
		}
	}
	if err := sc.Err(); err != nil {
		_, _ = fmt.Fprintln(w, "read the paths:", err)

		return 2
	}
	found, err := check(vfs, paths)
	if err != nil {
		_, _ = fmt.Fprintln(w, err)

		return 2
	}
	for _, f := range found {
		_, _ = fmt.Fprintln(w, f)
	}
	if len(found) > 0 {
		_, _ = fmt.Fprintln(w, "write the sentence with no em dash and no MUST")

		return 1
	}

	return 0
}
