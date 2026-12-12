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
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
)

type MainTestSuite struct {
	suite.Suite
}

func (s *MainTestSuite) TestMain() {
	tests := []struct {
		name         string
		in           string
		validateFunc func(code int, out string)
	}{
		{
			name: "when a file has an em dash, it exits 1 and names the line",
			in:   "/a.md\n",
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Contains(out, "/a.md:1: A "+emDash+" B")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := memfs.New()
			s.Require().NoError(avfs.WriteFile(vfs, "/a.md", []byte("A "+emDash+" B\n"), 0o644))
			var buf bytes.Buffer
			got := -1
			oldExit, oldIn, oldOut, oldFS := exit, in, out, hostFS
			exit = func(code int) { got = code }
			in, out, hostFS = strings.NewReader(tc.in), &buf, vfs
			s.T().Cleanup(func() { exit, in, out, hostFS = oldExit, oldIn, oldOut, oldFS })

			main()

			tc.validateFunc(got, buf.String())
		})
	}
}

func (s *MainTestSuite) TestRun() {
	tests := []struct {
		name         string
		in           io.Reader
		validateFunc func(code int, out string)
	}{
		{
			name: "when no file has a finding, it exits 0 and writes nothing",
			in:   strings.NewReader("/ok.md\n\n/ok.go\n"),
			validateFunc: func(code int, out string) {
				s.Equal(0, code)
				s.Empty(out)
			},
		},
		{
			name: "when a file has a finding, it exits 1 and writes the line and what to do",
			in:   strings.NewReader("/ok.md\n/bad.go\n"),
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Equal(
					"/bad.go:3: // the caller MUST hold it\n"+
						"write the sentence with no em dash and no MUST\n",
					out,
				)
			},
		},
		{
			name: "when a file cannot be read, it exits 2",
			in:   strings.NewReader("/gone.md\n"),
			validateFunc: func(code int, out string) {
				s.Equal(2, code)
				s.Contains(out, "read /gone.md")
			},
		},
		{
			name: "when the paths cannot be read, it exits 2",
			in:   iotest.ErrReader(errors.New("closed pipe")),
			validateFunc: func(code int, out string) {
				s.Equal(2, code)
				s.Equal("read the paths: closed pipe\n", out)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := memfs.New()
			s.Require().NoError(avfs.WriteFile(vfs, "/ok.md", []byte("A page.\n"), 0o644))
			s.Require().NoError(avfs.WriteFile(vfs, "/ok.go", []byte("package a\n// ok\n"), 0o644))
			s.Require().
				NoError(avfs.WriteFile(vfs, "/bad.go", []byte("package a\n\n// the caller MUST hold it\n"), 0o644))
			var buf bytes.Buffer

			code := run(vfs, tc.in, &buf)

			tc.validateFunc(code, buf.String())
		})
	}
}

func TestMainTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(MainTestSuite))
}
