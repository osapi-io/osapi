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

package install_test

import (
	"debug/buildinfo"
	"errors"
	"io"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/install"
)

const osapiMain = "github.com/osapi-io/osapi"

type BinaryPublicTestSuite struct {
	suite.Suite
}

func TestBinaryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BinaryPublicTestSuite))
}

// xbuilt is the read of the build info of a binary that osapi xbuild built
// for linux/amd64, with the module dep.
func xbuilt(
	dep string,
) func(io.ReaderAt) (*debug.BuildInfo, error) {
	return func(io.ReaderAt) (*debug.BuildInfo, error) {
		return &debug.BuildInfo{
			Path: "osapi.invalid/xbuild",
			Deps: []*debug.Module{{Path: dep, Version: "v0.0.0"}},
			Settings: []debug.BuildSetting{
				{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"},
			},
		}, nil
	}
}

func (s *BinaryPublicTestSuite) TestBuildOf() {
	tests := []struct {
		name string
		read func(io.ReaderAt) (*debug.BuildInfo, error)
		want install.Build
	}{
		{
			name: "when the binary has build info, its main package and its platform are read",
			read: build(osapiMain, "linux", "arm64"),
			want: install.Build{Main: osapiMain, OS: "linux", Arch: "arm64"},
		},
		{
			name: "when the build info does not read, the build is empty",
			read: func(io.ReaderAt) (*debug.BuildInfo, error) { return nil, errors.New("boom") },
		},
		{name: "when the file is not a Go binary, the build is empty", read: buildinfo.Read},
		{
			name: "when osapi xbuild built the binary, its main package is osapi",
			read: xbuilt("github.com/osapi-io/osapi"),
			want: install.Build{Main: osapiMain, OS: "linux", Arch: "amd64"},
		},
		{
			name: "when the main package of xbuild has no osapi module, it is not osapi",
			read: xbuilt("github.com/acme/gohai-raid"),
			want: install.Build{Main: "osapi.invalid/xbuild", OS: "linux", Arch: "amd64"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, install.BuildOf(tc.read, []byte("osapi")))
		})
	}
}

func (s *BinaryPublicTestSuite) TestRefusal() {
	tests := []struct {
		name  string
		build install.Build
		arch  string
		want  string
	}{
		{
			name:  "when uname names the CPU of an amd64 build, it fits",
			build: install.Build{Main: osapiMain, OS: "linux", Arch: "amd64"}, arch: "x86_64",
		},
		{
			name:  "when uname names the CPU of an arm64 build, it fits",
			build: install.Build{Main: osapiMain, OS: "linux", Arch: "arm64"}, arch: "aarch64",
		},
		{
			name:  "when Go names the CPU, it fits",
			build: install.Build{Main: osapiMain, OS: "linux", Arch: "arm64"}, arch: "arm64",
		},
		{
			name:  "when the CPU is not known, a build for Linux fits",
			build: install.Build{Main: osapiMain, OS: "linux", Arch: "arm64"},
		},
		{
			name:  "when the build is for another CPU, it is refused",
			build: install.Build{Main: osapiMain, OS: "linux", Arch: "arm64"}, arch: "x86_64",
			want: "is osapi for linux/arm64, not for linux/amd64",
		},
		{
			name:  "when the build is for another system, it is refused",
			build: install.Build{Main: osapiMain, OS: "darwin", Arch: "arm64"},
			want:  "is osapi for darwin/arm64, not for linux",
		},
		{
			name: "when the main package is another one, it is refused",
			build: install.Build{
				Main: "example.com/web",
				OS:   "linux",
				Arch: "arm64",
			},
			arch: "arm64",
			want: "is not an osapi binary",
		},
		{
			name: "when the file is not a Go binary, it is refused",
			arch: "arm64",
			want: "is not an osapi binary",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.build.Refusal(tc.arch))
		})
	}
}
