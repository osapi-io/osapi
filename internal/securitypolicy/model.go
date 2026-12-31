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

//nolint:goconst // the rules of the policy
package securitypolicy

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
)

// Access is what a rule of the model lets the agent do.
type Access string

const (
	// Read is a read of a path, and of each path below it.
	Read Access = "read"
	// Write is a write of a path, and of each path below it.
	Write Access = "write"
	// Lock is a read of a path, and of each path below it, with a lock of
	// each file, as rpm locks its database to read it.
	Lock Access = "lock"
	// Run is a run of a program, by its name.
	Run Access = "run"
	// Connect is a connection to a Unix socket, by its path.
	Connect Access = "connect"
	// Network is a socket of a family: tcp, udp, icmp, unix or netlink.
	Network Access = "network"
	// Listen is a socket of a family that the agent listens on: tcp.
	Listen Access = "listen"
	// Statfs is the size of each mounted filesystem, as df and zypper read
	// it at its mount point. Its target is /.
	Statfs Access = "statfs"
	// Process is a change that the agent makes to its own process: setpgid
	// or setcap.
	Process Access = "process"
	// Bus is a call to a service on the system bus of D-Bus, by its name.
	Bus Access = "bus"
	// Watch is an inotify watch of a directory.
	Watch Access = "watch"
	// Capability is a capability of Linux that a program of a unit of a
	// call uses, by its name, such as CAP_CHOWN.
	Capability Access = "capability"
	// Manage is a start and a stop of each unit of systemd, as systemctl
	// does as root.
	Manage Access = "manage"
)

// AnyPath is the target of Read for each file that the unit of a call shows
// its program.
const AnyPath = "*"

// busSocket is the socket of the system bus of D-Bus. Each Bus rule
// connects to it.
const busSocket = "/run/dbus/system_bus_socket"

// AnyProgram is the target of Run for a behavior that runs a program that
// its caller names, such as command exec.
const AnyProgram = "*"

// Rule is one rule of the model: an access, its target, and the
// declaration that it comes from.
type Rule struct {
	Access Access
	Target string
	From   string
}

// Agent are the files of the agent that the install makes: its config, its
// state and the socket of the broker, and the files of root that the agent
// reads: the list of the behaviors that the broker runs, the records of its
// rescues, and the output of each check of a new config. The install gives
// them, so that this package does not hold a second copy of its paths. An
// empty path is no rule.
//
// Streams is the directory of the runtime directory of each root broker,
// where the broker puts the standard input, output and error of each unit
// of a call. The domain of a unit reads and writes them.
//
// Keys, Secrets and Configs are the files of the trust of osapi, each a
// file or a directory with each path below it. Keys is agent.pki.key_dir,
// which the agent writes. Secrets are the keys of the signer, of the
// controller and of NATS, and the store of NATS, which holds the audit log:
// no unit of the broker reads them. Configs are the config of the broker
// and the policy of osapi: each unit reads them. Only the trust domain
// writes a file of the trust.
type Agent struct {
	Config  string
	State   string
	Socket  string
	Enabled string
	Rescue  string
	Check   string
	Streams string
	Keys    string
	Secrets []string
	Configs []string
}

// The platforms of each policy: SELinux enforces by default on the RHEL
// family, Fedora and SUSE, and AppArmor on the Debian family.
var (
	selinuxFamilies  = []behavior.PlatformName{family.RHEL, family.Fedora, family.SUSE}
	apparmorFamilies = []behavior.PlatformName{family.Debian}
)

