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

package packages_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/packages"
)

type RunManagerPublicTestSuite struct {
	suite.Suite
}

func (s *RunManagerPublicTestSuite) TestRunManager() {
	tests := []struct {
		name    string
		program string
		stdout  string
		stderr  string
		code    int
		err     error
		wantErr string
	}{
		{
			name:    "when the package manager exits 0",
			program: "zypper",
		},
		{
			name:    "when another process holds the lock of zypper",
			program: "zypper",
			stdout:  "System management is locked by the application with pid 4242 (zypper).\n",
			code:    7,
			wantErr: "zypper is busy: another process holds the lock of the package manager, " +
				"try again when it is done: System management is locked",
		},
		{
			name:    "when another process holds the rpm transaction lock of dnf",
			program: "dnf",
			stderr:  "Failed to obtain rpm transaction lock. Another transaction is in progress.\n",
			code:    1,
			wantErr: "dnf is busy: another process holds the lock of the package manager",
		},
		{
			name:    "when dnf fails for another reason",
			program: "dnf",
			stderr:  "No match for argument: tree\n",
			code:    1,
			wantErr: "command dnf failed with exit code 1: No match for argument: tree",
		},
		{
			name:    "when apt-get exits 7, which is not a lock",
			program: "apt-get",
			stderr:  "E: failed\n",
			code:    7,
			wantErr: "command apt-get failed with exit code 7: E: failed",
		},
		{
			name:    "when the package manager does not run",
			program: "zypper",
			err:     errors.New("the broker is down"),
			wantErr: "the broker is down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.program, []string{"refresh"}, "").
				Return(tc.stdout, tc.stderr, tc.code, tc.err)

			err := packages.RunManager(context.Background(), exec, tc.program, []string{"refresh"})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func TestRunManagerPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(RunManagerPublicTestSuite))
}
