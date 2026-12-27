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

package process_test

import (
	"context"
	"syscall"
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/process"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// TestSignal: root refuses each PID below 2 or above the largest pid_t,
// and each signal that osapi does
// not send, also when the agent that asked skipped its own checks.
func (s *StepsPublicTestSuite) TestSignal() {
	tests := []struct {
		name    string
		in      process.StepInput
		wantSig syscall.Signal
		wantErr string
	}{
		{
			name: "when the process may get the signal",
			in:   process.StepInput{PID: 1234, Signal: "HUP"}, wantSig: syscall.SIGHUP,
		},
		{
			name: "when the PID is 1", in: process.StepInput{PID: 1, Signal: "TERM"},
			wantErr: "refuses this process",
		},
		{
			name: "when the PID is 0", in: process.StepInput{PID: 0, Signal: "TERM"},
			wantErr: "refuses this process",
		},
		{
			name:    "when the PID is above the largest pid_t",
			in:      process.StepInput{PID: 4294967297, Signal: "TERM"},
			wantErr: "refuses this process",
		},
		{
			name: "when the PID is negative", in: process.StepInput{PID: -1, Signal: "TERM"},
			wantErr: "never starts with -",
		},
		{
			name:    "when osapi does not send the signal",
			in:      process.StepInput{PID: 1234, Signal: "STOP"},
			wantErr: "does not match",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got syscall.Signal
			process.SetSend(func(_ int, sig syscall.Signal) error {
				got = sig

				return nil
			})
			_, err := internalbehavior.Lookup(process.Behavior.Name()).
				PrivilegedStep("signal").
				Run(context.Background(),
					behavior.Host{}, tc.in)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Zero(got)

				return
			}
			s.NoError(err)
			s.Equal(tc.wantSig, got)
		})
	}
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	process.ResetSend()
}
