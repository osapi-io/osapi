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
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type HelpPublicTestSuite struct {
	suite.Suite
}

func (suite *HelpPublicTestSuite) TearDownTest() {
	lipgloss.SetColorProfile(termenv.Ascii)
}

// newRoot builds a small command tree with the theme applied.
func newRoot() (*cobra.Command, *cobra.Command) {
	root := &cobra.Command{Use: "osapi", Short: "test root"}
	child := &cobra.Command{
		Use:   "get",
		Short: "get a thing",
		RunE:  func(*cobra.Command, []string) error { return nil },
	}
	child.Flags().String("key", "", "the key")
	//nolint:errcheck // the flag is there
	_ = child.MarkFlagRequired("key")
	root.AddCommand(child)
	root.PersistentFlags().BoolP("json", "j", false, "Enable JSON output")

	cli.ApplyTheme(root, "1.2.3")

	return root, child
}

func (suite *HelpPublicTestSuite) TestHelp() {
	tests := []struct {
		name         string
		color        bool
		args         []string
		validateFunc func(string, error)
	}{
		{
			name: "when plain root help keeps cobra's text and no logo",
			args: []string{"--help"},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.Contains(suite.T(), out, "Usage:")
				assert.Contains(suite.T(), out, "Available Commands:")
				assert.Contains(suite.T(), out, "Flags:\n")
				assert.NotContains(suite.T(), out, "██")
				assert.NotContains(suite.T(), out, "\x1b[")
			},
		},
		{
			name:  "when colored root help draws the logo above the help",
			color: true,
			args:  []string{"--help"},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.Contains(suite.T(), out, "██")
				assert.Contains(suite.T(), out, "Usage:")
			},
		},
		{
			name:  "when colored child help has no logo",
			color: true,
			args:  []string{"get", "--help"},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.NotContains(suite.T(), out, "██")
				assert.Contains(suite.T(), out, "--key")
			},
		},
		{
			name: "when help names a command it gives the page of the command",
			args: []string{"help", "get", "--json"},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.Contains(suite.T(), out, `"path": "osapi get"`)
			},
		},
		{
			name: "when help names no command it is a usage error and prints nothing",
			args: []string{"help", "token", "generate", "--json"},
			validateFunc: func(out string, err error) {
				suite.EqualError(err, `unknown help topic "token generate" for "osapi"`)
				suite.True(cli.IsUsageError(err))
				suite.Empty(out)
			},
		},
		{
			name: "when help names a word under a command that has no such word it is a usage error",
			args: []string{"help", "get", "nosuch"},
			validateFunc: func(out string, err error) {
				suite.EqualError(err, `unknown help topic "get nosuch" for "osapi"`)
				suite.Empty(out)
			},
		},
		{
			name: "when help completes a topic it gives the commands that match",
			args: []string{"__complete", "help", "g"},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.Contains(suite.T(), out, "get\tget a thing")
			},
		},
		{
			name: "when help completes under a word that is no command it gives nothing",
			args: []string{"__complete", "help", "nosuch", ""},
			validateFunc: func(out string, err error) {
				suite.Require().NoError(err)
				assert.NotContains(suite.T(), out, "get")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			lipgloss.SetColorProfile(termenv.Ascii)
			if tc.color {
				lipgloss.SetColorProfile(termenv.TrueColor)
			}

			root, _ := newRoot()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetArgs(tc.args)

			err := root.Execute()
			tc.validateFunc(out.String(), err)
		})
	}
}

func (suite *HelpPublicTestSuite) TestIsUsageError() {
	tests := []struct {
		name string
		args []string
		err  error
		want bool
	}{
		{
			name: "when the command is unknown",
			args: []string{"gett"},
			want: true,
		},
		{
			name: "when a flag is unknown",
			args: []string{"get", "--nope"},
			want: true,
		},
		{
			name: "when a required flag is missing",
			args: []string{"get"},
			want: true,
		},
		{
			name: "when a local command's flag breaks a rule of its field",
			err:  fmt.Errorf("run: %w", &command.UsageError{Msg: "--roles is required"}),
			want: true,
		},
		{
			name: "when the error came from running the command",
			err:  errors.New("connection refused"),
			want: false,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			err := tc.err
			if err == nil {
				root, _ := newRoot()
				root.SetArgs(tc.args)
				_, err = root.ExecuteC()
				suite.Require().Error(err)
			}

			assert.Equal(suite.T(), tc.want, cli.IsUsageError(err))
		})
	}
}

