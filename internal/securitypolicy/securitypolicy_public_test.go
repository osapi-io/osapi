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
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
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

// agent are the files of an agent, as the install gives them.
var agent = securitypolicy.Agent{
	Config: "/etc/osapi/agent.yaml", State: "/var/lib/osapi/agent", Socket: "/run/osapi/root.sock",
	Enabled: "/etc/osapi/privileged/enabled", Rescue: "/var/lib/osapi/privileged/rescue",
	Check: "/run/osapi/rescue-check",
}

func (s *SecurityPolicyPublicTestSuite) TestSELinux() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		// specs are the collectors of the binary, or none.
		specs   func() []collectors.Spec
		files   securitypolicy.Agent
		want    []string
		wantNot []string
		wantErr string
	}{
		{
			name:      "with no behaviors, the module has only its header",
			behaviors: nil,
			want: []string{
				";; Print it with: osapi agent policy get\n",
				"(type osapi_agent_t)\n",
				"(optional osapi_agent_daemon (typeattributeset domain (osapi_agent_t))" +
					" (typeattributeset daemon (osapi_agent_t)))\n",
			},
			wantNot: []string{"osapi_mount_", "osapi_nnp_", "typepermissive"},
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
			name: "a call that writes a path with no label is an error",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("rsync", "-a").Writes("/mnt/backup/*")),
			},
			wantErr: "call a rsync: /mnt/backup/* has no SELinux label in securitypolicy: " +
				"add it to pathLabels",
		},
		{
			name: "a call that the policy confines gets a domain of its own",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				";; The domain of each unit of a declared call and of a privileged step\n",
				"(type osapi_call_a_timedatectl_t)\n",
			},
		},
		{
			name: "the files of the trust get their types, and no domain but the agent writes one",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			files: securitypolicy.Agent{
				Config: "/etc/osapi/agent.yaml", State: "/var/lib/osapi/agent",
				Keys:    "/var/lib/osapi/agent/pki",
				Secrets: []string{"/var/lib/osapi/signer"},
				Configs: []string{"/etc/osapi/privileged", "/var/lib/osapi/privileged/osapi.cil"},
			},
			want: []string{
				"(filecon \"/var/lib/osapi/agent/pki(/.*)?\" any " +
					"(system_u object_r osapi_agent_key_t ((s0) (s0))))\n",
				"(filecon \"/var/lib/osapi/signer(/.*)?\" any " +
					"(system_u object_r osapi_secret_t ((s0) (s0))))\n",
				"(filecon \"/var/lib/osapi/privileged/osapi\\.cil(/.*)?\" any " +
					"(system_u object_r osapi_config_t ((s0) (s0))))\n",
				"(allow osapi_agent_t osapi_agent_key_t (file (getattr open read write append " +
					"create unlink rename link setattr lock map)))\n",
				"(allow osapi_agent_t osapi_config_t (file (getattr open read map ioctl)))\n",
				"(typeattributeset osapi_readable_file (and (file_type) (not (osapi_secret_file))))\n",
				"(typeattributeset osapi_broad_file (and (osapi_any_file) (not (osapi_trust_file))))\n",
				"(optional osapi_trust_security_t (typeattributeset osapi_trust_file (security_t)))\n",
			},
			wantNot: []string{"osapi_broad_domain security_t (security (load_policy"},
		},
		{
			name: "the trust domain writes each file of the trust and loads the policy, and " +
				"changes no mode",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"(typeattribute osapi_trust_domain)\n",
				"(allow osapi_trust_domain osapi_trust_file (dir (all)))\n",
				"(allow osapi_trust_domain osapi_trust_file (file (all)))\n",
				"(allow osapi_trust_domain security_t (security (load_policy)))\n",
				"(optional osapi_trust_load (typeattributeset can_load_policy " +
					"(osapi_trust_domain)))\n",
			},
			wantNot: []string{"osapi_trust_domain security_t (security (setenforce"},
		},
		{
			name: "a broad domain asks the kernel through selinuxfs, and makes the home of a " +
				"user with the SELinux user of the user, as useradd does",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"(allow osapi_broad_domain security_t (file (getattr open read write)))\n",
				"(optional osapi_broad_identity (typeattributeset can_change_object_identity " +
					"(osapi_broad_domain)))\n",
			},
			wantNot: []string{
				"osapi_broad_domain security_t (security (load_policy",
				"osapi_broad_domain security_t (security (setenforce",
			},
		},
		{
			name: "a broad domain has each file of /proc, such as /proc/pressure that the plan " +
				"of install reads",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"(optional osapi_any_proc (typeattributeset osapi_any_file (proc_type)))\n",
			},
		},
		{
			name: "chpasswd asks whether the broad domain that runs it may change a password",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"(optional osapi_broad_passwd (allow osapi_broad_domain self (passwd (all))))\n",
			},
		},
		{
			name: "systemd binds a directory of the trust into the namespace of a unit, as " +
				"NATS has its store",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"(allow init_t osapi_trust_file (dir (getattr search mounton)))\n",
				"(allow init_t osapi_trust_file (file (getattr mounton)))\n",
			},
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
			name: "a program of a call that changes domain gets a transition from systemd, and " +
				"the domain of a step that runs one changes to it",
			behaviors: []*behavior.Behavior{
				probe(
					"a",
					behavior.Root("/usr/bin/dnf", "install").RootEquivalent(),
					behavior.Runs("chronyc", "uptime"),
					behavior.Privileged("set", func(context.Context, any, struct{}) (struct{}, error) {
						return struct{}{}, nil
					}).
						Runs("chpasswd"),
				),
			},
			want: []string{
				"(optional osapi_nnp_init_t_rpm_t (allow init_t rpm_t " +
					"(process2 (nnp_transition nosuid_transition))))\n",
				"(typetransition osapi_step_a_set_t passwd_exec_t process passwd_t)",
			},
			wantNot: []string{"uptime", "chronyc_t", "osapi_nnp_unconfined_service_t"},
		},
		{
			name:      "rpm locks the files of its database to read them",
			behaviors: []*behavior.Behavior{probe("a", behavior.Runs("rpm", "-qa"))},
			want: []string{
				"(optional osapi_agent_lock_rpm_var_lib_t_file (allow osapi_agent_t rpm_var_lib_t " +
					"(file (getattr open read map ioctl lock))))\n",
			},
		},
		{
			name: "a file of the agent with no label",
			files: securitypolicy.Agent{
				Config: "agent.yaml",
				State:  "/var/lib/osapi/agent",
				Socket: "/run/osapi/root.sock",
			},
			wantErr: "agent.yaml has no SELinux label in securitypolicy: add it to pathLabels",
		},
		{
			name: "the reads that a gohai extension of the binary declares for a host with content",
			specs: func() []collectors.Spec {
				specs, err := collectors.Extensions()
				s.Require().NoError(err)

				return specs
			},
			want: []string{
				// /srv/test-raid
				"(optional osapi_agent_read_var_t_dir (allow osapi_agent_t var_t " +
					"(dir (getattr open read search))))\n",
				// ~/.config/test-raid
				"(optional osapi_agent_home_config_home_t_file (allow osapi_agent_t config_home_t " +
					"(file (getattr open read map ioctl))))\n",
				"(optional osapi_agent_home_user_home_dir_t (allow osapi_agent_t user_home_dir_t " +
					"(dir (search))))\n",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			files := agent
			if !reflect.DeepEqual(tc.files, securitypolicy.Agent{}) {
				files = tc.files
			}
			var specs []collectors.Spec
			if tc.specs != nil {
				specs = tc.specs()
			}
			got, err := securitypolicy.SELinux(tc.behaviors, specs, files)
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

func (s *SecurityPolicyPublicTestSuite) TestAppArmor() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		// specs are the collectors of the binary, or none.
		specs   func() []collectors.Spec
		files   securitypolicy.Agent
		want    []string
		wantNot []string
		wantErr string
	}{
		{
			name:    "with no call, the file has the profile of the agent only",
			wantNot: []string{"# The profile of each unit", "profile osapi-call-"},
		},
		{
			name: "the files of the agent and its network",
			want: []string{
				"profile osapi-agent flags=(attach_disconnected) {\n",
				"  /etc/osapi/agent.yaml{,/**} r,\n",
				"  /var/lib/osapi/agent{,/**} rwk,\n",
				"  /run/osapi/root.sock{,/**} rw,\n",
				"  network inet stream,\n",
				"  network netlink raw,\n",
			},
		},
		{
			name: "a program that a behavior runs as the agent",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Runs("chronyc", "tracking")),
			},
			want: []string{"  /{,usr/,usr/local/}{,s}bin/chronyc ix,\n"},
		},
		{
			name: "the agent signals its own label, stacked on unconfined",
			want: []string{
				"  include <abstractions/base>\n" +
					"  signal (send) peer=osapi-agent//&unconfined,\n\n",
			},
		},
		{
			name:      "rpm locks the files of its database to read them",
			behaviors: []*behavior.Behavior{probe("a", behavior.Runs("rpm", "-qa"))},
			want: []string{
				"  /usr/lib/sysimage/rpm{,/**} rk,\n",
				"  /var/lib/rpm{,/**} rk,\n",
			},
		},
		{
			name: "the read of a gohai extension of the binary",
			specs: func() []collectors.Spec {
				specs, err := collectors.List()
				s.Require().NoError(err)

				return specs
			},
			want: []string{
				"  " + collectorstest.File + "{,/**} r,\n",
				// The reads that it declares for a host with content.
				"  " + collectorstest.ContentDir + "{,/**} r,\n",
				"  /**/.config/test-raid{,/**} r,\n",
				"  /{,usr/,usr/local/}{,s}bin/mdadm ix,\n",
			},
		},
		{
			name: "a call that the policy confines gets a profile of its own",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing()),
			},
			want: []string{
				"# The profile of each unit of a declared call and of a privileged step\n",
				"profile osapi-call-a-timedatectl flags=(attach_disconnected) {\n" +
					"  include <abstractions/base>\n" +
					"  signal (send) peer=osapi-call-a-timedatectl//&unconfined,\n\n",
			},
		},
		{
			name: "a call that writes a path that cannot be a path of a profile",
			behaviors: []*behavior.Behavior{
				probe("a", behavior.Root("rsync", "-a").Writes("/srv/{a,b}")),
			},
			wantErr: "call a rsync: write /srv/{a,b} cannot be a path of the AppArmor profile",
		},
		{
			name:    "a file of the agent that cannot be a path of the profile",
			files:   securitypolicy.Agent{Config: "/etc/osapi/a b", State: "/s", Socket: "/r"},
			wantErr: "read /etc/osapi/a b cannot be a path of the AppArmor profile",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			files := agent
			if !reflect.DeepEqual(tc.files, securitypolicy.Agent{}) {
				files = tc.files
			}
			var specs []collectors.Spec
			if tc.specs != nil {
				specs = tc.specs()
			}
			got, err := securitypolicy.AppArmor(tc.behaviors, specs, files)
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

func (s *SecurityPolicyPublicTestSuite) TestModel() {
	specs := []collectors.Spec{
		{
			Name: "os",
			Reads: []collectors.Reads{
				{
					Platform: "debian",
					Files: []string{
						"/etc/debian_version", "/etc/shadow", "/etc/ssh/ssh_host_ed25519_key",
						"/root/.ssh",
					},
					Commands: []string{"lsb_release -a"},
				},
				{Platform: "rhel", Files: []string{"/etc/redhat-release"}},
			},
		},
	}
	tests := []struct {
		name     string
		platform behavior.PlatformName
		want     []securitypolicy.Rule
		wantNot  []string
	}{
		{
			name:     "a Debian host reads as the Debian family",
			platform: "debian",
			want: []securitypolicy.Rule{
				{Access: securitypolicy.Read, Target: "/etc/debian_version", From: "collector os"},
				{Access: securitypolicy.Run, Target: "lsb_release", From: "collector os"},
				{Access: securitypolicy.Run, Target: "chronyc", From: "behavior a"},
			},
			wantNot: []string{
				"/etc/shadow", "/etc/ssh/ssh_host_ed25519_key", "/root/.ssh",
				"/etc/redhat-release",
			},
		},
		{
			name:     "a program that the agent runs adds what it needs",
			platform: "debian",
			want: []securitypolicy.Rule{
				{Access: securitypolicy.Network, Target: "unix", From: "program chronyc"},
				{
					Access: securitypolicy.Read,
					Target: "/etc/ssh/sshd_config.d",
					From:   "program sshd",
				},
				{Access: securitypolicy.Watch, Target: "/etc/sysconfig", From: "program zypper"},
				{Access: securitypolicy.Write, Target: "/tmp", From: "program apt"},
				{
					Access: securitypolicy.Bus,
					Target: "org.freedesktop.systemd1",
					From:   "program systemctl",
				},
				{
					Access: securitypolicy.Connect,
					Target: "/run/dbus/system_bus_socket",
					From:   "program systemctl",
				},
			},
		},
		{
			name:     "a program that a need runs adds its own needs",
			platform: "debian",
			want: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "dpkg", From: "program apt"},
				{Access: securitypolicy.Read, Target: "/etc/dpkg", From: "program dpkg"},
				{Access: securitypolicy.Run, Target: "gpg", From: "program zypper"},
				{Access: securitypolicy.Run, Target: "gpgsm", From: "program zypper"},
				{Access: securitypolicy.Run, Target: "networkctl", From: "program netplan"},
				{
					Access: securitypolicy.Connect,
					Target: "/run/systemd/netif/io.systemd.Network",
					From:   "program networkctl",
				},
			},
		},
		{
			name:     "a behavior reads the files that it writes, but not a path under a pattern",
			platform: "debian",
			want: []securitypolicy.Rule{
				{
					Access: securitypolicy.Read, Target: "/etc/systemd/system",
					From: "behavior a, which reads what it writes",
				},
				{
					Access: securitypolicy.Read, Target: "/etc/chrony.conf",
					From: "behavior a, which reads what it writes",
				},
			},
			wantNot: []string{"/home", "/home/*/.ssh", "/home/*/.ssh/authorized_keys", "*", "."},
		},
		{
			name:     "the agent listens for its metrics, and runs a program in its own group",
			platform: "debian",
			want: []securitypolicy.Rule{
				{
					Access: securitypolicy.Listen,
					Target: "tcp",
					From:   "the metrics server of the agent",
				},
				{
					Access: securitypolicy.Process, Target: "setpgid",
					From: "the process group of each program that the agent runs",
				},
				{
					Access: securitypolicy.Read, Target: "/sys/fs/cgroup",
					From: "the CPU limit of the unit, which the Go runtime reads",
				},
			},
		},
		{
			name:     "the code of a behavior reads as the agent",
			platform: "debian",
			want: []securitypolicy.Rule{
				{
					Access: securitypolicy.Read,
					Target: "/var/lib/apt/lists",
					From:   "behavior updates",
				},
			},
		},
		{
			name:     "the agent reads the files of the broker and of a check, its name service and its certificates",
			platform: "debian",
			want: []securitypolicy.Rule{
				{
					Access: securitypolicy.Read, Target: "/etc/osapi/privileged/enabled",
					From: "the behaviors that the root broker runs",
				},
				{
					Access: securitypolicy.Read, Target: "/var/lib/osapi/privileged/rescue",
					From: "the rescues of the root broker",
				},
				{
					Access: securitypolicy.Read, Target: "/run/osapi/rescue-check",
					From: "the output of each check of a new config",
				},
				{
					Access: securitypolicy.Read, Target: "/etc/gai.conf",
					From: "the name service of the agent and of the programs that it runs",
				},
				{
					Access: securitypolicy.Read, Target: "/etc/nsswitch.conf",
					From: "the name service of the agent and of the programs that it runs",
				},
				{
					Access: securitypolicy.Read, Target: "/etc/ssl/certs",
					From: "the certificates that TLS trusts",
				},
			},
		},
		{
			name:     "a SUSE host reads as the RHEL family",
			platform: "suse",
			want: []securitypolicy.Rule{
				{Access: securitypolicy.Read, Target: "/etc/redhat-release", From: "collector os"},
			},
			wantNot: []string{"/etc/debian_version"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := securitypolicy.Model(
				[]*behavior.Behavior{
					probe("updates", behavior.ReadsFiles("/var/lib/apt/lists")),
					probe(
						"a",
						behavior.Runs(
							"chronyc", "tracking", "systemctl", "sshd", "apt", "zypper", "netplan",
						),
						behavior.Writes(
							"/etc/systemd/system/osapi-*.service",
							"/etc/chrony.conf",
							"/home/*/.ssh/authorized_keys",
							"*",
						),
					),
				},
				specs,
				agent,
				tc.platform,
			)
			for _, w := range tc.want {
				s.Contains(got, w)
			}
			for _, r := range got {
				s.NotContains(tc.wantNot, r.Target)
			}
			s.IsNonDecreasing(func() []string {
				var keys []string
				for _, r := range got {
					keys = append(keys, string(r.Access)+" "+r.Target)
				}
				return keys
			}())
		})
	}
}

