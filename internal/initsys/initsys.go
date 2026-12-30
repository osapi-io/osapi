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
// manager of a host, systemd. It makes the file
// of the service and the commands that load, start, stop and remove it. The
// caller writes the file and runs the commands with its own file system and
// runner: the service behavior through its host, as root through the broker,
// or in the process of osapi install, which runs as root.
package initsys

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// systemctl is the program of systemd, and daemonReload its command that
// reads each unit file again.
const (
	systemctl    = "systemctl"
	daemonReload = "daemon-reload"
)

// SystemdDir is the directory of the unit files.
const SystemdDir = "/etc/systemd/system"

// Service is a program that systemd runs: its name, such as osapi-agent,
// its description, and the program and its arguments.
type Service struct {
	Name        string
	Description string
	Args        []string
	// Header is the comment at the top of the file, one line each, such as
	// who wrote it.
	Header []string
	// Sandbox are the lines of the [Service] section that run the service
	// as its own user in the sandbox of systemd, such as Sandbox.Lines
	// gives.
	// Empty runs it as root with no sandbox.
	Sandbox []string
	// Needs are the units that systemd starts before it, such as the socket
	// of the root broker for the agent.
	Needs []string
	// PartOf is the unit whose stop and restart systemd gives to this one too,
	// such as the controller for its signer.
	PartOf string
	// Prepare is the program and its arguments that systemd runs as root
	// before each start, outside the sandbox, such as the move of the keys
	// of the controller to its signer. Empty runs nothing.
	Prepare []string
	// Limits are the lines of the [Service] section that put the unit in
	// its slice and limit its resources, such as Slice=osapi.slice and
	// MemoryHigh=512M.
	Limits []string
}

// The slices of osapi (ADR 0050). Each component runs in Slice. The root
// broker, and each call and step that it runs, run in WorkSlice: because
// of the dash in its name, systemd makes it a child of Slice.
const (
	Slice     = "osapi.slice"
	WorkSlice = "osapi-work.slice"
)

// SliceLine is the line that puts a unit in Slice.
const SliceLine = "Slice=" + Slice

// OsapiSlice is the slice of osapi that a Slice= line of unit names: Slice,
// a slice whose name starts with osapi-, such as WorkSlice, or a value with
// a specifier, such as %p.slice. systemd expands a specifier, and the units
// of a behavior have names that start with osapi-, so it can name one. It
// is "" when unit names none. Only a unit of osapi runs in one: a workload
// that a behavior deploys runs outside them, with its own limits (ADR 0062).
func OsapiSlice(
	unit string,
) string {
	for _, line := range unitLines(unit) {
		key, value, ok := strings.Cut(line, "=")
		value = strings.TrimSpace(value)
		if ok && strings.TrimSpace(key) == "Slice" &&
			(value == Slice || strings.HasPrefix(value, "osapi-") || strings.Contains(value, "%")) {
			return value
		}
	}

	return ""
}

// unitLines are the lines of unit as systemd reads them (systemd.syntax(7)).
// \n, \r\n, \r and NUL end a line. A comment line is left out, also inside
// a continued line. A line that ends in an odd count of backslashes goes on
// at the next line, with a space in place of the last backslash.
func unitLines(
	unit string,
) []string {
	unit = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "\n").Replace(unit)
	var out []string
	continued := ""
	for _, line := range strings.Split(unit, "\n") {
		if t := strings.TrimLeft(line, " \t"); t != "" && strings.ContainsAny(t[:1], "#;") {
			continue
		}
		line = continued + line
		continued = ""
		if (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1 {
			continued = line[:len(line)-1] + " "

			continue
		}
		out = append(out, line)
	}

	// systemd reads a line that continues at the end of unit, too.
	return append(out, continued)
}

// Namespace is the namespace of the journal of the components of osapi,
// which systemd 245 or later has (NamespaceSystemd). journald keeps the
// logs of a namespace apart, with caps of their own, so the logs of osapi
// do not take the place of the other logs of the host. journalctl reads it
// with --namespace osapi.
const (
	Namespace        = "osapi"
	NamespaceLine    = "LogNamespace=" + Namespace
	NamespaceSystemd = 245
)

// The files where the install writes the limits of the unit of each
// component as it read them back, in the state of the component, where its
// heartbeat reads them.
const (
	AgentLimits      = "/var/lib/osapi/agent/limits.json"
	NATSLimits       = "/var/lib/osapi/nats/limits.json"
	ControllerLimits = ControllerDir + "/limits.json"
)

// The users of the units of the components.
const (
	AgentUser      = "osapi"
	NATSUser       = "osapi-nats"
	ControllerUser = "osapi-controller"
	SignerUser     = "osapi-signer"
)

