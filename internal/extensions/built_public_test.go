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
	"encoding/base64"
	"runtime/debug"
	"strings"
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

// backupPart is the extension of the tests with its declared powers.
var backupPart = types.ExtensionPart{
	Name: "acme.backup", Kind: types.ExtensionBehavior, Module: "github.com/acme/osapi-backup",
	Powers: types.ExtensionPowers{
		ReadsFiles: []string{"/etc/backup.conf"}, RunsAsRoot: []string{"tar"},
		Routes: []string{"POST /api/node/{hostname}/acme/backup"},
	},
}

func (s *BuiltPublicTestSuite) TestPartsFlag() {
	tests := []struct {
		name         string
		parts        []types.ExtensionPart
		validateFunc func(flag string)
	}{
		{
			name:  "when xbuild read the parts, the flag sets main.parts to them in base64url",
			parts: []types.ExtensionPart{backupPart},
			validateFunc: func(flag string) {
				value, ok := strings.CutPrefix(flag, "-X main.parts=")
				s.Require().True(ok)
				s.NotContains(value, " ")
				data, err := base64.RawURLEncoding.DecodeString(value)
				s.Require().NoError(err)
				s.JSONEq(`[{"name":"acme.backup","kind":"behavior",`+
					`"module":"github.com/acme/osapi-backup","powers":{`+
					`"reads_files":["/etc/backup.conf"],"runs_as_root":["tar"],`+
					`"routes":["POST /api/node/{hostname}/acme/backup"]}}]`, string(data))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.PartsFlag(tc.parts))
		})
	}
}

func (s *BuiltPublicTestSuite) TestParts() {
	tests := []struct {
		name         string
		info         *debug.BuildInfo
		validateFunc func(got []types.ExtensionPart, err error)
	}{
		{
			name: "when xbuild put the parts in the build information, they are the parts",
			info: built("-s -w -X main.with=github.com/acme/osapi-backup " +
				extensions.PartsFlag([]types.ExtensionPart{backupPart})),
			validateFunc: func(got []types.ExtensionPart, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionPart{backupPart}, got)
			},
		},
		{
			name: "when xbuild did not build the binary, it has none",
			info: built("-s -w"),
			validateFunc: func(got []types.ExtensionPart, err error) {
				s.Require().NoError(err)
				s.Empty(got)
				s.NotNil(got)
			},
		},
		{
			name: "when the binary has no build information, it has none",
			validateFunc: func(got []types.ExtensionPart, err error) {
				s.Require().NoError(err)
				s.Empty(got)
				s.NotNil(got)
			},
		},
		{
			name: "when the value is not base64url, it is an error",
			info: built("-X main.parts=a+b"),
			validateFunc: func(_ []types.ExtensionPart, err error) {
				s.ErrorContains(err, "the declared powers of the extensions: illegal base64")
			},
		},
		{
			name: "when the value is not a list, it is an error",
			info: built("-X main.parts=" + base64.RawURLEncoding.EncodeToString([]byte("{"))),
			validateFunc: func(_ []types.ExtensionPart, err error) {
				s.ErrorContains(err, "the declared powers of the extensions: unexpected end")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(extensions.Parts(tc.info))
		})
	}
}

func TestBuiltPublicTestSuite(t *testing.T) { suite.Run(t, new(BuiltPublicTestSuite)) }
