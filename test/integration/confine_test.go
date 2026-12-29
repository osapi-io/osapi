//go:build integration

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

package integration_test

import (
	"os"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
)

// TestConfinedCalls: the policy of the binary has a domain and a profile for
// each declared call that it confines, and the install loads them: the
// kernel has the profile of each such call on a host with AppArmor, and the
// module that semodule loaded has its domain on a host with SELinux. The
// write examples of the behaviors run each confined call in enforcing mode.
// The job of each VM fails on a denial of a domain or a profile of osapi
// (.github/scripts/int-vm.sh), and the report of verify names the example
// that ran when the policy recorded one.
func (s *BehaviorSmokeSuite) TestConfinedCalls() {
	if !serviceAgent() {
		s.T().Skip("needs root and the suite's own server under its real units")
	}
	var confined []behavior.Confinement
	for _, b := range behavior.All() {
		for _, c := range b.RootCallsOn(s.platform()) {
			conf := behavior.ConfinementOf(b.Name, c.Program)
			if b.Confines(c) && !slices.Contains(confined, conf) {
				confined = append(confined, conf)
			}
		}
	}
	s.Require().NotEmpty(confined)

	s.Run("the policy of the binary has the domain and the profile of each confined call",
		func() {
			module, stderr, code := runService("agent", "policy", "get", "--kind", "selinux")
			s.Require().NoError(exitError(code, stderr))
			profile, stderr, code := runService("agent", "policy", "get", "--kind", "apparmor")
			s.Require().NoError(exitError(code, stderr))
			for _, c := range confined {
				s.Contains(module, "(type "+c.Domain+")")
				s.Contains(profile, "profile "+c.Profile+" flags=(attach_disconnected) {")
			}
		})
	s.Run("the kernel enforces the profile of each confined call", func() {
		profiles, err := os.ReadFile("/sys/kernel/security/apparmor/profiles")
		if err != nil {
			s.T().Skip("the host has no AppArmor")
		}
		for _, c := range confined {
			s.Contains(strings.Split(string(profiles), "\n"), c.Profile+" (enforce)")
		}
	})
	s.Run("the module that semodule loaded has the domain of each confined call", func() {
		if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil {
			s.T().Skip("the host has no SELinux")
		}
		// The install writes the module there only after semodule loaded it.
		module, err := os.ReadFile(install.PolicyFile)
		s.Require().NoError(err)
		for _, c := range confined {
			s.Contains(string(module), "(type "+c.Domain+")")
		}
	})
}
