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

//go:build !linux

package process_test

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/process"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type SignalOtherPublicTestSuite struct {
	suite.Suite
}

func TestSignalOtherPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SignalOtherPublicTestSuite))
}

// TestSendSignal: a host that is not Linux signals no process.
func (s *SignalOtherPublicTestSuite) TestSendSignal() {
	tests := []struct {
		name   string
		pid    int
		wantIs error
	}{
		{name: "when the host is not Linux", pid: 1, wantIs: behavior.ErrUnsupported},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.ErrorIs(process.SendSignal(tc.pid, syscall.SIGTERM), tc.wantIs)
		})
	}
}
