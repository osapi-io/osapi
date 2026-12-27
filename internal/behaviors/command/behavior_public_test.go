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
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/command"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

// TestPermissions: exec is command:execute and admin only, and shell is
// command:shell, which the shell verb makes admin only.
func (s *BehaviorPublicTestSuite) TestPermissions() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "exec and shell have their own permissions and paths",
			validateFunc: func() {
				exec := internalbehavior.Lookup(command.Behavior.Name()).Method("exec")
				shell := internalbehavior.Lookup(command.Behavior.Name()).Method("shell")
				s.Equal(
					"command:execute",
					string(
						internalbehavior.Lookup(command.Behavior.Name()).
							Permission(exec.PermissionVerb()),
					),
				)
				s.True(exec.Admin)
				s.Equal(
					"command:shell",
					string(
						internalbehavior.Lookup(command.Behavior.Name()).
							Permission(shell.PermissionVerb()),
					),
				)
				s.Equal(
					"/api/node/{hostname}/command/exec",
					internalbehavior.Lookup(command.Behavior.Name()).Path(exec),
				)
				s.Equal(
					"/api/node/{hostname}/command/shell",
					internalbehavior.Lookup(command.Behavior.Name()).Path(shell),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExamples runs every example and refusal on a fake host with each
// platform's provider, through the methods.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				extensiontest.Check(s.T(), command.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
