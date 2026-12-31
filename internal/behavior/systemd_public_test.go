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
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type SystemdPublicTestSuite struct {
	suite.Suite
}

func TestSystemdPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SystemdPublicTestSuite))
}

// TearDownSubTest empties the registry that a row filled.
func (s *SystemdPublicTestSuite) TearDownSubTest() {
	behavior.Reset()
}

func (s *SystemdPublicTestSuite) TestUnit() {
	tests := []struct {
		name    string
		b       *behavior.Behavior
		writes  []string
		caps    []string
		relaxed []behavior.Relax
		want    []string
	}{
		{
			name: "when a call writes paths and needs capabilities",
			b:    rootBehavior(behavior.Relaxes(behavior.ProtectKernelTunables)),
			writes: []string{
				"/etc/sysctl.d/osapi-*.conf",
				"/etc/hosts",
				"*",
				"/etc/a/[ab]/x",
				"/etc/x",
			},
			caps: []string{"CAP_KILL", "CAP_CHOWN", "CAP_KILL"},
			want: []string{
				"ProtectSystem=strict",
				"ReadWritePaths=-/",
				"ReadWritePaths=-/etc",
				"ReadWritePaths=-/etc/a",
				"ReadWritePaths=-/etc/sysctl.d",
				"CapabilityBoundingSet=CAP_CHOWN CAP_KILL",
				"NoNewPrivileges=yes",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=yes",
				"ProtectKernelTunables=no",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
				"SystemCallFilter=~@clock",
				"SystemCallErrorNumber=EPERM",
			},
		},
		{
			name:    "when the step relaxes a setting that its behavior keeps",
			b:       rootBehavior(),
			relaxed: []behavior.Relax{behavior.PrivateDevices},
			want: []string{
				"ProtectSystem=strict",
				"CapabilityBoundingSet=",
				"NoNewPrivileges=yes",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=no",
				"ProtectKernelTunables=yes",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
				"SystemCallFilter=~@clock",
				"SystemCallErrorNumber=EPERM",
			},
		},
		{
			name: "when the behavior relaxes NoNewPrivileges",
			b: rootBehavior(behavior.Relaxes(behavior.NoNewPrivileges),
				behavior.Root("docker", "ps").RootEquivalent()),
			want: []string{
				"ProtectSystem=strict",
				"CapabilityBoundingSet=",
				"NoNewPrivileges=no",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=yes",
				"ProtectKernelTunables=yes",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
				"SystemCallFilter=~@clock",
				"SystemCallErrorNumber=EPERM",
			},
		},
		{
			name: "when a call needs a capability of the clock that its behavior keeps from it",
			b:    rootBehavior(),
			caps: []string{"CAP_SYS_TIME", "CAP_KILL", "CAP_WAKE_ALARM"},
			want: []string{
				"ProtectSystem=strict",
				"CapabilityBoundingSet=CAP_KILL",
				"NoNewPrivileges=yes",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=yes",
				"ProtectKernelTunables=yes",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
				"SystemCallFilter=~@clock",
				"SystemCallErrorNumber=EPERM",
			},
		},
		{
			name: "when the behavior relaxes ProtectClock",
			b:    rootBehavior(behavior.Relaxes(behavior.ProtectClock)),
			caps: []string{"CAP_SYS_TIME"},
			want: []string{
				"ProtectSystem=strict",
				"CapabilityBoundingSet=CAP_SYS_TIME",
				"NoNewPrivileges=yes",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=yes",
				"ProtectKernelTunables=yes",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
			},
		},
		{
			name: "when the behavior relaxes ProtectSystem",
			b: rootBehavior(behavior.Relaxes(behavior.ProtectSystem),
				behavior.Root("docker", "ps").RootEquivalent()),
			want: []string{
				"ProtectSystem=no",
				"CapabilityBoundingSet=",
				"NoNewPrivileges=yes",
				"PrivateTmp=yes",
				"Environment=HOME=/tmp",
				"ProtectHome=yes",
				"PrivateDevices=yes",
				"ProtectKernelTunables=yes",
				"ProtectKernelModules=yes",
				"ProtectControlGroups=yes",
				"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
				"SystemCallFilter=~@clock",
				"SystemCallErrorNumber=EPERM",
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.Unit(tc.writes, tc.caps, tc.relaxed...))
		})
	}
}