// Sandbox is the sandbox of the unit of a component: it runs as User, with
// no capability and no way to get one, in a sandbox that keeps the host
// read-only, except its StateDirectory under /var/lib, and ReadWritePaths.
type Sandbox struct {
	User string
	// Groups are the supplementary groups of the unit.
	Groups []string
	// StateDirectory is the directory under /var/lib that systemd makes,
	// such as osapi/agent, and StateMode its mode, such as 0711. At each
	// start systemd gives it StateMode, and when its owner or its group is
	// not the unit's, gives each file in it the unit's user and group. A
	// unit whose state has files of another group, such as osapi-admin,
	// has none: the install makes the directory, and ReadWritePaths has it.
	StateDirectory string
	StateMode      string
	// ReadWritePaths are the directories outside StateDirectory that the
	// unit may write.
	ReadWritePaths []string
}

// Lines are the lines of the [Service] section of s.
func (s Sandbox) Lines() []string {
	lines := []string{
		"User=" + s.User,
		"Group=" + s.User,
	}
	if len(s.Groups) > 0 {
		sorted := slices.Clone(s.Groups)
		slices.Sort(sorted)
		lines = append(lines, "SupplementaryGroups="+strings.Join(slices.Compact(sorted), " "))
	}
	lines = append(lines,
		"NoNewPrivileges=yes",
		"CapabilityBoundingSet=",
		"AmbientCapabilities=",
		// systemd before 242 ignores this line. The 239 of RHEL 8 has it.
		"RestrictSUIDSGID=yes",
		"ProtectSystem=strict",
		"ProtectHome=yes",
		"PrivateTmp=yes",
		"PrivateDevices=yes",
		"ProtectKernelTunables=yes",
		"ProtectKernelModules=yes",
		// ProtectKernelLogs=yes and ProtectClock=yes in a form that systemd 239
		// takes: they need 244 and 245. The empty bounding set holds no
		// CAP_SYSLOG, CAP_SYS_TIME or CAP_WAKE_ALARM. A call that sets a clock
		// or reads the kernel log fails with EPERM, and the files of the
		// kernel log are hidden.
		"SystemCallFilter=~@clock syslog",
		"SystemCallErrorNumber=EPERM",
		"InaccessiblePaths=-/proc/kmsg -/dev/kmsg",
		"ProtectControlGroups=yes",
		// The broker and the journal on Unix sockets, the routes and the
		// addresses of the host on netlink, and NATS and HTTP on IP.
		"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
	)
	if s.StateDirectory != "" {
		lines = append(lines,
			"StateDirectory="+s.StateDirectory,
			"StateDirectoryMode="+s.StateMode,
		)
	}
	if len(s.ReadWritePaths) > 0 {
		lines = append(lines, "ReadWritePaths="+strings.Join(s.ReadWritePaths, " "))
	}

	return append(lines,
		"ConfigurationDirectory=osapi",
		"UMask=0077",
	)
}

// AgentSandbox are the lines of the agent's unit: the agent runs as osapi.
// It gets root only through the root broker, on its socket. groups are the
// groups of the enabled behaviors, which the agent joins. The unit is the
// same on each host; nothing else changes it. The agent runs in its SELinux
// domain and its AppArmor profile, both in enforce mode. The "-" makes
// systemd start the agent also on a host that has no such domain or
// profile, such as a host where the install did not load them.
func AgentSandbox(
	groups []string,
) []string {
	return append(Sandbox{
		User: AgentUser, Groups: groups, StateDirectory: "osapi/agent", StateMode: "0711",
	}.Lines(),
		// A program that the agent runs, such as dnf5, writes its state under
		// HOME. The home of osapi does not exist, and ProtectHome=yes hides it.
		"Environment=HOME=/var/lib/osapi/agent",
		"SELinuxContext=-system_u:system_r:osapi_agent_t:s0",
		"AppArmorProfile=-osapi-agent",
	)
}

// NATSSandbox are the lines of the unit of the NATS server: it runs as
// osapi-nats, and writes only /var/lib/osapi/nats. The controller passes
// through it to the certificate of the server, so its mode is 0711.
func NATSSandbox() []string {
	return Sandbox{User: NATSUser, StateDirectory: "osapi/nats", StateMode: "0711"}.Lines()
}

// ControllerDir is the state directory of the controller.
const ControllerDir = "/var/lib/osapi/controller"

// ControllerSandbox are the lines of the unit of the controller: it runs
// as osapi-controller, and writes only ControllerDir. The install makes
// ControllerDir with the group osapi-admin, so the unit has no
// StateDirectory=, which would give each file in it the group
// osapi-controller at each start. NATS makes and switches its own
// certificate, so the controller has no group of NATS and writes no file
// of it. The group of the signer lets it reach the socket of the signer,
// and no file of the signer.
func ControllerSandbox() []string {
	return Sandbox{
		User: ControllerUser, Groups: []string{SignerUser}, ReadWritePaths: []string{ControllerDir},
	}.Lines()
}

// SignerDir is the key directory of the signer.
const SignerDir = "/var/lib/osapi/signer"

