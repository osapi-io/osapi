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

package xbuildcmd_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
)

// call is a run of the go command that a test recorded.
type call struct {
	env  []string
	args []string
}

type MethodsPublicTestSuite struct {
	suite.Suite

	fs    avfs.VFS
	calls []call
	// fail is the error of the run of each subcommand, such as version.
	fail map[string]error
	env  map[string]string
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.calls = nil
	s.fail = map[string]error{}
	s.env = map[string]string{}
}

// run is the go command of a test: it records each run, and go build
// writes the binary at the path of -o.
func (s *MethodsPublicTestSuite) run(
	_ context.Context,
	env []string,
	_ string,
	args ...string,
) ([]byte, error) {
	s.calls = append(s.calls, call{env: env, args: args})
	sub := args[0]
	if sub == "-C" {
		sub = args[2]
	}
	if err := s.fail[sub]; err != nil {
		return nil, err
	}
	if sub == "build" {
		out := args[slices.Index(args, "-o")+1]
		s.Require().NoError(s.fs.WriteFile(out, []byte("osapi binary"), 0o755))
	}

	return nil, nil
}

func (s *MethodsPublicTestSuite) deps() xbuildcmd.Deps {
	return xbuildcmd.Deps{
		FS:      s.fs,
		Run:     s.run,
		Getenv:  func(key string) string { return s.env[key] },
		Version: "v1.4.0",
		FIPS:    "v1.26.0-cd900eea",
	}
}

// build is the run of go build, which has the flags of the release.
func (s *MethodsPublicTestSuite) build() call {
	for _, c := range s.calls {
		if slices.Contains(c.args, "build") {
			return c
		}
	}
	s.FailNow("no go build")

	return call{}
}

func (s *MethodsPublicTestSuite) TestBuild() {
	const raid = "github.com/acme/gohai-raid@v1.2.0"
	tests := []struct {
		name         string
		with         []string
		dir          string
		edit         func(d *xbuildcmd.Deps)
		validateFunc func(out xbuildcmd.Output, err error)
	}{
		{
			name: "when it builds, it gives the path, the SHA-256 and the steps after it",
			with: []string{raid},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("/tmp/osapi", out.Path)
				// The SHA-256 of "osapi binary".
				s.Equal("0591c9c8960c122e84fe35618a6a38e51f9e3f13fee8d5c3be3d6449ca2fec5d",
					out.SHA256)
				s.Equal([]string{raid}, out.With)
				s.Equal([]xbuildcmd.Step{
					{Step: "/tmp/osapi version"},
					{Step: "/tmp/osapi agent extension validate"},
					{Step: "put " + out.Platform + ": /tmp/osapi in binaries, then osapi cluster apply"},
				}, out.Next)
			},
		},
		{
			name: "when it builds, go build has the flags and the version of a release",
			with: []string{raid},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				b := s.build()
				s.Equal([]string{"CGO_ENABLED=0", "GOFIPS140=v1.26.0-cd900eea"}, b.env)
				s.Contains(b.args,
					"-ldflags=-s -w -X github.com/osapi-io/osapi/cmd.version=1.4.0")
				s.Equal("build", b.args[2])
			},
		},
		{
			name: "when the environment has GOFIPS140, GOOS and GOARCH, the build has them",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{
					"GOFIPS140": "latest", "GOOS": "linux", "GOARCH": "arm64",
				}
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"CGO_ENABLED=0", "GOFIPS140=latest"}, s.build().env)
				s.Equal("linux/arm64", out.Platform)
			},
		},
		{
			name: "when this osapi was built with no GOFIPS140, the build has none",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) { d.FIPS = "" },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"CGO_ENABLED=0"}, s.build().env)
			},
		},
		{
			name: "when a --with names a release of osapi, the binary has its version",
			with: []string{raid, "github.com/osapi-io/osapi@v1.3.0"},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Contains(s.build().args,
					"-ldflags=-s -w -X github.com/osapi-io/osapi/cmd.version=1.3.0")
			},
		},
		{
			name: "when a --with names a checkout of osapi, the binary has no version",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			edit: func(d *xbuildcmd.Deps) {
				d.Version = ""
				s.Require().NoError(s.fs.MkdirAll("/src/osapi", 0o755))
				s.Require().NoError(s.fs.WriteFile("/src/osapi/go.mod",
					[]byte("module github.com/osapi-io/osapi\n"), 0o644))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Contains(s.build().args, "-ldflags=-s -w")
			},
		},
		{
			name: "when the build directory is the name of a subcommand, go build still has the flags",
			with: []string{raid},
			dir:  "/build",
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"-C", "/build", "build", "-ldflags=-s -w -X " +
					"github.com/osapi-io/osapi/cmd.version=1.4.0"}, s.build().args[:4])
			},
		},
		{
			name: "when this osapi is a development build, it is refused with the --with of a checkout",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) { d.Version = "" },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "give --with github.com/osapi-io/osapi=<dir>")
				s.Empty(s.calls)
			},
		},
		{
			name: "when the --with is only osapi, it is refused",
			with: []string{"github.com/osapi-io/osapi@v1.3.0"},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "no extension: give --with <package> for each extension")
			},
		},
		{
			name: "when there is no go command, it is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.fail["version"] = errors.New("exec: \"go\": executable file not found in $PATH")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "osapi xbuild runs the go command: install Go")
			},
		},
		{
			name: "when a --with is not a package, it is the error",
			with: []string{"-x"},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, `--with "-x"`)
				s.Empty(s.calls)
			},
		},
		{
			name: "when go build writes no binary, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				d.Run = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
					return nil, nil
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read the binary")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.edit != nil {
				tc.edit(&d)
			}

			out, err := xbuildcmd.Build(context.Background(), d, xbuildcmd.Input{
				With: tc.with, Output: "/tmp/osapi", Dir: tc.dir,
			})

			tc.validateFunc(out, err)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