// TestCallUnit: the unit of a call runs as root, with its capabilities and
// the settings that it relaxes.
func (s *SystemdPublicTestSuite) TestCallUnit() {
	tests := []struct {
		name    string
		call    *behavior.RootCall
		want    []string
		wantNot []string
		// opensAll is a unit with no InaccessiblePaths.
		opensAll bool
		// unmountable are the paths that systemd cannot hide on the host.
		unmountable []string
		// wantIn are the values that the line with each prefix holds.
		wantIn map[string][]string
		// wantNotIn are the values that the line with each prefix does not
		// hold.
		wantNotIn map[string][]string
		// wantPrefixNot are prefixes that no line has.
		wantPrefixNot []string
	}{
		{
			name: "when the call relaxes NoNewPrivileges, it runs as root without it",
			call: behavior.Root("docker", "ps").RootEquivalent().Needs("CAP_NET_RAW").
				Relaxes(behavior.NoNewPrivileges),
			want:    []string{"CapabilityBoundingSet=CAP_NET_RAW", "NoNewPrivileges=no"},
			wantNot: []string{"DynamicUser=yes", "AmbientCapabilities=CAP_NET_RAW"},
		},
		{
			name: "when the call is not RootEquivalent, /etc holds only what each program reads",
			call: behavior.Root("ip", "link", "show").Needs("CAP_NET_ADMIN"),
			want: []string{
				"TemporaryFileSystem=/etc:ro",
				"InaccessiblePaths=-/root",
			},
			wantIn: map[string][]string{
				"BindReadOnlyPaths=": {"-/etc/passwd", "-/etc/ld.so.cache", "-/etc/iproute2"},
			},
			wantNotIn: map[string][]string{
				"BindReadOnlyPaths=": {
					"-/etc/shadow", "-/etc/gshadow", "-/etc/ssh", "-/etc/ssl/private",
					"-/etc/wireguard", "-/etc/NetworkManager",
				},
			},
			wantNot: []string{"BindPaths="},
		},
		{
			name:          "when systemd cannot hide a secret on the host, the unit leaves it open",
			call:          behavior.Root("ip", "link", "show").Needs("CAP_NET_ADMIN"),
			unmountable:   []string{"/root"},
			want:          []string{"TemporaryFileSystem=/etc:ro"},
			wantPrefixNot: []string{"InaccessiblePaths="},
		},
		{
			name: "when the call writes a file in /etc itself, it opens each file of /etc",
			call: behavior.Root("useradd", "x").Writes(behavior.AccountFiles...).
				Reads("/root/.profile"),
			wantPrefixNot: []string{"TemporaryFileSystem=", "InaccessiblePaths="},
		},
		{
			name: "when the call reads a secret, it opens only that one",
			call: behavior.Root("sshd", "-t").
				Reads("/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/*.conf"),
			want: []string{"TemporaryFileSystem=/etc:ro", "InaccessiblePaths=-/root"},
			wantIn: map[string][]string{
				"BindReadOnlyPaths=": {"-/etc/ssh/sshd_config", "-/etc/ssh/sshd_config.d"},
			},
			wantNotIn: map[string][]string{
				"BindReadOnlyPaths=": {"-/etc/ssh"},
			},
		},
		{
			name: "when the call writes a file in /etc, the unit binds its directory to write",
			call: behavior.Root("netplan", "generate").Writes("/etc/netplan/*.yaml"),
			wantIn: map[string][]string{
				"BindReadOnlyPaths=": {"-/etc/netplan", "-/etc/udev"},
				"BindPaths=":         {"-/etc/netplan"},
			},
		},
		{
			name:          "when the call reads /etc itself, it opens each file of /etc",
			call:          behavior.Root("cat", "x").Reads("/etc"),
			want:          []string{"InaccessiblePaths=-/root"},
			wantPrefixNot: []string{"TemporaryFileSystem=", "BindReadOnlyPaths="},
		},
		{
			name:     "when the call writes each path, it opens each secret",
			call:     behavior.Root("tar", "x").Writes("*"),
			opensAll: true,
		},
		{
			name:     "when the call is RootEquivalent, it opens each secret",
			call:     behavior.Root("docker", "ps").RootEquivalent(),
			opensAll: true,
		},
		{
			name:    "when the call runs as a user, its unit runs as that user",
			call:    behavior.Root("chronyc", "reload", "sources").As("_chrony"),
			want:    []string{"User=_chrony", "CapabilityBoundingSet=", "NoNewPrivileges=yes"},
			wantNot: []string{"User=root"},
		},
		{
			name: "when the policy confines the call, its unit runs in its domain and profile",
			call: behavior.Root("timedatectl", "set-timezone", "UTC").WritesNothing(),
			want: []string{
				"SELinuxContext=system_u:system_r:osapi_call_probe_timedatectl_t:s0",
				"AppArmorProfile=-osapi-call-probe-timedatectl",
			},
		},
		{
			name: "when the call is RootEquivalent, its unit runs in its domain and profile",
			call: behavior.Root("useradd", "x").RootEquivalent().Writes("/etc/passwd"),
			want: []string{
				"SELinuxContext=system_u:system_r:osapi_call_probe_useradd_t:s0",
				"AppArmorProfile=-osapi-call-probe-useradd",
			},
		},
		{
			name:          "when the program has its own SELinux domain, its unit runs it there",
			call:          behavior.Root("docker", "ps").RootEquivalent().WritesNothing(),
			want:          []string{"AppArmorProfile=-osapi-call-probe-docker"},
			wantPrefixNot: []string{"SELinuxContext="},
		},
		{
			name:    "when the call runs as root",
			call:    behavior.Root("useradd", "x").Needs("CAP_CHOWN"),
			want:    []string{"CapabilityBoundingSet=CAP_CHOWN", "NoNewPrivileges=yes"},
			wantNot: []string{"DynamicUser=yes", "AmbientCapabilities=CAP_CHOWN"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := rootBehavior(tc.call)
			calls := b.EachRootCall()
			s.Require().Len(calls, 1)
			var unmountable func(string) bool
			if tc.unmountable != nil {
				unmountable = func(p string) bool { return slices.Contains(tc.unmountable, p) }
			}
			got := b.CallUnit(calls[0], unmountable)
			for _, w := range tc.want {
				s.Contains(got, w)
			}
			for _, w := range tc.wantNot {
				s.NotContains(got, w)
			}
			if tc.opensAll {
				for _, l := range got {
					s.NotContains(l, "InaccessiblePaths=")
					s.NotContains(l, "TemporaryFileSystem=")
				}
			}
			for prefix, values := range tc.wantIn {
				s.Subset(strings.Fields(lineWith(got, prefix)), values)
			}
			for prefix, values := range tc.wantNotIn {
				for _, v := range values {
					s.NotContains(strings.Fields(lineWith(got, prefix)), v)
				}
			}
			for _, prefix := range tc.wantPrefixNot {
				s.Empty(lineWith(got, prefix))
			}
		})
	}
}

