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
	"regexp"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/packages"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type RunManagerPublicTestSuite struct {
	suite.Suite
}

func (s *RunManagerPublicTestSuite) TestRunManager() {
	const (
		reading = "Reading package lists...\nBuilding dependency tree...\n" +
			"Reading state information...\n"
		refresh = "the package index of the host does not have it or is old: refresh the index " +
			"with osapi client node package updates update, then try again: " +
			"command apt-get failed with exit code 100: "
	)
	install := []string{"install", "-y", "--", "tree"}
	tests := []struct {
		name    string
		program string
		// args are the arguments, or refresh.
		args    []string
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
			name:    "when the index of apt-get does not have the package",
			program: "apt-get",
			args:    install,
			stdout:  reading,
			stderr:  "E: Unable to locate package tree\n",
			code:    100,
			wantErr: refresh + reading + "E: Unable to locate package tree",
		},
		{
			name:    "when the index of apt-get has only the name of the package",
			program: "apt-get",
			args:    install,
			stdout: reading + "Package tree is not available, but is referred to by another " +
				"package.\nThis may mean that the package is missing, has been obsoleted, or\n" +
				"is only available from another source\n\n",
			stderr:  "E: Package 'tree' has no installation candidate\n",
			code:    100,
			wantErr: refresh,
		},
		{
			name:    "when the index of apt-get does not have the version",
			program: "apt-get",
			args:    install,
			stdout:  reading,
			stderr:  "E: Version '2.1.1-3' for 'tree' was not found\n",
			code:    100,
			wantErr: refresh,
		},
		{
			name:    "when the mirror does not have the file of the index",
			program: "apt-get",
			args:    install,
			stdout: reading + "Err:1 http://archive.example.com/ubuntu noble/universe arm64 tree " +
				"arm64 2.1.1-2\n  404  Not Found [IP: 192.0.2.10 80]\n",
			stderr: "E: Failed to fetch http://archive.example.com/ubuntu/pool/universe/t/tree/" +
				"tree_2.1.1-2_arm64.deb  404  Not Found [IP: 192.0.2.10 80]\n" +
				"E: Unable to fetch some archives, maybe run apt-get update or try with " +
				"--fix-missing?\n",
			code:    100,
			wantErr: refresh,
		},
		{
			name:    "when apt-get install fails for another reason, its error is as it is",
			program: "apt-get",
			args:    install,
			stderr:  "E: You don't have enough free space in /var/cache/apt/archives/.\n",
			code:    100,
			wantErr: "command apt-get failed with exit code 100: E: You don't have enough",
		},
		{
			name:    "when the refresh of the index fails, it does not say to refresh",
			program: "apt-get",
			args:    []string{"update"},
			stderr: "E: The repository 'http://archive.example.com/ubuntu noble Release' " +
				"was not found.\n",
			code:    100,
			wantErr: "command apt-get failed with exit code 100: E: The repository",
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
			args := tc.args
			if args == nil {
				args = []string{"refresh"}
			}
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			exec.EXPECT().RunPrivilegedCmdFull(gomock.Any(), tc.program, args, "").
				Return(tc.stdout, tc.stderr, tc.code, tc.err)

			err := packages.RunManager(context.Background(), exec, tc.program, args)
			if tc.wantErr != "" {
				s.Require().Error(err)
				s.Regexp("^"+regexp.QuoteMeta(tc.wantErr), err.Error())

				return
			}
			s.NoError(err)
		})
	}
}

func TestRunManagerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RunManagerPublicTestSuite))
}
