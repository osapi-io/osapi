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

// Package initsys is how osapi runs a program as a service under the service
// manager of a host: systemd on Linux and launchd on macOS. It makes the file
// of the service and the commands that load, start, stop and remove it. The
// caller writes the file and runs the commands with its own file system and
// runner: osapi agent service install as root, or the service behavior through
// its host, as root through the broker.
package initsys

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The directories of the service files.
const (
	SystemdDir = "/etc/systemd/system"
	LaunchdDir = "/Library/LaunchDaemons"
)

// Service is a program that a service manager runs: its name, such as
// osapi-agent, its launchd label, such as io.osapi.agent, its description,
// the program and its arguments, and the log of launchd.
type Service struct {
	Name        string
	Label       string
	Description string
	Args        []string
	Log         string
	// Header is the comment at the top of the file, one line each, such as
	// who wrote it.
	Header []string
	// Sandbox are the lines of the [Service] section that run the service
	// as its own user in the sandbox of systemd, such as AgentSandbox gives.
	// Empty runs it as root with no sandbox.
	Sandbox []string
	// Needs are the units that systemd starts before it, such as the socket
	// of the root broker for the agent.
	Needs []string
	// User and Group are the user and the group that launchd runs the
	// daemon as. Empty is root.
	User, Group string
}

// AgentUser is the user that the agent's unit runs as.
const AgentUser = "osapi"

// AgentSandbox are the lines of the agent's unit: the agent runs as osapi
// with no capability and no way to get one, in a sandbox that keeps the
// host read-only. It gets root only through the root broker, on its
// socket. groups are the groups of the enabled behaviors, which the agent
// joins. The unit is the same on each host; nothing else changes it.
func AgentSandbox(
	groups []string,
) []string {
	lines := []string{
		"User=" + AgentUser,
		"Group=" + AgentUser,
	}
	if len(groups) > 0 {
		sorted := slices.Clone(groups)
		slices.Sort(sorted)
		lines = append(lines, "SupplementaryGroups="+strings.Join(slices.Compact(sorted), " "))
	}

	return append(lines,
		"NoNewPrivileges=yes",
		"CapabilityBoundingSet=",
		"AmbientCapabilities=",
		"RestrictSUIDSGID=yes",
		"ProtectSystem=strict",
		"ProtectHome=yes",
		"PrivateTmp=yes",
		"PrivateDevices=yes",
		"ProtectKernelTunables=yes",
		"ProtectKernelModules=yes",
		"ProtectKernelLogs=yes",
		"ProtectClock=yes",
		"ProtectControlGroups=yes",
		// The broker and the journal on Unix sockets, the routes of the
		// host on netlink, and NATS on IP.
		"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
		"StateDirectory=osapi/agent",
		"StateDirectoryMode=0711",
		"ConfigurationDirectory=osapi",
		"UMask=0077",
	)
}

// The names of the units of the root broker on Linux, and its label on
// macOS.
const (
	BrokerSocketName  = "osapi-privileged.socket"
	BrokerServiceName = "osapi-privileged@.service"
	BrokerLabel       = "io.osapi.privileged"
)

// BrokerSocket is the socket unit of the root broker: root owns the socket
// at path, and only the group of the agent may connect to it. systemd
// starts one broker for each connection, at most 64 at a time. systemd
// refuses a connection past that, and the call of the agent fails with
// that error. The trigger limit is high, so a burst of calls does not stop
// the socket: systemd stops a socket that triggers more than the burst in
// the interval.
func BrokerSocket(
	path string,
	header []string,
) []byte {
	var b strings.Builder
	for _, l := range header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&b, "[Unit]\nDescription=osapi root broker socket\n\n"+
		"[Socket]\nListenStream=%s\nSocketUser=root\nSocketGroup=%s\nSocketMode=0660\n"+
		"Accept=yes\nMaxConnections=64\nTriggerLimitIntervalSec=1s\nTriggerLimitBurst=200\n\n"+
		"[Install]\nWantedBy=sockets.target\n",
		path, AgentUser)

	return []byte(b.String())
}

// BrokerService is the template unit of the root broker: it runs bin as
// osapi agent privileged serve as root, with the connection as its
// standard input and output, in a sandbox. It starts each call and step in
// a transient unit of its own, which systemd-run asks systemd for.
func BrokerService(
	bin string,
	header []string,
) []byte {
	var b strings.Builder
	for _, l := range header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&b, "[Unit]\nDescription=osapi root broker\n\n"+
		"[Service]\nExecStart=%s\nStandardInput=socket\nStandardOutput=socket\n"+
		"StandardError=journal\nRuntimeDirectory=osapi/privileged/%%i\n"+
		"RuntimeDirectoryMode=0700\n%s",
		execStart([]string{bin, "agent", "privileged", "serve"}), sandbox(brokerSandbox))

	return []byte(b.String())
}

