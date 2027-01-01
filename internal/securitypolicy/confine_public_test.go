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
	"flag"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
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
// the units of the broker and the files of the trust.
var streams = securitypolicy.Agent{
	Streams: "/run/osapi/privileged", Keys: "/var/lib/osapi/agent/pki",
	Secrets: []string{"/var/lib/osapi/signer"}, Configs: []string{"/etc/osapi/privileged"},
}

// step is the function of a privileged step of a test.
func step(
	context.Context,
	any,
	struct{},
) (struct{}, error) {
	return struct{}{}, nil
}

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
		probe("net",
			behavior.Privileged("destroy", step).Bus("org.freedesktop.NetworkManager").
				WritesNothing(),
			behavior.Privileged("write", step).Writes("/etc/net/*").Runs("docker").
				Needs("CAP_CHOWN").RootEquivalent(),
			behavior.Privileged("signal", step).Needs("CAP_KILL").WritesNothing()),
		probe("install",
			behavior.Privileged("install", step).Writes("*").Runs(behavior.AnyProgram).
				RootEquivalent(),
			behavior.Privileged("plan", step).Runs(behavior.AnyProgram).Read(),
			behavior.Privileged("compare", step).Needs("CAP_DAC_READ_SEARCH").Read()),
	}
}

func (s *ConfinePublicTestSuite) TestUnits() {
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		// migrations registers a migration of an extension and one of osapi.
		migrations bool
		want       []securitypolicy.Unit
		wantErr    string
	}{
		{
			name: "when the build has a migration of an extension, it has a unit of its own " +
				"domain that writes what it reads and writes, and one of osapi has none",
			migrations: true,
			want: []securitypolicy.Unit{{
				Confinement: securitypolicy.MigrationConfinement("acme.move-store"),
				Owner:       "acme.move-store", Program: securitypolicy.MigrationProgram,
				Writes: []string{"/var/lib/acme/old.db", "/var/lib/acme/store/*"},
				Caps:   securitypolicy.MigrationCaps(),
			}},
		},
		{
			name:      "when the calls of a behavior run one program, they share a unit",
			behaviors: confined()[3:4],
			want: []securitypolicy.Unit{
				{
					// docker has its own domain, and is equal to root.
					Confinement: behavior.ConfinementOf("svc", "docker"),
					Owner:       "svc", Program: "docker", Kind: securitypolicy.Broad,
				},
				{
					Confinement: behavior.ConfinementOf("svc", "systemctl"),
					Owner:       "svc", Program: "systemctl",
				},
			},
		},
		{
			name:      "when a behavior has steps, each step has a unit of its kind",
			behaviors: confined()[4:],
			want: []securitypolicy.Unit{
				{
					// compare reads the files of the trust for the plan.
					Confinement: behavior.StepConfinementOf("install", "compare"),
					Owner:       "install", Step: "compare", ReadsTrust: true,
					Caps: []string{"CAP_DAC_READ_SEARCH"},
				},
				{
					Confinement: behavior.StepConfinementOf("install", "install"),
					Owner:       "install", Step: "install", Kind: securitypolicy.Trust,
					Writes: []string{"*"}, Runs: []string{"*"},
				},
				{
					// The plan runs each program, and reads no file of the trust.
					Confinement: behavior.StepConfinementOf("install", "plan"),
					Owner:       "install", Step: "plan", Kind: securitypolicy.Broad,
					Runs: []string{"*"},
				},
				{
					Confinement: behavior.StepConfinementOf("net", "destroy"),
					Owner:       "net", Step: "destroy",
					Bus: []string{"org.freedesktop.NetworkManager"},
				},
				{
					Confinement: behavior.StepConfinementOf("net", "signal"),
					Owner:       "net", Step: "signal", Caps: []string{"CAP_KILL"},
				},
				{
					Confinement: behavior.StepConfinementOf("net", "write"),
					Owner:       "net", Step: "write", Kind: securitypolicy.Broad,
					Writes: []string{"/etc/net/*"}, Runs: []string{"docker"},
					Caps: []string{"CAP_CHOWN"},
				},
			},
		},
		{
			name: "when a step is compare of install, its narrow unit reads the trust, and a " +
				"compare of another behavior does not",
			behaviors: []*behavior.Behavior{
				probe("install", behavior.Privileged("compare", step).Read()),
				probe("acme", behavior.Privileged("compare", step).Read()),
			},
			want: []securitypolicy.Unit{
				{
					Confinement: behavior.StepConfinementOf("acme", "compare"),
					Owner:       "acme", Step: "compare",
				},
				{
					Confinement: behavior.StepConfinementOf("install", "compare"),
					Owner:       "install", Step: "compare", ReadsTrust: true,
				},
			},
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
			wantErr: "the call acme.sync rsync and the call acme_sync rsync have the domain " +
				"osapi_call_acme_sync_rsync_t: rename one",
		},
		{
			name: "when a step and a step of another behavior give one domain, it is an error",
			behaviors: []*behavior.Behavior{
				probe("a.b", behavior.Privileged("c", step).WritesNothing()),
				probe("a", behavior.Privileged("b-c", step).WritesNothing()),
			},
			wantErr: "the step a.b c and the step a b-c have the domain osapi_step_a_b_c_t: " +
				"rename one",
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
			if tc.migrations {
				ext := migration.Register(migration.Define(1, "acme.move-store", "v1.2.0",
					"Move", nil, nil, migration.Reads("/var/lib/acme/old.db"),
					migration.Writes("/var/lib/acme/store/*")))
				// The package of a migration of an extension is of its own module.
				ext.By = "github.com/acme/osapi-store/migrations"
				migration.Register(migration.Define(1, "move-store", "v0.4.0", "Move", nil, nil))
				defer migration.Unregister("acme.move-store")
				defer migration.Unregister("move-store")
			}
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
		{
			name: "when the step runs a program and calls a service, it has each",
			unit: securitypolicy.Unit{
				Owner: "net", Step: "destroy", Runs: []string{"/usr/bin/ip"},
				Bus: []string{"org.freedesktop.NetworkManager"},
			},
			want: []securitypolicy.Rule{
				{
					Access: securitypolicy.Bus, Target: "org.freedesktop.NetworkManager",
					From: "step net destroy",
				},
				{
					Access: securitypolicy.Connect, Target: "/run/dbus/system_bus_socket",
					From: "step net destroy",
				},
				{
					Access: securitypolicy.Network, Target: "netlink",
					From: "the sockets of the unit of step net destroy",
				},
				{Access: securitypolicy.Network, Target: "netlink-admin", From: "program ip"},
				{
					Access: securitypolicy.Network, Target: "unix",
					From: "the sockets of the unit of step net destroy",
				},
				{Access: securitypolicy.Process, Target: "setcap", From: "program ip"},
				{
					Access: securitypolicy.Process, Target: "setpgid",
					From: "the process group of each program of step net destroy",
				},
				{
					Access: securitypolicy.Read, Target: "*",
					From: "step net destroy, which reads each file that its unit shows it",
				},
				{Access: securitypolicy.Run, Target: "ip", From: "step net destroy"},
				{Access: securitypolicy.Run, Target: "osapi", From: "step net destroy"},
				{
					Access: securitypolicy.Write, Target: "/tmp",
					From: "the private /tmp of the unit of step net destroy",
				},
			},
		},
		{
			name: "when the step writes a path, it writes the temporary file beside it, " +
				"and a tree has its own",
			unit: securitypolicy.Unit{
				Owner: "net", Step: "write", Writes: []string{"/etc/net/*.conf", "/etc/net/d/**"},
			},
			want: []securitypolicy.Rule{
				rule(securitypolicy.Network, "netlink",
					"the sockets of the unit of step net write"),
				rule(securitypolicy.Network, "unix", "the sockets of the unit of step net write"),
				rule(securitypolicy.Read, "*",
					"step net write, which reads each file that its unit shows it"),
				rule(securitypolicy.Run, "osapi", "step net write"),
				rule(securitypolicy.Write, "/etc/net/*.conf", "step net write"),
				rule(securitypolicy.Write, "/etc/net/*.conf.osapi-*",
					"the temporary file beside /etc/net/*.conf of step net write"),
				rule(securitypolicy.Write, "/etc/net/d/**", "step net write"),
				rule(
					securitypolicy.Write,
					"/tmp",
					"the private /tmp of the unit of step net write",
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
		render    func(securitypolicy.Unit, []securitypolicy.Rule, securitypolicy.Agent) ([]string, []securitypolicy.Rule, error)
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
			wantErr:   "the call a.b ip and the call a_b ip have the domain osapi_call_a_b_ip_t: rename one",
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
	broad := securitypolicy.Unit{
		Confinement: behavior.StepConfinementOf("net", "write"), Owner: "net", Step: "write",
		Kind: securitypolicy.Broad, Writes: []string{"/etc/net/*"}, Runs: []string{"docker"},
		Caps: []string{"CAP_CHOWN"},
	}
	trust := securitypolicy.Unit{
		Confinement: behavior.StepConfinementOf("install", "install"), Owner: "install",
		Step: "install", Kind: securitypolicy.Trust, Writes: []string{"*"},
		Runs: []string{"docker"},
	}
	own := securitypolicy.Unit{
		Confinement: behavior.ConfinementOf("pkg", "dnf"), Owner: "pkg", Program: "dnf",
		Kind: securitypolicy.Broad,
	}
	hostnameSet := securitypolicy.Unit{
		Confinement: behavior.StepConfinementOf("hostname", "set"), Owner: "hostname",
		Step: "set", Runs: []string{"hostnamectl"},
	}
	builtIn, err := securitypolicy.Units(behavior.All(), securitypolicy.AppArmorFamilies)
	s.Require().NoError(err)
	var fileWrite, plan, compare, containers, locked securitypolicy.Unit
	for _, u := range builtIn {
		switch u.Profile {
		case "osapi-step-file-write":
			fileWrite = u
		case "osapi-step-install-plan":
			plan = u
		case "osapi-step-install-compare":
			compare = u
		case "osapi-step-docker-containers":
			containers = u
		case "osapi-step-user-locked":
			locked = u
		}
	}
	rule := func(a securitypolicy.Access, target string) securitypolicy.Rule {
		return securitypolicy.Rule{Access: a, Target: target}
	}
	tests := []struct {
		name    string
		render  func(securitypolicy.Unit, []securitypolicy.Rule, securitypolicy.Agent) ([]string, []securitypolicy.Rule, error)
		unit    securitypolicy.Unit
		rules   []securitypolicy.Rule
		want    []string
		wantNot []string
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
				"(optional osapi_call_svc_systemctl_read_osapi_readable_file_file (allow " +
					"osapi_call_svc_systemctl_t osapi_readable_file (file (getattr open read map " +
					"ioctl))))",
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
			name: "SELinux: a write of a keyfile of NetworkManager is a write of the type of " +
				"system-connections",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Write,
				"/etc/NetworkManager/system-connections/osapi-*.nmconnection.osapi-*")},
			want: []string{
				"(optional osapi_call_svc_systemctl_write_NetworkManager_etc_rw_t_dir (allow " +
					"osapi_call_svc_systemctl_t NetworkManager_etc_rw_t (dir (getattr open read " +
					"search write add_name remove_name create rmdir setattr rename))))",
			},
			wantNot: []string{
				"(optional osapi_call_svc_systemctl_write_etc_t_dir (allow " +
					"osapi_call_svc_systemctl_t etc_t (dir (getattr open read " +
					"search write add_name remove_name create rmdir setattr rename))))",
			},
		},
		{
			name: "SELinux: a step that runs a program sets the process group of the " +
				"program, as the exec of osapi does",
			render: securitypolicy.SELinuxUnit, unit: hostnameSet,
			rules: securitypolicy.UnitModel(hostnameSet, streams),
			want: []string{
				"(allow osapi_step_hostname_set_t self (process (setpgid)))",
			},
		},
		{
			name: "SELinux: CAP_KILL also reads the /proc/<pid> of each process, as the " +
				"signal step reads the process that it signals",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Capability, "CAP_KILL")},
			want: []string{
				"(allow osapi_call_svc_systemctl_t domain (dir (getattr open read search)))",
				"(allow osapi_call_svc_systemctl_t domain (file (getattr open read)))",
				"(allow osapi_call_svc_systemctl_t domain (lnk_file (getattr read)))",
			},
		},
		{
			name:   "SELinux: CAP_KILL is a signal of each process",
			render: securitypolicy.SELinuxUnit, unit: svc,
			rules: []securitypolicy.Rule{rule(securitypolicy.Capability, "CAP_KILL")},
			want: []string{
				"(allow osapi_call_svc_systemctl_t self (capability (kill)))",
				"(allow osapi_call_svc_systemctl_t domain (process (signal signull sigkill sigstop)))",
			},
		},
		{
			name:   "SELinux: a broad domain is in the attribute of the broad domains",
			render: securitypolicy.SELinuxUnit, unit: broad,
			rules: securitypolicy.UnitModel(broad, streams),
			want: []string{
				";; step net write: broad",
				"(typeattributeset osapi_broad_domain (osapi_step_net_write_t))",
				"(optional osapi_step_net_write_entry_bin_t (allow osapi_step_net_write_t bin_t " +
					"(file (entrypoint execute getattr open read map))))",
			},
			wantNot: []string{"(allow osapi_step_net_write_t self (capability (chown)))"},
		},
		{
			name:   "SELinux: a program with its own domain changes to it",
			render: securitypolicy.SELinuxUnit, unit: broad,
			rules: securitypolicy.UnitModel(broad, streams),
			want: []string{
				"(optional osapi_step_net_write_own_container_runtime_t_container_runtime_exec_t " +
					"(typetransition osapi_step_net_write_t container_runtime_exec_t process " +
					"container_runtime_t) (allow osapi_step_net_write_t container_runtime_exec_t " +
					"(file (getattr open read execute map))) (allow osapi_step_net_write_t " +
					"container_runtime_t (process (transition))) (allow osapi_step_net_write_t " +
					"container_runtime_t (process2 (nnp_transition nosuid_transition))) (allow " +
					"container_runtime_t osapi_step_net_write_t (fd (use))) (allow " +
					"container_runtime_t osapi_step_net_write_t (fifo_file (getattr read write " +
					"append ioctl lock))) (allow container_runtime_t osapi_step_net_write_t " +
					"(process (sigchld))))",
			},
		},
		{
			name: "SELinux: the trust domain is broad and writes the trust, with no " +
				"unconfined attribute, and a program with its own domain changes to it",
			render: securitypolicy.SELinuxUnit, unit: trust,
			rules: securitypolicy.UnitModel(trust, streams),
			want: []string{
				";; step install install: trust",
				"(typeattributeset osapi_broad_domain (osapi_step_install_install_t))",
				"(typeattributeset osapi_trust_domain (osapi_step_install_install_t))",
				"(optional osapi_step_install_install_own_container_runtime_t_" +
					"container_runtime_exec_t (typetransition osapi_step_install_install_t " +
					"container_runtime_exec_t process container_runtime_t) (allow " +
					"osapi_step_install_install_t container_runtime_exec_t (file (getattr open " +
					"read execute map))) (allow osapi_step_install_install_t container_runtime_t " +
					"(process (transition))) (allow osapi_step_install_install_t " +
					"container_runtime_t (process2 (nnp_transition nosuid_transition))) (allow " +
					"container_runtime_t osapi_step_install_install_t (fd (use))) (allow " +
					"container_runtime_t osapi_step_install_install_t (fifo_file (getattr read " +
					"write append ioctl lock))) (allow container_runtime_t " +
					"osapi_step_install_install_t (process (sigchld))))",
			},
			wantNot: []string{
				"(optional osapi_step_install_install_unconfined (typeattributeset " +
					"unconfined_domain_type (osapi_step_install_install_t)))",
			},
		},
		{
			name:   "SELinux: the domain of the plan of install is broad, and reads no secret",
			render: securitypolicy.SELinuxUnit, unit: plan,
			rules: securitypolicy.UnitModel(plan, streams),
			want: []string{
				";; step install plan: broad",
				"(typeattributeset osapi_broad_domain (osapi_step_install_plan_t))",
			},
			wantNot: []string{
				"(allow osapi_step_install_plan_t osapi_secret_file (dir (getattr open read " +
					"search ioctl lock)))",
				"(allow osapi_step_install_plan_t osapi_secret_file (file (getattr open read " +
					"map ioctl lock execute execute_no_trans)))",
				"(optional osapi_step_install_plan_unconfined (typeattributeset " +
					"unconfined_domain_type (osapi_step_install_plan_t)))",
			},
		},
		{
			name: "SELinux: the domain of compare of install is narrow, and reads the secrets " +
				"for the plan",
			render: securitypolicy.SELinuxUnit, unit: compare,
			rules: securitypolicy.UnitModel(compare, streams),
			want: []string{
				";; step install compare: narrow, reads the trust",
				"(allow osapi_step_install_compare_t osapi_secret_file (dir (getattr open " +
					"read search ioctl lock)))",
				"(allow osapi_step_install_compare_t osapi_secret_file (file (getattr open " +
					"read map ioctl lock)))",
			},
			wantNot: []string{
				"(allow osapi_step_install_compare_t osapi_secret_file (file (getattr open " +
					"read map ioctl lock execute execute_no_trans)))",
				"(typeattributeset osapi_broad_domain (osapi_step_install_compare_t))",
				"(optional osapi_step_install_compare_unconfined (typeattributeset " +
					"unconfined_domain_type (osapi_step_install_compare_t)))",
			},
		},
		{
			name:   "SELinux: a call of a program with its own domain gets none",
			render: securitypolicy.SELinuxUnit, unit: own,
			rules: securitypolicy.UnitModel(own, streams),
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
			name:   "AppArmor: each profile but the trust profile denies the files of the trust",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules: []securitypolicy.Rule{rule(securitypolicy.Run, "timedatectl")},
			want: []string{
				"  deny /var/lib/osapi/agent/pki{,/**} rwlk,",
				"  deny /var/lib/osapi/signer{,/**} rwlk,",
				"  deny /etc/osapi/privileged{,/**} wl,",
				"  deny /sys/kernel/security/{,**} w,",
			},
		},
		{
			name:   "AppArmor: CAP_KILL is a signal of each process",
			render: securitypolicy.AppArmorUnit, unit: tz,
			rules: []securitypolicy.Rule{rule(securitypolicy.Capability, "CAP_KILL")},
			want:  []string{"  capability kill,", "  signal (send),"},
		},
		{
			name: "AppArmor: a broad profile lets each thing, and writes the trees that its " +
				"sandbox opens",
			render: securitypolicy.AppArmorUnit, unit: broad,
			rules: securitypolicy.UnitModel(broad, streams),
			want: []string{
				"# step net write: broad",
				"profile osapi-step-net-write flags=(attach_disconnected) {",
				"  capability,",
				"  /{,**} mrlkix,",
				"  /etc/net{,/**} w,",
				"  /run/osapi/privileged{,/**} w,",
				"  /tmp{,/**} w,",
				"  deny /var/lib/osapi/signer{,/**} rwlk,",
			},
			wantNot: []string{"  /{,**} w,"},
		},
		{
			name:   "AppArmor: a broad profile that writes each file writes each path",
			render: securitypolicy.AppArmorUnit,
			unit: securitypolicy.Unit{
				Confinement: behavior.ConfinementOf("pkg", "apt-get"), Owner: "pkg",
				Program: "apt-get", Kind: securitypolicy.Broad,
				Relaxed: []behavior.Relax{behavior.ProtectSystem},
			},
			want: []string{"  /{,**} w,", "  deny /sys/kernel/security/{,**} w,"},
		},
		{
			name: "AppArmor: the write step of file writes only the trees of its write " +
				"allowlist, and not a file of the trust",
			render: securitypolicy.AppArmorUnit, unit: fileWrite,
			rules: securitypolicy.UnitModel(fileWrite, streams),
			want: []string{
				"  /etc{,/**} w,", "  /opt{,/**} w,", "  /srv{,/**} w,", "  /var/lib{,/**} w,",
				"  deny /var/lib/osapi/agent/pki{,/**} rwlk,",
				"  deny /etc/osapi/privileged{,/**} wl,",
			},
			wantNot: []string{"  /{,**} w,", "  /usr{,/**} w,"},
		},
		{
			name: "AppArmor: the profile of the plan of install is broad, and denies each read " +
				"of a secret",
			render: securitypolicy.AppArmorUnit, unit: plan,
			rules: securitypolicy.UnitModel(plan, streams),
			want: []string{
				"# step install plan: broad",
				"profile osapi-step-install-plan flags=(attach_disconnected) {",
				"  /{,**} mrlkix,",
				"  deny /var/lib/osapi/agent/pki{,/**} rwlk,",
				"  deny /var/lib/osapi/signer{,/**} rwlk,",
				"  deny /etc/osapi/privileged{,/**} wl,",
				"  deny /sys/kernel/security/{,**} w,",
			},
			wantNot: []string{
				"  /{,**} w,",
				"  deny /var/lib/osapi/agent/pki{,/**} wl,",
				"  deny /var/lib/osapi/signer{,/**} wl,",
			},
		},
		{
			name: "AppArmor: a broad profile connects to each socket in /run, as the plan of " +
				"install connects to the private socket of systemd",
			render: securitypolicy.AppArmorUnit, unit: plan,
			rules: securitypolicy.UnitModel(plan, streams),
			want:  []string{"  /run/** w,"},
		},
		{
			name: "AppArmor: docker as root connects to the socket of dockerd, as the step " +
				"containers of docker does",
			render: securitypolicy.AppArmorUnit, unit: containers,
			rules: securitypolicy.UnitModel(containers, streams),
			want: []string{
				"  /{,usr/,usr/local/}{,s}bin/docker ix,",
				"  /run/docker.sock{,/**} rw,",
			},
		},
		{
			name: "AppArmor: the step locked of user runs id, with which the users collector " +
				"of gohai names the current user",
			render: securitypolicy.AppArmorUnit, unit: locked,
			rules: securitypolicy.UnitModel(locked, streams),
			want: []string{
				"  /{,usr/,usr/local/}{,s}bin/id ix,",
				"  /usr/lib/cargo/bin/coreutils/id ix,",
			},
		},
		{
			name: "AppArmor: the profile of compare of install is narrow, runs no program, and " +
				"denies only a write of the files of the trust",
			render: securitypolicy.AppArmorUnit, unit: compare,
			rules: securitypolicy.UnitModel(compare, streams),
			want: []string{
				"# step install compare: narrow, reads the trust",
				"profile osapi-step-install-compare flags=(attach_disconnected) {",
				"  /{,**} r,",
				"  capability dac_read_search,",
				"  deny /var/lib/osapi/agent/pki{,/**} wl,",
				"  deny /var/lib/osapi/signer{,/**} wl,",
				"  deny /etc/osapi/privileged{,/**} wl,",
			},
			wantNot: []string{
				"  /{,**} mrlkix,",
				"  capability,",
				"  network,",
				"  deny /var/lib/osapi/agent/pki{,/**} rwlk,",
				"  deny /var/lib/osapi/signer{,/**} rwlk,",
			},
		},
		{
			name: "AppArmor: the trust profile has the rules of a broad profile, and denies " +
				"no file of the trust",
			render: securitypolicy.AppArmorUnit, unit: trust,
			rules: securitypolicy.UnitModel(trust, streams),
			want: []string{
				"# step install install: trust",
				"profile osapi-step-install-install flags=(attach_disconnected) {",
				"  capability,",
				"  /{,**} mrlkix,",
				"  /{,**} w,",
				"}",
			},
			wantNot: []string{
				"profile osapi-step-install-install flags=(unconfined) {",
				"  deny /sys/kernel/security/{,**} w,",
				"  deny /var/lib/osapi/signer{,/**} rwlk,",
			},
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
			want: []string{"  /{,**} r,", "  /run/chrony/*{,/**} rwk,", "  capability net_admin,"},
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
			got, wrote, err := tc.render(tc.unit, tc.rules, streams)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Subset(got, tc.want)
			for _, l := range tc.wantNot {
				s.NotContains(got, l)
			}
			s.Equal(tc.rules, wrote)
		})
	}
}