func (s *SystemdPublicTestSuite) TestStepUnit() {
	tests := []struct {
		name string
		step *behavior.PrivilegedStep
		want []string
	}{
		{
			name: "when a step runs, its unit has its sandbox in its domain and its profile",
			step: behavior.Privileged("set", signal).Writes("/etc/probe/*").Needs("CAP_CHOWN"),
			want: []string{
				"ReadWritePaths=-/etc/probe",
				"CapabilityBoundingSet=CAP_CHOWN",
				"SELinuxContext=system_u:system_r:osapi_step_probe_set_t:s0",
				"AppArmorProfile=-osapi-step-probe-set",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := rootBehavior(tc.step)
			got := b.StepUnit(b.PrivilegedStep("set"))
			for _, w := range tc.want {
				s.Contains(got, w)
			}
		})
	}
}

func (s *SystemdPublicTestSuite) TestIsRootEquivalent() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want bool
	}{
		{
			name: "when a call is root-equivalent",
			b:    rootBehavior(behavior.Root("docker", "ps").RootEquivalent()),
			want: true,
		},
		{
			name: "when a step is root-equivalent",
			b:    rootBehavior(signalStep().RootEquivalent()),
			want: true,
		},
		{
			name: "when no call or step is root-equivalent",
			b:    rootBehavior(behavior.Root("netplan", "apply")),
		},
		{
			name: "when a write step that it uses is root-equivalent",
			b: rootBehavior(behavior.Requires(rootSteps),
				behavior.UsesSteps(rootSteps, "set")),
			want: true,
		},
		{
			name: "when a call that it uses is root-equivalent",
			b: rootBehavior(behavior.Requires(rootSteps),
				behavior.UsesCalls(rootSteps, "run")),
			want: true,
		},
		{
			name: "when a read step of a required behavior is root-equivalent",
			b:    rootBehavior(behavior.Requires(rootRead)),
			want: true,
		},
		{
			name: "when it uses no root-equivalent step or call of a required behavior",
			b:    rootBehavior(behavior.Requires(rootSteps)),
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.IsRootEquivalent())
		})
	}
}

