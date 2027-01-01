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

package securitypolicy

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

const (
	netplan           = "netplan"
	shutdown          = "shutdown"
	tcp               = "tcp"
	udp               = "udp"
	unix              = "unix"
	netlinkAdmin      = "netlink-admin"
	busNetworkd       = "org.freedesktop.network1"
	busResolved       = "org.freedesktop.resolve1"
	busSystemd        = "org.freedesktop.systemd1"
	install           = "install"
	systemctl         = "systemctl"
	busLogind         = "org.freedesktop.login1"
	binType           = "bin_t"
	dirTmp            = "/tmp"
	dirUserdb         = "/run/systemd/userdb"
	busNetworkManager = "org.freedesktop.NetworkManager"
	dirRPMSysimage    = "/usr/lib/sysimage/rpm"
	dirRPM            = "/var/lib/rpm"
	dirProc1NS        = "/proc/1/ns"
	dirProcSelfNS     = "/proc/self/ns"
	fileHosts         = "/etc/hosts"
	etcType           = "etc_t"
	certType          = "cert_t"
	localeType        = "locale_t"
	passwdFileType    = "passwd_file_t"
	netConfType       = "net_conf_t"
	selinuxConfigType = "selinux_config_t"
	usrType           = "usr_t"
	nsfsType          = "nsfs_t"
	securityType      = "security_t"
	rpmExecType       = "rpm_exec_t"
	classDirRead      = "dir (getattr open read search)"
	classLinkRead     = "lnk_file (getattr read)"
	permGetattr       = "getattr"
)

// Profile is the name of the AppArmor profile of the agent. The unit of the
// agent names it with AppArmorProfile=.
const Profile = "osapi-agent"

// binDirs are the directories where a program that the agent runs by name
// can be, as an AppArmor alternation.
const binDirs = "/{,usr/,usr/local/}{,s}bin/"

// apparmorLinks are the files that a program is a link to on the Debian
// family, and the files outside binDirs that the program runs by their
// path. AppArmor checks the run of a program at the path of the file that
// the link names, not at the path of the link. On Ubuntu 26.04 a program of
// coreutils is a link to a file of uutils or of GNU coreutils. netplan
// generate and netplan apply run the generator of netplan, and netplan
// apply runs its configure.
var apparmorLinks = map[string][]string{
	"df": {"/usr/bin/gnudf"},
	"id": {"/usr/bin/gnuid", "/usr/lib/cargo/bin/coreutils/id"},
	netplan: {
		"/usr/share/netplan/netplan.script",
		"/usr/libexec/netplan/configure",
		"/usr/libexec/netplan/generate",
	},
	"sh":     {binDirs + "dash"},
	shutdown: {binDirs + systemctl},
	"uname":  {"/usr/bin/gnuuname", "/usr/lib/cargo/bin/coreutils/uname"},
}

// apparmorNetwork are the network rules of each family of Network and of
// Listen. An ICMP socket that pings with no root is a datagram socket.
var apparmorNetwork = map[string][]string{
	tcp:          {"network inet stream,", "network inet6 stream,"},
	udp:          {"network inet dgram,", "network inet6 dgram,"},
	"icmp":       {"network inet dgram,", "network inet6 dgram,"},
	unix:         {"network unix dgram,", "network unix stream,"},
	"netlink":    {"network netlink raw,"},
	netlinkAdmin: {"network netlink raw,"},
}

// apparmorPath is p in a profile: /proc is @{PROC}, and the /proc/self of
// the agent is its own pid.
func apparmorPath(
	p string,
) string {
	switch {
	case p == "/proc/self" || strings.HasPrefix(p, "/proc/self/"):
		return "@{PROC}/@{pid}" + strings.TrimPrefix(p, "/proc/self")
	case p == "/proc" || strings.HasPrefix(p, "/proc/"):
		return "@{PROC}" + strings.TrimPrefix(p, "/proc")
	}

	return p
}

// readProperties is the read of the properties of an object of a service of
// D-Bus, which each status of a service does.
const readProperties = "interface=org.freedesktop.DBus.Properties member={Get,GetAll}"

// busMethods are the methods of each service of D-Bus that the agent calls,
// past its properties: the status reads of systemctl, the Describe of
// networkctl, and the DNS delegates that resolvectl of systemd 258 and later
// lists. The profile refuses a call that is not here.
var busMethods = map[string][]string{
	busNetworkd: {"interface=org.freedesktop.network1.Manager member=Describe"},
	busResolved: {"interface=org.freedesktop.resolve1.Manager member=ListDelegates"},
	busSystemd: {
		"interface=org.freedesktop.systemd1.Manager " +
			"member={GetUnit,GetUnitFileState,ListUnitFiles,ListUnitFilesByPatterns," +
			"ListUnits,ListUnitsByPatterns,ListUnitsFiltered,LoadUnit}",
	},
}

// tree is p and each path below it in a profile. @{PROC} ends with a slash,
// so /proc is @{PROC}{,**}: @{PROC}{,/**} would need two slashes.
func tree(
	p string,
) string {
	if p = apparmorPath(p); p == "@{PROC}" {
		return p + "{,**}"
	}

	return p + "{,/**}"
}

