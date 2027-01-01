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
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen"
)

type ExtensiongenPublicTestSuite struct {
	suite.Suite
}

// osapi is the module of osapi, whose built-in parts the program links.
const osapi = "github.com/osapi-io/osapi"

// testPackage is the package of the test, which registers the parts of its
// rows.
const testPackage = "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen_test"

func (s *ExtensiongenPublicTestSuite) TestMain() {
	tests := []struct {
		name         string
		args         func(root string) []string
		setup        func()
		stdout       io.Writer
		wantCode     int
		validateFunc func(root string, stdout string, stderr string)
	}{
		{
			name: "when the pass of the parts runs, each behavior gets its group",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			wantCode: 0,
			validateFunc: func(root string, _ string, _ string) {
				s.FileExists(filepath.Join(root, "internal/behaviors/timezone/gen/group.go"))
				s.FileExists(
					filepath.Join(root, "internal/controller/endpoints/cluster/gen/api.go"),
				)
				data, err := os.ReadFile(filepath.Join(root, "gen/step/step.go"))
				s.Require().NoError(err)
				s.Contains(string(data), "func TimezoneGet(")
			},
		},
		{
			name: "when the pass of the parts runs, it writes the parts of the module",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			wantCode: 0,
			validateFunc: func(_ string, stdout string, _ string) {
				var got extensiongen.Parts
				s.Require().NoError(json.Unmarshal([]byte(stdout), &got))
				s.Contains(got.Behaviors, "timezone")
				s.Contains(got.Groups, "cluster")
			},
		},
		{
			name: "when the module registers only a reconciler, a sink type, a vault type and a " +
				"migration, the parts have them",
			args: func(root string) []string {
				return []string{
					"--root",
					root,
					"--module",
					testPackage,
					"--pass",
					extensiongen.PassParts,
				}
			},
			setup: func() {
				reconciler.Register(reconciler.Define("acme.tick", "Does nothing.",
					func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					}))
				sink.RegisterBy(sink.Define("acme.relay", "Relays.", nil,
					func(struct{}, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }),
					testPackage)
				vault.RegisterBy(
					vault.Define[struct{}]("acme.store", "Each secret in the store.", nil, nil),
					testPackage,
				)
				migration.Register(migration.Define(1, "acme.move-store", "v0.1.0", "Move",
					nil, nil, migration.Writes("/var/lib/acme/store/*")))
			},
			wantCode: 0,
			validateFunc: func(_ string, stdout string, _ string) {
				s.JSONEq(
					`{"behaviors":[],"groups":[],"reconcilers":["acme.tick"],"sinks":["acme.relay"],`+
						`"vaults":["acme.store"],"migrations":["acme.move-store"]}`,
					stdout,
				)
				reconciler.Unregister("acme.tick")
				sink.Unregister("acme.relay")
				vault.Unregister("acme.store")
				migration.Unregister("acme.move-store")
			},
		},
		{
			name: "when the parts cannot be written, the pass fails",
			args: func(root string) []string {
				return []string{
					"--root",
					root,
					"--module",
					"example.com/none",
					"--pass",
					extensiongen.PassParts,
				}
			},
			stdout:   failing{},
			wantCode: 1,
			validateFunc: func(_ string, _ string, stderr string) {
				s.Contains(stderr, "write the parts: closed")
			},
		},
		{
			name: "when the module registers no part, the parts are empty",
			args: func(root string) []string {
				return []string{
					"--root",
					root,
					"--module",
					"example.com/none",
					"--pass",
					extensiongen.PassParts,
				}
			},
			wantCode: 0,
			validateFunc: func(_ string, stdout string, _ string) {
				s.JSONEq(
					`{"behaviors":[],"groups":[],"reconcilers":[],"sinks":[],"vaults":[],"migrations":[]}`,
					stdout,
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
			validateFunc: func(root string, _ string, _ string) {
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
			validateFunc: func(_ string, _ string, stderr string) {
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
			validateFunc: func(_ string, _ string, stderr string) {
				s.Contains(stderr, "osapi extension generate:")
			},
		},
		{
			name: "when the directory of the typed steps is a file, the pass of the parts fails",
			args: func(root string) []string {
				s.Require().NoError(os.MkdirAll(filepath.Join(root, "gen"), 0o755))
				s.Require().NoError(os.WriteFile(filepath.Join(root, "gen/step"), nil, 0o600))

				return []string{"--root", root, "--module", osapi, "--pass", extensiongen.PassParts}
			},
			wantCode: 1,
			validateFunc: func(_ string, _ string, stderr string) {
				s.Contains(stderr, "not a directory")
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
			validateFunc: func(_ string, _ string, stderr string) {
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
			validateFunc: func(_ string, _ string, stderr string) {
				s.Contains(stderr, "acme.twice")
			},
		},
		{
			name: "when the pass is not one, it fails",
			args: func(root string) []string {
				return []string{"--root", root, "--module", osapi, "--pass", "all"}
			},
			wantCode: 1,
			validateFunc: func(_ string, _ string, stderr string) {
				s.Contains(stderr, `no pass "all"`)
			},
		},
		{
			name:     "when a flag is not one, the code is 2",
			args:     func(string) []string { return []string{"--nope"} },
			wantCode: 2,
			validateFunc: func(_ string, _ string, stderr string) {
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
			var stdout, stderr bytes.Buffer
			var out io.Writer = &stdout
			if tc.stdout != nil {
				out = tc.stdout
			}

			code := extensiongen.Main(tc.args(root), out, &stderr)

			s.Equal(tc.wantCode, code)
			tc.validateFunc(root, stdout.String(), stderr.String())
		})
	}
}

// failing is a standard output that is closed.
type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestExtensiongenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensiongenPublicTestSuite))
}
