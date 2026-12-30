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

package exec_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/exec"
)

type RunPrivilegedCmdFullPublicTestSuite struct {
	suite.Suite
}

func (s *RunPrivilegedCmdFullPublicTestSuite) TestRunPrivilegedCmdFull() {
	tests := []struct {
		name         string
		cmd          string
		args         []string
		stdin        string
		validateFunc func(out string, errOut string, code int, err error)
	}{
		{
			name: "when the command writes both and exits with a code, they are apart",
			cmd:  "/bin/sh",
			args: []string{"-c", "echo out; echo err >&2; exit 3"},
			validateFunc: func(out string, errOut string, code int, err error) {
				s.Require().NoError(err)
				s.Equal("out\n", out)
				s.Equal("err\n", errOut)
				s.Equal(3, code)
			},
		},
		{
			name:  "when stdin is set, it goes to the standard input of the command",
			cmd:   "cat",
			stdin: "A=1\n",
			validateFunc: func(out string, _ string, code int, err error) {
				s.Require().NoError(err)
				s.Equal("A=1\n", out)
				s.Equal(0, code)
			},
		},
		{
			name: "when the program does not start, it is the error",
			cmd:  "/nonexistent/osapi-probe",
			validateFunc: func(_ string, _ string, _ int, err error) {
				s.ErrorContains(err, "failed to execute command")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			e := exec.New(slog.Default(), 10*time.Minute)
			tt.validateFunc(e.RunPrivilegedCmdFull(context.Background(), tt.cmd, tt.args, tt.stdin))
		})
	}
}

func TestRunPrivilegedCmdFullPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RunPrivilegedCmdFullPublicTestSuite))
}
