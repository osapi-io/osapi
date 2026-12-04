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
	Name: "osapi-app", Label: "io.osapi.app", Description: "osapi app",
	Args:   []string{"/usr/local/bin/app", "--name", "a&b<c>"},
	Log:    "/var/log/app.log",
	Header: []string{"Written by a test."},
}

func (s *InitsysPublicTestSuite) TestSystemd() {
	s.Equal("/etc/systemd/system/osapi-app.service", initsys.SystemdPath("osapi-app"))
	s.Equal(
		[][]string{{"systemctl", "daemon-reload"}, {"systemctl", "enable", "--now", "osapi-app"}},
		initsys.SystemdEnable("osapi-app"),
	)
	s.Equal(
		[][]string{{"systemctl", "disable", "--now", "osapi-app"}, {"systemctl", "daemon-reload"}},
		initsys.SystemdDisable("osapi-app"),
	)
	s.Equal([]string{"systemctl", "daemon-reload"}, initsys.SystemdReload())
	s.Equal(
		[]string{"systemctl", "restart", "osapi-app.service"},
		initsys.SystemdAct("restart", "osapi-app"),
	)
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

			tt.validateFunc(string(initsys.SystemdUnit(service)))
		})
	}
}

func (s *InitsysPublicTestSuite) TestSystemdOneshot() {
	s.Run("when a step of the boot is written, it runs once before the service", func() {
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
	})
}

func (s *InitsysPublicTestSuite) TestSystemdInstance() {
	s.Run("when a template is written, its instance is the last argument", func() {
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
	})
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
	s.Run("when systemd gave no socket, there is nothing to tell", func() {
		s.T().Setenv("NOTIFY_SOCKET", "")
		s.NoError(initsys.Notify("READY=1"))
	})

	s.Run("when systemd gave a socket, the state is sent to it", func() {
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
	})

	s.Run("when the socket does not answer, it is an error", func() {
		s.T().Setenv("NOTIFY_SOCKET", filepath.Join(s.T().TempDir(), "none"))
		s.ErrorContains(initsys.Notify("READY=1"), "notify systemd")
	})

	s.Run("when the socket is an abstract one that nobody listens on, it is an error", func() {
		s.T().Setenv("NOTIFY_SOCKET", "@osapi-test-none")
		s.ErrorContains(initsys.Notify("READY=1"), "notify systemd")
	})

	s.Run("when the state is too large for the socket, it is an error", func() {
		sock := s.sockPath()
		conn, err := net.ListenPacket("unixgram", sock)
		s.Require().NoError(err)
		defer func() { _ = conn.Close() }()
		s.T().Setenv("NOTIFY_SOCKET", sock)

		s.ErrorContains(initsys.Notify(strings.Repeat("x", 4<<20)), "notify systemd")
	})
}

func (s *InitsysPublicTestSuite) TestLaunchd() {
	s.Equal("/Library/LaunchDaemons/io.osapi.app.plist", initsys.LaunchdPath("io.osapi.app"))
	plist := string(initsys.LaunchdPlist(svc))
	s.Contains(plist, "<!-- Written by a test. -->\n<plist")
	s.Contains(plist, "<string>io.osapi.app</string>")
	s.Contains(plist, "<string>a&amp;b&lt;c&gt;</string>", "an argument is XML-escaped")
	s.Contains(plist, "<key>StandardOutPath</key>\n  <string>/var/log/app.log</string>")
	s.Contains(plist, "<key>KeepAlive</key>\n  <true/>")

	noLog := svc
	noLog.Log = ""
	s.NotContains(string(initsys.LaunchdPlist(noLog)), "StandardOutPath")

	s.Equal(
		[][]string{
			{"launchctl", "bootstrap", "system", "/Library/LaunchDaemons/io.osapi.app.plist"},
		},
		initsys.LaunchdLoad("io.osapi.app"),
	)
	s.Equal(
		[][]string{{"launchctl", "bootout", "system/io.osapi.app"}},
		initsys.LaunchdUnload("io.osapi.app"),
	)
}
