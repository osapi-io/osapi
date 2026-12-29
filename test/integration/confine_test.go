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

	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
)

// TestConfinedCalls: the policy of the binary has a domain and a profile for
// each declared call that it confines, and the install loads them: the
// kernel has the profile of each such call on a host with AppArmor, and the
// module that semodule loaded has its domain on a host with SELinux. The
// module holds the calls of the SELinux families and the AppArmor file those
// of Debian, on each host. The write examples of the behaviors run each
// confined call in enforcing mode. The job of each VM fails on a denial of a
// domain or a profile of osapi (.github/scripts/int-vm.sh), and the report of
// verify names the example that ran when the policy recorded one.
func (s *BehaviorSmokeSuite) TestConfinedCalls() {
	if !serviceAgent() {
		s.T().Skip("needs root and the suite's own server under its real units")
	}
	domains := confinedOn(family.RHEL, family.Fedora, family.SUSE)
	profiles := confinedOn(family.Debian)
	s.Require().NotEmpty(domains)
	s.Require().NotEmpty(profiles)

	s.Run("the policy of the binary has the domain and the profile of each confined call",
		func() {
			module, stderr, code := runService("agent", "policy", "get", "--kind", "selinux")
			s.Require().NoError(exitError(code, stderr))
			profile, stderr, code := runService("agent", "policy", "get", "--kind", "apparmor")
			s.Require().NoError(exitError(code, stderr))
			for _, c := range domains {
				s.Contains(module, "(type "+c.Domain+")")
			}
			for _, c := range profiles {
				s.Contains(profile, "profile "+c.Profile+" flags=(attach_disconnected) {")
			}
		})
	s.Run("the kernel enforces the profile of each confined call", func() {
		loaded, err := os.ReadFile("/sys/kernel/security/apparmor/profiles")
		if err != nil {
			s.T().Skip("the host has no AppArmor")
		}
		for _, c := range profiles {
			s.Contains(strings.Split(string(loaded), "\n"), c.Profile+" (enforce)")
		}
	})
	s.Run("the module that semodule loaded has the domain of each confined call", func() {
		if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil {
			s.T().Skip("the host has no SELinux")
		}
		// The install writes the module there only after semodule loaded it.
		module, err := os.ReadFile(install.PolicyFile)
		s.Require().NoError(err)
		for _, c := range domains {
			s.Contains(string(module), "(type "+c.Domain+")")
		}
	})
}

// confinedOn are the confinements of the calls that the policy confines on
// the platforms, each one time.
func confinedOn(
	platforms ...behavior.PlatformName,
) []behavior.Confinement {
	var out []behavior.Confinement
	for _, b := range behavior.All() {
		for _, p := range platforms {
			for _, c := range b.RootCallsOn(p) {
				conf := behavior.ConfinementOf(b.Name, c.Program)
				if b.Confines(c) && !slices.Contains(out, conf) {
					out = append(out, conf)
				}
			}
		}
	}

	return out
}