func (suite *HelpPublicTestSuite) TestPrintError() {
	tests := []struct {
		name         string
		args         []string
		err          error
		json         bool
		validateFunc func(string)
	}{
		{
			name: "when a usage error prints the command's usage",
			args: []string{"get", "--nope"},
			validateFunc: func(out string) {
				assert.Contains(suite.T(), out, "[err] unknown flag: --nope")
				assert.Contains(suite.T(), out, "Usage:\n  osapi get [flags]")
				assert.Contains(suite.T(), out, "--key string")
			},
		},
		{
			name: "when a runtime error prints no usage",
			err:  errors.New("connection refused"),
			validateFunc: func(out string) {
				assert.Equal(suite.T(), "[err] connection refused\n", out)
			},
		},
		{
			name: "when json prints a plain error line",
			args: []string{"get", "--nope"},
			json: true,
			validateFunc: func(out string) {
				assert.JSONEq(
					suite.T(),
					`{"error":"unknown flag: --nope","reason":"usage_error"}`,
					out,
				)
			},
		},
		{
			name: "when json and a runtime error the code is generic",
			err:  errors.New("connection refused"),
			json: true,
			validateFunc: func(out string) {
				assert.JSONEq(
					suite.T(),
					`{"error":"connection refused","reason":"error"}`,
					out,
				)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			root, child := newRoot()
			cmd, err := child, tc.err
			if err == nil {
				root.SetArgs(tc.args)
				cmd, err = root.ExecuteC()
			}

			var out bytes.Buffer
			cli.PrintError(&out, cmd, err, tc.json)

			tc.validateFunc(out.String())
		})
	}
}

func (suite *HelpPublicTestSuite) TestUsageErrorUnwrap() {
	root, _ := newRoot()
	root.SetArgs([]string{"get", "--nope"})
	_, err := root.ExecuteC()

	assert.Equal(suite.T(), "unknown flag: --nope", fmt.Sprint(err))
	assert.NotNil(suite.T(), errors.Unwrap(err))
}

func (suite *HelpPublicTestSuite) TestHelpJSON() {
	tests := []struct {
		name         string
		args         []string
		validateFunc func(cli.HelpDocument)
	}{
		{
			name: "when the root is described it carries the error contract",
			args: []string{"--help", "--json"},
			validateFunc: func(doc cli.HelpDocument) {
				assert.Equal(suite.T(), "1.2.3", doc.Version)
				assert.Equal(suite.T(), "osapi", doc.Command.Path)
				assert.Contains(suite.T(), doc.Command.Long, `"reason"`)
				names := make([]string, 0, len(doc.Command.Subcommands))
				for _, s := range doc.Command.Subcommands {
					names = append(names, s.Name)
				}
				assert.Equal(suite.T(), []string{"completion", "get"}, names)
			},
		},
		{
			name: "when a command is described its required flag is marked",
			args: []string{"get", "--help", "--json"},
			validateFunc: func(doc cli.HelpDocument) {
				assert.Equal(suite.T(), "osapi get", doc.Command.Path)
				assert.True(suite.T(), doc.Command.Runnable)
				byName := map[string]cli.HelpFlag{}
				for _, f := range doc.Command.Flags {
					byName[f.Name] = f
				}
				assert.True(suite.T(), byName["key"].Required)
				assert.False(suite.T(), byName["key"].Inherited)
				assert.True(suite.T(), byName["json"].Inherited)
				assert.NotContains(suite.T(), byName, "hidden")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			root, child := newRoot()
			child.Flags().String("hidden", "", "not shown")
			suite.Require().NoError(child.Flags().MarkHidden("hidden"))
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetArgs(tc.args)

			suite.Require().NoError(root.Execute())

			var doc cli.HelpDocument
			suite.Require().NoError(json.Unmarshal(out.Bytes(), &doc))
			tc.validateFunc(doc)
		})
	}
}

