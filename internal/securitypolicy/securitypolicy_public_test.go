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

package securitypolicy_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

type SecurityPolicyPublicTestSuite struct {
	suite.Suite
}

func TestSecurityPolicyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SecurityPolicyPublicTestSuite))
}

// probe is a behavior named name that runs on each Linux platform.
func probe(
	name string,
	opts ...behavior.Option,
) *behavior.Behavior {
	return behavior.Define(name, "Probe", append([]behavior.Option{behavior.Node}, opts...)...)
}

func (s *SecurityPolicyPublicTestSuite) TestSELinux() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		want      []string
		wantNot   []string
		wantErr   string
	}{
		{
			name:      "with no behaviors, the module has only its header",
			behaviors: nil,
			want:      []string{";; Print it with: osapi agent policy get\n"},
			wantNot:   []string{"(optional"},
		},
		{
			name:      "a call gets a rule for each type of each path that it binds",
			behaviors: []*behavior.Behavior{probe("a", behavior.Root("sysctl", "-n", "x"))},
			want: []string{
				"(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t " +
					"(file (create getattr setattr open read mounton))))\n",
				"(optional osapi_mount_ld_so_cache_t_file (allow init_t ld_so_cache_t " +
					"(file (create getattr setattr open read mounton))))\n",
				"(optional osapi_mount_selinux_config_t_dir (allow init_t selinux_config_t " +
					"(dir (create getattr setattr search add_name write mounton))))\n",
			},
		},
		{
			name: "a directory above a bound path gets its own rule",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("netplan", "generate").Writes("/etc/netplan/*.yaml")),
			},
			want: []string{
				"(optional osapi_mount_cert_t_dir (allow init_t cert_t " +
					"(dir (create getattr setattr search add_name write mounton))))\n",
				"(optional osapi_mount_udev_etc_t_dir ",
				"(optional osapi_mount_systemd_networkd_unit_file_t_dir ",
			},
		},
		{
			name: "a path that has no label is an error",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("sshd", "-t").Reads("/etc/ssh/sshd_config")),
			},
			wantErr: "/etc/ssh/sshd_config has no SELinux label in securitypolicy: add it to etcLabels",
		},
		{
			name: "a root-equivalent call binds nothing",
			behaviors: []*behavior.Behavior{
				probe(
					"a",
					behavior.Root("sshd", "-t").Reads("/etc/ssh/sshd_config").RootEquivalent(),
				),
			},
			wantNot: []string{"(optional osapi_mount_"},
		},
		{
			name: "a program that changes domain gets a transition from the domain that runs it",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("/usr/bin/dnf", "install").RootEquivalent(),
					behavior.Runs("chronyc", "uptime")),
			},
			want: []string{
				"(optional osapi_nnp_init_t_rpm_t (allow init_t rpm_t " +
					"(process2 (nnp_transition nosuid_transition))))\n",
				"(optional osapi_nnp_unconfined_service_t_chronyc_t (allow unconfined_service_t " +
					"chronyc_t (process2 (nnp_transition nosuid_transition))))\n",
			},
			wantNot: []string{"uptime", "osapi_nnp_init_t_chronyc_t"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := securitypolicy.SELinux(tc.behaviors)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			for _, w := range tc.want {
				s.Contains(got, w)
			}
			for _, w := range tc.wantNot {
				s.NotContains(got, w)
			}
		})
	}
}
