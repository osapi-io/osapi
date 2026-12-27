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

package command_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/command"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// TestRunStep: the step run runs the program as root, and keeps its output
// short enough that the JSON of its result fits in the output of its unit.
func (s *StepsPublicTestSuite) TestRunStep() {
	mib := strings.Repeat("y\n", 1<<19)
	tests := []struct {
		name         string
		in           command.RunStepInput
		cwd          string
		answer       *behavior.CmdResult
		err          error
		validateFunc func(command.RunStepResult, error)
	}{
		{
			name:   "when the directory is empty, the program runs in /",
			in:     command.RunStepInput{Program: "echo", Args: []string{"hi"}, Timeout: 5},
			cwd:    "/",
			answer: &behavior.CmdResult{Stdout: "hi\n", ExitCode: 0, DurationMs: 2},
			validateFunc: func(got command.RunStepResult, err error) {
				s.Require().NoError(err)
				s.Equal(command.RunStepResult{Stdout: "hi\n", DurationMs: 2}, got)
			},
		},
		{
			name: "when the command wrote 2 MiB, the step keeps what fits and counts the rest",
			in:   command.RunStepInput{Program: "yes", Cwd: "/tmp"},
			cwd:  "/tmp",
			answer: &behavior.CmdResult{
				Stdout:   mib + fmt.Sprintf("\n[%d more bytes of output not kept]\n", 1<<20),
				ExitCode: 141,
			},
			validateFunc: func(got command.RunStepResult, err error) {
				s.Require().NoError(err)
				i := strings.LastIndex(got.Stdout, "\n[")
				s.Require().GreaterOrEqual(i, 0)
				var n int
				_, scanErr := fmt.Sscanf(
					got.Stdout[i:],
					"\n[%d more bytes of output not kept]\n",
					&n,
				)
				s.Require().NoError(scanErr)
				s.Equal(2<<20, i+n)
				s.Equal(141, got.ExitCode)
			},
		},
		{
			name: "when the program cannot start",
			in:   command.RunStepInput{Program: "nope"},
			cwd:  "/",
			err:  errors.New("not found"),
			validateFunc: func(_ command.RunStepResult, err error) {
				s.EqualError(err, "run nope: not found")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			e := hostmocks.NewMockExec(gomock.NewController(s.T()))
			e.EXPECT().RunCmdFull(gomock.Any(), tc.in.Program, tc.in.Args, tc.cwd, tc.in.Timeout).
				Return(tc.answer, tc.err)

			out, err := internalbehavior.Lookup(command.Behavior.Name()).PrivilegedStep("run").Run(
				context.Background(), behavior.Host{Exec: e}, tc.in)
			got, _ := out.(command.RunStepResult)
			tc.validateFunc(got, err)
		})
	}
}
