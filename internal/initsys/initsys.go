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
// its host, with sudo.
package initsys

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"path/filepath"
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
}

// SystemdPath is the unit file of the service name, such as
// /etc/systemd/system/osapi-agent.service.
func SystemdPath(
	name string,
) string {
	return filepath.Join(SystemdDir, name+".service")
}

// SystemdUnit is the unit file of s: it starts after the network is up, and
// systemd starts it again 5 seconds after it stops.
func SystemdUnit(
	s Service,
) []byte {
	var b strings.Builder
	for _, l := range s.Header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(
		&b,
		"[Unit]\nDescription=%s\nAfter=network-online.target\nWants=network-online.target\n\n"+
			"[Service]\nExecStart=%s\nRestart=always\nRestartSec=5\n\n"+
			"[Install]\nWantedBy=multi-user.target\n",
		s.Description,
		execStart(s.Args),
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
