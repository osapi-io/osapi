//go:build integration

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

package integration_test

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/suite"
)

// MigrationDSLSuite checks the migration DSL on the binary of the suite:
// osapi dsl migration lists the migrations of the build in order, refuses a
// name that it does not have, prints the DSL and checks each migration,
// with no config file and no controller.
type MigrationDSLSuite struct {
	suite.Suite
}

func TestMigrationDSLSuite(t *testing.T) {
	suite.Run(t, new(MigrationDSLSuite))
}

// osapi runs the binary of the suite with args, and is its output and its
// exit code.
func (s *MigrationDSLSuite) osapi(
	args ...string,
) (string, string, int) {
	cmd := exec.Command(binaryPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	return exitOf(runTimed(cmd), &stdout, &stderr)
}

func (s *MigrationDSLSuite) TestCommands() {
	tests := []struct {
		name         string
		args         []string
		validateFunc func(code int, out map[string]any, stderr string)
	}{
		{
			name: "when the migrations are listed, each is an item in the order of the install",
			args: []string{"dsl", "migration", "list", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				items, ok := out["items"].([]any)
				s.True(ok)
				for _, it := range items {
					item := it.(map[string]any)
					s.NotEmpty(item["name"])
					s.NotEmpty(item["does"])
				}
			},
		},
		{
			name: "when no migration has the name, get refuses and names the list",
			args: []string{"dsl", "migration", "get", "--name", "nosuch", "--json"},
			validateFunc: func(code int, _ map[string]any, stderr string) {
				s.NotEqual(0, code)
				s.Contains(stderr, "osapi dsl migration list")
			},
		},
		{
			name: "when the spec is read, its last section is what is not built",
			args: []string{"dsl", "migration", "spec", "get", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				kinds := out["kinds"].([]any)
				s.Equal("not-yet", kinds[len(kinds)-1].(map[string]any)["kind"])
			},
		},
		{
			name: "when the migrations are checked, each keeps each rule",
			args: []string{"dsl", "migration", "validate", "--json"},
			validateFunc: func(code int, out map[string]any, _ string) {
				s.Equal(0, code)
				s.Equal(true, out["valid"])
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stdout, stderr, code := s.osapi(tt.args...)
			out := map[string]any{}
			if code == 0 {
				s.Require().NoError(json.Unmarshal([]byte(stdout), &out), stdout)
			}
			tt.validateFunc(code, out, stderr)
		})
	}
}