// SignerRuntimeDir is the directory of the socket of the signer under
// /run, which systemd makes at each start with the group of the signer.
const SignerRuntimeDir = "osapi-signer"

// SignerSandbox are the lines of the unit of the signer: it runs as
// osapi-signer, writes only SignerDir, and has no network, as it talks only
// on its socket in /run/osapi-signer. The install makes SignerDir with the
// group osapi-admin, so the unit has no StateDirectory=. The directory of
// the socket has the group of the signer, which only the controller has.
func SignerSandbox() []string {
	return append(Sandbox{User: SignerUser, ReadWritePaths: []string{SignerDir}}.Lines(),
		"RuntimeDirectory="+SignerRuntimeDir,
		"RuntimeDirectoryMode=0750",
		"PrivateNetwork=yes",
	)
}

// The names of the units of the root broker.
const (
	BrokerSocketName  = "osapi-privileged.socket"
	BrokerServiceName = "osapi-privileged@.service"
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
// standard input and output, in a sandbox, in WorkSlice. It starts each call and step in
// a transient unit of its own, which it asks systemd for on the private
// socket of systemd. runtime is agent.broker.runtime: the broker reads no
// config, so the unit gives it with --runtime.
func BrokerService(
	bin string,
	runtime string,
	header []string,
) []byte {
	var b strings.Builder
	for _, l := range header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&b, "[Unit]\nDescription=osapi root broker\n\n"+
		"[Service]\nExecStart=%s\nStandardInput=socket\nStandardOutput=socket\n"+
		"StandardError=journal\nRuntimeDirectory=osapi/privileged/%%i\n"+
		"RuntimeDirectoryMode=0700\nSlice=%s\n%s",
		execStart([]string{bin, "agent", "privileged", "serve", "--runtime", runtime}),
		WorkSlice, sandbox(brokerSandbox))

	return []byte(b.String())
}

// brokerSandbox are the lines of the sandbox of the broker. It reads the
// enabled list, which root owns, and asks systemd on a Unix socket for each
// transient unit. systemd checks that the user is root, not a capability,
// and starts each unit as its own child, with the sandbox of the unit, not
// this one. Thus the broker has no capability: its bounding set is empty.
// The private socket is /run/systemd/private, which ProtectSystem=strict
// leaves open, because a connect to a socket does not write the file.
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

// SystemdPath is the unit file of the unit name: name.service, such as
// /etc/systemd/system/osapi-agent.service for osapi-agent, or name itself
// for a socket unit, such as osapi-privileged.socket.
func SystemdPath(
	name string,
) string {
	if strings.HasSuffix(name, ".socket") {
		return filepath.Join(SystemdDir, name)
	}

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
	if s.PartOf != "" {
		fmt.Fprintf(&b, "PartOf=%s\n", s.PartOf)
	}
	b.WriteString("\n[Service]\n")
	if len(s.Prepare) > 0 {
		// The + runs it with full privileges, outside the User= and the
		// sandbox of the unit.
		fmt.Fprintf(&b, "ExecStartPre=+%s\n", execStart(s.Prepare))
	}
	fmt.Fprintf(
		&b,
		"ExecStart=%s\nRestart=always\nRestartSec=5\n%s\n"+
			"[Install]\nWantedBy=multi-user.target\n",
		execStart(s.Args),
		sandbox(slices.Concat(s.Sandbox, s.Limits)),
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
			"[Service]\nType=oneshot\nExecStart=%s\n%s\n"+
			"[Install]\nWantedBy=multi-user.target\n",
		s.Description,
		before,
		execStart(s.Args),
		sandbox(s.Limits),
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
	b.WriteString(sandbox(slices.Concat(settings, s.Limits)))

	return []byte(b.String())
}

// SystemdSlice is the unit file of a slice of osapi, such as Slice, with
// the lines of its [Slice] section, such as MemoryHigh=1G.
func SystemdSlice(
	description string,
	header []string,
	lines []string,
) []byte {
	var b strings.Builder
	for _, l := range header {
		b.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\n\n[Slice]\n%s", description, sandbox(lines))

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
		{systemctl, daemonReload},
		{systemctl, "enable", "--now", name},
	}
}

// SystemdReload is the command that makes systemd read the unit files
// again, after one of them changed.
func SystemdReload() []string {
	return []string{systemctl, daemonReload}
}

// SystemdDisable are the commands that stop the service name and keep it from
// starting at boot, then forget its unit. Remove the unit file between the
// two, to remove the service.
func SystemdDisable(
	name string,
) [][]string {
	return [][]string{
		{systemctl, "disable", "--now", name},
		{systemctl, daemonReload},
	}
}

// SystemdAct is the command of action, such as start or restart, on the
// unit name, such as osapi-app.service or osapi-app.socket.
func SystemdAct(
	action string,
	name string,
) []string {
	return []string{systemctl, action, name}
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