func (suite *HelpPublicTestSuite) TestExitCode() {
	root, _ := newRoot()
	root.SetArgs([]string{"get", "--nope"})
	_, err := root.ExecuteC()

	assert.Equal(suite.T(), cli.ExitUsage, cli.ExitCode(err))
	assert.Equal(suite.T(), cli.ExitError, cli.ExitCode(errors.New("boom")))
	// The end of the run of a privileged step names the code of its kind.
	assert.Equal(suite.T(), 3, cli.ExitCode(errors.Join(command.Fail(),
		privileged.StepFailed(fmt.Errorf("x: %w", behavior.ErrInvalid)))))
	// A program that failed does not give osapi its exit code.
	exitErr := exec.Command("sh", "-c", "exit 2").Run()
	var programExit *exec.ExitError
	require.ErrorAs(suite.T(), exitErr, &programExit)
	assert.Equal(
		suite.T(),
		cli.ExitError,
		cli.ExitCode(fmt.Errorf("restart the unit: %w", exitErr)),
	)

	for status, want := range map[int]string{
		400: string(types.ReasonInvalidRequest),
		401: string(types.ReasonUnauthorized),
		403: string(types.ReasonForbidden),
		404: string(types.ReasonNotFound),
		409: string(types.ReasonConflict),
		503: string(types.ReasonServerError),
		418: cli.ReasonAPIError,
	} {
		assert.Equal(suite.T(), want, cli.APIReason(status))
	}
}

func TestHelpPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HelpPublicTestSuite))
}

func (suite *HelpPublicTestSuite) TestGuardGroups() {
	tests := []struct {
		name      string
		args      []string
		wantErr   string
		wantUsage bool
		wantHelp  bool
	}{
		{
			name:      "when a group gets a word it does not know",
			args:      []string{"group", "lst"},
			wantErr:   `unknown command "lst" for "root group"`,
			wantUsage: true,
		},
		{name: "when a group runs bare its help prints", args: []string{"group"}, wantHelp: true},
		{name: "when a subcommand runs it is untouched", args: []string{"group", "list"}},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			root := &cobra.Command{Use: "root"}
			group := &cobra.Command{Use: "group", Short: "A group"}
			group.AddCommand(&cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}})
			root.AddCommand(group)
			root.SilenceErrors = true
			root.SilenceUsage = true
			cli.GuardGroups(root)

			var out strings.Builder
			root.SetOut(&out)
			root.SetArgs(tc.args)
			_, err := root.ExecuteC()

			if tc.wantErr != "" {
				suite.EqualError(err, tc.wantErr)
				suite.Equal(tc.wantUsage, cli.IsUsageError(err))

				return
			}
			suite.NoError(err)
			if tc.wantHelp {
				suite.Contains(out.String(), "A group")
			}
			doc, err := cli.HelpJSON(group, "dev")
			suite.Require().NoError(err)
			suite.Contains(string(doc), `"runnable": false`)
		})
	}
}

func (suite *HelpPublicTestSuite) TestPlain() {
	long := strings.Repeat("word ", 20)
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "when the text has a link keeps its text",
			in:   "[File management](../features/file-management.md) tells how.",
			want: "File management tells how.",
		},
		{
			name: "when the text has code and bold removes the marks",
			in:   "Give `--var key=value` and **Uses**.",
			want: "Give --var key=value and Uses.",
		},
		{
			name: "when a paragraph is long wraps it",
			in:   strings.TrimSpace(long),
			want: strings.TrimSpace(strings.Repeat("word ", 15)) + "\n" +
				strings.TrimSpace(strings.Repeat("word ", 5)),
		},
		{
			name: "when the text has two paragraphs keeps both",
			in:   "One\ntwo.\n\nThree.",
			want: "One two.\n\nThree.",
		},
		{
			name: "when a paragraph is a list wraps each item under its text",
			in: "- `one`: " + strings.TrimSpace(strings.Repeat("word ", 16)) + "\n" +
				"- two\nmore",
			want: "- one: " + strings.TrimSpace(strings.Repeat("word ", 14)) + "\n" +
				"  word word\n- two more",
		},
		{
			name: "when a word is longer than a line keeps it whole",
			in:   strings.Repeat("x", 90) + " y",
			want: strings.Repeat("x", 90) + "\ny",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, cli.Plain(tc.in))
		})
	}
}