func (s *SystemdPublicTestSuite) TestMatchWrite() {
	tests := []struct {
		name    string
		pattern string
		path    string
		want    bool
	}{
		{
			name: "when the pattern is *, it holds each path", pattern: "*", path: "/etc/a",
			want: true,
		},
		{
			name:    "when a path.Match pattern matches, it holds the path",
			pattern: "/etc/sysctl.d/osapi-*.conf", path: "/etc/sysctl.d/osapi-a.conf", want: true,
		},
		{
			name:    "when a path.Match pattern does not match a path below, it does not hold it",
			pattern: "/etc/*", path: "/etc/app/a.conf",
		},
		{
			name: "when the pattern is a tree, it holds its directory", pattern: "/etc/**",
			path: "/etc", want: true,
		},
		{
			name:    "when the pattern is a tree, it holds each path below its directory",
			pattern: "/etc/**", path: "/etc/app/conf.d/a.conf", want: true,
		},
		{
			name:    "when the directory of a tree is a pattern, it holds each path below a match",
			pattern: "/home/*/**", path: "/home/ann/.ssh/authorized_keys", want: true,
		},
		{
			name: "when the path is outside the tree, it does not hold it", pattern: "/etc/**",
			path: "/etcd/a",
		},
		{
			name: "when the pattern does not parse, it holds nothing", pattern: "/etc/[",
			path: "/etc/[",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.MatchWrite(tc.pattern, tc.path))
		})
	}
}

func (s *SystemdPublicTestSuite) TestRootGroup() {
	tests := []struct {
		name  string
		group string
		want  bool
	}{
		{name: "when the group gives root", group: "docker", want: true},
		{name: "when the group is the last that gives root", group: "microk8s", want: true},
		{name: "when the group reaches the daemon of Incus", group: "incus", want: true},
		{name: "when the group administers Incus", group: "incus-admin", want: true},
		{name: "when the group does not give root", group: "systemd-journal"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.RootGroup(tc.group))
		})
	}
}

func (s *SystemdPublicTestSuite) TestRootGroups() {
	tests := []struct {
		name  string
		first string
	}{
		{name: "when a caller changes the list, the next list is the same", first: "docker"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			groups := behavior.RootGroups()
			groups[0] = "x"
			s.Equal(tc.first, behavior.RootGroups()[0])
		})
	}
}

