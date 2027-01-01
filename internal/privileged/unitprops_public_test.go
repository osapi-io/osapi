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
package privileged_test

import (
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	_ "github.com/osapi-io/osapi/internal/behaviors/all/gen"
	"github.com/osapi-io/osapi/internal/privileged"
)

type UnitPropsPublicTestSuite struct {
	suite.Suite
}

// transient is the D-Bus signature of each property that systemd sets on a
// transient unit, from its setters in src/core/dbus-*.c of systemd 239 to
// 257. A value of another signature fails the start of the unit with
// "Failed to set unit properties: Unexpected message contents".
var transient = map[string]string{
	"Description": "s", "RemainAfterExit": "b", "Type": "s", "Slice": "s", "User": "s",
	"ProtectSystem": "s", "ProtectHome": "s", "SELinuxContext": "s",
	"NoNewPrivileges": "b", "PrivateTmp": "b", "PrivateDevices": "b", "DynamicUser": "b",
	"ProtectControlGroups": "b", "ProtectKernelModules": "b", "ProtectKernelTunables": "b",
	"Environment": "as", "ReadWritePaths": "as", "ReadOnlyPaths": "as", "InaccessiblePaths": "as",
	"CapabilityBoundingSet": "t", "AmbientCapabilities": "t", "RuntimeMaxUSec": "t",
	"RestrictAddressFamilies": "(bas)", "SystemCallFilter": "(bas)", "SystemCallErrorNumber": "i",
	"TemporaryFileSystem": "a(ss)", "BindPaths": "a(ssbt)", "BindReadOnlyPaths": "a(ssbt)",
	"AppArmorProfile": "(bs)", "ExecStart": "a(sasb)",
	"StandardInputFile": "s", "StandardOutputFile": "s", "StandardErrorFile": "s",
}

func TestUnitPropsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(UnitPropsPublicTestSuite))
}