// apparmorAllows reports whether the rules of a profile let perm on p, as
// AppArmor matches a path: a directory ends with /, a * or a ** that follows
// a / matches one character or more, and a deny rule wins.
func apparmorAllows(
	lines []string,
	p string,
	perm string,
) bool {
	allowed := false
	for _, l := range lines {
		l, deny := strings.CutPrefix(strings.TrimSpace(l), "deny ")
		glob, perms, ok := strings.Cut(strings.TrimSuffix(l, ","), " ")
		if !ok || !strings.Contains(perms, perm) ||
			!strings.HasPrefix(glob, "/") && !strings.HasPrefix(glob, "@{") {
			continue
		}
		var re strings.Builder
		for i := 0; i < len(glob); i++ {
			switch c := glob[i]; {
			case strings.HasPrefix(glob[i:], "@{PROC}"):
				re.WriteString("/proc/")
				i += len("@{PROC}") - 1
			case strings.HasPrefix(glob[i:], "@{pid}"):
				re.WriteString("[0-9]+")
				i += len("@{pid}") - 1
			case c == '*':
				if strings.HasSuffix(re.String(), "/") {
					re.WriteString("[^/]")
				}
				if strings.HasPrefix(glob[i:], "**") {
					re.WriteString(".*")
					i++
				} else {
					re.WriteString("[^/]*")
				}
			case c == '?':
				re.WriteString("[^/]")
			case c == '{':
				re.WriteString("(?:")
			case c == '}':
				re.WriteString(")")
			case c == ',':
				re.WriteString("|")
			default:
				re.WriteString(regexp.QuoteMeta(string(c)))
			}
		}
		if regexp.MustCompile("^" + re.String() + "$").MatchString(p) {
			if deny {
				return false
			}
			allowed = true
		}
	}

	return allowed
}

