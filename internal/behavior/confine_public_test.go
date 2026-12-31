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

package behavior_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type ConfinePublicTestSuite struct {
	suite.Suite
}

func TestConfinePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ConfinePublicTestSuite))
}

func (s *ConfinePublicTestSuite) TestConfinementOf() {
	tests := []struct {
		name    string
		owner   string
		program string
		want    behavior.Confinement
	}{
		{
			name:    "when the names are words, the domain and the profile hold them",
			owner:   "ntp",
			program: "systemctl",
			want: behavior.Confinement{
				Domain:  "osapi_call_ntp_systemctl_t",
				Profile: "osapi-call-ntp-systemctl",
			},
		},
		{
			name:    "when a name has a dot or a dash, the domain has _ in its place",
			owner:   "acme.Backup",
			program: "update-ca-certificates",
			want: behavior.Confinement{
				Domain:  "osapi_call_acme_backup_update_ca_certificates_t",
				Profile: "osapi-call-acme.backup-update-ca-certificates",
			},
		},
		{
			name:    "when a name has a character of the syntax of a profile, it is -",
			owner:   "acme",
			program: "a+b{c}",
			want: behavior.Confinement{
				Domain:  "osapi_call_acme_a_b_c__t",
				Profile: "osapi-call-acme-a-b-c-",
			},
		},
		{
			name:    "when the program has its own SELinux domain, the call keeps it",
			owner:   "package",
			program: "dnf",
			want: behavior.Confinement{
				Domain: "rpm_t", Profile: "osapi-call-package-dnf", Own: true,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.ConfinementOf(tc.owner, tc.program))
		})
	}
}

func (s *ConfinePublicTestSuite) TestStepConfinementOf() {
	tests := []struct {
		name  string
		owner string
		step  string
		want  behavior.Confinement
	}{
		{
			name:  "when the names are words, the domain and the profile hold them",
			owner: "install",
			step:  "uninstall",
			want: behavior.Confinement{
				Domain:  "osapi_step_install_uninstall_t",
				Profile: "osapi-step-install-uninstall",
			},
		},
		{
			name:  "when a name has a dot or a dash, the domain has _ in its place",
			owner: "acme.Net",
			step:  "checkpoint-destroy",
			want: behavior.Confinement{
				Domain:  "osapi_step_acme_net_checkpoint_destroy_t",
				Profile: "osapi-step-acme.net-checkpoint-destroy",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.StepConfinementOf(tc.owner, tc.step))
		})
	}
}

func (s *ConfinePublicTestSuite) TestOwnDomain() {
	tests := []struct {
		name    string
		program string
		want    string
	}{
		{
			name: "when the program has its own domain, it is the domain", program: "dnf",
			want: "rpm_t",
		},
		{
			name:    "when the program is a path, its name has the domain",
			program: "/usr/bin/docker", want: "container_runtime_t",
		},
		{name: "when the program has no domain of its own, it is empty", program: "systemctl"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.OwnDomain(tc.program))
		})
	}
}

func (s *ConfinePublicTestSuite) TestOwnPrograms() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "when it lists them, each program with a domain of its own is there, sorted",
			want: []string{"chpasswd", "dnf", "docker", "passwd", "rpm", "zypper"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.OwnPrograms())
		})
	}
}

func (s *ConfinePublicTestSuite) TestUnit() {
	tests := []struct {
		name string
		c    behavior.Confinement
		want []string
	}{
		{
			name: "when a unit runs in a confinement, a host without it ignores it",
			c:    behavior.ConfinementOf("ntp", "systemctl"),
			want: []string{
				"SELinuxContext=system_u:system_r:osapi_call_ntp_systemctl_t:s0",
				"AppArmorProfile=-osapi-call-ntp-systemctl",
			},
		},
		{
			name: "when the program has its own domain, the unit sets no SELinux context",
			c:    behavior.ConfinementOf("package", "dnf"),
			want: []string{"AppArmorProfile=-osapi-call-package-dnf"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.c.Unit())
		})
	}
}
