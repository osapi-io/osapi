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

package cli_test

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/wiring"
)

type RootPublicTestSuite struct {
	suite.Suite
}

func TestRootPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(RootPublicTestSuite))
}

func (s *RootPublicTestSuite) TearDownSubTest() {
	cli.ResetErrOut()
	//nolint:errcheck // it clears the errors of a row, which checks its own
	_ = wiring.Take()
}

// execTree is a root with a command for each way that a command ends.
func execTree() *cobra.Command {
	root := &cobra.Command{Use: "osapi", SilenceErrors: true, SilenceUsage: true}
	run := func(name string, fn func(*cobra.Command) error) {
		root.AddCommand(&cobra.Command{
			Use:  name,
			RunE: func(c *cobra.Command, _ []string) error { return fn(c) },
		})
	}
	run("ok", func(*cobra.Command) error { return nil })
	run("fatal", func(*cobra.Command) error {
		return cli.Fatal("invalid config", errors.New("not yaml"),
			slog.String("osapiFile", "bad.yaml"))
	})
	run("reported", func(*cobra.Command) error {
		cli.HandleError(errors.New("no such file"))

		return nil
	})
	run("failed", func(*cobra.Command) error { return command.Fail() })
	run("broke", func(*cobra.Command) error { return errors.New("it broke") })
	// signal sends the process sig, and waits for the context of the
	// command to end.
	signal := func(sig os.Signal) func(*cobra.Command) error {
		return func(c *cobra.Command) error {
			p, err := os.FindProcess(os.Getpid())
			if err != nil {
				return err
			}
			if err := p.Signal(sig); err != nil {
				return err
			}
			select {
			case <-c.Context().Done():
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("the signal did not end the context")
			}
		}
	}
	run("interrupt", signal(os.Interrupt))
	run("terminate", signal(syscall.SIGTERM))

	return root
}

func (s *RootPublicTestSuite) TestExecute() {
	tests := []struct {
		name string
		args []string
		json bool
		// setup prepares the row.
		setup        func()
		validateFunc func(code int, stderr string, errOut string, ended bool)
	}{
		{
			name: "when the command succeeds it is 0",
			args: []string{"ok"},
			validateFunc: func(code int, stderr string, _ string, ended bool) {
				s.Equal(cli.ExitOK, code)
				s.Empty(stderr)
				s.True(ended)
			},
		},
		{
			name: "when the commands are built wrong it is 1, and no command runs",
			args: []string{"ok"},
			setup: func() {
				wiring.Report(errors.New("group token registered twice"))
			},
			validateFunc: func(code int, stderr string, _ string, ended bool) {
				s.Equal(cli.ExitError, code)
				s.Equal("osapi is built wrong: group token registered twice\n", stderr)
				s.False(ended)
			},
		},
		{
			name: "when the config file does not load it prints the fatal error, and is 1",
			args: []string{"fatal"},
			validateFunc: func(code int, _ string, errOut string, ended bool) {
				s.Equal(cli.ExitError, code)
				s.Contains(errOut, "invalid config: not yaml")
				s.Contains(errOut, "osapiFile: bad.yaml")
				s.True(ended)
			},
		},
		{
			name: "when a command reports its failure through HandleError it is 1",
			args: []string{"reported"},
			validateFunc: func(code int, _ string, errOut string, _ bool) {
				s.Equal(cli.ExitError, code)
				s.Contains(errOut, "no such file")
			},
		},
		{
			name: "when the output of a command says what failed it prints nothing more, and is 1",
			args: []string{"failed"},
			validateFunc: func(code int, stderr string, errOut string, _ bool) {
				s.Equal(cli.ExitError, code)
				s.Empty(stderr)
				s.Empty(errOut)
			},
		},
		{
			name: "when a command returns an error it prints it, and is 1",
			args: []string{"broke"},
			validateFunc: func(code int, stderr string, _ string, _ bool) {
				s.Equal(cli.ExitError, code)
				s.Contains(stderr, "it broke")
			},
		},
		{
			name: "when a command returns an error with --json it prints the error document",
			args: []string{"broke"},
			json: true,
			validateFunc: func(code int, stderr string, _ string, _ bool) {
				s.Equal(cli.ExitError, code)
				s.JSONEq(`{"error":"it broke","reason":"error"}`, stderr)
			},
		},
		{
			name: "when the arguments name no command it is 2",
			args: []string{"nosuch"},
			validateFunc: func(code int, stderr string, _ string, _ bool) {
				s.Equal(cli.ExitUsage, code)
				s.Contains(stderr, `unknown command "nosuch"`)
			},
		},
		{
			name: "when the process gets an interrupt it ends the context of the command",
			args: []string{"interrupt"},
			validateFunc: func(code int, stderr string, _ string, _ bool) {
				s.Equal(cli.ExitOK, code)
				s.Empty(stderr)
			},
		},
		{
			name: "when the process gets a SIGTERM it ends the context of the command",
			args: []string{"terminate"},
			validateFunc: func(code int, stderr string, _ string, _ bool) {
				s.Equal(cli.ExitOK, code)
				s.Empty(stderr)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			//nolint:errcheck // it clears the errors of an earlier row
			_ = wiring.Take()
			if tc.setup != nil {
				tc.setup()
			}
			var stderr, errOut bytes.Buffer
			cli.SetErrOut(&errOut)
			root := execTree()
			root.SetArgs(tc.args)
			ended := false

			code := cli.Execute(root, &stderr, func() bool { return tc.json },
				func() { ended = true })

			tc.validateFunc(code, stderr.String(), errOut.String(), ended)
		})
	}
}

// configTree is a root with a command that reads the config and commands
// that read none.
func configTree() *cobra.Command {
	root := &cobra.Command{Use: "osapi"}
	root.PersistentFlags().StringP("osapi-file", "f", "", "the config file")
	leaf := func(parent *cobra.Command, name string) *cobra.Command {
		c := &cobra.Command{Use: name, Run: func(*cobra.Command, []string) {}}
		parent.AddCommand(c)

		return c
	}
	leaf(root, "version")
	leaf(leaf(root, "config"), "list")
	leaf(leaf(leaf(root, "client"), "config"), "update")

	return root
}

func (s *RootPublicTestSuite) TestSkipsConfig() {
	paths := map[string]bool{"osapi version": true, "osapi config": true}

	tests := []struct {
		name         string
		args         []string
		validateFunc func(skips bool)
	}{
		{
			name:         "when the command is in the paths it reads no config",
			args:         []string{"version"},
			validateFunc: func(skips bool) { s.True(skips) },
		},
		{
			name:         "when a command above it is in the paths it reads no config",
			args:         []string{"config", "list"},
			validateFunc: func(skips bool) { s.True(skips) },
		},
		{
			name:         "when a flag comes before the command it finds the command",
			args:         []string{"-f", "osapi.yaml", "config", "list"},
			validateFunc: func(skips bool) { s.True(skips) },
		},
		{
			name:         "when only a name of its path is in the paths it reads the config",
			args:         []string{"client", "config", "update"},
			validateFunc: func(skips bool) { s.False(skips) },
		},
		{
			name:         "when the arguments name no command it reads the config",
			args:         []string{"nosuch"},
			validateFunc: func(skips bool) { s.False(skips) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(cli.SkipsConfig(configTree(), tc.args, paths))
		})
	}
}