// TestBuiltInUnits: each renderer writes each rule of the model of each unit
// of a built-in call, so the two policies cannot let a unit do different
// things, and each profile of a step lets it do what its filesystem does.
func (s *ConfinePublicTestSuite) TestBuiltInUnits() {
	// walks checks that the profile of each step lets the walk of its
	// filesystem open each directory from / to the directory of each path
	// that the step writes, as the walk of MkdirAll does before it makes
	// one, and write the path and the temporary file of atomicfile beside it.
	walks := func(u securitypolicy.Unit, lines []string) {
		if u.Step == "" {
			return
		}
		var refused []string
		for _, w := range u.Writes {
			if w == securitypolicy.AnyPath {
				continue
			}
			p := strings.NewReplacer("*", "x", "?", "x").Replace(w)
			for d := path.Dir(p); ; d = path.Dir(d) {
				if dir := strings.TrimSuffix(d, "/") + "/"; !apparmorAllows(lines, dir, "r") {
					refused = append(refused, u.Profile+" opens "+dir)
				}
				if d == "/" {
					break
				}
			}
			for _, f := range []string{p, p + ".osapi-1-1-0123456789abcdef"} {
				if !apparmorAllows(lines, f, "w") {
					refused = append(refused, u.Profile+" writes "+f)
				}
			}
		}
		s.Empty(refused)
	}
	tests := []struct {
		name         string
		platforms    []behavior.PlatformName
		render       func(securitypolicy.Unit, []securitypolicy.Rule, securitypolicy.Agent) ([]string, []securitypolicy.Rule, error)
		validateFunc func(securitypolicy.Unit, []string)
	}{
		{
			name:      "the SELinux domains",
			platforms: securitypolicy.SELinuxPlatforms,
			render:    securitypolicy.SELinuxUnit,
		},
		{
			name:      "the AppArmor profiles",
			platforms: securitypolicy.AppArmorFamilies,
			render:    securitypolicy.AppArmorUnit,
		},
		{
			name: "each AppArmor profile of a step opens each directory from / to each " +
				"directory that the step makes, and writes its files there",
			platforms:    securitypolicy.AppArmorFamilies,
			render:       securitypolicy.AppArmorUnit,
			validateFunc: walks,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			units, err := securitypolicy.Units(behavior.All(), tc.platforms)
			s.Require().NoError(err)
			s.NotEmpty(units)
			for _, u := range units {
				model := securitypolicy.UnitModel(u, streams)
				lines, wrote, err := tc.render(u, model, streams)
				s.Require().NoError(err)
				s.Equal(model, wrote)
				if tc.validateFunc != nil {
					tc.validateFunc(u, lines)
				}
			}
		})
	}
}

