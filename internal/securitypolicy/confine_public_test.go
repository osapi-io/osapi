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
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

// update rewrites the golden files of the policy of the units:
//
//	go test ./internal/securitypolicy/ -run TestConfinePublicTestSuite -update
var update = flag.Bool("update", false, "rewrite the golden files of the policy of the units")

type ConfinePublicTestSuite struct {
	suite.Suite
}

func TestConfinePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ConfinePublicTestSuite))
}

// streams are the files of an agent, with the directory of the streams of
// the units of the broker.
var streams = securitypolicy.Agent{Streams: "/run/osapi/privileged"}

// confined are behaviors whose calls have each declaration that a policy of
// a unit reads.
func confined() []*behavior.Behavior {
	return []*behavior.Behavior{
		probe("acme.sync",
			behavior.Root("rsync", "-a", "/srv/data/", "/srv/backup/").
				Writes("/srv/backup/*").Needs("CAP_CHOWN", "CAP_MAC_ADMIN")),
		probe("clock", behavior.Relaxes(behavior.ProtectClock, behavior.ProtectKernelTunables),
			behavior.Root("hwclock", "--systohc").WritesNothing().Needs("CAP_SYS_TIME")),
		probe("link",
			behavior.Root("ip", "link", "delete", "x").WritesNothing().
				Needs("CAP_NET_ADMIN", "CAP_SYS_TIME")),
		probe("svc",
			behavior.Root("systemctl", "restart", "chronyd").WritesNothing(),
			behavior.Root("systemctl", "reset-failed", "chronyd").WritesNothing(),
			behavior.Root("docker", "ps").RootEquivalent().WritesNothing()),
	}
}