func (s *SystemdPublicTestSuite) TestProblems() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when the groups, settings and capabilities are valid",
			b: rootBehavior(behavior.Groups("systemd-journal"),
				behavior.Root("docker", "ps").WritesNothing().RootEquivalent(),
				behavior.Relaxes(behavior.ProtectHome),
				signalStep()),
		},
		{
			name: "when a group gives root",
			b: rootBehavior(behavior.Groups("docker"),
				behavior.Root("docker", "ps").WritesNothing().RootEquivalent()),
			want: []string{"the group docker gives root without the broker"},
		},
		{
			name: "when a group is not a group name",
			b:    rootBehavior(behavior.Groups("Bad Group")),
			want: []string{`the group "Bad Group" is not a group name`},
		},
		{
			name: "when a setting is not one that a transient unit turns off",
			b:    rootBehavior(behavior.Relaxes("ProtectProc")),
			want: []string{`Relaxes("ProtectProc") is not a setting`},
		},
		{
			name: "when ProtectSystem is off and nothing is RootEquivalent",
			b:    rootBehavior(behavior.Relaxes(behavior.ProtectSystem)),
			want: []string{"Relaxes(ProtectSystem) lets root write each file"},
		},
		{
			name: "when NoNewPrivileges is off and nothing is RootEquivalent",
			b:    rootBehavior(behavior.Relaxes(behavior.NoNewPrivileges)),
			want: []string{"Relaxes(NoNewPrivileges) lets a program gain privileges"},
		},
		{
			name: "when NoNewPrivileges is off on a RootEquivalent behavior",
			b: rootBehavior(behavior.Relaxes(behavior.NoNewPrivileges),
				behavior.Root("docker", "ps").WritesNothing().RootEquivalent()),
		},
		{
			name: "when a step relaxes a setting of the sandbox",
			b:    rootBehavior(signalStep().Relaxes(behavior.PrivateDevices)),
		},
		{
			name: "when a step relaxes a setting that a transient unit does not turn off",
			b:    rootBehavior(signalStep().Relaxes("ProtectProc")),
			want: []string{`the step signal relaxes "ProtectProc", which is not a setting`},
		},
		{
			name: "when a step relaxes ProtectSystem and is not RootEquivalent",
			b: rootBehavior(behavior.Privileged("signal", signal).
				Describe("Send a signal").
				Arg("pid", `[0-9]{1,10}`).
				Arg("signal", `[A-Z]{1,8}`).
				Arg("hash", `[a-z]{0,8}`).Secret().
				Data("body", 4).
				Arg("Plain", `[a-z]{0,4}`).
				Writes("/run/x").
				Relaxes(behavior.ProtectSystem)),
			want: []string{
				"the step signal relaxes ProtectSystem, which only a RootEquivalent step may relax",
			},
		},
		{
			name: "when a call that is not RootEquivalent relaxes NoNewPrivileges",
			b: rootBehavior(
				behavior.Root("ip", "link", "show").WritesNothing().Needs("CAP_NET_ADMIN").
					Relaxes(behavior.NoNewPrivileges),
			),
			want: []string{
				"ip: it relaxes NoNewPrivileges, which only a RootEquivalent call",
			},
		},
		{
			name: "when a RootEquivalent call relaxes NoNewPrivileges",
			b: rootBehavior(behavior.Root("docker", "ps").WritesNothing().RootEquivalent().
				Relaxes(behavior.NoNewPrivileges)),
		},
		{
			name: "when a call relaxes a setting that a transient unit does not turn off",
			b: rootBehavior(
				behavior.Root("ip", "link", "show").WritesNothing().Needs("CAP_NET_ADMIN").
					Relaxes("ProtectProc"),
			),
			want: []string{`ip: it relaxes "ProtectProc", which is not a setting`},
		},
		{
			name: "when a call that is not RootEquivalent relaxes ProtectSystem",
			b: rootBehavior(
				behavior.Root("ip", "link", "show").WritesNothing().Needs("CAP_NET_ADMIN").
					Relaxes(behavior.ProtectSystem),
			),
			want: []string{"ip: it relaxes ProtectSystem, which only a RootEquivalent call"},
		},
		{
			name: "when a call that is not RootEquivalent writes each file",
			b:    rootBehavior(behavior.Root("netplan", "apply").Writes("*")),
			want: []string{`netplan: it writes "*", which only a RootEquivalent call may write`},
		},
		{
			name: "when a RootEquivalent call writes each file",
			b:    rootBehavior(behavior.Root("netplan", "apply").Writes("*").RootEquivalent()),
		},
		{
			name: "when a call runs as a user of the host",
			b: rootBehavior(
				behavior.Root("chronyc", "reload", "sources").WritesNothing().As("_chrony"),
			),
		},
		{
			name: "when a call runs as root by name",
			b: rootBehavior(
				behavior.Root("chronyc", "reload", "sources").WritesNothing().As("root"),
			),
			want: []string{`chronyc: As("root") is the default; remove it`},
		},
		{
			name: "when a call runs as a user that is not a user name",
			b: rootBehavior(
				behavior.Root("chronyc", "reload", "sources").WritesNothing().As("Chrony!"),
			),
			want: []string{`chronyc: the user "Chrony!" is not a user name`},
		},
		{
			name: "when a call needs a capability that is not a capability name",
			b: rootBehavior(
				behavior.Root("useradd", "x").WritesNothing().RootEquivalent().Needs("chown"),
			),
			want: []string{`the call useradd needs "chown", which is not a capability name`},
		},
		{
			name: "when a call writes a path that is not absolute",
			b: rootBehavior(
				behavior.Root("useradd", "x").RootEquivalent().Writes("etc/passwd"),
			),
			want: []string{`useradd: it writes "etc/passwd", which is not "*" or an absolute ` +
				`path.Match pattern`},
		},
		{
			name: "when a capability is not a capability name",
			b:    rootBehavior(signalStep().Needs("kill")),
			want: []string{`the step signal needs "kill", which is not a capability name`},
		},
		{
			name: "when UsesSteps names a write step of a required behavior",
			b: rootBehavior(
				behavior.Requires(usedFiles),
				behavior.UsesSteps(usedFiles, "write"),
			),
		},
		{
			name: "when UsesSteps names a behavior that is not required",
			b:    rootBehavior(behavior.UsesSteps(usedFiles, "write")),
			want: []string{"UsesSteps names usedfiles, which this behavior does not require"},
		},
		{
			name: "when UsesSteps names a read step or no step",
			b: rootBehavior(behavior.Requires(usedFiles),
				behavior.UsesSteps(usedFiles, "list", "none")),
			want: []string{
				"UsesSteps names usedfiles list, which is not a write step of usedfiles",
				"UsesSteps names usedfiles none, which is not a write step of usedfiles",
			},
		},
		{
			name: "when UsesCalls names a call of a required behavior",
			b: rootBehavior(behavior.Requires(usedFiles),
				behavior.UsesCalls(usedFiles, "apply")),
		},
		{
			name: "when UsesCalls names a behavior that is not required",
			b:    rootBehavior(behavior.UsesCalls(usedFiles, "apply")),
			want: []string{"UsesCalls names usedfiles, which this behavior does not require"},
		},
		{
			name: "when UsesCalls names no call",
			b: rootBehavior(behavior.Requires(usedFiles),
				behavior.UsesCalls(usedFiles, "none")),
			want: []string{
				"UsesCalls names usedfiles none, which is not a call that usedfiles names",
			},
		},
		{
			name: "when two calls have one name",
			b: rootBehavior(behavior.Root("netplan", "apply").WritesNothing().Named("apply"),
				behavior.Root("netplan", "generate").WritesNothing().Named("apply")),
			want: []string{"two calls are named apply"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range behavior.ValidateBehavior(tc.b) {
				if p.Rule == behavior.RuleRoot {
					got = append(got, p.Message)
				}
			}
			s.Len(got, len(tc.want))
			for i, w := range tc.want {
				s.Contains(got[i], w)
			}
		})
	}
}