// apparmorTarget reports whether the profile can have the target of r: no
// white space, no !, no \ and no character of a pattern, a path that is
// clean and absolute, or below a directory of homePathLabels in a home for a
// read, and a program by its name. A write can be a path.Match pattern, as
// a call declares it, with *, ? and a class: AppArmor reads them as
// path.Match does. One bad path stops apparmor_parser for the whole profile.
func apparmorTarget(
	r Rule,
) bool {
	bad := "\"{}[]*?^,!\\"
	if r.Access == Write {
		bad = "\"{}^,!\\"
	}
	if strings.ContainsFunc(r.Target, unicode.IsSpace) || strings.ContainsAny(r.Target, bad) {
		return false
	}
	clean := path.Clean(r.Target) == r.Target
	switch r.Access {
	case Read, Watch:
		if rest, ok := strings.CutPrefix(r.Target, "~/"); ok {
			_, err := homeTypes(rest)

			return clean && err == nil
		}

		return clean && strings.HasPrefix(r.Target, "/")
	case Lock, Write, Connect:
		return clean && strings.HasPrefix(r.Target, "/")
	case Run:
		return !strings.Contains(r.Target, "/")
	}

	return true
}

// apparmorAgent are the rules of the profile of the agent for rules, and
// the rules that it wrote.
func apparmorAgent(
	rules []Rule,
) ([]string, []Rule, error) {
	return apparmorRules(rules, false)
}

// apparmorRules are the rules of a profile for rules, sorted, and the rules
// that it wrote. The profile of a unit of a call lets each method of a
// service of D-Bus that it calls: the program asks as root, such as
// timedatectl set-timezone. The agent calls only the methods of busMethods.
func apparmorRules(
	rules []Rule,
	unit bool,
) ([]string, []Rule, error) {
	var lines []string
	var wrote []Rule
	for _, r := range rules {
		if r.Access == Read && r.Target == AnyPath {
			// A * that follows a / matches one character or more, so /** is
			// not /, which the walk of the filesystem of a step opens first.
			lines = appendNew(lines, "/{,**} r,")
			wrote = append(wrote, r)

			continue
		}
		if r.Access == Run && r.Target == AnyProgram {
			// A child of the agent stays in the profile, so the profile
			// still limits what it reads and writes.
			lines = appendNew(lines, "/** ix,")
			wrote = append(wrote, r)

			continue
		}
		if !apparmorTarget(r) {
			return nil, nil, fmt.Errorf(
				"%s %s cannot be a path of the AppArmor profile",
				r.Access,
				r.Target,
			)
		}
		var add []string
		switch r.Access {
		case Read, Watch:
			add = []string{tree(r.Target) + " r,"}
			if rest, ok := strings.CutPrefix(r.Target, "~/"); ok {
				// The home of a user can be anywhere, such as /var/spool/lpd.
				// A read of a directory is a read of each path below it.
				add = []string{"/**/" + rest + "{,/**} r,"}
			}
		case Lock:
			add = []string{tree(r.Target) + " rk,"}
		case Write:
			add = []string{tree(r.Target) + " rwk,"}
		case Run:
			add = []string{binDirs + r.Target + " ix,"}
			for _, l := range apparmorLinks[r.Target] {
				add = append(add, l+" ix,")
			}
		case Connect:
			add = []string{tree(r.Target) + " rw,"}
		case Network, Listen:
			n, ok := apparmorNetwork[r.Target]
			if !ok {
				return nil, nil, fmt.Errorf(
					"%s %s has no AppArmor rule in securitypolicy",
					r.Access,
					r.Target,
				)
			}
			add = n
		case Bus:
			// dbus-strict lets a client say hello to the bus. A reply to a
			// call that the profile allows needs no rule.
			add = []string{"include <abstractions/dbus-strict>"}
			if unit {
				add = append(add, fmt.Sprintf("dbus send bus=system peer=(name=%s),", r.Target))

				break
			}
			for _, m := range append([]string{readProperties}, busMethods[r.Target]...) {
				add = append(add, fmt.Sprintf(
					"dbus send bus=system %s peer=(name=%s),", m, r.Target,
				))
			}
		case Capability:
			add = []string{
				"capability " + strings.ToLower(strings.TrimPrefix(r.Target, "CAP_")) + ",",
			}
			// CAP_KILL is a signal of each process, of each profile.
			if r.Target == "CAP_KILL" {
				add = append(add, "signal (send),")
			}
		case Statfs, Process, Manage:
			// AppArmor does not mediate the size of a filesystem, the
			// process group of a process, or what systemd lets a caller do
			// to a unit. A process can drop a capability with no rule.
		default:
			return nil, nil, fmt.Errorf("%s has no AppArmor rule in securitypolicy", r.Access)
		}
		lines = appendNew(lines, add...)
		wrote = append(wrote, r)
	}
	slices.Sort(lines)

	return lines, wrote, nil
}