func (s *ConfinePublicTestSuite) TestUnits() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		want      []securitypolicy.Unit
		wantErr   string
	}{
		{
			name:      "when the calls of a behavior run one program, they share a unit",
			behaviors: confined()[3:],
			want: []securitypolicy.Unit{{
				Confinement: behavior.ConfinementOf("svc", "systemctl"),
				Owner:       "svc", Program: "systemctl",
			}},
		},
		{
			name:      "when a call writes, needs and relaxes, its unit has each",
			behaviors: confined()[:3],
			want: []securitypolicy.Unit{
				{
					Confinement: behavior.ConfinementOf("acme.sync", "rsync"),
					Owner:       "acme.sync", Program: "rsync",
					Writes: []string{"/srv/backup/*"}, Caps: []string{"CAP_CHOWN", "CAP_MAC_ADMIN"},
				},
				{
					// ProtectClock keeps CAP_SYS_TIME in the unit.
					Confinement: behavior.ConfinementOf("clock", "hwclock"),
					Owner:       "clock", Program: "hwclock", Caps: []string{"CAP_SYS_TIME"},
					Relaxed: []behavior.Relax{
						behavior.ProtectClock, behavior.ProtectKernelTunables,
					},
				},
				{
					// The unit drops CAP_SYS_TIME without ProtectClock.
					Confinement: behavior.ConfinementOf("link", "ip"),
					Owner:       "link", Program: "ip", Caps: []string{"CAP_NET_ADMIN"},
				},
			},
		},
		{
			name: "when two behaviors give one domain, it is an error",
			behaviors: []*behavior.Behavior{
				probe("acme.sync", behavior.Root("rsync", "-a").WritesNothing()),
				probe("acme_sync", behavior.Root("rsync", "-a").WritesNothing()),
			},
			wantErr: "the calls of rsync by acme.sync and of rsync by acme_sync have the domain " +
				"osapi_call_acme_sync_rsync_t: rename one",
		},
		{
			name: "when a behavior has no provider for the platform, its calls have no unit",
			behaviors: []*behavior.Behavior{
				probe("deb", behavior.Platform(behavior.PlatformDebian,
					func(host.Host) (struct{}, error) { return struct{}{}, nil }),
					behavior.Root("ip", "link").WritesNothing()),
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := securitypolicy.Units(tc.behaviors, securitypolicy.SELinuxPlatforms)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *ConfinePublicTestSuite) TestUnitModel() {
	rule := func(a securitypolicy.Access, target, from string) securitypolicy.Rule {
		return securitypolicy.Rule{Access: a, Target: target, From: from}
	}
	tests := []struct {
		name  string
		unit  securitypolicy.Unit
		agent securitypolicy.Agent
		want  []securitypolicy.Rule
	}{
		{
			name: "when the unit writes and needs, it has the rules of each, and of its unit",
			unit: securitypolicy.Unit{
				Owner: "acme.sync", Program: "rsync", Writes: []string{"/srv/backup/*"},
				Caps: []string{"CAP_CHOWN"}, Relaxed: []behavior.Relax{behavior.PrivateDevices},
			},
			agent: streams,
			want: []securitypolicy.Rule{
				rule(securitypolicy.Capability, "CAP_CHOWN", "call acme.sync rsync"),
				rule(
					securitypolicy.Network,
					"netlink",
					"the sockets of the unit of call acme.sync rsync",
				),
				rule(
					securitypolicy.Network,
					"unix",
					"the sockets of the unit of call acme.sync rsync",
				),
				rule(securitypolicy.Read, "*",
					"call acme.sync rsync, which reads each file that its unit shows it"),
				rule(securitypolicy.Run, "rsync", "call acme.sync rsync"),
				rule(
					securitypolicy.Write,
					"/dev",
					"Relaxes(PrivateDevices) of call acme.sync rsync",
				),
				rule(securitypolicy.Write, "/run/osapi/privileged",
					"the standard input, output and error of the unit of call acme.sync rsync"),
				rule(securitypolicy.Write, "/srv/backup/*", "call acme.sync rsync"),
				rule(
					securitypolicy.Write,
					"/tmp",
					"the private /tmp of the unit of call acme.sync rsync",
				),
			},
		},
		{
			name: "when the program asks a daemon, it has what the program needs as root",
			unit: securitypolicy.Unit{Owner: "svc", Program: "systemctl"},
			want: []securitypolicy.Rule{
				rule(securitypolicy.Bus, "org.freedesktop.systemd1", "program systemctl"),
				rule(securitypolicy.Connect, "/run/dbus/system_bus_socket", "program systemctl"),
				rule(securitypolicy.Connect, "/run/systemd/private", "program systemctl"),
				rule(securitypolicy.Manage, "systemd", "program systemctl"),
				rule(
					securitypolicy.Network,
					"netlink",
					"the sockets of the unit of call svc systemctl",
				),
				rule(
					securitypolicy.Network,
					"unix",
					"the sockets of the unit of call svc systemctl",
				),
				rule(securitypolicy.Read, "*",
					"call svc systemctl, which reads each file that its unit shows it"),
				rule(securitypolicy.Run, "systemctl", "call svc systemctl"),
				rule(securitypolicy.Statfs, "/", "program systemctl"),
				rule(
					securitypolicy.Write,
					"/tmp",
					"the private /tmp of the unit of call svc systemctl",
				),
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, securitypolicy.UnitModel(tc.unit, tc.agent))
		})
	}
}

func (s *ConfinePublicTestSuite) TestUnitPolicy() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		platforms []behavior.PlatformName
		render    func(securitypolicy.Unit, []securitypolicy.Rule) ([]string, []securitypolicy.Rule, error)
		golden    string
		wantErr   string
	}{
		{
			name:      "when the calls have each declaration, the SELinux domains are the golden file",
			behaviors: confined(),
			platforms: securitypolicy.SELinuxPlatforms,
			render:    securitypolicy.SELinuxUnit,
			golden:    "units.cil.golden",
		},
		{
			name:      "when the calls have each declaration, the AppArmor profiles are the golden file",
			behaviors: confined(),
			platforms: securitypolicy.AppArmorFamilies,
			render:    securitypolicy.AppArmorUnit,
			golden:    "units.apparmor.golden",
		},
		{
			name: "when two behaviors give one domain, it is an error",
			behaviors: []*behavior.Behavior{
				probe("a.b", behavior.Root("ip", "link").WritesNothing()),
				probe("a_b", behavior.Root("ip", "link").WritesNothing()),
			},
			platforms: securitypolicy.SELinuxPlatforms,
			render:    securitypolicy.SELinuxUnit,
			wantErr:   "the calls of ip by a.b and of ip by a_b have the domain osapi_call_a_b_ip_t: rename one",
		},
		{
			name: "when a call writes a path with no label, it is an error",
			behaviors: []*behavior.Behavior{
				probe("acme", behavior.Root("rsync", "-a").Writes("/mnt/backup/*")),
			},
			platforms: securitypolicy.SELinuxPlatforms,
			render:    securitypolicy.SELinuxUnit,
			wantErr: "call acme rsync: /mnt/backup/* has no SELinux label in securitypolicy: " +
				"add it to pathLabels",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			lines, err := securitypolicy.UnitPolicy(tc.behaviors, tc.platforms, streams, tc.render)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			got := []byte(strings.Join(lines, "\n") + "\n")
			golden := filepath.Join("testdata", tc.golden)
			if *update {
				s.Require().NoError(os.WriteFile(golden, got, 0o644))
			}
			want, err := os.ReadFile(golden)
			s.Require().NoError(err)
			s.Equal(string(want), string(got))
		})
	}
}

