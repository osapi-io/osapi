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

// Command hiddendefault fails on a default that the code holds and the config
// does not: a constant or a variable named default or fallback, and an if that
// puts a constant in place of a zero number. Such a value is not in --help,
// in osapi config list or in the docs, and nobody can change it without a new
// build. The value goes in the owner of its config key, as ADR 0048 of specs
// has it. just hidden-default-check runs it from the root of the repository.
package main

import (
	"io"
	"os"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
)

// exit ends the process, out is where the findings go, and hostFS is what
// the files are read from. A test replaces them.
var (
	exit             = os.Exit
	out    io.Writer = os.Stdout
	hostFS avfs.VFS  = osfs.NewWithNoIdm()
)

func main() {
	exit(run(hostFS, ".", out))
}