func (s *SystemdPublicTestSuite) TestAdminProblems() {
	rooted := behavior.Define("rooted", "Rooted", behavior.Node, onLinux,
		behavior.Root("netplan", "apply").WritesNothing())
	user := func(opts ...behavior.Option) *behavior.Behavior {
		return behavior.Define("user", "User", append([]behavior.Option{
			behavior.Node, onLinux, behavior.Requires(rooted),
		}, opts...)...)
	}
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when each write that reaches root is admin only",
			b: user(behavior.Write("update", set).Describe("Set").AdminOnly(),
				behavior.Read("get", set).Describe("Get")),
		},
		{
			name: "when a write gives a reason",
			b: user(
				behavior.Write("update", set).Describe("Set").NotAdminOnly("a person decided"),
			),
		},
		{
			name: "when a write that reaches root through a behavior that it uses is not marked",
			b:    user(behavior.Write("update", set).Describe("Set")),
			want: []string{"update: a write of a behavior that reaches root"},
		},
		{
			name: "when a write has both marks",
			b: user(behavior.Write("update", set).Describe("Set").AdminOnly().
				NotAdminOnly("x")),
			want: []string{"update: a method is .AdminOnly() or .NotAdminOnly(reason), not both"},
		},
		{
			name: "when a read gives a reason",
			b: user(behavior.Write("update", set).Describe("Set").AdminOnly(),
				behavior.Read("get", set).Describe("Get").NotAdminOnly("x")),
			want: []string{"get: .NotAdminOnly is for a write that reaches root"},
		},
		{
			name: "when the behavior is internal, the behaviors that use it carry the mark",
			b: behavior.Define("inner", "Inner", behavior.Node, behavior.Internal, onLinux,
				behavior.Root("netplan", "apply").WritesNothing(),
				behavior.Write("update", set).Describe("Set")),
		},
		{
			name: "when two behaviors use each other, it stops",
			b:    cycle(),
			want: []string{},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range behavior.ValidateBehavior(tc.b) {
				if p.Rule == behavior.RuleRoot {
					got = append(got, p.Method+": "+p.Message)
				}
			}
			s.Len(got, len(tc.want))
			for i, w := range tc.want {
				s.Contains(got[i], w)
			}
		})
	}
}