func (s *UnitPropsPublicTestSuite) TestUnitProperties() {
	head := []privileged.Property{
		{Name: "Description", Value: "/bin/x a"},
		{Name: "RemainAfterExit", Value: true},
	}
	exec := privileged.Property{Name: "ExecStart", Value: privileged.ExecStart("/bin/x", "a")}
	with := func(props ...privileged.Property) []privileged.Property {
		return append(append(append([]privileged.Property{}, head...), props...), exec)
	}
	argv := func(props ...string) []string {
		return privileged.UnitArgv("u.service", props, []string{"/bin/x", "a"})
	}

	tests := []struct {
		name         string
		argv         []string
		validateFunc func(string, []privileged.Property, error)
	}{
		{
			name: "when the unit has each kind of setting, it gets the D-Bus value of each",
			argv: argv(
				"NoNewPrivileges=yes", "ProtectKernelTunables=no", "PrivateTmp=true",
				"DynamicUser=0", "ProtectSystem=strict", "User=nobody",
				"ReadWritePaths=-/etc/a /etc/b", "Environment=HOME=/tmp",
				"CapabilityBoundingSet=", "AmbientCapabilities=CAP_NET_ADMIN cap_chown",
				"RestrictAddressFamilies=AF_UNIX AF_INET",
				"SystemCallFilter=~@clock syslog", "SystemCallErrorNumber=EPERM",
				"TemporaryFileSystem=/etc:ro /x",
				"BindReadOnlyPaths=-/a /b:/c /d:/e:norbind /f:/g:rbind",
				"RuntimeMaxSec=300000ms",
				"StandardInput=file:/run/in", "StandardOutput=file:/run/out",
				"StandardError=file:/run/err",
				"SELinuxContext=system_u:system_r:osapi_call_ntp_systemctl_t:s0",
				"AppArmorProfile=osapi-call-ntp-systemctl",
			),
			validateFunc: func(unit string, props []privileged.Property, err error) {
				s.Require().NoError(err)
				s.Equal("u.service", unit)
				s.Equal(with(
					privileged.Property{Name: "Type", Value: "exec"},
					privileged.Property{Name: "Slice", Value: "osapi-work.slice"},
					privileged.Property{Name: "NoNewPrivileges", Value: true},
					privileged.Property{Name: "ProtectKernelTunables", Value: false},
					privileged.Property{Name: "PrivateTmp", Value: true},
					privileged.Property{Name: "DynamicUser", Value: false},
					privileged.Property{Name: "ProtectSystem", Value: "strict"},
					privileged.Property{Name: "User", Value: "nobody"},
					privileged.Property{
						Name:  "ReadWritePaths",
						Value: []string{"-/etc/a", "/etc/b"},
					},
					privileged.Property{Name: "Environment", Value: []string{"HOME=/tmp"}},
					privileged.Property{Name: "CapabilityBoundingSet", Value: uint64(0)},
					privileged.Property{Name: "AmbientCapabilities", Value: uint64(1<<12 | 1)},
					privileged.Property{
						Name:  "RestrictAddressFamilies",
						Value: privileged.Families(true, "AF_UNIX", "AF_INET"),
					},
					privileged.Property{
						Name:  "SystemCallFilter",
						Value: privileged.Families(false, "@clock", "syslog"),
					},
					privileged.Property{Name: "SystemCallErrorNumber", Value: int32(1)},
					privileged.Property{
						Name:  "TemporaryFileSystem",
						Value: privileged.Tmpfs("/etc", "ro", "/x", ""),
					},
					privileged.Property{Name: "BindReadOnlyPaths", Value: privileged.Binds(
						privileged.Bind("/a", "/a", true, 16384),
						privileged.Bind("/b", "/c", false, 16384),
						privileged.Bind("/d", "/e", false, 0),
						privileged.Bind("/f", "/g", false, 16384),
					)},
					privileged.Property{Name: "RuntimeMaxUSec", Value: uint64(300000000)},
					privileged.Property{Name: "StandardInputFile", Value: "/run/in"},
					privileged.Property{Name: "StandardOutputFile", Value: "/run/out"},
					privileged.Property{Name: "StandardErrorFile", Value: "/run/err"},
					privileged.Property{
						Name:  "SELinuxContext",
						Value: "system_u:system_r:osapi_call_ntp_systemctl_t:s0",
					},
					privileged.Property{Name: "AppArmorProfile", Value: privileged.Label(false,
						"osapi-call-ntp-systemctl")},
				), props)
			},
		},
		{
			name: "when a list has a ~, it inverts the capabilities and denies the families",
			argv: argv("CapabilityBoundingSet=~CAP_SYS_ADMIN",
				"RestrictAddressFamilies=~AF_INET", "RestrictAddressFamilies=none"),
			validateFunc: func(unit string, props []privileged.Property, err error) {
				s.Require().NoError(err)
				s.Equal("u.service", unit)
				s.Equal(with(
					privileged.Property{Name: "Type", Value: "exec"},
					privileged.Property{Name: "Slice", Value: "osapi-work.slice"},
					privileged.Property{Name: "CapabilityBoundingSet", Value: ^uint64(1 << 21)},
					privileged.Property{
						Name:  "RestrictAddressFamilies",
						Value: privileged.Families(false, "AF_INET"),
					},
					privileged.Property{
						Name:  "RestrictAddressFamilies",
						Value: privileged.Families(true),
					},
				), props)
			},
		},
		{
			name: "when an argument has a $, systemd gets $$, so it does not expand it",
			argv: privileged.UnitArgv("u.service", nil,
				[]string{"/bin/sh", "-c", "kill -9 $$", "${HOME}", "$PATH"}),
			validateFunc: func(_ string, props []privileged.Property, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Property{
					Name: "ExecStart",
					Value: privileged.ExecStart(
						"/bin/sh",
						"-c",
						"kill -9 $$$$",
						"$${HOME}",
						"$$PATH",
					),
				}, props[len(props)-1])
			},
		},
		{
			name: "when the argv has no command, it is refused",
			argv: []string{"--unit=u.service", "--"},
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the unit has no command")
			},
		},
		{
			name: "when the argv has no --, it is refused",
			argv: []string{"--unit=u.service"},
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the unit has no command")
			},
		},
		{
			name: "when the unit has no name, it is refused",
			argv: []string{"--", "/bin/x"},
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the unit has no name")
			},
		},
		{
			name: "when an option is not one of UnitArgv, it is refused",
			argv: []string{"--unit=u.service", "--wait", "--", "/bin/x"},
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, `an option that the broker does not know: "--wait"`)
			},
		},
		{
			name: "when a setting has no =, it is refused",
			argv: argv("NoNewPrivileges"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, `the setting "NoNewPrivileges" has no value`)
			},
		},
		{
			name: "when a setting is not one that the broker converts, it is refused",
			argv: argv("MemoryMax=1G"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the setting MemoryMax is not one that the broker converts")
			},
		},
		{
			name: "when an SELinux context has a -, it is refused: systemd keeps the - in it",
			argv: argv("SELinuxContext=-system_u:system_r:osapi_call_ntp_systemctl_t:s0"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the setting SELinuxContext: systemd takes no - in the "+
					"context of a transient unit")
			},
		},
		{
			name: "when a boolean is not a boolean, it is refused",
			argv: argv("PrivateTmp=maybe"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, `the setting PrivateTmp: "maybe" is not a boolean`)
			},
		},
		{
			name: "when an error number is not EPERM, it is refused",
			argv: argv("SystemCallErrorNumber=EACCES"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, `the setting SystemCallErrorNumber: "EACCES" is not EPERM`)
			},
		},
		{
			name: "when a capability is not a capability, it is refused",
			argv: argv("CapabilityBoundingSet=CAP_NOPE"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(
					err,
					`the setting CapabilityBoundingSet: "CAP_NOPE" is not a capability`,
				)
			},
		},
		{
			name: "when a bind mount has an option that is not rbind or norbind, it is refused",
			argv: argv("BindPaths=/a:/b:ro"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, `the setting BindPaths: "ro" is not rbind or norbind`)
			},
		},
		{
			name: "when a bind mount has four parts, it is refused",
			argv: argv("BindPaths=/a:/b:rbind:x"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(
					err,
					`the setting BindPaths: "/a:/b:rbind:x" has more than three parts`,
				)
			},
		},
		{
			name: "when a runtime is not a duration, it is refused",
			argv: argv("RuntimeMaxSec=5min"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(err, "the setting RuntimeMaxSec")
			},
		},
		{
			name: "when a stream is not a file, it is refused",
			argv: argv("StandardOutput=journal"),
			validateFunc: func(_ string, _ []privileged.Property, err error) {
				s.ErrorContains(
					err,
					"the setting StandardOutput: the broker sets only file:<path>",
				)
			},
		},
	}
	// converted checks that each property has the signature that systemd
	// reads.
	converted := func(unit string, props []privileged.Property, err error) {
		s.Require().NoError(err)
		s.Equal("u.service", unit)
		got := map[string]string{}
		want := map[string]string{}
		for _, p := range props {
			got[p.Name] = dbus.MakeVariant(p.Value).Signature().String()
			want[p.Name] = transient[p.Name]
		}
		s.Equal(want, got)
	}
	// The broker converts the unit of each call and step that a behavior
	// grants, so a new setting, or a value of a type that systemd does not
	// read, fails here and not on a host.
	for _, b := range behavior.All() {
		for _, p := range behavior.LinuxFamilies() {
			for _, c := range b.GrantedCalls(p) {
				tests = append(tests, struct {
					name         string
					argv         []string
					validateFunc func(string, []privileged.Property, error)
				}{
					name: "when the call " + c.Call.Name + " of " + b.Name + " on " + string(p) +
						" runs, the broker converts its unit",
					argv: argv(append(c.From.CallUnit(c.Call, func(string) bool { return false }),
						"RuntimeMaxSec=1000ms")...),
					validateFunc: converted,
				})
			}
			for _, g := range b.GrantedSteps(p) {
				tests = append(tests, struct {
					name         string
					argv         []string
					validateFunc func(string, []privileged.Property, error)
				}{
					name: "when the step " + g.Step.Name + " of " + b.Name + " on " + string(p) +
						" runs, the broker converts its unit",
					argv: argv(
						g.From.Unit(g.Step.AllWrites(), g.Step.Caps, g.Step.Relaxed...)...),
					validateFunc: converted,
				})
			}
		}
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			unit, props, err := privileged.UnitProperties(tc.argv)
			tc.validateFunc(unit, props, err)
		})
	}
}
