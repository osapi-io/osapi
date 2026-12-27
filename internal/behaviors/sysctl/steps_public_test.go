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

package sysctl_test

import (
	"context"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// TearDownSubTest puts back the refused patterns that a row replaced.
func (s *StepsPublicTestSuite) TearDownSubTest() {
	sysctl.ResetRefused()
}

// TestWrite: root checks the parameter in a conf file before it writes it,
// also when the agent that asked skipped its own checks.
func (s *StepsPublicTestSuite) TestWrite() {
	tests := []struct {
		name    string
		content string
		// refused, when set, replaces the refused patterns.
		refused []string
		wantErr string
	}{
		{name: "when the file sets one parameter", content: "vm.swappiness = 10\n"},
		{
			// refused is a deny list: a pattern that does not parse must not
			// let a key through.
			name:    "when a refused pattern does not parse, it refuses the key",
			content: "vm.swappiness = 10\n",
			refused: []string{"["},
			wantErr: "vm.swappiness",
		},
		{
			name:    "when the file keeps the value from before",
			content: "# Before: 60\nvm.swappiness = 10\n",
		},
		{
			name:    "when the line before is not a # Before: line",
			content: "# note\nvm.swappiness = 10\n",
			wantErr: "after one # Before: line",
		},
		{
			name:    "when the value from before is not a value that apply allows",
			content: "# Before: /x\nvm.swappiness = 10\n",
			wantErr: "after one # Before: line",
		},
		{
			name:    "when the file has more than one line",
			content: "vm.swappiness = 10\nkernel.core_pattern = |/x\n",
			wantErr: "one key = value line",
		},
		{
			name:    "when the file is not a key = value line",
			content: "vm.swappiness\n",
			wantErr: "one key = value line",
		},
		{
			name:    "when the parameter makes the kernel run a program",
			content: "kernel.core_pattern = core\n",
			wantErr: "refuses this kernel parameter",
		},
		{
			name:    "when the value holds a slash",
			content: "vm.swappiness = /x\n",
			wantErr: "not a value that the apply step allows",
		},
		{
			name:    "when the value is empty",
			content: "vm.swappiness = \n",
			wantErr: "not a value that the apply step allows",
		},
		{
			name:    "when the key holds a slash",
			content: "vm/swappiness = 10\n",
			wantErr: "not a kernel parameter name",
		},
		{
			name:    "when the key is kernel.poweroff_cmd",
			content: "kernel.poweroff_cmd = x\n",
			wantErr: "refuses this kernel parameter",
		},
		{
			name:    "when the key is kernel.hotplug",
			content: "kernel.hotplug = x\n",
			wantErr: "refuses this kernel parameter",
		},
		{
			name:    "when the key is under fs.binfmt_misc",
			content: "fs.binfmt_misc.register = x\n",
			wantErr: "refuses this kernel parameter",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.refused != nil {
				sysctl.SetRefused(tc.refused)
			}
			_, err := internalbehavior.Lookup(sysctl.Behavior.Name()).
				PrivilegedStep("write").
				Run(context.Background(),
					behavior.Host{FS: memfs.New()}, managedfile.WriteInput{
						Path: "/etc/sysctl.d/osapi-vm.swappiness.conf", Content: []byte(tc.content),
						Mode: 0o644,
					})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

// TestApply: root refuses a value or a parameter that the step does not
// allow, before it runs sysctl.
func (s *StepsPublicTestSuite) TestApply() {
	tests := []struct {
		name    string
		in      sysctl.ApplyInput
		wantErr string
	}{
		{
			name:    "when the value holds a slash",
			in:      sysctl.ApplyInput{Key: "vm.swappiness", Value: "/x"},
			wantErr: "value",
		},
		{
			name:    "when the key is kernel.core_pattern",
			in:      sysctl.ApplyInput{Key: "kernel.core_pattern", Value: "core"},
			wantErr: "kernel.core_pattern",
		},
		{
			name:    "when the key is kernel.poweroff_cmd",
			in:      sysctl.ApplyInput{Key: "kernel.poweroff_cmd", Value: "x"},
			wantErr: "kernel.poweroff_cmd",
		},
		{
			name:    "when the key is kernel.hotplug",
			in:      sysctl.ApplyInput{Key: "kernel.hotplug", Value: "x"},
			wantErr: "kernel.hotplug",
		},
		{
			name:    "when the key is under fs.binfmt_misc",
			in:      sysctl.ApplyInput{Key: "fs.binfmt_misc.register", Value: "x"},
			wantErr: "fs.binfmt_misc.register",
		},
		{
			name:    "when the key is under kernel.usermodehelper",
			in:      sysctl.ApplyInput{Key: "kernel.usermodehelper.bset", Value: "x"},
			wantErr: "kernel.usermodehelper.bset",
		},
		{
			name:    "when the key is kernel.yama.ptrace_scope",
			in:      sysctl.ApplyInput{Key: "kernel.yama.ptrace_scope", Value: "0"},
			wantErr: "kernel.yama.ptrace_scope",
		},
		{
			name:    "when the key is kernel.randomize_va_space",
			in:      sysctl.ApplyInput{Key: "kernel.randomize_va_space", Value: "0"},
			wantErr: "kernel.randomize_va_space",
		},
		{
			name:    "when the key starts with fs.protected_",
			in:      sysctl.ApplyInput{Key: "fs.protected_symlinks", Value: "0"},
			wantErr: "fs.protected_symlinks",
		},
		{
			name:    "when the key is fs.suid_dumpable",
			in:      sysctl.ApplyInput{Key: "fs.suid_dumpable", Value: "2"},
			wantErr: "fs.suid_dumpable",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := internalbehavior.Lookup(sysctl.Behavior.Name()).
				PrivilegedStep("apply").
				Run(context.Background(),
					behavior.Host{FS: memfs.New()}, tc.in)
			s.ErrorContains(err, tc.wantErr)
		})
	}
}
