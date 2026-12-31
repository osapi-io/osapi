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
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/cli"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// AgentTestSuite holds that the agent keeps its keys in a directory of its
// own. A default of /etc/osapi/pki, the controller's and the NATS server's,
// made an agent that had keys there from an older install sign with them,
// so the controller refused each of its results (osapi-io/osapi#1393).
type AgentTestSuite struct {
	suite.Suite

	// args and stdin are what a row of TestAgentPrivileged changes.
	args  []string
	stdin *os.File
}

func (s *AgentTestSuite) TestAgentKeyDirIsItsOwn() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the key directory of the agent is its own, not that of the controller or of NATS",
			validateFunc: func() {
				s.Equal("/var/lib/osapi/agent/pki", agentcmd.Defaults.PKI.KeyDir)
				s.NotEqual(controllercmd.Defaults.PKI.KeyDir, agentcmd.Defaults.PKI.KeyDir)
				s.NotEqual(natsserver.Defaults.Server.KeyDir, agentcmd.Defaults.PKI.KeyDir)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// SetupSubTest keeps what a row of TestAgentPrivileged changes.
func (s *AgentTestSuite) SetupSubTest() {
	s.args, s.stdin = os.Args, os.Stdin
}

// TearDownSubTest puts back what a row of TestAgentPrivileged changed.
func (s *AgentTestSuite) TearDownSubTest() {
	os.Args = s.args
	os.Stdin = s.stdin
	rootCmd.SetArgs(nil)
	rootCmd.SetIn(nil)
}

// refuseIn is the input of the step refuse of the behavior cmdprivtest.
type refuseIn struct{}

// cmdPrivTest is a behavior of the tests, whose step refuse refuses its
// input as a provider does, with behavior.ErrInvalid.
// The migrations of the tests of migrate: one that moves a file, one that
// is done, and one that fails.
var (
	_ = migration.Register(migration.Define(1, "acme.cmd-move", "v1.2.0", "Move", nil,
		func(context.Context, migration.Host) ([]migration.Change, error) {
			return []migration.Change{
				{Path: "/var/lib/acme/old", Does: "move to /var/lib/acme/new"},
			}, nil
		}))
	_ = migration.Register(migration.Define(2, "acme.cmd-done", "v1.2.0", "Move", nil,
		func(context.Context, migration.Host) ([]migration.Change, error) { return nil, nil }))
	_ = migration.Register(migration.Define(3, "acme.cmd-fail", "v1.2.0", "Move", nil,
		func(context.Context, migration.Host) ([]migration.Change, error) {
			return nil, errors.New("no disk")
		}))
)

var cmdPrivTest = behavior.Register(behavior.Define("cmdprivtest", "A step that refuses",
	behavior.Node, behavior.Internal,
	behavior.Privileged("refuse", func(context.Context, host.Host, refuseIn) (struct{}, error) {
		return struct{}{}, fmt.Errorf("/etc/x: a directory, not a file: %w", behavior.ErrInvalid)
	}),
))

// TestAgentPrivileged: osapi agent privileged serve and run run as root,
// and only the broker starts them. They read no config file and no
// environment of the agent, and help does not list them.
func (s *AgentTestSuite) TestAgentPrivileged() {
	tests := []struct {
		name string
		args []string
		// setup prepares the row, and gives the standard input.
		setup func() *os.File
		// validateFunc checks the error and the output of the command.
		validateFunc func(err error, out string)
	}{
		{
			name: "when run gets a config file that does not parse, it reads none",
			args: []string{"agent", "privileged", "run", "nosuch", "step"},
			setup: func() *os.File {
				bad := filepath.Join(s.T().TempDir(), "osapi.yaml")
				s.Require().NoError(os.WriteFile(bad, []byte(":\tnot yaml"), 0o600))
				s.T().Setenv("OSAPI_OSAPIFILE", bad)
				os.Args = []string{
					"osapi",
					"agent",
					"privileged",
					"run",
					"nosuch",
					"step",
					"-f",
					bad,
				}
				s.True(skipConfig())
				rootCmd.SetIn(strings.NewReader("{}"))

				return nil
			},
			validateFunc: func(err error, out string) {
				// The broker passes the standard error on as the error of
				// the step: it is the bare error, with no mark.
				s.ErrorIs(err, clicommand.FailedError{})
				s.Equal("no behavior nosuch\n", out)
			},
		},
		{
			name: "when a step refuses its input, run exits with the code of invalid",
			args: []string{"agent", "privileged", "run", cmdPrivTest.Name, "refuse"},
			setup: func() *os.File {
				rootCmd.SetIn(strings.NewReader("{}"))

				return nil
			},
			validateFunc: func(err error, out string) {
				s.ErrorIs(err, clicommand.FailedError{})
				s.Equal(3, cli.ExitCode(err))
				s.Equal("/etc/x: a directory, not a file: invalid input\n", out)
			},
		},
		{
			name:  "when migrate names a migration of the build, it prints the changes of its apply",
			args:  []string{"agent", "privileged", "migrate", "acme.cmd-move"},
			setup: func() *os.File { return nil },
			validateFunc: func(err error, out string) {
				s.Require().NoError(err)
				s.JSONEq(`[{"path":"/var/lib/acme/old","does":"move to /var/lib/acme/new"}]`, out)
			},
		},
		{
			name:  "when the apply of the migration changes nothing, it prints an empty list",
			args:  []string{"agent", "privileged", "migrate", "acme.cmd-done"},
			setup: func() *os.File { return nil },
			validateFunc: func(err error, out string) {
				s.Require().NoError(err)
				s.JSONEq(`[]`, out)
			},
		},
		{
			name:  "when the apply of the migration fails, it is the error",
			args:  []string{"agent", "privileged", "migrate", "acme.cmd-fail"},
			setup: func() *os.File { return nil },
			validateFunc: func(err error, _ string) {
				s.EqualError(err, "no disk")
			},
		},
		{
			name:  "when migrate names no migration of the build, it is the error",
			args:  []string{"agent", "privileged", "migrate", "acme.nosuch"},
			setup: func() *os.File { return nil },
			validateFunc: func(err error, _ string) {
				s.ErrorContains(
					err,
					"no migration acme.nosuch: osapi dsl migration list has each one",
				)
			},
		},
		{
			name: "when serve gets standard input that is not a Unix socket",
			args: []string{"agent", "privileged", "serve"},
			setup: func() *os.File {
				f, err := os.CreateTemp(s.T().TempDir(), "stdin")
				s.Require().NoError(err)

				return f
			},
			validateFunc: func(err error, _ string) {
				s.ErrorContains(err, "the peer of the socket")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if f := tc.setup(); f != nil {
				os.Stdin = f
			}
			var out bytes.Buffer
			rootCmd.SetArgs(tc.args)
			rootCmd.SetOut(&out)
			rootCmd.SetErr(&out)

			tc.validateFunc(rootCmd.Execute(), out.String())

			c, _, err := rootCmd.Find(tc.args[:3])
			s.Require().NoError(err)
			s.True(c.Hidden)
		})
	}
}

func TestAgentTestSuite(t *testing.T) {
	suite.Run(t, new(AgentTestSuite))
}
