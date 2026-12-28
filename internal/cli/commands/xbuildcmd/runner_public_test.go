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

package xbuildcmd_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
)

type RunnerPublicTestSuite struct {
	suite.Suite
}

// TestRun runs real commands: the go command of the test, and the commands
// of the shell.
func (s *RunnerPublicTestSuite) TestRun() {
	tests := []struct {
		name         string
		env          []string
		cmd          string
		args         []string
		validateFunc func(out []byte, err error)
	}{
		{
			name: "when the command passes, it gives its output, with the environment",
			env:  []string{"XBUILD_TEST=on"},
			cmd:  "sh",
			args: []string{"-c", "echo $XBUILD_TEST $GOWORK"},
			validateFunc: func(out []byte, err error) {
				s.Require().NoError(err)
				s.Equal("on off\n", string(out))
			},
		},
		{
			name: "when the command fails, the error has its standard error",
			cmd:  "sh",
			args: []string{"-c", "echo broken >&2; exit 3"},
			validateFunc: func(_ []byte, err error) {
				s.EqualError(err, "exec sh: exit status 3: broken")
			},
		},
		{
			name: "when the command fails with no standard error, the error has its status",
			cmd:  "sh",
			args: []string{"-c", "exit 4"},
			validateFunc: func(_ []byte, err error) {
				s.EqualError(err, "exec sh: exit status 4")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(xbuildcmd.Run(context.Background(), tt.env, tt.cmd, tt.args...))
		})
	}
}

// TestRunBare runs the commands of the shell.
func (s *RunnerPublicTestSuite) TestRunBare() {
	tests := []struct {
		name         string
		env          []string
		validateFunc func(out []byte, err error)
	}{
		{
			name: "when the command passes, it has only the variables of env",
			env:  []string{"XBUILD_TEST=on"},
			validateFunc: func(out []byte, err error) {
				s.Require().NoError(err)
				s.Equal("on/\n", string(out))
			},
		},
		{
			name: "when env is empty, the command has no variable of this process",
			validateFunc: func(out []byte, err error) {
				s.Require().NoError(err)
				s.Equal("/\n", string(out))
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(xbuildcmd.RunBare(context.Background(), tt.env, "sh",
				"-c", "echo $XBUILD_TEST/$HOME"))
		})
	}
}

func TestRunnerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RunnerPublicTestSuite))
}
