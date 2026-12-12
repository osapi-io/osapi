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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestBehavior() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the behavior is registered and valid",
			validateFunc: func() {
				assert.Same(s.T(), sysctl.Behavior, behavior.Lookup("sysctl"))
				assert.Empty(s.T(), behavior.ValidateBehavior(sysctl.Behavior))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExamples runs every example and refusal on a fake host with the Linux
// provider and checks its output and effects.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				behaviortest.Run(s.T(), sysctl.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestStepCaps: apply refuses the parameters that need CAP_SYS_PTRACE and
// CAP_SYS_RAWIO, so only reload, which sets each parameter of the files,
// has them.
func (s *BehaviorPublicTestSuite) TestStepCaps() {
	tests := []struct {
		name    string
		step    string
		want    []string
		without []string
	}{
		{
			name:    "when the step is apply",
			step:    "apply",
			want:    []string{"CAP_SYS_ADMIN", "CAP_NET_ADMIN", "CAP_MAC_ADMIN"},
			without: []string{"CAP_SYS_PTRACE", "CAP_SYS_RAWIO"},
		},
		{
			name: "when the step is reload",
			step: "reload",
			want: []string{
				"CAP_SYS_ADMIN",
				"CAP_SYS_PTRACE",
				"CAP_SYS_RAWIO",
				"CAP_NET_ADMIN",
				"CAP_MAC_ADMIN",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			step := sysctl.Behavior.PrivilegedStep(tt.step)
			s.Require().NotNil(step)
			s.ElementsMatch(tt.want, step.Caps)
			for _, c := range tt.without {
				s.NotContains(step.Caps, c)
			}
		})
	}
}

// TestUnitDevices: sysctl --system sets vm.mmap_min_addr, which needs
// CAP_SYS_RAWIO, and PrivateDevices=yes takes that capability. Only the unit
// of reload turns it off; the other steps keep the private /dev.
func (s *BehaviorPublicTestSuite) TestUnitDevices() {
	tests := []struct {
		name string
		step string
		want string
	}{
		{name: "when the step is reload", step: "reload", want: "PrivateDevices=no"},
		{name: "when the step is apply", step: "apply", want: "PrivateDevices=yes"},
		{name: "when the step writes a conf file", step: "write", want: "PrivateDevices=yes"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			step := sysctl.Behavior.PrivilegedStep(tt.step)
			s.Require().NotNil(step)
			unit := sysctl.Behavior.Unit(step.WritePaths, step.Caps, step.Relaxed...)
			s.Contains(unit, tt.want)
			s.Contains(unit, "ProtectKernelTunables=no")
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
