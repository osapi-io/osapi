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
	"os/exec"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
)

// TestConfinedCalls: the policy of the binary has a domain and a profile for
// each declared call and each privileged step, and the install loads them:
// the kernel has the profile of each one on a host with AppArmor, and the
// module that semodule loaded has its domain on a host with SELinux. A call
// of a program with an SELinux domain of its own, such as dnf, keeps it. The
// module holds the units of the SELinux families and the AppArmor file those
// of Debian, on each host. The write examples of the behaviors run each call
// and step in enforcing mode, and a read of install runs its step compare,
// which reads the files of the trust, and its step plan, which reads none of
// them. The job of each VM fails on a denial of a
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

	s.Run("the policy of the binary has the domain and the profile of each call and step",
		func() {
			module, stderr, code := runService("agent", "policy", "get", "--kind", "selinux")
			s.Require().NoError(exitError(code, stderr))
			profile, stderr, code := runService("agent", "policy", "get", "--kind", "apparmor")
			s.Require().NoError(exitError(code, stderr))
			for _, c := range domains {
				if !c.Own {
					s.Contains(module, "(type "+c.Domain+")")
				}
			}
			for _, c := range profiles {
				s.Contains(profile, "profile "+c.Profile+" flags=(")
			}
			// The trust domain of install is the one profile that is
			// unconfined.
			trust := behavior.StepConfinementOf("install", "install")
			s.Contains(profile, "profile "+trust.Profile+" flags=(unconfined) {")
			s.Contains(module, "(typeattributeset unconfined_domain_type ("+trust.Domain+"))")
		})
	s.Run("the kernel enforces the profile of each call and step", func() {
		loaded, err := os.ReadFile("/sys/kernel/security/apparmor/profiles")
		if err != nil {
			s.T().Skip("the host has no AppArmor")
		}
		lines := strings.Split(string(loaded), "\n")
		// Only the trust domain of install loads unconfined.
		trust := []string{
			behavior.StepConfinementOf("install", "install").Profile,
			behavior.StepConfinementOf("install", "uninstall").Profile,
		}
		for _, c := range profiles {
			s.Run(c.Profile, func() {
				mode := " (enforce)"
				if slices.Contains(trust, c.Profile) {
					mode = " (unconfined)"
				}
				s.Contains(lines, c.Profile+mode)
			})
		}
	})
	s.Run("the module that semodule loaded has the domain of each call and step", func() {
		if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil {
			s.T().Skip("the host has no SELinux")
		}
		// The install writes the module there only after semodule loaded it.
		module, err := os.ReadFile(install.PolicyFile)
		s.Require().NoError(err)
		for _, c := range domains {
			if !c.Own {
				s.Contains(string(module), "(type "+c.Domain+")")
			}
		}
	})
	s.Run("a broad domain does not write a file of the trust", func() {
		// The name osapi-int-deny marks the denial that this test makes, which
		// the job of the VM does not count (.github/scripts/int-vm.sh).
		broad := behavior.StepConfinementOf("command", "run")
		target := install.AgentKeyDir + "/osapi-int-deny"
		args := []string{
			"--wait", "--pipe", "--collect", "--quiet",
			"--property=AppArmorProfile=" + broad.Profile,
		}
		if _, err := os.Stat("/sys/fs/selinux/enforce"); err == nil {
			args = append(args, "--property=SELinuxContext=system_u:system_r:"+broad.Domain+":s0")
		} else if _, err := os.Stat("/sys/kernel/security/apparmor/profiles"); err != nil {
			s.T().Skip("the host has no SELinux and no AppArmor")
		}
		args = append(args, "/bin/sh", "-c", "echo x > "+target)
		out, err := exec.Command("systemd-run", args...).CombinedOutput()
		s.Error(err)
		s.Contains(string(out), "Permission denied")
		_, serr := os.Stat(target)
		s.True(os.IsNotExist(serr))
	})
	s.Run("install get compares the files of the trust in the step compare", func() {
		if !serviceServer() {
			s.T().Skip("needs NATS and the controller of the suite's own server on this host")
		}
		// The step compare reads the keys of the signer, the store of NATS and
		// nats-auth for the plan. The domain of the step plan, which runs each
		// program, denies them, so a denial fails the job of the VM.
		b := behavior.Lookup("install")
		s.Require().NotNil(b)
		m := b.Method("get")
		s.Require().NotNil(m)
		in := install.GetInput{Components: []install.Part{install.NATS, install.Controller}}
		for _, r := range s.results(commandLine(b, m, in)) {
			s.Equal("ok", r["status"])
			// The install of the suite made the directory of the signer, so
			// compare gives it as the install writes it, and the plan has no
			// change of it.
			s.Contains(r["steps"], map[string]any{
				"behavior": "directory", "method": "update", "item": install.SignerDir,
				"changed": false,
			})
		}
	})
}

// confinedOn are the confinements of the calls and the steps on the
// platforms, each one time.
func confinedOn(
	platforms ...behavior.PlatformName,
) []behavior.Confinement {
	var out []behavior.Confinement
	add := func(c behavior.Confinement) {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	for _, b := range behavior.All() {
		for _, p := range platforms {
			for _, c := range b.RootCallsOn(p) {
				add(behavior.ConfinementOf(b.Name, c.Program))
			}
			for _, st := range b.StepsOn(p) {
				add(behavior.StepConfinementOf(b.Name, st.Name))
			}
		}
	}

	return out
}
