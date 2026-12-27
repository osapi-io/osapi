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

package extensiongen_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen"
)

type ExtensiongenPublicTestSuite struct {
	suite.Suite
}

// osapi is the module of osapi, whose built-in parts the program links.
const osapi = "github.com/osapi-io/osapi"

func (s *ExtensiongenPublicTestSuite) TestMain() {
	tests := []struct {
		name         string
		args         func(root string) []string
		setup        func()
		wantCode     int
		validateFunc func(root string, stderr string)
	}{
		{
			name: "when the pass of the parts runs, each behavior gets its group",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			wantCode: 0,
			validateFunc: func(root string, _ string) {
				s.FileExists(filepath.Join(root, "internal/behaviors/timezone/gen/group.go"))
				s.FileExists(
					filepath.Join(root, "internal/controller/endpoints/cluster/gen/api.go"),
				)
			},
		},
		{
			name: "when the pass of the groups runs on a module with no part, it writes nothing",
			args: func(root string) []string {
				return []string{
					"--root",
					root,
					"--module",
					"example.com/none",
					"--pass",
					extensiongen.PassGroups,
				}
			},
			wantCode: 0,
			validateFunc: func(root string, _ string) {
				entries, err := os.ReadDir(root)
				s.Require().NoError(err)
				s.Empty(entries)
			},
		},
		{
			name: "when the groups of the behaviors are not linked, the pass of the groups fails",
			args: func(root string) []string {
				return []string{
					"--root",
					root,
					"--module",
					osapi,
					"--pass",
					extensiongen.PassGroups,
				}
			},
			wantCode: 1,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, "has no endpoint group")
			},
		},
		{
			name: "when the root is not a directory, the pass of the parts fails",
			args: func(root string) []string {
				file := filepath.Join(root, "file")
				s.Require().NoError(os.WriteFile(file, nil, 0o600))

				return []string{"--root", file, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			wantCode: 1,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, "osapi extension generate:")
			},
		},
		{
			name: "when the module has only endpoint groups and the root is not a directory, the pass fails",
			args: func(root string) []string {
				file := filepath.Join(root, "file")
				s.Require().NoError(os.WriteFile(file, nil, 0o600))

				return []string{
					"--root", file, "--module", osapi + "/internal/controller",
					"--pass", extensiongen.PassParts,
				}
			},
			wantCode: 1,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, "osapi extension generate:")
			},
		},
		{
			name: "when a name is registered twice, the pass stops",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			setup: func() {
				wiring.Duplicate("behavior", "acme.twice", "example.com/a", "example.com/b")
			},
			wantCode: 1,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, "acme.twice")
			},
		},
		{
			name: "when the pass is not one, it fails",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", "all"}
			},
			wantCode: 1,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, `no pass "all"`)
			},
		},
		{
			name:     "when a flag is not one, the code is 2",
			args:     func(string) []string { return []string{"--nope"} },
			wantCode: 2,
			validateFunc: func(_ string, stderr string) {
				s.Contains(stderr, "nope")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			root := s.T().TempDir()
			if tc.setup != nil {
				tc.setup()
			}
			var stderr bytes.Buffer

			code := extensiongen.Main(tc.args(root), &stderr)

			s.Equal(tc.wantCode, code)
			tc.validateFunc(root, stderr.String())
		})
	}
}

func TestExtensiongenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensiongenPublicTestSuite))
}
