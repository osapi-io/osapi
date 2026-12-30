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

package main

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"path"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
)

type CheckTestSuite struct {
	suite.Suite
}

// tree is a file system in memory with files under /r, each file a path and
// its text. When failRead is true, each open of a Go file fails.
func (s *CheckTestSuite) tree(
	files map[string]string,
	failRead bool,
) avfs.VFS {
	vfs := memfs.New()
	for name, data := range files {
		p := path.Join("/r", name)
		s.Require().NoError(vfs.MkdirAll(path.Dir(p), 0o755))
		s.Require().NoError(avfs.WriteFile(vfs, p, []byte(data), 0o600))
	}
	if !failRead {
		return vfs
	}
	fail := failfs.New(vfs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = fail.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, fp *failfs.FailParam) error {
		if fn == avfs.FnOpenFile && strings.HasSuffix(fp.Path, ".go") {
			return errors.New("permission denied")
		}

		return nil
	})

	return fail
}

// findings is each finding of src, a file of the package p, as rule and
// line.
func (s *CheckTestSuite) findings(
	src string,
) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", "package p\n\n"+src, parser.ParseComments)
	s.Require().NoError(err)
	found := checkFile(fset, f)
	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, f.rule+" "+strings.TrimPrefix(f.String(), "p.go:"))
	}

	return out
}