// cycle is a behavior that uses a behavior that uses it, and that has no
// call of its own.
func cycle() *behavior.Behavior {
	a := behavior.Define("a", "A", behavior.Node, onLinux,
		behavior.Write("update", set).Describe("Set"))
	b := behavior.Define("b", "B", behavior.Node, onLinux, behavior.Requires(a))
	a.Requires = append(a.Requires, b)

	return a
}

// TestGranted: the files of a behavior grant the calls and the steps of
// the behaviors that it uses, except a step that it replaces with one of
// its own name, and their groups and sandbox settings.
// rootSteps is a behavior with a root-equivalent write step, set, and a
// root-equivalent call, run, which a behavior can use.
var rootSteps = behavior.Define("rootsteps", "Root steps", behavior.Node, behavior.Internal,
	onLinux,
	behavior.Privileged("set", signal).WritesNothing().RootEquivalent(),
	behavior.Root("docker", "ps").WritesNothing().Named("run").RootEquivalent())

// rootRead is a behavior with a root-equivalent read step, which each
// behavior that requires it is granted.
var rootRead = behavior.Define("rootread", "Root read", behavior.Node, behavior.Internal,
	onLinux,
	behavior.Privileged("list", signal).Read().RootEquivalent())

// usedFiles is a behavior with a write step and a read step, which a
// behavior can use with UsesSteps.
var usedFiles = behavior.Define("usedfiles", "Used files", behavior.Node, behavior.Internal,
	onLinux,
	behavior.Privileged("write", signal).Writes("/etc/x"),
	behavior.Privileged("list", signal).Read(),
	behavior.Root("netplan", "apply").WritesNothing().Named("apply"))

func (s *SystemdPublicTestSuite) TestRequester() {
	tests := []struct {
		name  string
		names []string
		want  string
	}{
		{name: "when no method runs", want: ""},
		{name: "when a method runs", names: []string{"dns"}, want: "dns"},
		{name: "when a method runs inside another", names: []string{"dns", "nets"}, want: "dns"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx := context.Background()
			for _, n := range tc.names {
				ctx = behavior.WithRequester(ctx, n)
			}
			s.Equal(tc.want, behavior.RequesterOf(ctx))
		})
	}
}