// TestUnconfined: the check fails a behavior whose call or step a policy
// does not confine, and the policy of each registered behavior confines each
// one.
func (s *ConfinePublicTestSuite) TestUnconfined() {
	render := func(behaviors []*behavior.Behavior) (string, string) {
		module, err := securitypolicy.SELinux(behaviors, nil, streams)
		s.Require().NoError(err)
		profiles, err := securitypolicy.AppArmor(behaviors, nil, streams)
		s.Require().NoError(err)

		return module, profiles
	}
	tests := []struct {
		name      string
		behaviors []*behavior.Behavior
		policy    func(module, profiles string) (string, string)
		want      []string
	}{
		{
			name:      "when the policy has each domain and profile, it confines each call and step",
			behaviors: confined(),
		},
		{
			name:      "when the policy of each registered behavior is checked, it confines each one",
			behaviors: behavior.All(),
		},
		{
			name:      "when the module has no domain of a step, the check names the step",
			behaviors: confined()[4:5],
			policy: func(module, profiles string) (string, string) {
				return strings.ReplaceAll(module, "(type osapi_step_net_destroy_t)", ""), profiles
			},
			want: []string{
				"step net destroy has no SELinux domain osapi_step_net_destroy_t: " +
					"the policy confines each call and each step",
			},
		},
		{
			name:      "when the profiles have no profile of a call, the check names the call",
			behaviors: confined()[3:4],
			policy: func(module, profiles string) (string, string) {
				return module, strings.ReplaceAll(profiles,
					"profile osapi-call-svc-systemctl flags=", "")
			},
			want: []string{
				"call svc systemctl has no AppArmor profile osapi-call-svc-systemctl: " +
					"the policy confines each call and each step",
			},
		},
		{
			name: "when a call of a program with its own domain has no domain of osapi, it is " +
				"confined",
			behaviors: confined()[3:4],
			policy: func(module, profiles string) (string, string) {
				return strings.ReplaceAll(module, "osapi_call_svc_docker_t", ""), profiles
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			module, profiles := render(tc.behaviors)
			if tc.policy != nil {
				module, profiles = tc.policy(module, profiles)
			}
			var got []string
			for _, p := range securitypolicy.Unconfined(tc.behaviors, module, profiles) {
				s.Equal(behavior.RulePolicy, p.Rule)
				got = append(got, p.Message)
			}
			s.Equal(tc.want, got)
		})
	}
}