// TestModels checks that the policy of each family has a rule for each
// access of the model of the behaviors and the collectors of this binary.
func (s *SecurityPolicyPublicTestSuite) TestModels() {
	specs, err := collectors.List()
	s.Require().NoError(err)
	files := securitypolicy.Agent{
		Config: "/etc/osapi/agent.yaml",
		State:  "/var/lib/osapi/agent",
		Socket: "/run/osapi/root.sock",
	}
	tests := []struct {
		name     string
		families []behavior.PlatformName
		render   func([]securitypolicy.Rule) ([]string, []securitypolicy.Rule, error)
	}{
		{
			name:     "the SELinux domain",
			families: securitypolicy.SELinuxFamilies,
			render:   securitypolicy.SELinuxAgent,
		},
		{
			name:     "the AppArmor profile",
			families: securitypolicy.AppArmorFamilies,
			render:   securitypolicy.AppArmorAgent,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			model := securitypolicy.Models(behavior.All(), specs, files, tc.families)
			_, wrote, err := tc.render(model)
			s.Require().NoError(err)
			s.Equal(model, wrote)
		})
	}
}

func (s *SecurityPolicyPublicTestSuite) TestProblems() {
	// acme is the spec that gohai extension get prints for an extension
	// that declares reads that a policy cannot have.
	acme := func() ([]collectors.Spec, error) {
		return []collectors.Spec{{
			Name: "acme.raid",
			Reads: []collectors.Reads{
				{
					Platform: "rhel",
					Files:    []string{"/mnt/raid", "~/.gnupg/raid"},
					Commands: []string{"raidctl --list"},
				},
				{
					Platform: "debian",
					Files:    []string{"mnt/raid", "~/shadow"},
					Commands: []string{"/sbin/mdadm --detail"},
				},
			},
		}}, nil
	}
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		list      func() ([]collectors.Spec, error)
		want      []string
	}{
		{
			name: "when each read of each extension of the binary has a rule, there is no problem",
			list: collectors.List,
		},
		{
			name: "when an extension declares a read that a policy cannot have",
			list: acme,
			want: []string{
				"collector acme.raid: /mnt/raid has no SELinux label in securitypolicy: add it to pathLabels",
				"collector acme.raid: ~/.gnupg/raid has no SELinux label in securitypolicy: add it to homePathLabels",
				"collector acme.raid: run raidctl has no SELinux type in securitypolicy: add it to programLabels",
				"collector acme.raid: read mnt/raid cannot be a path of the AppArmor profile",
				"collector acme.raid: read ~/shadow cannot be a path of the AppArmor profile",
				"collector acme.raid: run /sbin/mdadm cannot be a path of the AppArmor profile",
			},
		},
		{
			name: "when a call writes a path that a domain or a profile cannot have",
			behaviors: []*behavior.Behavior{
				probe("acme", behavior.Root("rsync", "-a").Writes("/mnt/{a,b}")),
			},
			list: collectors.List,
			want: []string{
				"call acme rsync: /mnt/{a,b} has no SELinux label in securitypolicy: " +
					"add it to pathLabels",
				"call acme rsync: write /mnt/{a,b} cannot be a path of the AppArmor profile",
			},
		},
		{
			name: "when two behaviors give one domain",
			behaviors: []*behavior.Behavior{
				probe("a.b", behavior.Root("ip", "link").WritesNothing()),
				probe("a_b", behavior.Root("ip", "link").WritesNothing()),
			},
			list: collectors.List,
			want: []string{
				"the call a.b ip and the call a_b ip have the domain osapi_call_a_b_ip_t: " +
					"rename one",
			},
		},
		{
			name: "when the list of the collectors fails",
			list: func() ([]collectors.Spec, error) { return nil, errors.New("no catalog") },
			want: []string{"list the collectors: no catalog"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range securitypolicy.Problems(tc.behaviors, tc.list, agent) {
				s.Equal(behavior.RulePolicy, p.Rule)
				s.Equal(behavior.Checks.Fix(behavior.RulePolicy), p.Fix)
				got = append(got, p.Message)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *SecurityPolicyPublicTestSuite) TestAgentRules() {
	rule := func(a securitypolicy.Access, target string) []securitypolicy.Rule {
		return []securitypolicy.Rule{{Access: a, Target: target}}
	}
	tests := []struct {
		name    string
		render  func([]securitypolicy.Rule) ([]string, []securitypolicy.Rule, error)
		rules   []securitypolicy.Rule
		want    string
		wantErr string
	}{
		{
			name:   "SELinux: the AppArmor profiles that gohai reads are in securityfs, security_t",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/sys/kernel/security/apparmor/profiles"),
			want: "(optional osapi_agent_read_security_t_file (allow osapi_agent_t security_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: the pci.ids of hwdata that gohai reads is hwdata_t",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/usr/share/hwdata/pci.ids"),
			want: "(optional osapi_agent_read_hwdata_t_file (allow osapi_agent_t hwdata_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: a program that the caller names",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Run, securitypolicy.AnyProgram),
			want: "(optional osapi_agent_run_exec_type_file (allow osapi_agent_t exec_type " +
				"(file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: a program whose file has its own type",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Run, "systemctl"),
			want: "(optional osapi_agent_run_systemd_systemctl_exec_t_file (allow osapi_agent_t " +
				"systemd_systemctl_exec_t (file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: gpg, which zypper runs, has the type of gpg",
			render: securitypolicy.SELinuxAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "gpg", From: "program zypper"},
			},
			want: "(optional osapi_agent_run_gpg_exec_t_file (allow osapi_agent_t gpg_exec_t " +
				"(file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: gpgsm, which zypper runs, has the type of gpg",
			render: securitypolicy.SELinuxAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "gpgsm", From: "program zypper"},
			},
			want: "(optional osapi_agent_run_gpg_exec_t_file (allow osapi_agent_t gpg_exec_t " +
				"(file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: mdadm, which a gohai extension runs, has its own type",
			render: securitypolicy.SELinuxAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "mdadm", From: "collector acme.raid"},
			},
			want: "(optional osapi_agent_run_mdadm_exec_t_file (allow osapi_agent_t mdadm_exec_t " +
				"(file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: a program of a built-in collector with no entry is bin_t",
			render: securitypolicy.SELinuxAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "lsblk", From: "collector disk"},
			},
			want: "(optional osapi_agent_run_bin_t_file (allow osapi_agent_t bin_t " +
				"(file (getattr open read execute execute_no_trans map))))",
		},
		{
			name:   "SELinux: a program of a gohai extension with no entry",
			render: securitypolicy.SELinuxAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Run, Target: "raidctl", From: "collector acme.raid"},
			},
			wantErr: "run raidctl has no SELinux type in securitypolicy: add it to programLabels",
		},
		{
			name:   "SELinux: a network family with no rule",
			render: securitypolicy.SELinuxAgent, rules: rule(securitypolicy.Network, "sctp"),
			wantErr: "network sctp has no SELinux rule in securitypolicy",
		},
		{
			name:   "SELinux: an access with no rule",
			render: securitypolicy.SELinuxAgent, rules: rule("mount", "/x"),
			wantErr: "mount has no SELinux rule in securitypolicy",
		},
		{
			name:   "SELinux: a read is a read of each path below it that has its own label",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/proc/sys"),
			want: "(optional osapi_agent_read_sysctl_crypto_t_file (allow osapi_agent_t sysctl_crypto_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: a write renames a directory, as the confirm of a pending change does",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Write, "/var/lib/osapi/agent/pending"),
			want: "(optional osapi_agent_write_var_lib_t_dir (allow osapi_agent_t var_lib_t " +
				"(dir (getattr open read search write add_name remove_name create rmdir setattr rename))))",
		},
		{
			name:   "SELinux: a read of the pressure of the host reads its label on Fedora",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/proc/pressure"),
			want: "(optional osapi_agent_read_proc_psi_t_dir (allow osapi_agent_t proc_psi_t " +
				"(dir (getattr open read search))))",
		},
		{
			name:   "SELinux: a read of /proc reads the /proc of each process",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/proc"),
			want: "(optional osapi_agent_read_domain_dir (allow osapi_agent_t domain " +
				"(dir (getattr open read search))))",
		},
		{
			name:   "SELinux: a connection to a socket of the domain that serves it",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Connect, "/run/systemd/userdb/io.systemd.Multiplexer"),
			want: "(optional osapi_agent_connect_systemd_userdbd_t (allow osapi_agent_t systemd_userdbd_t " +
				"(unix_stream_socket (connectto))))",
		},
		{
			name:    "SELinux: a socket that no domain serves",
			render:  securitypolicy.SELinuxAgent,
			rules:   rule(securitypolicy.Connect, "/run/other.sock"),
			wantErr: "socket /run/other.sock has no SELinux peer in securitypolicy: add it to socketPeers",
		},
		{
			name:   "SELinux: a port that the agent listens on",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Listen, "tcp"),
			want: "(optional osapi_agent_listen_tcp (allow osapi_agent_t unreserved_port_t " +
				"(tcp_socket (name_bind))))",
		},
		{
			name:    "SELinux: a family that the agent listens on with no rule",
			render:  securitypolicy.SELinuxAgent,
			rules:   rule(securitypolicy.Listen, "udp"),
			wantErr: "listen udp has no SELinux rule in securitypolicy",
		},
		{
			name:   "SELinux: a call on the bus, its reply, and what the service checks",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Bus, "org.freedesktop.systemd1"),
			want: "(optional osapi_agent_bus_org_freedesktop_systemd1 (allow osapi_agent_t " +
				"systemd_unit_file_type (service (status))))",
		},
		{
			name:   "SELinux: the size of each filesystem",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Statfs, "/"),
			want:   "(optional osapi_agent_statfs (allow osapi_agent_t filesystem_type (filesystem (getattr))))",
		},
		{
			name:   "SELinux: the attributes of a mount point that is a file, as /proc/mtrr",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Statfs, "/"),
			want:   "(optional osapi_agent_statfs (allow osapi_agent_t mtrr_device_t (file (getattr))))",
		},
		{
			name:   "SELinux: df reads the memory.pressure that systemd mounts in the unit",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Statfs, "/"),
			want: "(optional osapi_agent_statfs (allow osapi_agent_t cgroup_memory_pressure_t " +
				"(file (getattr))))",
		},
		{
			name:   "SELinux: a change to the process of the agent",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Process, "setpgid"),
			want:   "(allow osapi_agent_t self (process (setpgid)))",
		},
		{
			name:   "SELinux: a watch of a directory, in its own block",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Watch, "/etc/sysconfig"),
			want:   "(optional osapi_agent_watch_etc_t (allow osapi_agent_t etc_t (dir (watch))))",
		},
		{
			name:    "SELinux: a watch of a path with no label",
			render:  securitypolicy.SELinuxAgent,
			rules:   rule(securitypolicy.Watch, "/mnt"),
			wantErr: "/mnt has no SELinux label in securitypolicy: add it to pathLabels",
		},
		{
			name:   "SELinux: a read of /srv is a read of var_t",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/srv/acme"),
			want: "(optional osapi_agent_read_var_t_file (allow osapi_agent_t var_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: /etc/hostname has its own type",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/etc/hostname"),
			want: "(optional osapi_agent_read_hostname_etc_t_file (allow osapi_agent_t hostname_etc_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: the defaults of GRUB have the type of the boot loader",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/etc/default/grub"),
			want: "(optional osapi_agent_read_bootloader_etc_t_file (allow osapi_agent_t bootloader_etc_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:   "SELinux: the module store of SELinux has its own type",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "/var/lib/selinux"),
			want: "(optional osapi_agent_read_semanage_store_t_dir (allow osapi_agent_t semanage_store_t " +
				"(dir (getattr open read search))))",
		},
		{
			name:   "SELinux: a read in the home of each user searches each home",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "~/.ssh/authorized_keys"),
			want: "(optional osapi_agent_home_print_spool_t (allow osapi_agent_t print_spool_t " +
				"(dir (search))))",
		},
		{
			name:   "SELinux: a read in the home of each user reads the type of its path",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "~/.ssh/authorized_keys"),
			want: "(optional osapi_agent_home_ssh_home_t_file (allow osapi_agent_t ssh_home_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:    "SELinux: a directory of a home with no label",
			render:  securitypolicy.SELinuxAgent,
			rules:   rule(securitypolicy.Read, "~/.gnupg/pubring.kbx"),
			wantErr: "~/.gnupg/pubring.kbx has no SELinux label in securitypolicy: add it to homePathLabels",
		},
		{
			name:   "SELinux: a read in ~/.config of each user reads config_home_t",
			render: securitypolicy.SELinuxAgent,
			rules:  rule(securitypolicy.Read, "~/.config/acme/raid.conf"),
			want: "(optional osapi_agent_home_config_home_t_file (allow osapi_agent_t config_home_t " +
				"(file (getattr open read map ioctl))))",
		},
		{
			name:    "SELinux: a whole directory of a home",
			render:  securitypolicy.SELinuxAgent,
			rules:   rule(securitypolicy.Read, "~/.ssh"),
			wantErr: "~/.ssh is a whole directory of each home: name a path below it",
		},
		{
			name:    "AppArmor: a read in a home under a directory with no label",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "~/shadow"),
			wantErr: "read ~/shadow cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a whole directory of a home",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "~/.config"),
			wantErr: "read ~/.config cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a path with a tab",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/acme\tx"),
			wantErr: "read /srv/acme\tx cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a path with a newline",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/acme\nx"),
			wantErr: "read /srv/acme\nx cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a path with a carriage return",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/acme\rx"),
			wantErr: "read /srv/acme\rx cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a path with !",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/acme!"),
			wantErr: "read /srv/acme! cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a path with a backslash",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/acme\\"),
			wantErr: "read /srv/acme\\ cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a read that is not an absolute path",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "srv/acme"),
			wantErr: "read srv/acme cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a read that is not clean",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Read, "/srv/../etc/shadow"),
			wantErr: "read /srv/../etc/shadow cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a write in a home",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Write, "~/.config/acme"),
			wantErr: "write ~/.config/acme cannot be a path of the AppArmor profile",
		},
		{
			name:    "AppArmor: a program by its path, not its name",
			render:  securitypolicy.AppArmorAgent,
			rules:   rule(securitypolicy.Run, "/usr/sbin/mdadm"),
			wantErr: "run /usr/sbin/mdadm cannot be a path of the AppArmor profile",
		},
		{
			name:   "AppArmor: a program that the caller names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, securitypolicy.AnyProgram),
			want:   "/** ix,",
		},
		{
			name:   "AppArmor: sh runs dash, the file that its link names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "sh"),
			want:   "/{,usr/,usr/local/}{,s}bin/dash ix,",
		},
		{
			name:   "AppArmor: netplan runs its script, the file that its link names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "netplan"),
			want:   "/usr/share/netplan/netplan.script ix,",
		},
		{
			name:   "AppArmor: netplan runs its generator, by its path",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "netplan"),
			want:   "/usr/libexec/netplan/generate ix,",
		},
		{
			name:   "AppArmor: netplan runs its configure, by its path",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "netplan"),
			want:   "/usr/libexec/netplan/configure ix,",
		},
		{
			name:   "AppArmor: uname runs the uutils file that its link names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "uname"),
			want:   "/usr/lib/cargo/bin/coreutils/uname ix,",
		},
		{
			name:   "AppArmor: uname runs gnuuname, the file that its link names with coreutils-from-gnu",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "uname"),
			want:   "/usr/bin/gnuuname ix,",
		},
		{
			name:   "AppArmor: id runs the uutils file that its link names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "id"),
			want:   "/usr/lib/cargo/bin/coreutils/id ix,",
		},
		{
			name:   "AppArmor: id runs gnuid, the file that its link names with coreutils-from-gnu",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "id"),
			want:   "/usr/bin/gnuid ix,",
		},
		{
			name:   "AppArmor: df runs gnudf, the file that its link names",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Run, "df"),
			want:   "/usr/bin/gnudf ix,",
		},
		{
			name:   "AppArmor: the proc of the agent",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Read, "/proc/self/status"),
			want:   "@{PROC}/@{pid}/status{,/**} r,",
		},
		{
			name:   "AppArmor: proc",
			render: securitypolicy.AppArmorAgent, rules: rule(securitypolicy.Read, "/proc/meminfo"),
			want: "@{PROC}/meminfo{,/**} r,",
		},
		{
			name:   "AppArmor: all of proc",
			render: securitypolicy.AppArmorAgent, rules: rule(securitypolicy.Read, "/proc"),
			want: "@{PROC}{,**} r,",
		},
		{
			name:   "AppArmor: a call on the bus",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Bus, "org.freedesktop.systemd1"),
			want: "dbus send bus=system interface=org.freedesktop.systemd1.Manager " +
				"member={GetUnit,GetUnitFileState,ListUnitFiles,ListUnitFilesByPatterns," +
				"ListUnits,ListUnitsByPatterns,ListUnitsFiltered,LoadUnit} " +
				"peer=(name=org.freedesktop.systemd1),",
		},
		{
			name:   "AppArmor: resolvectl lists the DNS delegates of resolved",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Bus, "org.freedesktop.resolve1"),
			want: "dbus send bus=system interface=org.freedesktop.resolve1.Manager " +
				"member=ListDelegates peer=(name=org.freedesktop.resolve1),",
		},
		{
			name:   "AppArmor: a port that the agent listens on",
			render: securitypolicy.AppArmorAgent, rules: rule(securitypolicy.Listen, "tcp"),
			want: "network inet6 stream,",
		},
		{
			name:   "AppArmor: the size of a filesystem and the process group need no rule",
			render: securitypolicy.AppArmorAgent,
			rules: []securitypolicy.Rule{
				{Access: securitypolicy.Statfs, Target: "/"},
				{Access: securitypolicy.Process, Target: "setpgid"},
				{Access: securitypolicy.Read, Target: "/proc/meminfo"},
			},
			want: "@{PROC}/meminfo{,/**} r,",
		},
		{
			name:   "AppArmor: a watch of a directory is a read of it",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Watch, "/etc/sysconfig"),
			want:   "/etc/sysconfig{,/**} r,",
		},
		{
			name:   "AppArmor: a read in the home of each user, wherever the home is",
			render: securitypolicy.AppArmorAgent,
			rules:  rule(securitypolicy.Read, "~/.ssh/authorized_keys"),
			want:   "/**/.ssh/authorized_keys{,/**} r,",
		},
		{
			name:   "AppArmor: a network family with no rule",
			render: securitypolicy.AppArmorAgent, rules: rule(securitypolicy.Network, "sctp"),
			wantErr: "network sctp has no AppArmor rule in securitypolicy",
		},
		{
			name:   "AppArmor: an access with no rule",
			render: securitypolicy.AppArmorAgent, rules: rule("mount", "/x"),
			wantErr: "mount has no AppArmor rule in securitypolicy",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, wrote, err := tc.render(tc.rules)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Contains(got, tc.want)
			s.Equal(tc.rules, wrote)
		})
	}
}
