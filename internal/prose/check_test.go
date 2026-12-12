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
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
)

type CheckTestSuite struct {
	suite.Suite
}

func (s *CheckTestSuite) TestCheck() {
	tests := []struct {
		name         string
		files        map[string]string
		paths        []string
		validateFunc func(found []finding, err error)
	}{
		{
			name: "when a line comment has an em dash, it is a finding",
			files: map[string]string{
				"/a.go": "package a\n\n// Run starts" + emDash + "and stops.\nfunc Run() {}\n",
			},
			paths: []string{"/a.go"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{
						{path: "/a.go", line: 3, text: "// Run starts" + emDash + "and stops."},
					},
					found,
				)
			},
		},
		{
			name: "when a block comment has an em dash, it is a finding on its line",
			files: map[string]string{
				"/a.go": "package a\n\n/*\nRun starts " + emDash + " and stops.\n*/\nfunc Run() {}\n",
			},
			paths: []string{"/a.go"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{
						{path: "/a.go", line: 4, text: "Run starts " + emDash + " and stops."},
					},
					found,
				)
			},
		},
		{
			name: "when a comment has the word in capitals, it is a finding",
			files: map[string]string{
				"/a.go": "package a\n\nfunc F() {} // the caller MUST hold the lock\n",
			},
			paths: []string{"/a.go"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{{path: "/a.go", line: 3, text: "// the caller MUST hold the lock"}},
					found,
				)
			},
		},
		{
			name: "when a string has a URL and an em dash, or a comment has MUSTARD, nothing is found",
			files: map[string]string{
				"/a.go": "package a\n\nvar u = \"https://example.com " + emDash + " MUST\"\n\n" +
					"// MUSTARD, MUST_X and must are words.\nfunc G() {}\n",
			},
			paths: []string{"/a.go"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Empty(found)
			},
		},
		{
			name: "when a Go file does not compile, its comments are read",
			files: map[string]string{
				"/a.go": "package a\n\nfunc {\n// broken " + emDash + " here\n",
			},
			paths: []string{"/a.go"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{{path: "/a.go", line: 4, text: "// broken " + emDash + " here"}},
					found,
				)
			},
		},
		{
			name: "when a page has an em dash or the word in capitals, each line is a finding",
			files: map[string]string{
				"/a.md":  "# Title\n\nA page " + emDash + " with a dash.\n",
				"/b.mdx": "You MUST do it.\n",
			},
			paths: []string{"/a.md", "/b.mdx"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal([]finding{
					{path: "/a.md", line: 3, text: "A page " + emDash + " with a dash."},
					{path: "/b.mdx", line: 1, text: "You MUST do it."},
				}, found)
			},
		},
		{
			name: "when an em dash is in a fenced code block, it is not a finding until the fence closes",
			files: map[string]string{
				"/a.md": "Text.\n\n```go\n// a " + emDash + " b\n```\n\nAfter " + emDash + " the block.\n",
			},
			paths: []string{"/a.md"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{{path: "/a.md", line: 7, text: "After " + emDash + " the block."}},
					found,
				)
			},
		},
		{
			name: "when a tilde fence holds a backtick line, the backtick line does not close it",
			files: map[string]string{
				"/a.md": "  ~~~~\n  ```\n  MUST " + emDash + "\n  ~~~ not a close\n  ~~~~\nMUST\n",
			},
			paths: []string{"/a.md"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal([]finding{{path: "/a.md", line: 6, text: "MUST"}}, found)
			},
		},
		{
			name: "when the source of the UI has an em dash in a comment, a string or a component, it is a finding",
			files: map[string]string{
				"/a.ts":  "// a " + emDash + " b\nconst s = 'x " + emDash + " y'\n",
				"/b.tsx": "export const C = () => <p>Saved " + emDash + " now</p>\n",
			},
			paths: []string{"/a.ts", "/b.tsx"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal([]finding{
					{path: "/a.ts", line: 1, text: "// a " + emDash + " b"},
					{path: "/a.ts", line: 2, text: "const s = 'x " + emDash + " y'"},
					{
						path: "/b.tsx",
						line: 1,
						text: "export const C = () => <p>Saved " + emDash + " now</p>",
					},
				}, found)
			},
		},
		{
			name: "when the source of the UI has a fence in a string, it is not a page",
			files: map[string]string{
				"/a.ts": "const md = `\n```\n`\n// after " + emDash + " it\n",
			},
			paths: []string{"/a.ts"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]finding{{path: "/a.ts", line: 4, text: "// after " + emDash + " it"}},
					found,
				)
			},
		},
		{
			name: "when the source of the UI has the word in capitals, nothing is found",
			files: map[string]string{
				"/a.tsx": "enum Level { MUST, SHOULD }\nconst s = 'You MUST sign in'\n",
			},
			paths: []string{"/a.tsx"},
			validateFunc: func(found []finding, err error) {
				s.Require().NoError(err)
				s.Empty(found)
			},
		},
		{
			name:  "when a file cannot be read, it returns the error",
			files: map[string]string{},
			paths: []string{"/gone.md"},
			validateFunc: func(found []finding, err error) {
				s.ErrorContains(err, "read /gone.md")
				s.Nil(found)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := memfs.New()
			for p, content := range tc.files {
				s.Require().NoError(avfs.WriteFile(vfs, p, []byte(content), 0o644))
			}

			found, err := check(vfs, tc.paths)

			tc.validateFunc(found, err)
		})
	}
}

func TestCheckTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(CheckTestSuite))
}
