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
	assert.Same(s.T(), sysctl.Behavior, behavior.Lookup("sysctl"))
	assert.Empty(s.T(), behavior.ValidateBehavior(sysctl.Behavior))
}

// TestExamples runs every example and refusal on a fake host with the Debian
// provider and checks its output and effects.
func (s *BehaviorPublicTestSuite) TestExamples() {
	behaviortest.Run(s.T(), sysctl.Behavior)
}

// TestUnitDevices: sysctl --system sets vm.mmap_min_addr, which needs
// CAP_SYS_RAWIO. PrivateDevices=yes takes that capability, so the unit of a
// step of sysctl does not set it.
func (s *BehaviorPublicTestSuite) TestUnitDevices() {
	unit := sysctl.Behavior.Unit(nil, []string{"CAP_SYS_RAWIO"})

	s.Contains(unit, "PrivateDevices=no")
	s.Contains(unit, "ProtectKernelTunables=no")
}

func TestBehaviorPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
