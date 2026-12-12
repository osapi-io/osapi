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

// Command testshape checks the shape of the tests of the repository, which
// the Test file conventions of CONTRIBUTING.md give: one test method for
// each function, its cases in a table, one suite in a file, a test function
// that only runs its suite, and no custom assertion message. just
// test-shape-check runs it from the root of the repository.
package main

import (
	_ "embed"
	"io"
	"os"
)

// knownList is the list of the breaks that the repository had when each
// rule came: osapi-io/osapi#2021 removes the custom messages,
// osapi-io/osapi#2022 the second test methods, and osapi-io/osapi#1941 the
// methods with no table. Each fix changes the list, because an entry that
// no longer matches fails the check.
//
//go:embed known.txt
var knownList string

// exit ends the process, and out is where the findings go. A test
// replaces them.
var (
	exit           = os.Exit
	out  io.Writer = os.Stdout
)

func main() {
	exit(run(".", knownList, out))
}