// grants is the fixture of the Granted tests: dns requires nets, which
// requires files, and dns uses the write step and the call apply of nets.
func grants() (files, nets, dns *behavior.Behavior) {
	files = behavior.Define("files", "Files", behavior.Node, behavior.Internal, onLinux,
		behavior.Privileged("write", signal).Writes("*"),
		behavior.Privileged("remove", signal).Writes("*"),
		behavior.Privileged("list", signal).Read(),
		behavior.Groups("adm"))
	nets = behavior.Define("nets", "Nets", behavior.Node, behavior.Internal, onLinux,
		behavior.Requires(files),
		behavior.Root("netplan", "apply").Named("apply").Writes("/run/netplan/*").
			Needs("CAP_NET_ADMIN"),
		behavior.Root("netplan", "generate").Named("generate"),
		behavior.Privileged("write", signal).Writes("/etc/netplan/osapi-*.yaml"),
		behavior.Relaxes(behavior.ProtectClock))
	dns = behavior.Define("dns", "DNS", behavior.Node, onLinux,
		behavior.Requires(nets), behavior.Requires(nets),
		behavior.UsesSteps(nets, "write"),
		behavior.UsesCalls(nets, "apply"))

	return files, nets, dns
}

// registerGrants registers the fixture of grants, and other, which has a
// group of its own.
func registerGrants() {
	files, nets, dns := grants()
	behavior.Reset()
	behavior.Register(files)
	behavior.Register(nets)
	behavior.Register(dns)
	behavior.Register(behavior.Define("other", "Other", behavior.Node, onLinux,
		behavior.Groups("systemd-journal")))
}

func (s *SystemdPublicTestSuite) TestGrantedCalls() {
	_, nets, dns := grants()
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when the behavior names one of the calls of a required behavior",
			b:    dns,
			want: []string{"nets: netplan apply"},
		},
		{
			name: "when the behavior names no call of a required behavior",
			b: behavior.Define("quiet", "Quiet", behavior.Node, onLinux,
				behavior.Requires(nets)),
			want: []string{},
		},
		{
			name: "when the behavior declares the calls",
			b:    nets,
			want: []string{"nets: netplan apply", "nets: netplan generate"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := []string{}
			for _, c := range tc.b.GrantedCalls(behavior.PlatformDebian) {
				got = append(got, c.Owner+": "+c.Call.String())
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *SystemdPublicTestSuite) TestGrantedSteps() {
	files, _, dns := grants()
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when the behavior uses a write step and requires a read step",
			b:    dns,
			want: []string{"nets write", "files list"},
		},
		{
			name: "when the behavior declares its steps",
			b:    files,
			want: []string{"files write", "files remove", "files list"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := []string{}
			for _, g := range tc.b.GrantedSteps(behavior.PlatformDebian) {
				got = append(got, g.Owner+" "+g.Step.Name)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *SystemdPublicTestSuite) TestGrantedGroups() {
	_, _, dns := grants()
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{name: "when a required behavior declares a group", b: dns, want: []string{"adm"}},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.GrantedGroups())
		})
	}
}

func (s *SystemdPublicTestSuite) TestGranted() {
	tests := []struct {
		name    string
		enabled []string
		want    map[string]bool
	}{
		{
			name:    "when a behavior is enabled, the ones that it requires are granted",
			enabled: []string{"dns", "missing"},
			want:    map[string]bool{"dns": true, "nets": true, "files": true},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			registerGrants()
			s.Equal(tc.want, behavior.Granted(tc.enabled))
		})
	}
}

func (s *SystemdPublicTestSuite) TestGroupsOf() {
	tests := []struct {
		name    string
		enabled []string
		want    []string
	}{
		{
			name:    "when the behaviors declare groups",
			enabled: []string{"dns", "other"},
			want:    []string{"adm", "systemd-journal"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			registerGrants()
			s.Equal(tc.want, behavior.GroupsOf(tc.enabled))
		})
	}
}

// lineWith is the value of the line of lines with prefix, or "".
func lineWith(
	lines []string,
	prefix string,
) string {
	for _, l := range lines {
		if v, ok := strings.CutPrefix(l, prefix); ok {
			return v
		}
	}

	return ""
}
