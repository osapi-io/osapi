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

package extensions_test

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type BuiltPublicTestSuite struct {
	suite.Suite
}

// built is the build information of a binary of osapi xbuild with ldflags.
func built(
	ldflags string,
) *debug.BuildInfo {
	return &debug.BuildInfo{
		Path: "osapi.invalid/xbuild",
		Deps: []*debug.Module{
			{Path: "github.com/osapi-io/osapi", Version: "v1.4.0", Sum: "h1:osapi="},
			{Path: "github.com/acme/osapi-backup", Version: "v0.4.0", Sum: "h1:backup="},
			{
				Path: "github.com/acme/gohai-raid", Version: "v1.2.0",
				Replace: &debug.Module{Path: "../gohai-raid"},
			},
		},
		Settings: []debug.BuildSetting{
			{Key: "CGO_ENABLED", Value: "0"},
			{Key: "-ldflags", Value: ldflags},
		},
	}
}

func (s *BuiltPublicTestSuite) TestBuilt() {
	tests := []struct {
		name         string
		info         *debug.BuildInfo
		validateFunc func(got []types.BuildModule)
	}{
		{
			name: "when xbuild built extensions in, it is the module of each package, by module",
			info: built("-s -w -X github.com/osapi-io/osapi/cmd.version=v1.4.0 -X main.with=" +
				"github.com/acme/osapi-backup/backup,github.com/acme/gohai-raid,github.com/acme/osapi-backup"),
			validateFunc: func(got []types.BuildModule) {
				s.Equal([]types.BuildModule{
					{Module: "github.com/acme/gohai-raid", ModuleVersion: "(devel)"},
					{
						Module:        "github.com/acme/osapi-backup",
						ModuleVersion: "v0.4.0",
						Sum:           "h1:backup=",
					},
				}, got)
			},
		},
		{
			name: "when a package has no module of the build, it is not in the list",
			info: built("-s -w -X main.with=github.com/other/thing"),
			validateFunc: func(got []types.BuildModule) {
				s.Empty(got)
				s.NotNil(got)
			},
		},
		{
			name: "when xbuild did not build the binary, it has none",
			info: built("-s -w -X github.com/osapi-io/osapi/cmd.version=v1.4.0"),
			validateFunc: func(got []types.BuildModule) {
				s.Empty(got)
			},
		},
		{
			name: "when the binary has no build information, it has none",
			validateFunc: func(got []types.BuildModule) {
				s.Empty(got)
				s.NotNil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.Built(tc.info))
		})
	}
}

func TestBuiltPublicTestSuite(t *testing.T) { suite.Run(t, new(BuiltPublicTestSuite)) }
