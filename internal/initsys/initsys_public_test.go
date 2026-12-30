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
package initsys_test

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
)

type InitsysPublicTestSuite struct {
	suite.Suite
}

func TestInitsysPublicTestSuite(t *testing.T) {
	suite.Run(t, new(InitsysPublicTestSuite))
}

var svc = initsys.Service{
	Name: "osapi-app", Description: "osapi app",
	Args:   []string{"/usr/local/bin/app", "--name", "a&b<c>"},
	Header: []string{"Written by a test."},
}

func (s *InitsysPublicTestSuite) TestOsapiSlice() {
	tests := []struct {
		name         string
		unit         string
		validateFunc func(slice string)
	}{
		{
			name:         "when a unit names osapi.slice, it is the slice",
			unit:         "[Service]\nExecStart=/bin/app\nSlice=osapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a unit names a slice that starts with osapi-, with spaces, it is the slice",
			unit:         "[Service]\nSlice = osapi-work.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.WorkSlice, slice) },
		},
		{
			name:         "when a unit names a slice with the specifier of its prefix, it is the slice",
			unit:         "[Service]\nSlice=%p.slice\n",
			validateFunc: func(slice string) { s.Equal("%p.slice", slice) },
		},
		{
			name:         "when a unit names a slice with the specifier of its name, it is the slice",
			unit:         "[Service]\nSlice=%N.slice\n",
			validateFunc: func(slice string) { s.Equal("%N.slice", slice) },
		},
		{
			name:         "when a unit continues the value of Slice= on the next line, it is the slice",
			unit:         "[Service]\nSlice=\\\nosapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a unit continues the key Slice on the next line, it is the slice",
			unit:         "[Service]\nSlice\\\n=osapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a unit with CRLF line ends continues Slice=, it is the slice",
			unit:         "[Service]\r\nSlice=\\\r\nosapi.slice\r\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a comment is inside a continued Slice=, it is left out",
			unit:         "[Service]\nSlice=\\\n# a comment\\\n; a comment\nosapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a carriage return ends the line before Slice=, it is the slice",
			unit:         "[Service]\nSlice=app.slice\rSlice=osapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a NUL ends the line before Slice=, it is the slice",
			unit:         "[Service]\nExecStart=/bin/app\x00Slice=osapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a line ends in two backslashes, the next line is its own",
			unit:         "[Service]\nExecStart=/bin/app \\\\\nSlice=osapi.slice\n",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when the last line of a unit continues, it is a line",
			unit:         "[Service]\nSlice=osapi.slice\\",
			validateFunc: func(slice string) { s.Equal(initsys.Slice, slice) },
		},
		{
			name:         "when a continued line joins ExecStart and Slice=, it is none",
			unit:         "[Service]\nExecStart=/bin/app \\\nSlice=osapi.slice\n",
			validateFunc: func(slice string) { s.Empty(slice) },
		},
		{
			name:         "when a unit names a slice of its own, it is none",
			unit:         "[Service]\nSlice=app.slice\n",
			validateFunc: func(slice string) { s.Empty(slice) },
		},
		{
			name:         "when a unit has no Slice=, it is none",
			unit:         "[Service]\nExecStart=/bin/app --slice=osapi.slice\n",
			validateFunc: func(slice string) { s.Empty(slice) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(initsys.OsapiSlice(tc.unit))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdPath() {
	tests := []struct {
		name         string
		unit         string
		validateFunc func(got string)
	}{
		{
			name: "when the unit is named, it is under /etc/systemd/system",
			unit: "osapi-app",
			validateFunc: func(got string) {
				s.Equal("/etc/systemd/system/osapi-app.service", got)
			},
		},
		{
			name: "when the unit is a socket, it keeps its kind",
			unit: "osapi-app.socket",
			validateFunc: func(got string) {
				s.Equal("/etc/systemd/system/osapi-app.socket", got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(initsys.SystemdPath(tt.unit))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdEnable() {
	tests := []struct {
		name         string
		unit         string
		validateFunc func(got [][]string)
	}{
		{
			name: "when the unit is named, it reloads, then enables and starts it",
			unit: "osapi-app",
			validateFunc: func(got [][]string) {
				s.Equal([][]string{
					{"systemctl", "daemon-reload"},
					{"systemctl", "enable", "--now", "osapi-app"},
				}, got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(initsys.SystemdEnable(tt.unit))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdDisable() {
	tests := []struct {
		name         string
		unit         string
		validateFunc func(got [][]string)
	}{
		{
			name: "when the unit is named, it disables and stops it, then reloads",
			unit: "osapi-app",
			validateFunc: func(got [][]string) {
				s.Equal([][]string{
					{"systemctl", "disable", "--now", "osapi-app"},
					{"systemctl", "daemon-reload"},
				}, got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(initsys.SystemdDisable(tt.unit))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdReload() {
	tests := []struct {
		name         string
		validateFunc func(got []string)
	}{
		{
			name: "when it is called, it reloads the units",
			validateFunc: func(got []string) {
				s.Equal([]string{"systemctl", "daemon-reload"}, got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(initsys.SystemdReload())
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdAct() {
	tests := []struct {
		name         string
		action       string
		unit         string
		validateFunc func(got []string)
	}{
		{
			name:   "when the action is restart, it restarts the unit",
			action: "restart",
			unit:   "osapi-app.service",
			validateFunc: func(got []string) {
				s.Equal([]string{"systemctl", "restart", "osapi-app.service"}, got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(initsys.SystemdAct(tt.action, tt.unit))
		})
	}
}

func (s *InitsysPublicTestSuite) TestAgentSandbox() {
	tests := []struct {
		name         string
		groups       []string
		validateFunc func(got []string)
	}{
		{
			name: "when the agent has no group, it has no capability",
			validateFunc: func(got []string) {
				s.Equal([]string{"User=osapi", "Group=osapi", "NoNewPrivileges=yes"}, got[:3])
				s.Contains(got, "CapabilityBoundingSet=")
				s.Contains(got, "AmbientCapabilities=")
				s.Contains(got, "ProtectSystem=strict")
				s.NotContains(strings.Join(got, "\n"), "SupplementaryGroups=")
			},
		},
		{
			name: "the agent cannot set a clock or read the kernel log, also with systemd 239",
			validateFunc: func(got []string) {
				s.Contains(got, "SystemCallFilter=~@clock syslog")
				s.Contains(got, "SystemCallErrorNumber=EPERM")
				s.Contains(got, "InaccessiblePaths=-/proc/kmsg -/dev/kmsg")
				s.NotContains(strings.Join(got, "\n"), "ProtectClock=")
				s.NotContains(strings.Join(got, "\n"), "ProtectKernelLogs=")
			},
		},
		{
			name: "the agent runs in its domain and its profile, and starts without them",
			validateFunc: func(got []string) {
				s.Contains(got, "SELinuxContext=-system_u:system_r:osapi_agent_t:s0")
				s.Contains(got, "AppArmorProfile=-osapi-agent")
			},
		},
		{
			name: "a program that the agent runs has its state directory as its home",
			validateFunc: func(got []string) {
				s.Contains(got, "Environment=HOME=/var/lib/osapi/agent")
			},
		},
		{
			name:   "when the agent has groups, each is a supplementary group once, in order",
			groups: []string{"systemd-journal", "adm", "adm"},
			validateFunc: func(got []string) {
				s.Contains(got, "SupplementaryGroups=adm systemd-journal")
			},
		},
		{
			name:   "when the groups are not in order, the unit sorts them and the list of the caller stays",
			groups: []string{"b", "a"},
			validateFunc: func(got []string) {
				s.Contains(got, "SupplementaryGroups=a b")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			groups := append([]string(nil), tc.groups...)
			got := initsys.AgentSandbox(groups)
			s.Equal(tc.groups, groups)
			tc.validateFunc(got)
		})
	}
}

func (s *InitsysPublicTestSuite) TestNATSSandbox() {
	tests := []struct {
		name         string
		validateFunc func(got []string)
	}{
		{
			name: "when NATS runs, it is osapi-nats with no capability, and writes only its state",
			validateFunc: func(got []string) {
				s.Equal(
					[]string{"User=osapi-nats", "Group=osapi-nats", "NoNewPrivileges=yes"},
					got[:3],
				)
				s.Contains(got, "CapabilityBoundingSet=")
				s.Contains(got, "ProtectSystem=strict")
				s.Contains(got, "StateDirectory=osapi/nats")
				s.Contains(got, "StateDirectoryMode=0711")
				s.Equal([]string{"ConfigurationDirectory=osapi", "UMask=0077"}, got[len(got)-2:])
				s.NotContains(strings.Join(got, "\n"), "ReadWritePaths=")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(initsys.NATSSandbox())
		})
	}
}

func (s *InitsysPublicTestSuite) TestControllerSandbox() {
	tests := []struct {
		name         string
		validateFunc func(got []string)
	}{
		{
			// systemd gives a StateDirectory= the owner, the group and the
			// mode of the unit at each start, which would undo the group
			// osapi-admin of the keys of the controller: the install makes
			// the directory, and the unit may only write it.
			name: "the controller has no group of NATS, reaches the signer, and writes only its state",
			validateFunc: func(got []string) {
				s.Equal(
					[]string{
						"User=osapi-controller",
						"Group=osapi-controller",
						"SupplementaryGroups=osapi-signer",
						"NoNewPrivileges=yes",
					},
					got[:4],
				)
				s.Contains(got, "ReadWritePaths=/var/lib/osapi/controller")
				s.NotContains(strings.Join(got, "\n"), "StateDirectory")
				s.NotContains(strings.Join(got, "\n"), "/var/lib/osapi/nats")
				s.NotContains(strings.Join(got, "\n"), "/var/lib/osapi/signer")
				s.Contains(got, "CapabilityBoundingSet=")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(initsys.ControllerSandbox())
		})
	}
}

func (s *InitsysPublicTestSuite) TestSignerSandbox() {
	tests := []struct {
		name         string
		validateFunc func(got []string)
	}{
		{
			name: "the signer writes only its keys, has its socket in /run, and no network",
			validateFunc: func(got []string) {
				s.Equal([]string{"User=osapi-signer", "Group=osapi-signer"}, got[:2])
				s.Contains(got, "ReadWritePaths=/var/lib/osapi/signer")
				s.Contains(got, "RuntimeDirectory=osapi-signer")
				s.Contains(got, "RuntimeDirectoryMode=0750")
				s.Contains(got, "PrivateNetwork=yes")
				s.Contains(got, "CapabilityBoundingSet=")
				s.NotContains(strings.Join(got, "\n"), "StateDirectory")
				s.NotContains(strings.Join(got, "\n"), "SupplementaryGroups=")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(initsys.SignerSandbox())
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdUnit() {
	unit := func(execStart string) string {
		return "# Written by a test.\n[Unit]\nDescription=osapi app\n" +
			"After=network-online.target\nWants=network-online.target\n\n" +
			"[Service]\nExecStart=" + execStart + "\nRestart=always\nRestartSec=5\n\n" +
			"[Install]\nWantedBy=multi-user.target\n"
	}
	tests := []struct {
		name         string
		args         []string
		needs        []string
		partOf       string
		prepare      []string
		sandbox      []string
		limits       []string
		validateFunc func(string)
	}{
		{
			name: "arguments that systemd does not split stay as they are",
			args: []string{"/usr/local/bin/app", "--name", "a&b<c>"},
			validateFunc: func(got string) {
				s.Equal(unit("/usr/local/bin/app --name a&b<c>"), got)
			},
		},
		{
			name: "an argument with a space is quoted",
			args: []string{"/usr/local/bin/osapi", "-f", "/etc/my osapi/agent.yaml"},
			validateFunc: func(got string) {
				s.Equal(unit(`/usr/local/bin/osapi -f "/etc/my osapi/agent.yaml"`), got)
			},
		},
		{
			name: "a specifier, a variable, a quote and a backslash are escaped",
			args: []string{"/bin/app", `100%`, `$HOME`, `say "hi"`, `a\b`},
			validateFunc: func(got string) {
				s.Equal(unit(`/bin/app "100%%" "$$HOME" "say \"hi\"" "a\\b"`), got)
			},
		},
		{
			name:  "when the service needs a unit, it wants it and starts after it",
			args:  []string{"/usr/local/bin/osapi"},
			needs: []string{initsys.BrokerSocketName},
			validateFunc: func(got string) {
				s.Contains(got, "Wants=network-online.target\nWants=osapi-privileged.socket\n"+
					"After=osapi-privileged.socket\n\n[Service]")
			},
		},
		{
			name:    "when the service prepares, root runs the program before each start",
			args:    []string{"/usr/local/bin/osapi", "start"},
			prepare: []string{"/usr/local/bin/osapi", "-f", "/etc/my osapi.yaml", "adopt"},
			validateFunc: func(got string) {
				s.Contains(got, "[Service]\nExecStartPre=+/usr/local/bin/osapi -f "+
					`"/etc/my osapi.yaml" adopt`+"\nExecStart=/usr/local/bin/osapi start\n")
			},
		},
		{
			name:   "when the service is part of a unit, a stop and a restart of the unit are its own",
			args:   []string{"/usr/local/bin/osapi"},
			partOf: "osapi-controller.service",
			validateFunc: func(got string) {
				s.Contains(got, "Wants=network-online.target\nPartOf=osapi-controller.service\n\n"+
					"[Service]")
			},
		},
		{
			name:    "when the service has a sandbox, its lines are in the service",
			args:    []string{"/usr/local/bin/osapi"},
			sandbox: []string{"User=osapi", "ProtectSystem=strict"},
			validateFunc: func(got string) {
				s.Contains(got, "RestartSec=5\nUser=osapi\nProtectSystem=strict\n\n[Install]")
			},
		},
		{
			name:    "when the service has limits, they are in the service after its sandbox",
			args:    []string{"/usr/local/bin/osapi"},
			sandbox: []string{"User=osapi"},
			limits:  []string{initsys.SliceLine, "MemoryHigh=512M"},
			validateFunc: func(got string) {
				s.Contains(
					got,
					"RestartSec=5\nUser=osapi\nSlice=osapi.slice\nMemoryHigh=512M\n\n[Install]",
				)
			},
		},
		{
			name: "an empty argument stays an argument",
			args: []string{"/bin/app", ""},
			validateFunc: func(got string) {
				s.Equal(unit(`/bin/app ""`), got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			service := svc
			service.Args = tt.args
			service.Needs = tt.needs
			service.PartOf = tt.partOf
			service.Prepare = tt.prepare
			service.Sandbox = tt.sandbox
			service.Limits = tt.limits

			tt.validateFunc(string(initsys.SystemdUnit(service)))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdOneshot() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a step of the boot is written, it runs once before the service",
			validateFunc: func() {
				unit := string(initsys.SystemdOneshot(initsys.Service{
					Description: "osapi rescue",
					Args:        []string{"/usr/bin/osapi", "agent", "rescue", "--all"},
					Header:      []string{"Written by a test."},
				}, "osapi-agent"))
				s.Contains(unit, "# Written by a test.\n")
				s.Contains(unit, "Before=osapi-agent.service\n")
				s.Contains(unit, "Type=oneshot\n")
				s.Contains(unit, "ExecStart=/usr/bin/osapi agent rescue --all\n")
				s.NotContains(unit, "Restart=")
			},
		},
		{
			name: "when a step of the boot has limits, they are in its service",
			validateFunc: func() {
				unit := string(initsys.SystemdOneshot(initsys.Service{
					Description: "osapi rescue", Args: []string{"/usr/bin/osapi"},
					Limits: []string{initsys.SliceLine},
				}, "osapi-agent"))
				s.Contains(unit, "ExecStart=/usr/bin/osapi\nSlice=osapi.slice\n\n[Install]")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *InitsysPublicTestSuite) TestSystemdInstance() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a template is written, its instance is the last argument",
			validateFunc: func() {
				unit := string(initsys.SystemdInstance(initsys.Service{
					Description: "osapi rescue of job",
					Args: []string{
						"/usr/bin/osapi",
						"-f",
						"/etc/osapi/osapi.yaml",
						"agent",
						"rescue",
					},
					Header: []string{"Written by a test."},
				}, "--job", "Type=notify", "Restart=on-failure"))
				s.Contains(unit, "# Written by a test.\n")
				s.Contains(unit, "Description=osapi rescue of job %i\n")
				s.Contains(unit, "Type=notify\n")
				s.Contains(
					unit,
					"ExecStart=/usr/bin/osapi -f /etc/osapi/osapi.yaml agent rescue --job %i\n",
				)
				s.Contains(unit, "Restart=on-failure\n", "a rescue that fails runs again")
				s.NotContains(unit, "[Install]")
			},
		},
		{
			name: "when a template has limits, they are after its settings",
			validateFunc: func() {
				unit := string(initsys.SystemdInstance(initsys.Service{
					Description: "osapi rescue of job", Args: []string{"/usr/bin/osapi"},
					Limits: []string{initsys.SliceLine},
				}, "--job", "Type=oneshot"))
				s.Contains(unit, "--job %i\nType=oneshot\nSlice=osapi.slice\n")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// sockPath is a short path for a socket: the path of a socket has a small
// limit, and the temp directory of a test is long.
func (s *InitsysPublicTestSuite) sockPath() string {
	dir, err := os.MkdirTemp("/tmp", "ntf")
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = os.RemoveAll(dir) })

	return filepath.Join(dir, "n")
}

func (s *InitsysPublicTestSuite) TestNotify() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when systemd gave no socket, there is nothing to tell",
			validateFunc: func() {
				s.T().Setenv("NOTIFY_SOCKET", "")
				s.NoError(initsys.Notify("READY=1"))
			},
		},
		{
			name: "when systemd gave a socket, the state is sent to it",
			validateFunc: func() {
				sock := s.sockPath()
				conn, err := net.ListenPacket("unixgram", sock)
				s.Require().NoError(err)
				defer func() { _ = conn.Close() }()
				s.T().Setenv("NOTIFY_SOCKET", sock)

				s.Require().NoError(initsys.Notify("READY=1"))

				buf := make([]byte, 64)
				n, _, err := conn.ReadFrom(buf)
				s.Require().NoError(err)
				s.Equal("READY=1", string(buf[:n]))
			},
		},
		{
			name: "when the socket does not answer, it is an error",
			validateFunc: func() {
				s.T().Setenv("NOTIFY_SOCKET", filepath.Join(s.T().TempDir(), "none"))
				s.ErrorContains(initsys.Notify("READY=1"), "notify systemd")
			},
		},
		{
			name: "when the socket is an abstract one that nobody listens on, it is an error",
			validateFunc: func() {
				s.T().Setenv("NOTIFY_SOCKET", "@osapi-test-none")
				s.ErrorContains(initsys.Notify("READY=1"), "notify systemd")
			},
		},
		{
			name: "when the state is too large for the socket, it is an error",
			validateFunc: func() {
				sock := s.sockPath()
				conn, err := net.ListenPacket("unixgram", sock)
				s.Require().NoError(err)
				defer func() { _ = conn.Close() }()
				s.T().Setenv("NOTIFY_SOCKET", sock)

				s.ErrorContains(initsys.Notify(strings.Repeat("x", 4<<20)), "notify systemd")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *InitsysPublicTestSuite) TestBrokerSocket() {
	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "when the socket is written, it accepts a connection for each broker",
			path: "/run/osapi/privileged.sock",
			want: "# Written by a test.\n[Unit]\nDescription=osapi root broker socket\n\n" +
				"[Socket]\nListenStream=/run/osapi/privileged.sock\nSocketUser=root\n" +
				"SocketGroup=osapi\nSocketMode=0660\nAccept=yes\nMaxConnections=64\n" +
				"TriggerLimitIntervalSec=1s\nTriggerLimitBurst=200\n\n" +
				"[Install]\nWantedBy=sockets.target\n",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, string(initsys.BrokerSocket(tc.path, svc.Header)))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdSlice() {
	tests := []struct {
		name         string
		lines        []string
		validateFunc func(string)
	}{
		{
			name: "when a slice has no limit, it has an empty section",
			validateFunc: func(got string) {
				s.Equal(
					"# Written by a test.\n[Unit]\nDescription=osapi components\n\n[Slice]\n",
					got,
				)
			},
		},
		{
			name:  "when a slice has limits, each is a line of its section",
			lines: []string{"MemoryHigh=1G", "TasksMax=64"},
			validateFunc: func(got string) {
				s.Equal("# Written by a test.\n[Unit]\nDescription=osapi components\n\n[Slice]\n"+
					"MemoryHigh=1G\nTasksMax=64\n", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(string(initsys.SystemdSlice("osapi components", svc.Header, tc.lines)))
		})
	}
}

func (s *InitsysPublicTestSuite) TestBrokerService() {
	tests := []struct {
		name    string
		bin     string
		want    []string
		wantNot []string
	}{
		{
			name: "when the service is written, it serves the connection as root",
			bin:  "/usr/local/bin/osapi",
			want: []string{
				"# Written by a test.\n[Unit]\nDescription=osapi root broker\n",
				"ExecStart=/usr/local/bin/osapi agent privileged serve --runtime 5m\n" +
					"StandardInput=socket\nStandardOutput=socket\n",
				"CapabilityBoundingSet=\n",
				"NoNewPrivileges=yes\n",
				"RuntimeDirectory=osapi/privileged/%i\nRuntimeDirectoryMode=0700\n" +
					"Slice=osapi-work.slice\n",
			},
			wantNot: []string{"User="},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := string(initsys.BrokerService(tc.bin, "5m", svc.Header))
			for _, w := range tc.want {
				s.Contains(got, w)
			}
			for _, w := range tc.wantNot {
				s.NotContains(got, w)
			}
		})
	}
}