// TestUnitRules: each renderer of the policy of a unit writes the rules of
// its model, with the name of the unit.
func (s *ConfinePublicTestSuite) TestUnitRules() {
	svc := securitypolicy.Unit{
		Confinement: behavior.ConfinementOf("svc", "systemctl"), Owner: "svc", Program: "systemctl",
	}
	tz := securitypolicy.Unit{
		Confinement: behavior.ConfinementOf(
			"tz",
			"timedatectl",
		),
		Owner:   "tz",
		Program: "timedatectl",
	}
	netplan := securitypolicy.Unit{
		Confinement: behavior.ConfinementOf("netconfig", "netplan"),
		Owner:       "netconfig",
		Program:     "netplan",
	}
	chronyc := securitypolicy.Unit{
		Confinement: behavior.ConfinementOf("ntp", "chronyc"), Owner: "ntp", Program: "chronyc",
	}
	rule := func(a securitypolicy.Access, target string) securitypolicy.Rule {
		return securitypolicy.Rule{Access: a, Target: target}
	}
	tests := []struct {
		name    string
		render  func(securitypolicy.Unit, []securitypolicy.Rule) ([]string, []securitypolicy.Rule, error)
		unit    securitypolicy.Unit
		rules   []securitypolicy.Rule
		want    []string
		wantErr string
	}{
		{
			name:   "SELinux: systemd starts the program, so the type of its file is the entry",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Run, "systemctl")},
			want: []string{
				"(type osapi_call_svc_systemctl_t)",
				"(optional osapi_call_svc_systemctl_entry (allow init_t osapi_call_svc_systemctl_t " +
					"(process (transition))) (allow init_t osapi_call_svc_systemctl_t (process2 " +
					"(nnp_transition nosuid_transition))) (allow osapi_call_svc_systemctl_t init_t " +
					"(fd (use))))",
				"(optional osapi_call_svc_systemctl_entry_systemd_systemctl_exec_t " +
					"(allow osapi_call_svc_systemctl_t systemd_systemctl_exec_t " +
					"(file (entrypoint execute getattr open read map))))",
			},
		},
		{
			name:   "SELinux: a read of each file is a read of each type of a file",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Read, securitypolicy.AnyPath)},
			want: []string{
				"(optional osapi_call_svc_systemctl_read_file_type_file (allow " +
					"osapi_call_svc_systemctl_t file_type (file (getattr open read map ioctl))))",
				"(optional osapi_call_svc_systemctl_read_nsfs_t_file (allow " +
					"osapi_call_svc_systemctl_t nsfs_t (file (getattr open read map ioctl))))",
			},
		},
		{
			name:   "SELinux: a capability of 32 or more has the class capability2",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{
				rule(securitypolicy.Capability, "CAP_CHOWN"),
				rule(securitypolicy.Capability, "CAP_MAC_ADMIN"),
			},
			want: []string{
				"(allow osapi_call_svc_systemctl_t self (capability (chown)))",
				"(allow osapi_call_svc_systemctl_t self (capability2 (mac_admin)))",
			},
		},
		{
			name:   "SELinux: systemd checks the domain that starts and stops a unit",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Manage, "systemd")},
			want: []string{
				"(optional osapi_call_svc_systemctl_manage (allow osapi_call_svc_systemctl_t " +
					"systemd_unit_file_type (service (start stop status reload))))",
				"(optional osapi_call_svc_systemctl_manage (allow osapi_call_svc_systemctl_t " +
					"init_t (system (status reload))))",
			},
		},
		{
			name:   "SELinux: a write of a pattern is a write of the type of its directory",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Write, "/srv/backup/*")},
			want: []string{
				"(optional osapi_call_svc_systemctl_write_var_t_file (allow " +
					"osapi_call_svc_systemctl_t var_t (file (getattr open read write append create " +
					"unlink rename link setattr lock map))))",
			},
		},
		{
			name:   "SELinux: a rule with no SELinux rule",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules:   []securitypolicy.Rule{rule(securitypolicy.Network, "sctp")},
			wantErr: "network sctp has no SELinux rule in securitypolicy",
		},
		{
			name:   "AppArmor: systemd starts the program in the profile, which signals its label",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules: []securitypolicy.Rule{rule(securitypolicy.Run, "timedatectl")},
			want: []string{
				"profile osapi-call-tz-timedatectl flags=(attach_disconnected) {",
				"  signal (send) peer=osapi-call-tz-timedatectl//&unconfined,",
				"  /{,usr/,usr/local/}{,s}bin/timedatectl ix,",
				"}",
			},
		},
		{
			name: "AppArmor: netplan apply as root runs ip, ethtool and the generator of netplan, " +
				"and its udevadm asks udev on each socket",
			render: securitypolicy.AppArmorUnit,
			unit:   netplan,
			rules:  securitypolicy.UnitModel(netplan, streams),
			want: []string{
				"  /{,usr/,usr/local/}{,s}bin/ip ix,",
				"  /{,usr/,usr/local/}{,s}bin/ethtool ix,",
				"  /usr/libexec/netplan/generate ix,",
				"  /run/udev/io.systemd.Udev{,/**} rw,",
				"  network inet dgram,",
			},
		},
		{
			name:   "AppArmor: chronyc asks chronyd on its UDP port of localhost",
			render: securitypolicy.AppArmorUnit, unit: chronyc,
			rules: securitypolicy.UnitModel(chronyc, streams),
			want:  []string{"  network inet dgram,"},
		},
		{
			name:   "AppArmor: a program that asks a service as root may call each method",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules: []securitypolicy.Rule{rule(securitypolicy.Bus, "org.freedesktop.timedate1")},
			want:  []string{"  dbus send bus=system peer=(name=org.freedesktop.timedate1),"},
		},
		{
			name:   "AppArmor: a read of each file, a write of a pattern and a capability",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules: []securitypolicy.Rule{
				rule(securitypolicy.Read, securitypolicy.AnyPath),
				rule(securitypolicy.Write, "/run/chrony/*"),
				rule(securitypolicy.Capability, "CAP_NET_ADMIN"),
				rule(securitypolicy.Manage, "systemd"),
			},
			want: []string{"  /** r,", "  /run/chrony/*{,/**} rwk,", "  capability net_admin,"},
		},
		{
			name:   "AppArmor: a write with a character of the syntax of a profile",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules:   []securitypolicy.Rule{rule(securitypolicy.Write, "/run/{a,b}")},
			wantErr: "write /run/{a,b} cannot be a path of the AppArmor profile",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, wrote, err := tc.render(tc.unit, tc.rules)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Subset(got, tc.want)
			s.Equal(tc.rules, wrote)
		})
	}
}

// TestBuiltInUnits: each renderer writes each rule of the model of each unit
// of a built-in call, so the two policies cannot let a unit do different
// things.
func (s *ConfinePublicTestSuite) TestBuiltInUnits() {
	tests := []struct {
		name      string
		platforms []behavior.PlatformName
		render    func(securitypolicy.Unit, []securitypolicy.Rule) ([]string, []securitypolicy.Rule, error)
	}{
		{"the SELinux domains", securitypolicy.SELinuxPlatforms, securitypolicy.SELinuxUnit},
		{"the AppArmor profiles", securitypolicy.AppArmorFamilies, securitypolicy.AppArmorUnit},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			units, err := securitypolicy.Units(behavior.All(), tc.platforms)
			s.Require().NoError(err)
			s.NotEmpty(units)
			for _, u := range units {
				model := securitypolicy.UnitModel(u, streams)
				_, wrote, err := tc.render(u, model)
				s.Require().NoError(err)
				s.Equal(model, wrote)
			}
		})
	}
}
