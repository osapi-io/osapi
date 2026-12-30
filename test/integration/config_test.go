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
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
)

// ConfigSuite checks the config file of osapi on the binary of the suite:
// config validate refuses a key that osapi does not have and a value that
// breaks its rule, a command takes a file with a key that osapi does not
// have, and each value that the code waits on has its default in the
// config.
type ConfigSuite struct {
	suite.Suite
}

func TestConfigSuite(t *testing.T) {
	suite.Run(t, new(ConfigSuite))
}

// osapi runs the binary of the suite with the config file that has file,
// and is its output and its exit code.
func (s *ConfigSuite) osapi(
	file string,
	args ...string,
) (string, string, int) {
	path := filepath.Join(s.T().TempDir(), "osapi.yaml")
	s.Require().NoError(os.WriteFile(path, []byte(file), 0o600))
	cmd := exec.Command(binaryPath, append([]string{"-f", path}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	return exitOf(runTimed(cmd), &stdout, &stderr)
}

func (s *ConfigSuite) TestFile() {
	tests := []struct {
		name         string
		file         string
		args         []string
		validateFunc func(code int, out string)
	}{
		{
			name: "when the file has a key that osapi does not have, config validate names it",
			file: "agent:\n  nosuchkey: 1\n",
			args: []string{"config", "validate", "--json"},
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Contains(out, `"key":"agent.nosuchkey"`)
			},
		},
		{
			// The install of an upgrade writes the config with the release
			// that runs it, so the next release must start with a key that
			// it dropped.
			name: "when the file has a key that osapi does not have, a command takes the file",
			file: "agent:\n  nosuchkey: 1\n",
			args: []string{"client", "health"},
			validateFunc: func(_ int, out string) {
				s.NotContains(out, "osapi has no key")
			},
		},
		{
			name: "when the file has a resync of the reconcilers under one minute, config validate names it",
			file: "controller:\n  reconcilers:\n    resync: 1s\n",
			args: []string{"config", "validate", "--json"},
			validateFunc: func(code int, out string) {
				s.Equal(1, code)
				s.Contains(out, `"key":"controller.reconcilers.resync"`)
			},
		},
		{
			name: "when each key of the file is a key of osapi, config validate passes",
			file: "agent:\n  max_jobs: 2\n",
			args: []string{"config", "validate", "--json"},
			validateFunc: func(code int, out string) {
				s.Zero(code)
				s.Contains(out, `"valid":true`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stdout, stderr, code := s.osapi(tt.file, tt.args...)

			tt.validateFunc(code, stdout+stderr)
		})
	}
}

func (s *ConfigSuite) TestDefaults() {
	tests := []struct {
		name    string
		key     string
		wantOut string
	}{
		{
			name:    "when no file sets it, the timeout of the CLI is its default",
			key:     "controller.client.timeout",
			wantOut: `"10m"`,
		},
		{
			name:    "when no file sets it, the timeout of a command is its default",
			key:     "agent.exec.timeout",
			wantOut: `"10m"`,
		},
		{
			name:    "when no file sets it, the suite of the keys is its default",
			key:     "crypto.suite",
			wantOut: `"hybrid"`,
		},
		{
			name:    "when no file sets it, the timeout of the join of an agent is its default",
			key:     "agent.pki.join_timeout",
			wantOut: `"1m"`,
		},
		{
			name:    "when no file sets it, the runtime of a root call is its default",
			key:     "agent.broker.runtime",
			wantOut: `"5m"`,
		},
		{
			name:    "when no file sets it, the resync of a reconciler of the controller is its default",
			key:     "controller.reconcilers.resync",
			wantOut: `"10m"`,
		},
		{
			name:    "when no file sets it, the workers of a reconciler of the agent are its default",
			key:     "agent.reconcilers.workers",
			wantOut: `1`,
		},
		{
			name:    "when no file sets it, the resync of a reconciler of NATS is its default",
			key:     "nats.server.reconcilers.resync",
			wantOut: `"10m"`,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stdout, stderr, code := s.osapi("", "config", "get", "--key", tt.key, "--json")
			s.T().Log(stderr)

			s.Zero(code)
			s.Contains(stdout, `"default":`+tt.wantOut)
		})
	}
}
