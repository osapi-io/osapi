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

package cmd

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"
)

// VersionTestSuite checks what this binary knows of its own build: the
// version and the GOFIPS140 that osapi xbuild builds with.
type VersionTestSuite struct {
	suite.Suite
}

func TestVersionTestSuite(t *testing.T) {
	suite.Run(t, new(VersionTestSuite))
}

func (s *VersionTestSuite) TestReleaseVersion() {
	tests := []struct {
		name    string
		version string
		info    *debug.BuildInfo
		want    string
	}{
		{
			name:    "when the release set the version, it is the version",
			version: "v1.4.0",
			want:    "v1.4.0",
		},
		{
			name: "when go install built a release, it is the version of the module",
			info: &debug.BuildInfo{Main: debug.Module{
				Path: "github.com/osapi-io/osapi", Version: "v1.4.0",
			}},
			want: "v1.4.0",
		},
		{
			name: "when go build built a checkout, it is no release",
			info: &debug.BuildInfo{Main: debug.Module{
				Path:    "github.com/osapi-io/osapi",
				Version: "v1.4.1-0.20261226010203-abcdef123456+dirty",
			}},
		},
		{
			name: "when a replace points osapi to a directory, it is no release",
			info: &debug.BuildInfo{Main: debug.Module{
				Path: "github.com/osapi-io/osapi", Version: "v1.4.0",
				Replace: &debug.Module{Path: "/src/osapi"},
			}},
		},
		{
			name: "when the main package is not osapi, it is no release",
			info: &debug.BuildInfo{Main: debug.Module{Path: "osapi.invalid/xbuild"}},
		},
		{
			name: "when there is no build info, it is no release",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			was, wasRead := version, readBuildInfo
			defer func() { version, readBuildInfo = was, wasRead }()
			version = tc.version
			readBuildInfo = func() (*debug.BuildInfo, bool) { return tc.info, tc.info != nil }

			s.Equal(tc.want, releaseVersion())
		})
	}
}

func (s *VersionTestSuite) TestBuildFIPS() {
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "when the build had GOFIPS140, it is the version of the module, with no snapshot",
			info: &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "GOOS", Value: "linux"}, {Key: "GOFIPS140", Value: "v1.26.0-cd900eea"},
			}},
			want: "v1.26.0",
		},
		{
			name: "when the GOFIPS140 of the build has no snapshot, it is the value",
			info: &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "GOFIPS140", Value: "latest"},
			}},
			want: "latest",
		},
		{
			name: "when the build had no GOFIPS140, it is empty",
			info: &debug.BuildInfo{},
		},
		{
			name: "when there is no build info, it is empty",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			was := readBuildInfo
			defer func() { readBuildInfo = was }()
			readBuildInfo = func() (*debug.BuildInfo, bool) { return tc.info, tc.info != nil }

			s.Equal(tc.want, buildFIPS())
		})
	}
}

func (s *VersionTestSuite) TestModuleVersion() {
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "when osapi xbuild built from a version that is not a release, it is the version of the module",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "osapi.invalid/xbuild", Version: "(devel)"},
				Deps: []*debug.Module{
					{Path: "github.com/acme/gohai-raid", Version: "v1.2.0"},
					{
						Path:    "github.com/osapi-io/osapi",
						Version: "v1.4.1-0.20261226010203-abcdef123456",
					},
				},
			},
			want: "v1.4.1-0.20261226010203-abcdef123456",
		},
		{
			name: "when a replace points the osapi module to a directory, it is empty",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "osapi.invalid/xbuild", Version: "(devel)"},
				Deps: []*debug.Module{{
					Path: "github.com/osapi-io/osapi", Version: "v0.0.0",
					Replace: &debug.Module{Path: "/src/osapi"},
				}},
			},
		},
		{
			name: "when the main package is osapi, it is empty",
			info: &debug.BuildInfo{Main: debug.Module{Path: "github.com/osapi-io/osapi"}},
		},
		{
			name: "when the build has no osapi module, it is empty",
			info: &debug.BuildInfo{Main: debug.Module{Path: "example.com/other"}},
		},
		{
			name: "when there is no build info, it is empty",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			was := readBuildInfo
			defer func() { readBuildInfo = was }()
			readBuildInfo = func() (*debug.BuildInfo, bool) { return tc.info, tc.info != nil }

			s.Equal(tc.want, moduleVersion())
		})
	}
}