// programNeeds is what a program that the agent runs does past its run:
// the files that it reads, the sockets that it connects to, and the services
// of D-Bus that it calls. Each Run of the model adds the needs of its
// program.
var programNeeds = map[string][]Rule{
	// chronyc asks chronyd on a Unix socket.
	// apt reads its config, not the credentials in /etc/apt/auth.conf.d,
	// its pins, its cache of the packages and the packages that it installed
	// as a dependency, and runs dpkg for the architecture of the host, with
	// the tables of dpkg. With no cache file, apt builds the cache, and
	// checks the signature of each list in a file of /tmp, which the unit of
	// the agent keeps private.
	"apt": {
		{Access: Read, Target: "/etc/apt/apt.conf"},
		{Access: Read, Target: "/etc/apt/apt.conf.d"},
		{Access: Read, Target: "/etc/apt/preferences.d"},
		{Access: Read, Target: "/usr/share/dpkg"},
		{Access: Read, Target: "/var/cache/apt"},
		{Access: Read, Target: "/var/lib/apt/extended_states"},
		{Access: Run, Target: "dpkg"},
		{Access: Write, Target: "/tmp"},
	},
	// chronyc asks chronyd on its UDP port of localhost, then on its socket.
	"chronyc": {
		{Access: Network, Target: "udp"},
		{Access: Network, Target: "unix"},
	},
	"df":         {{Access: Statfs, Target: "/"}},
	"dpkg":       {{Access: Read, Target: "/etc/dpkg"}},
	"dpkg-query": {{Access: Read, Target: "/var/lib/dpkg"}},
	// ethtool asks the kernel with an ioctl on an inet datagram socket when
	// its netlink does not have the request.
	"ethtool": {{Access: Network, Target: "udp"}},
	// getent asks systemd for the users and the groups that it makes.
	"getent":      {{Access: Connect, Target: "/run/systemd/userdb"}},
	"hostnamectl": {{Access: Bus, Target: "org.freedesktop.hostname1"}},
	// ip drops its capabilities, and reads the names of its tables and of
	// the network namespaces.
	"ip": {
		{Access: Process, Target: "setcap"},
		{Access: Read, Target: "/etc/iproute2"},
		{Access: Read, Target: "/run/netns"},
		{Access: Read, Target: "/usr/share/iproute2"},
	},
	"journalctl": {
		{Access: Read, Target: "/run/log/journal"},
		{Access: Read, Target: "/var/log/journal"},
		{Access: Statfs, Target: "/"},
	},
	"loginctl": {{Access: Bus, Target: "org.freedesktop.login1"}},
	"lscpu": {
		{Access: Read, Target: "/sys/devices/system/cpu"},
		{Access: Read, Target: "/sys/kernel/cpu_byteorder"},
	},
	// lsblk reads the devices from sysfs and the udev database, and the
	// mounts from libmount. For a mount of /dev/root, libmount also scans
	// /dev and reads /run/blkid/blkid.tab. The profile refuses both, with
	// no change to the output: under PrivateDevices=yes /dev has no block
	// device, and lsblk finds a mount by its device number.
	"lsblk": {
		{Access: Read, Target: "/run/mount"},
		{Access: Read, Target: "/run/udev"},
		{Access: Read, Target: "/sys/dev"},
		{Access: Read, Target: "/sys/devices"},
	},
	// netplan is Python: it reads its modules and the path of Python. Its
	// status asks systemd-networkd, on D-Bus, through networkctl and through
	// busctl.
	"netplan": {
		{Access: Bus, Target: "org.freedesktop.network1"},
		{Access: Read, Target: "/run/systemd/netif"},
		{Access: Read, Target: "/usr/local/lib"},
		{Access: Read, Target: "/usr/share/netplan"},
		{Access: Run, Target: "busctl"},
		{Access: Run, Target: "networkctl"},
	},
	// networkctl of a newer systemd, such as on Ubuntu 26.04, asks
	// systemd-networkd on its Varlink socket, not on D-Bus.
	"networkctl": {{Access: Connect, Target: "/run/systemd/netif/io.systemd.Network"}},
	// nmcli reads the profiles and the devices of NetworkManager.
	"nmcli":      {{Access: Bus, Target: "org.freedesktop.NetworkManager"}},
	"resolvectl": {{Access: Bus, Target: "org.freedesktop.resolve1"}},
	// sshd -T reads its config, for AuthorizedKeysFile.
	"sshd": {
		{Access: Read, Target: "/etc/ssh/sshd_config"},
		{Access: Read, Target: "/etc/ssh/sshd_config.d"},
	},
	// rpm locks its database to read it: with flock on SUSE, and with the
	// locks of SQLite on Fedora and RHEL.
	"rpm": {
		{Access: Lock, Target: "/usr/lib/sysimage/rpm"},
		{Access: Lock, Target: "/var/lib/rpm"},
	},
	// systemctl and timedatectl, as each program of systemd, compare the
	// namespaces of their process and of PID 1, and read the type of the
	// filesystem of the cgroups.
	"systemctl": {
		{Access: Bus, Target: "org.freedesktop.systemd1"},
		{Access: Read, Target: "/proc/1/ns"},
		{Access: Read, Target: "/proc/self/ns"},
		{Access: Statfs, Target: "/"},
	},
	// systemd-detect-virt compares the namespaces of the agent and of PID 1.
	"systemd-detect-virt": {
		{Access: Read, Target: "/proc/1/ns"},
		{Access: Read, Target: "/proc/self/ns"},
		{Access: Read, Target: "/sys/devices/virtual/dmi"},
	},
	"timedatectl": {
		{Access: Bus, Target: "org.freedesktop.timedate1"},
		{Access: Read, Target: "/proc/1/ns"},
		{Access: Read, Target: "/proc/self/ns"},
		{Access: Statfs, Target: "/"},
	},
	// zypper reads its cache and the database of rpm, the free space of
	// each filesystem, and asks NetworkManager whether the host is online.
	// It runs gpg on the keys of the rpm database, in a keyring in the
	// /var/tmp of the unit, which has the type of /tmp. It also runs gpgsm
	// for its version.
	"zypper": {
		{Access: Bus, Target: "org.freedesktop.NetworkManager"},
		{Access: Network, Target: "unix"},
		{Access: Run, Target: "gpg"},
		{Access: Run, Target: "gpgsm"},
		{Access: Lock, Target: "/usr/lib/sysimage/rpm"},
		{Access: Read, Target: "/var/cache/zypp"},
		{Access: Lock, Target: "/var/lib/rpm"},
		{Access: Statfs, Target: "/"},
		{Access: Watch, Target: "/etc/sysconfig"},
		{Access: Write, Target: "/tmp"},
	},
}

