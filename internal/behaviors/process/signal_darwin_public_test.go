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

//go:build darwin

package process_test

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/process"
)

type SignalPublicTestSuite struct {
	suite.Suite
}

func TestSignalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SignalPublicTestSuite))
}

func (s *SignalPublicTestSuite) TestSendSignal() {
	tests := []struct {
		name string
		// child signals a child that the test starts, in place of pid.
		child   bool
		pid     int
		wantIs  error
		wantErr string
	}{
		{name: "when the process is a child of the test", child: true},
		{
			name:   "when the process is osapi's own program",
			pid:    os.Getpid(),
			wantIs: process.ErrRefused,
		},
		{name: "when the process is not there", pid: 999999, wantErr: "process 999999"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			pid := tc.pid
			var cmd *exec.Cmd
			if tc.child {
				cmd = exec.Command("sleep", "30")
				s.Require().NoError(cmd.Start())
				pid = cmd.Process.Pid
			}
			err := process.SendSignal(pid, syscall.SIGTERM)
			switch {
			case tc.wantIs != nil:
				s.ErrorIs(err, tc.wantIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.NoError(err)
				s.Error(cmd.Wait())
			}
		})
	}
}