func (s *CheckTestSuite) TestCheckFile() {
	tests := []struct {
		name         string
		src          string
		validateFunc func(got []string)
	}{
		{
			name: "when a constant named default has a number, it is a finding",
			src:  "const DefaultLimit = 100\n",
			validateFunc: func(got []string) {
				s.Equal([]string{"name 3:7: name: DefaultLimit is a default in the code"}, got)
			},
		},
		{
			name: "when a variable named fallback has a duration, it is a finding",
			src:  "var fallbackWait = 2 * time.Minute\n",
			validateFunc: func(got []string) {
				s.Equal([]string{"name 3:5: name: fallbackWait is a default in the code"}, got)
			},
		},
		{
			name: "when a default is a conversion, a text or a negative number, each is a finding",
			src: "const (\n\tdefaultA = time.Duration(5)\n\tdefaultB = \"x\"\n" +
				"\tdefaultC = -(1)\n\tdefaultD = int64(2)\n)\n",
			validateFunc: func(got []string) {
				s.Equal([]string{
					"name 4:2: name: defaultA is a default in the code",
					"name 5:2: name: defaultB is a default in the code",
					"name 6:2: name: defaultC is a default in the code",
					"name 7:2: name: defaultD is a default in the code",
				}, got)
			},
		},
		{
			name: "when a default is a struct, a function, a call, a name or has no value, it is no finding",
			src: "var Defaults = T{}\nvar defaultFn = func() {}\nvar defaultCall = f(1)\n" +
				"var defaultName = other.Value\nvar defaultNone int\nvar defaultConv = T(1)\n" +
				"var defaultParen = (*T)(nil)\nvar other = 5\ntype defaultType int\n",
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
		{
			name: "when an allow comment gives a reason, it keeps the finding",
			src:  "//hiddendefault:allow the default of a flag\nconst DefaultFile = \"/etc/x\"\n",
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
		{
			name: "when an allow comment gives no reason, the finding stays",
			src:  "//hiddendefault:allow \nconst DefaultFile = \"/etc/x\"\n",
			validateFunc: func(got []string) {
				s.Equal([]string{"name 4:7: name: DefaultFile is a default in the code"}, got)
			},
		},
		{
			name: "when an if puts a constant in place of a zero, each is a finding",
			src: "func f(limit int, c C) {\n" +
				"\tif limit == 0 {\n\t\tlimit = 20\n\t}\n" +
				"\tif c.Wait <= 0 {\n\t\tc.Wait = 5 * time.Second\n\t}\n" +
				"\tif limit <= 0 {\n\t\tlimit = pkg.DefaultLimit\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = int(Max / time.Second)\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = (Max)\n\t}\n}\n",
			validateFunc: func(got []string) {
				s.Equal([]string{
					"zero 4:2: zero: a zero limit becomes a value of the code",
					"zero 7:2: zero: a zero c.Wait becomes a value of the code",
					"zero 10:2: zero: a zero limit becomes a value of the code",
					"zero 13:2: zero: a zero limit becomes a value of the code",
					"zero 16:2: zero: a zero limit becomes a value of the code",
				}, got)
			},
		},
		{
			name: "when an if is not a constant in place of a zero, it is no finding",
			src: "func f(limit int, s string) {\n" +
				"\tif ok {\n\t\tlimit = 1\n\t}\n" +
				"\tif x := 1; x == 0 {\n\t\tlimit = 1\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = 1\n\t} else {\n\t\tlimit = 2\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = 1\n\t\tlimit = 2\n\t}\n" +
				"\tif limit > 0 {\n\t\tlimit = 1\n\t}\n" +
				"\tif limit == 1 {\n\t\tlimit = 2\n\t}\n" +
				"\tif limit == other {\n\t\tlimit = 2\n\t}\n" +
				"\tif limit == 0 {\n\t\treturn\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit := 1\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit, s = 1, \"\"\n\t}\n" +
				"\tif f() == 0 {\n\t\tlimit = 1\n\t}\n" +
				"\tif limit == 0 {\n\t\tother = 1\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = next()\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = nil\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = f().x\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = []int{1}[0]\n\t}\n" +
				"\tif limit == 0 {\n\t\tlimit = (*T)(x)\n\t}\n}\n",
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
		{
			name: "when cmp.Or ends in a number, a duration or a name of a default, each is a finding",
			src: "var a = cmp.Or(limit, 20)\nvar b = cmp.Or(wait, 5*time.Second)\n" +
				"var c = cmp.Or(limit, defaultLimit)\nvar d = cmp.Or(limit, pkg.DefaultLimit)\n" +
				"var e = cmp.Or(wait, time.Minute)\n",
			validateFunc: func(got []string) {
				s.Equal([]string{
					"zero 3:9: zero: cmp.Or puts a value of the code in place of a zero",
					"zero 4:9: zero: cmp.Or puts a value of the code in place of a zero",
					"zero 5:9: zero: cmp.Or puts a value of the code in place of a zero",
					"zero 6:9: zero: cmp.Or puts a value of the code in place of a zero",
					"zero 7:9: zero: cmp.Or puts a value of the code in place of a zero",
				}, got)
			},
		},
		{
			name: "when cmp.Or ends in a text or a value of the caller, it is no finding",
			src: "var a = cmp.Or(dir, \"x\")\nvar b = cmp.Or(dir, other)\n" +
				"var c = cmp.Or(dir, pkg.Other)\nvar d = cmp.Or(dir, base+\"x\")\n" +
				"var e = cmp.Or(dir, f())\nvar g = cmp.Or(dir)\nvar h = other.Or(dir, 1)\n",
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(s.findings(tt.src))
		})
	}
}

func (s *CheckTestSuite) TestCheck() {
	tests := []struct {
		name         string
		files        map[string]string
		root         string
		failRead     bool
		validateFunc func(got []string, err error)
	}{
		{
			name: "when a file of the tree has a default, it is a finding; a test, a generated file and a skipped directory are not read",
			files: map[string]string{
				"a.go":           "package a\n\nconst DefaultLimit = 100\n",
				"a_test.go":      "package a\n\nconst DefaultLimit = 100\n",
				"b.gen.go":       "package a\n\nconst DefaultLimit = 100\n",
				"c.go":           "// Code generated by x. DO NOT EDIT.\n\npackage a\n\nconst DefaultLimit = 100\n",
				"gen/d.go":       "package gen\n\nconst DefaultLimit = 100\n",
				"README.md":      "const DefaultLimit = 100\n",
				"sub/e.go":       "package sub\n\nfunc f(n int) {\n\tif n == 0 {\n\t\tn = 1\n\t}\n}\n",
				"node_modules/f": "x",
			},
			validateFunc: func(got []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"a.go:3:7: name: DefaultLimit is a default in the code",
					"sub/e.go:4:2: zero: a zero n becomes a value of the code",
				}, got)
			},
		},
		{
			name:  "when a file does not parse, it is the error",
			files: map[string]string{"a.go": "package\n"},
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "expected 'IDENT'")
			},
		},
		{
			name:     "when a file cannot be read, it is the error",
			files:    map[string]string{"a.go": "package a\n"},
			failRead: true,
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "permission denied")
			},
		},
		{
			name: "when the root is not there, it is the error",
			root: "nothere",
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "no such file or directory")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := s.tree(tt.files, tt.failRead)
			found, err := check(vfs, path.Join("/r", tt.root))
			got := make([]string, 0, len(found))
			for _, f := range found {
				got = append(got, strings.TrimPrefix(f.String(), "/r/"))
			}
			tt.validateFunc(got, err)
		})
	}
}

func (s *CheckTestSuite) TestRun() {
	tests := []struct {
		name         string
		vfs          avfs.VFS
		root         string
		src          string
		validateFunc func(code int, out string)
	}{
		{
			name: "when the repository has no hidden default, it exits 0",
			vfs:  osfs.NewWithNoIdm(),
			root: "../..",
			validateFunc: func(code int, _ string) {
				s.Equal(0, code)
			},
		},
		{
			name: "when a file has a default, it prints it and the fix, and exits 1",
			root: "/r",
			src:  "package a\n\nconst DefaultLimit = 100\n",
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Contains(
					out,
					"a.go:3:7: name: DefaultLimit is a default in the code\nhiddendefault: give each value",
				)
			},
		},
		{
			name: "when the tree cannot be read, it exits 1",
			root: "nothere",
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Contains(out, "hiddendefault: lstat nothere: no such file or directory")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.vfs
			if vfs == nil {
				vfs = s.tree(map[string]string{"a.go": tt.src}, false)
			}
			var out bytes.Buffer

			code := run(vfs, tt.root, &out)

			tt.validateFunc(code, strings.ReplaceAll(out.String(), "/r/", ""))
		})
	}
}

func TestCheckTestSuite(t *testing.T) { suite.Run(t, new(CheckTestSuite)) }