// brokerSandbox are the lines of the sandbox of the broker. It reads the
// enabled list, which root owns, and asks systemd on a Unix socket for each
// transient unit. systemd checks that the user is root, not a capability,
// and starts each unit as its own child, with the sandbox of the unit, not
// this one. Thus the broker has no capability: its bounding set is empty.
// The lab confirms that the broker starts and stops units with it.
var brokerSandbox = []string{
	"CapabilityBoundingSet=",
	"ProtectSystem=strict",
	"ProtectHome=yes",
	"PrivateTmp=yes",
	"PrivateDevices=yes",
	"NoNewPrivileges=yes",
	"RestrictAddressFamilies=AF_UNIX",
	"UMask=0077",
}

// BrokerLog is the file of the standard error of the broker on macOS. With
// inetdCompatibility, launchd connects the standard error to the socket
// when no path is set, and an error text would go to the agent. The file is
// in /var/log, which root owns, not in the directory of the agent.
const BrokerLog = "/var/log/osapi-privileged.log"

// BrokerPlist is the launch daemon of the root broker on macOS: launchd
// listens on path for it, with mode 0660 and the group gid of the agent,
// and starts one broker for each connection, with the connection as its
// standard input and output, and its standard error in BrokerLog. macOS
// has no transient unit, so the broker runs each call and step itself.
func BrokerPlist(
	bin string,
	path string,
	gid int,
	header []string,
) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
`)
	for _, l := range header {
		b.WriteString("<!-- " + l + " -->\n")
	}
	b.WriteString("<plist version=\"1.0\">\n<dict>\n  <key>Label</key>\n  <string>" +
		BrokerLabel + "</string>\n  <key>ProgramArguments</key>\n  <array>\n")
	for _, a := range []string{bin, "agent", "privileged", "serve"} {
		b.WriteString("    <string>" + esc(a) + "</string>\n")
	}
	b.WriteString("  </array>\n  <key>inetdCompatibility</key>\n  <dict>\n" +
		"    <key>Wait</key>\n    <false/>\n  </dict>\n  <key>Sockets</key>\n  <dict>\n" +
		"    <key>Listeners</key>\n    <dict>\n      <key>SockPathName</key>\n      <string>" +
		esc(path) + "</string>\n      <key>SockPathMode</key>\n      <integer>432</integer>\n" +
		"      <key>SockPathOwner</key>\n      <integer>0</integer>\n" +
		"      <key>SockPathGroup</key>\n      <integer>" + strconv.Itoa(gid) + "</integer>\n" +
		"    </dict>\n  </dict>\n  <key>StandardErrorPath</key>\n  <string>" +
		BrokerLog + "</string>\n</dict>\n</plist>\n")

	return []byte(b.String())
}

// SystemdPath is the unit file of the service name, such as
// /etc/systemd/system/osapi-agent.service.
func SystemdPath(
	name string,
) string {
	return filepath.Join(SystemdDir, name+".service")
}

// SystemdUnit is the unit file of s: it starts after the network is up and
// after the units that it needs, and systemd starts it again 5 seconds
// after it stops.
func SystemdUnit(
	s Service,
) []byte {
	var b strings.Builder
	for _, l := range s.Header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\nAfter=network-online.target\n"+
		"Wants=network-online.target\n", s.Description)
	for _, n := range s.Needs {
		fmt.Fprintf(&b, "Wants=%s\nAfter=%s\n", n, n)
	}
	fmt.Fprintf(
		&b,
		"\n[Service]\nExecStart=%s\nRestart=always\nRestartSec=5\n%s\n"+
			"[Install]\nWantedBy=multi-user.target\n",
		execStart(s.Args),
		sandbox(s.Sandbox),
	)

	return []byte(b.String())
}

// SystemdOneshot is the unit file of s as a step of the boot: it runs one
// time, after the network units and before the service before.
func SystemdOneshot(
	s Service,
	before string,
) []byte {
	var b strings.Builder
	for _, l := range s.Header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(
		&b,
		"[Unit]\nDescription=%s\nAfter=network.target\nBefore=%s.service\n\n"+
			"[Service]\nType=oneshot\nExecStart=%s\n\n"+
			"[Install]\nWantedBy=multi-user.target\n",
		s.Description,
		before,
		execStart(s.Args),
	)

	return []byte(b.String())
}

// SystemdInstance is the unit file of the template s, whose instance is the
// last argument of the program: ExecStart runs s.Args and then the
// instance, written as %i, which systemd fills with the part of the unit
// name after the @. Nothing starts it at boot: a caller starts an instance by
// name, such as osapi-rescue@<job>.service. settings are the lines of the
// [Service] section after ExecStart, such as Type=notify.
func SystemdInstance(
	s Service,
	flag string,
	settings ...string,
) []byte {
	var b strings.Builder
	for _, l := range s.Header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(
		&b,
		"[Unit]\nDescription=%s %%i\nAfter=network.target\n\n"+
			"[Service]\nExecStart=%s %s %%i\n",
		s.Description,
		execStart(s.Args),
		flag,
	)
	for _, l := range settings {
		b.WriteString(l + "\n")
	}

	return []byte(b.String())
}

// sandbox is the lines of the sandbox, each with its newline.
func sandbox(
	lines []string,
) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\n")
	}

	return b.String()
}

// systemdQuote escapes an argument inside the double quotes of a unit file:
// systemd reads a backslash and a double quote as escapes, a % as a
// specifier and a $ as a variable.
var systemdQuote = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"%", "%%",
	"$", "$$",
	"\n", `\n`,
	"\t", `\t`,
)

// execStart is the ExecStart line of args. An argument that systemd would
// split, or expand, is in double quotes, so the service gets each argument
// as it is.
func execStart(
	args []string,
) string {
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = a
		if a == "" || strings.ContainsAny(a, " \t\n\"'\\%$;") {
			words[i] = `"` + systemdQuote.Replace(a) + `"`
		}
	}

	return strings.Join(words, " ")
}

// SystemdEnable are the commands that load the unit of name and start it,
// now and at each boot.
func SystemdEnable(
	name string,
) [][]string {
	return [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--now", name},
	}
}

// SystemdReload is the command that makes systemd read the unit files
// again, after one of them changed.
func SystemdReload() []string {
	return []string{"systemctl", "daemon-reload"}
}

// SystemdDisable are the commands that stop the service name and keep it from
// starting at boot, then forget its unit. Remove the unit file between the
// two, to remove the service.
func SystemdDisable(
	name string,
) [][]string {
	return [][]string{
		{"systemctl", "disable", "--now", name},
		{"systemctl", "daemon-reload"},
	}
}

// SystemdAct is the command of action, such as start or restart, on the
// service name.
func SystemdAct(
	action string,
	name string,
) []string {
	return []string{"systemctl", action, name + ".service"}
}

// LaunchdPath is the plist of the label, such as
// /Library/LaunchDaemons/io.osapi.agent.plist.
func LaunchdPath(
	label string,
) string {
	return filepath.Join(LaunchdDir, label+".plist")
}

// LaunchdPlist is the plist of s, a daemon that launchd starts at boot and
// starts again when it stops.
func LaunchdPlist(
	s Service,
) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
`)
	for _, l := range s.Header {
		b.WriteString("<!-- " + l + " -->\n")
	}
	b.WriteString(
		"<plist version=\"1.0\">\n<dict>\n  <key>Label</key>\n  <string>" + esc(
			s.Label,
		) + "</string>\n",
	)
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	for _, a := range s.Args {
		b.WriteString("    <string>" + esc(a) + "</string>\n")
	}
	b.WriteString(
		"  </array>\n  <key>RunAtLoad</key>\n  <true/>\n  <key>KeepAlive</key>\n  <true/>\n",
	)
	if s.User != "" {
		b.WriteString("  <key>UserName</key>\n  <string>" + esc(s.User) + "</string>\n")
	}
	if s.Group != "" {
		b.WriteString("  <key>GroupName</key>\n  <string>" + esc(s.Group) + "</string>\n")
	}
	if s.Log != "" {
		b.WriteString("  <key>StandardOutPath</key>\n  <string>" + esc(s.Log) + "</string>\n")
		b.WriteString("  <key>StandardErrorPath</key>\n  <string>" + esc(s.Log) + "</string>\n")
	}
	b.WriteString("</dict>\n</plist>\n")

	return []byte(b.String())
}

// LaunchdLoad are the commands that load the plist of label into the system
// domain, which starts it.
func LaunchdLoad(
	label string,
) [][]string {
	return [][]string{{"launchctl", "bootstrap", "system", LaunchdPath(label)}}
}

// LaunchdUnload are the commands that stop the daemon label and unload it.
// Remove its plist after them, to remove the service.
func LaunchdUnload(
	label string,
) [][]string {
	return [][]string{{"launchctl", "bootout", "system/" + label}}
}

// esc is s with the characters of XML escaped.
func esc(
	s string,
) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))

	return b.String()
}

// Notify tells systemd the state of this process, such as READY=1, through
// the socket in NOTIFY_SOCKET. A process that systemd did not start with a
// socket has nothing to tell, and Notify does nothing for it.
func Notify(
	state string,
) error {
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return nil
	}
	if strings.HasPrefix(addr, "@") {
		addr = "\x00" + addr[1:]
	}
	conn, err := net.Dial("unixgram", addr)
	if err != nil {
		return fmt.Errorf("notify systemd: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte(state)); err != nil {
		return fmt.Errorf("notify systemd: %w", err)
	}

	return nil
}
