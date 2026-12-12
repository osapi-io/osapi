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

package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"path"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/pattern"
)

// emDash is the character that the rule forbids. The escape keeps it out
// of this file.
const emDash = "\u2014"

// must is the word must in capital letters, as a word: not MUSTARD.
var must = pattern.New(`\bMUST\b`)

// finding is a line of prose that breaks the rule.
type finding struct {
	path string
	line int
	text string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d: %s", f.path, f.line, f.text)
}

// check reads each file of paths and returns each line of prose that has an
// em dash or the word must in capital letters. The prose of a Go file is its
// comments. The prose of a page, each other file, is its text out of the
// fenced code blocks. The rule for the source of the UI, a .ts or a .tsx
// file, names only the em dash, in a comment and in the text that a person
// reads. Code has no em dash, so each line of the file is read for it.
func check(
	vfs avfs.VFS,
	paths []string,
) ([]finding, error) {
	var out []finding
	for _, p := range paths {
		src, err := avfs.ReadFile(vfs, p)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		switch path.Ext(p) {
		case ".go":
			out = append(out, comments(p, src)...)
		case ".ts", ".tsx":
			out = append(out, lines(p, src)...)
		default:
			out = append(out, page(p, src)...)
		}
	}

	return out, nil
}

// bad tells whether line has an em dash or the word must in capital letters.
func bad(
	line string,
) bool {
	return strings.Contains(line, emDash) || must.MatchString(line)
}

// lines returns each line of src that has an em dash.
func lines(
	name string,
	src []byte,
) []finding {
	var out []finding
	for i, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, emDash) {
			out = append(out, finding{path: name, line: i + 1, text: strings.TrimSpace(line)})
		}
	}

	return out
}

// comments returns each line of a comment of the Go source src, // or /* */,
// that is bad. A string is not a comment, so a URL in a string is not read.
// A source that does not compile still gives its comments.
func comments(
	name string,
	src []byte,
) []finding {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile(name, -1, len(src)), src, nil, scanner.ScanComments)

	var out []finding
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok != token.COMMENT {
			continue
		}
		start := fset.Position(pos).Line
		for i, line := range strings.Split(lit, "\n") {
			if bad(line) {
				out = append(
					out,
					finding{path: name, line: start + i, text: strings.TrimSpace(line)},
				)
			}
		}
	}
}

// page returns each line of the page src that is bad, out of its fenced code
// blocks. A fence opens with three or more backticks or tildes, and the same
// characters, at least as many and with nothing after them, close it.
func page(
	name string,
	src []byte,
) []finding {
	var out []finding
	fence := ""
	for i, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		marker := fenceOf(trimmed)
		switch {
		case fence == "" && marker != "":
			fence = marker
		case fence != "":
			if marker != "" && marker[0] == fence[0] && len(marker) >= len(fence) &&
				strings.TrimSpace(trimmed[len(marker):]) == "" {
				fence = ""
			}
		case bad(line):
			out = append(out, finding{path: name, line: i + 1, text: strings.TrimSpace(line)})
		}
	}

	return out
}

// fenceOf is the run of backticks or tildes at the start of line when it is
// three or more long, and empty when the line does not start a fence.
func fenceOf(
	line string,
) string {
	for _, c := range "`~" {
		run := len(line) - len(strings.TrimLeft(line, string(c)))
		if run >= 3 {
			return line[:run]
		}
	}

	return ""
}