// nameService are the files that the C library and Go read to resolve a name
// or a user, in the agent and in each program that it runs.
var nameService = []string{
	"/etc/gai.conf",
	"/etc/host.conf",
	"/etc/hosts",
	"/etc/nsswitch.conf",
}

// trustedCerts are the directories of the certificates that Go trusts for
// TLS, on the Debian family and on the RHEL family.
var trustedCerts = []string{"/etc/pki/tls/certs", "/etc/ssl/certs"}

// collectorPlatform is the platform of the Reads of a collector for a host
// of platform. gohai lists the reads of the Debian and the RHEL families
// only. A host of SUSE or Fedora reads as the RHEL family does.
func collectorPlatform(
	platform behavior.PlatformName,
) string {
	if platform == family.Debian {
		return family.Debian
	}

	return family.RHEL
}

// Model is what the agent does on a host of platform, from the declarations:
// the reads and commands of each collector, the programs that each behavior
// runs as the agent and what each program needs, the files that each
// behavior writes, and the files of the agent. Each rule is there once,
// sorted by access and target.
func Model(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
	platform behavior.PlatformName,
) []Rule {
	var rules []Rule
	add := func(a Access, target, from string) {
		// A collector looks at a file that only root can read, such as
		// /etc/shadow. The agent is not root, and its policy never lets it
		// read one.
		if target == "" || behavior.RootOnly(target) {
			return
		}
		if slices.ContainsFunc(
			rules,
			func(r Rule) bool { return r.Access == a && r.Target == target },
		) {
			return
		}
		rules = append(rules, Rule{Access: a, Target: target, From: from})
	}
	add(Read, agent.Config, "the config of the agent")
	add(Write, agent.State, "the state of the agent")
	add(Connect, agent.Socket, "the socket of the root broker")
	add(Network, "tcp", "the NATS server")
	add(Network, "udp", "the name of the NATS server")
	add(Network, "netlink", "the interfaces of the host")
	add(Network, "icmp", "the ping of the connectivity behavior")
	add(Listen, "tcp", "the metrics server of the agent")
	add(Read, "/sys/fs/cgroup", "the CPU limit of the unit, which the Go runtime reads")
	add(Read, agent.Enabled, "the behaviors that the root broker runs")
	add(Read, agent.Rescue, "the rescues of the root broker")
	add(Read, agent.Check, "the output of each check of a new config")
	for _, f := range nameService {
		add(Read, f, "the name service of the agent and of the programs that it runs")
	}
	for _, d := range trustedCerts {
		add(Read, d, "the certificates that TLS trusts")
	}
	add(Process, "setpgid", "the process group of each program that the agent runs")
	for _, s := range specs {
		for _, r := range s.Reads {
			if r.Platform != collectorPlatform(platform) {
				continue
			}
			for _, f := range r.Files {
				add(Read, f, "collector "+s.Name)
			}
			for _, c := range r.Commands {
				add(Run, strings.Fields(c)[0], "collector "+s.Name)
			}
		}
	}
	for _, b := range behaviors {
		_, runs := b.Programs(platform)
		for _, p := range runs {
			add(Run, path.Base(p), "behavior "+b.Name)
		}
		for _, w := range b.Writes {
			if r, ok := written(w); ok {
				add(Read, r, "behavior "+b.Name+", which reads what it writes")
			}
		}
		for _, r := range b.ReadFiles {
			add(Read, r, "behavior "+b.Name)
		}
	}
	// A need can be the run of another program, such as dpkg for apt, so
	// the loop reads the rules that it adds too.
	for i := 0; i < len(rules); i++ {
		r := rules[i]
		if r.Access != Run {
			continue
		}
		for _, n := range programNeeds[r.Target] {
			add(n.Access, n.Target, "program "+r.Target)
			if n.Access == Bus {
				add(Connect, busSocket, "program "+r.Target)
			}
		}
	}
	slices.SortFunc(rules, func(a, b Rule) int {
		return cmp.Or(cmp.Compare(a.Access, b.Access), cmp.Compare(a.Target, b.Target))
	})

	return rules
}

// written is the path that the agent reads for a path that a behavior
// writes: the file itself, or its directory when only its name is a pattern.
// A pattern above the name, such as /home/*/.ssh, names directories that the
// agent does not read, and "*" is any path.
func written(
	pattern string,
) (string, bool) {
	dir, name := path.Split(pattern)
	switch {
	case strings.ContainsAny(dir, "*?["):
		return "", false
	case strings.ContainsAny(name, "*?["):
		return path.Clean(dir), dir != ""
	}

	return pattern, true
}

// models is the union of the model of each platform of platforms.
func models(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
	platforms []behavior.PlatformName,
) []Rule {
	var all []Rule
	for _, p := range platforms {
		for _, r := range Model(behaviors, specs, agent, p) {
			if !slices.ContainsFunc(
				all,
				func(o Rule) bool { return o.Access == r.Access && o.Target == r.Target },
			) {
				all = append(all, r)
			}
		}
	}
	slices.SortFunc(all, func(a, b Rule) int {
		return cmp.Or(cmp.Compare(a.Access, b.Access), cmp.Compare(a.Target, b.Target))
	})

	return all
}
