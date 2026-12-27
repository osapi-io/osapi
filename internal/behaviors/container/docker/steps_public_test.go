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

package docker_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// notKept is the line of a stream that lost n bytes.
func notKept(n int) string {
	return fmt.Sprintf("\n[%d more bytes of output not kept]\n", n)
}

// kept is the bytes of a stream that the step kept, and the bytes that its
// last line says it did not keep.
func (s *StepsPublicTestSuite) kept(
	stream string,
) (int, int) {
	i := strings.LastIndex(stream, "\n[")
	s.Require().GreaterOrEqual(i, 0)
	var n int
	_, err := fmt.Sscanf(stream[i:], "\n[%d more bytes of output not kept]\n", &n)
	s.Require().NoError(err)

	return i, n
}

// TestExecStep: the result of exec is written as JSON on the standard
// output of the unit of the step, which the broker keeps up to MaxOutput
// bytes. The step keeps each stream short enough that the JSON fits, and
// says how many bytes it did not keep.
func (s *StepsPublicTestSuite) TestExecStep() {
	// mib is 1 MiB of output, as internal/exec keeps of a stream.
	mib := strings.Repeat("y\n", 1<<19)
	tests := []struct {
		name         string
		env          string
		stdout       string
		stderr       string
		validateFunc func(docker.ExecStepResult)
	}{
		{
			name:   "when the output is short, the step keeps it",
			stdout: "hi\n",
			stderr: "warn\n",
			validateFunc: func(got docker.ExecStepResult) {
				s.Equal(docker.ExecStepResult{Stdout: "hi\n", Stderr: "warn\n"}, got)
			},
		},
		{
			name:   "when the command wrote 2 MiB, the step keeps what fits and counts the rest",
			stdout: mib + notKept(1<<20),
			stderr: "warn\n",
			validateFunc: func(got docker.ExecStepResult) {
				i, n := s.kept(got.Stdout)
				s.Equal(2<<20, i+n)
				s.Equal("warn\n", got.Stderr)
			},
		},
		{
			name:   "when each stream is long, each gets half",
			stdout: mib,
			stderr: strings.Repeat("<", 1<<20),
			validateFunc: func(got docker.ExecStepResult) {
				i, n := s.kept(got.Stdout)
				s.Equal(1<<20, i+n)
				i, n = s.kept(got.Stderr)
				s.Equal(1<<20, i+n)
			},
		},
		{
			name:   "when the stream of errors is long and the output short",
			stdout: "hi\n",
			stderr: mib,
			validateFunc: func(got docker.ExecStepResult) {
				s.Equal("hi\n", got.Stdout)
				i, n := s.kept(got.Stderr)
				s.Equal(1<<20, i+n)
			},
		},
		{
			name:   "when the command has an env file, its output fits too",
			env:    "A=1",
			stdout: mib,
			stderr: mib,
			validateFunc: func(got docker.ExecStepResult) {
				i, n := s.kept(got.Stdout)
				s.Equal(1<<20, i+n)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			e := hostmocks.NewMockExec(ctrl)
			args := []string{"exec", "--", "web", "cat"}
			if tc.env != "" {
				args = []string{"exec", "--env-file", "/dev/stdin", "--", "web", "cat"}
				e.EXPECT().RunPrivilegedCmdFull(gomock.Any(), "docker", args, tc.env).
					Return(tc.stdout, tc.stderr, 0, nil)
			} else {
				e.EXPECT().RunCmdFull(gomock.Any(), "docker", args, "", 0).
					Return(&behavior.CmdResult{Stdout: tc.stdout, Stderr: tc.stderr}, nil)
			}

			out, err := internalbehavior.Lookup(docker.Behavior.Name()).
				PrivilegedStep("exec").
				Run(context.Background(),
					behavior.Host{Exec: e},
					docker.ExecStepInput{Name: "web", Command: []string{"cat"}, Env: tc.env})

			s.Require().NoError(err)
			got := out.(docker.ExecStepResult)
			data, err := json.Marshal(got)
			s.Require().NoError(err)
			s.LessOrEqual(len(data), privileged.MaxOutput)
			tc.validateFunc(got)
		})
	}
}
