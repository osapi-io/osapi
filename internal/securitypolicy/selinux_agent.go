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
	"fmt"
	"slices"
	"strings"
)

// agentType is the SELinux domain of the agent.
const agentType = "osapi_agent_t"

// pathLabels are the SELinux types of the paths that the agent reads and
// writes, in the targeted policy of each family. A path takes the types of
// its longest entry, the path itself or a directory above it. self is the
// domain of the process that reads its own /proc/self.
var pathLabels = map[string][]string{
	"/.dockerenv":       {"root_t"},
	"/.dockerinit":      {"root_t"},
	"/boot":             {"boot_t"},
	"/dev":              {"device_t"},
	"/etc":              {"etc_t"},
	"/etc/default/grub": {"bootloader_etc_t", "etc_t"},
	"/etc/group":        {"passwd_file_t"},
	"/etc/hostname":     {"hostname_etc_t", "etc_t"},
	"/etc/hosts":        {"net_conf_t"},
	"/etc/localtime":    {"locale_t"},
	"/etc/machine-id":   {"machineid_t", "etc_t"},
	// NetworkManager writes its profiles, and osapi its keyfiles, in
	// system-connections.
	"/etc/NetworkManager":                    {"NetworkManager_etc_t"},
	"/etc/NetworkManager/system-connections": {"NetworkManager_etc_rw_t"},
	"/etc/passwd":                            {"passwd_file_t"},
	"/etc/pki":                               {"cert_t"},
	"/etc/resolv.conf":                       {"net_conf_t"},
	"/etc/selinux":                           {"selinux_config_t"},
	"/etc/systemd/system":                    {"systemd_unit_file_t"},
	"/etc/ssh":                               {"sshd_key_t", "etc_t"},
	"/etc/ssl":                               {"cert_t"},
	"/etc/timezone":                          {"locale_t", "etc_t"},
	"/home":                                  {"home_root_t", "user_home_dir_t", "user_home_t"},
	"/lib":                                   {"lib_t"},
	"/opt":                                   {"usr_t"},
	// The /proc/<pid> of each process has the domain of the process.
	"/proc":        {"proc_t", "domain"},
	"/proc/1":      {"init_t"},
	"/proc/1/ns":   {"nsfs_t"},
	"/proc/irq":    {"sysctl_irq_t"},
	"/proc/mdstat": {"proc_mdstat_t"},
	"/proc/net":    {"proc_net_t"},
	// Fedora labels the files of the pressure of the host proc_psi_t.
	"/proc/pressure": {"proc_psi_t", "proc_t"},
	"/proc/self":     {"self"},
	"/proc/self/ns":  {"nsfs_t"},
	// sysctl_type is each type of /proc/sys, such as sysctl_vm_t.
	"/proc/sys":                        {"sysctl_t", "sysctl_type"},
	"/proc/sys/crypto":                 {"sysctl_crypto_t"},
	"/proc/sys/fs/binfmt_misc":         {"binfmt_misc_fs_t"},
	"/proc/sys/fs/protected_hardlinks": {"proc_security_t"},
	"/proc/sys/fs/protected_symlinks":  {"proc_security_t"},
	"/proc/sys/kernel":                 {"sysctl_kernel_t"},
	"/proc/xen":                        {"proc_xen_t"},
	"/run":                             {"var_run_t"},
	"/run/dbus":                        {"system_dbusd_var_run_t"},
	"/run/docker.sock":                 {"container_var_run_t"},
	"/run/log/journal":                 {"syslogd_var_run_t"},
	"/run/mount":                       {"mount_var_run_t"},
	"/run/netns":                       {"ifconfig_var_run_t"},
	"/run/systemd":                     {"init_var_run_t"},
	"/run/systemd/resolve":             {"systemd_resolved_var_run_t"},
	"/run/systemd/userdb":              {"systemd_userdbd_runtime_t"},
	"/run/udev":                        {"udev_var_run_t"},
	"/run/user":                        {"user_tmp_t"},
	"/srv":                             {"var_t"},
	"/sys":                             {"sysfs_t"},
	"/sys/fs/cgroup":                   {"cgroup_t"},
	"/sys/fs/selinux":                  {"security_t"},
	"/sys/kernel/security":             {"security_t"},
	"/tmp":                             {"tmp_t"},
	"/usr":                             {"usr_t"},
	"/usr/bin":                         {"bin_t"},
	"/usr/lib/os-release":              {"etc_t", "usr_t"},
	"/usr/lib/sysimage/rpm":            {"rpm_var_lib_t"},
	"/usr/local/share/ca-certificates": {"cert_t", "usr_t"},
	"/usr/sbin":                        {"bin_t"},
	"/usr/share/ca-certificates":       {"cert_t", "usr_t"},
	"/usr/share/hwdata":                {"hwdata_t"},
	"/usr/share/pki":                   {"cert_t"},
	"/var":                             {"var_t"},
	"/var/cache/zypp":                  {"rpm_var_cache_t"},
	"/var/lib":                         {"var_lib_t"},
	"/var/lib/dbus":                    {"system_dbusd_var_lib_t"},
	"/var/lib/dhcp":                    {"dhcpc_state_t"},
	"/var/lib/rpm":                     {"rpm_var_lib_t"},
	"/var/lib/selinux":                 {"semanage_store_t"},
	"/var/log":                         {"var_log_t"},
	"/var/run":                         {"var_run_t"},
	"/var/run/docker.sock":             {"container_var_run_t"},
}

// programLabels are the SELinux types of the programs that the agent runs,
// by name, where the type is not bin_t. A program that only a gohai
// extension runs needs an entry, bin_t too: the enforcing lab runs check
// the bin_t of each built-in program, and nothing checks an extension.
var programLabels = map[string][]string{
	// A program that a caller names, as command exec runs, can be of each
	// type of a program. It runs in the domain of the agent, so the domain
	// still limits what it reads and writes.
	AnyProgram:   {"exec_type"},
	"chpasswd":   {"passwd_exec_t"},
	"chronyc":    {"chronyc_exec_t"},
	"dnf":        {"rpm_exec_t"},
	"docker":     {"container_runtime_exec_t"},
	"gpg":        {"gpg_exec_t"},
	"gpgsm":      {"gpg_exec_t"},
	"hostname":   {"hostname_exec_t"},
	"ip":         {"ifconfig_exec_t"},
	"journalctl": {"journalctl_exec_t"},
	"mdadm":      {"mdadm_exec_t"},
	"passwd":     {"passwd_exec_t"},
	"rpm":        {"rpm_exec_t"},
	"sh":         {"shell_exec_t"},
	// shutdown is a link to systemctl.
	"shutdown":  {"systemd_systemctl_exec_t"},
	"sshd":      {"sshd_exec_t"},
	"systemctl": {"systemd_systemctl_exec_t"},
	"tc":        {"ifconfig_exec_t"},
	"virsh":     {"virsh_exec_t"},
	"zypper":    {"rpm_exec_t"},
}

// homeLabels are the types of the homes of the users that a collector reads
// in, such as the authorized keys that the ssh collector reads: a home under
// /home, and the homes of the service users that the lab records, such as
// /var/spool/lpd of lp.
var homeLabels = []string{
	"mail_spool_t",
	"named_cache_t",
	"print_spool_t",
	"public_content_t",
	"sssd_var_run_t",
	"user_home_dir_t",
}

// homePathLabels are the types of a path in a home, by its first directory.
// ssh_home_t is also the type of the private keys in ~/.ssh: only the modes
// of the files keep them closed to the agent.
var homePathLabels = map[string][]string{
	".config": {"config_home_t"},
	".ssh":    {"ssh_home_t"},
}

// homeTypes are the types of rest, a path in the home of each user, from
// homePathLabels by its first directory. Both renderers take a read in a
// home only below such a directory: the AppArmor rule /**/<rest> matches at
// each depth, so ~/shadow would match /etc/shadow, and the whole directory,
// such as ~/.ssh, has the private keys of each user.
func homeTypes(
	rest string,
) ([]string, error) {
	dir, below, _ := strings.Cut(rest, "/")
	types, ok := homePathLabels[dir]
	switch {
	case !ok:
		return nil, fmt.Errorf(
			"~/%s has no SELinux label in securitypolicy: add it to homePathLabels",
			rest,
		)
	case below == "":
		return nil, fmt.Errorf("~/%s is a whole directory of each home: name a path below it", rest)
	}

	return types, nil
}

// homeRules are the rules of a read of rest in the home of each user: the
// search of each home, and the read of the type of rest.
func homeRules(
	rest string,
) ([]string, error) {
	types, err := homeTypes(rest)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range homeLabels {
		out = append(out, fmt.Sprintf(
			"(optional osapi_agent_home_%s (allow osapi_agent_t %s (dir (search))))", t, t,
		))
	}
	for _, t := range types {
		for _, p := range agentPerms[Read] {
			out = append(out, fmt.Sprintf(
				"(optional osapi_agent_home_%s_%s (allow osapi_agent_t %s (%s)))",
				t, strings.Fields(p)[0], t, p,
			))
		}
	}

	return out, nil
}

// fromExtension reports whether r comes from a gohai extension: the name of
// an extension has a dot, and that of a built-in collector has none.
func fromExtension(
	r Rule,
) bool {
	name, ok := strings.CutPrefix(r.From, "collector ")

	return ok && strings.Contains(name, ".")
}

// socketPeers are the domains that serve the sockets that the agent connects
// to, by the path of the socket or of its directory.
var socketPeers = map[string][]string{
	// The root broker. systemd makes its socket with the domain of the
	// broker, or with its own when it cannot find that domain.
	"/run/osapi":       {"init_t", "unconfined_service_t"},
	"/run/dbus":        {"system_dbusd_t"},
	"/run/docker.sock": {"container_runtime_t"},
	// systemd serves the users that it makes from PID 1, which was kernel_t
	// when it made the socket, and systemd-userdbd and systemd-homed serve
	// the others.
	"/run/systemd/userdb": {"init_t", "kernel_t", "systemd_homed_t", "systemd_userdbd_t"},
	// systemd serves systemctl of root on its private socket,
	// systemd-networkd serves networkctl on its Varlink socket, and udev
	// serves udevadm on its control socket and on its Varlink socket.
	"/run/systemd/netif":        {"systemd_networkd_t"},
	"/run/systemd/private":      {"init_t"},
	"/run/udev/control":         {"udev_t"},
	"/run/udev/io.systemd.Udev": {"udev_t"},
}

// labelOf are the types of p, from its longest entry in pathLabels, and the
// types of each entry below p: a read or a write of p is one of each path
// below it too.
func labelOf(
	p string,
) ([]string, error) {
	var types []string
	for q := p; q != "/" && q != "."; q = dirOf(q) {
		if t, ok := pathLabels[q]; ok {
			types = slices.Clone(t)

			break
		}
	}
	if types == nil {
		return nil, fmt.Errorf(
			"%s has no SELinux label in securitypolicy: add it to pathLabels",
			p,
		)
	}
	for q, t := range pathLabels {
		if strings.HasPrefix(q, p+"/") {
			types = appendNew(types, t...)
		}
	}

	return types, nil
}

// peersOf are the domains that serve the socket p, from its longest entry
// in socketPeers.
func peersOf(
	p string,
) ([]string, error) {
	for q := p; q != "/" && q != "."; q = dirOf(q) {
		if t, ok := socketPeers[q]; ok {
			return t, nil
		}
	}

	return nil, fmt.Errorf(
		"socket %s has no SELinux peer in securitypolicy: add it to socketPeers",
		p,
	)
}

// dirOf is the directory of p.
func dirOf(
	p string,
) string {
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}

	return p[:i]
}

// agentPerms are the classes and permissions of each access, on the type
// of its target.
var agentPerms = map[Access][]string{
	Read: {
		"dir (getattr open read search)",
		"file (getattr open read map ioctl)",
		"lnk_file (getattr read)",
		"sock_file (getattr)",
	},
	Lock: {
		"dir (getattr open read search)",
		"file (getattr open read map ioctl lock)",
		"lnk_file (getattr read)",
		"sock_file (getattr)",
	},
	// A rename of a directory is a write of it: the confirm of a pending
	// change renames its snapshot directory.
	Write: {
		"dir (getattr open read search write add_name remove_name create rmdir setattr rename)",
		"file (getattr open read write append create unlink rename link setattr lock map)",
	},
	Run: {"file (getattr open read execute execute_no_trans map)"},
	// A client lists a directory of sockets, such as /run/systemd/userdb,
	// and follows its links to find the socket that it connects to.
	Connect: {
		"dir (getattr open read search)",
		"lnk_file (getattr read)",
		"sock_file (getattr write)",
	},
}

// networkRules are the rules of each family of Network.
var networkRules = map[string][]string{
	"tcp": {
		"(allow osapi_agent_t self (tcp_socket (create connect getattr getopt setopt read write shutdown)))",
		"(allow osapi_agent_t port_type (tcp_socket (name_connect)))",
	},
	"udp": {
		"(allow osapi_agent_t self (udp_socket (create connect getattr setopt read write)))",
	},
	// An ICMP datagram socket, which pings with no root.
	"icmp": {
		"(allow osapi_agent_t self (icmp_socket (create bind connect getattr getopt setopt read write)))",
		"(allow osapi_agent_t node_t (icmp_socket (node_bind)))",
	},
	"unix": {
		"(allow osapi_agent_t self (unix_dgram_socket (create bind connect getattr ioctl read write)))",
		"(allow osapi_agent_t self (unix_stream_socket (connectto)))",
	},
	"netlink": {
		"(allow osapi_agent_t self (netlink_route_socket (create bind getattr getopt setopt read write nlmsg_read)))",
	},
	// A change of a link, as ip link delete makes as root.
	"netlink-admin": {
		"(allow osapi_agent_t self (netlink_route_socket (create bind getattr getopt setopt read write nlmsg_read nlmsg_write)))",
	},
}

// capability2 are the capabilities whose SELinux class is capability2: the
// number of each is 32 or more.
var capability2 = []string{
	"CAP_MAC_OVERRIDE", "CAP_MAC_ADMIN", "CAP_SYSLOG", "CAP_WAKE_ALARM", "CAP_BLOCK_SUSPEND",
	"CAP_AUDIT_READ", "CAP_PERFMON", "CAP_BPF", "CAP_CHECKPOINT_RESTORE",
}

// manageRules let a program start and stop each unit, as systemctl does as
// root: systemd checks the service class on the type of the file of the
// unit, and the system class on itself for its status and a reload.
var manageRules = []string{
	"(allow osapi_agent_t systemd_unit_file_type (service (start stop status reload)))",
	"(allow osapi_agent_t init_t (system (status reload)))",
}

// listenRules are the rules of each family of Listen. The port of the
// metrics server is a setting: a port that the policy gives to a service,
// such as 8080, is not unreserved_port_t.
var listenRules = map[string][]string{
	"tcp": {
		"(allow osapi_agent_t self (tcp_socket (create bind listen accept getattr getopt setopt read write shutdown)))",
		"(allow osapi_agent_t node_t (tcp_socket (node_bind)))",
		"(allow osapi_agent_t unreserved_port_t (tcp_socket (name_bind)))",
	},
}

// blockNames start the names of the optional blocks of each access.
var blockNames = map[Access]string{Network: "net", Listen: "listen", Bus: "bus"}

// statfsRules let df and zypper read the size of each filesystem, at its
// mount point. zypper also lists the mount point. A mount point can be a
// file: ProtectKernelTunables=yes of the unit of the agent mounts
// /proc/mtrr, and systemd mounts the memory.pressure of the cgroup of the
// unit on Fedora. df reads the attributes of each.
var statfsRules = []string{
	"(allow osapi_agent_t filesystem_type (filesystem (getattr)))",
	"(allow osapi_agent_t filesystem_type (dir (getattr open read search)))",
	"(allow osapi_agent_t mtrr_device_t (file (getattr)))",
	"(allow osapi_agent_t cgroup_memory_pressure_t (file (getattr)))",
}

// busRules are the rules of each service of D-Bus that the agent calls: the
// call, the reply, and what the service checks of the caller.
var busRules = map[string][]string{
	"org.freedesktop.NetworkManager": {
		"(allow osapi_agent_t NetworkManager_t (dbus (send_msg)))",
		"(allow NetworkManager_t osapi_agent_t (dbus (send_msg)))",
	},
	"org.freedesktop.hostname1": {
		"(allow osapi_agent_t systemd_hostnamed_t (dbus (send_msg)))",
		"(allow systemd_hostnamed_t osapi_agent_t (dbus (send_msg)))",
	},
	"org.freedesktop.network1": {
		"(allow osapi_agent_t systemd_networkd_t (dbus (send_msg)))",
		"(allow systemd_networkd_t osapi_agent_t (dbus (send_msg)))",
	},
	"org.freedesktop.login1": {
		"(allow osapi_agent_t systemd_logind_t (dbus (send_msg)))",
		"(allow systemd_logind_t osapi_agent_t (dbus (send_msg)))",
	},
	"org.freedesktop.resolve1": {
		"(allow osapi_agent_t systemd_resolved_t (dbus (send_msg)))",
		"(allow systemd_resolved_t osapi_agent_t (dbus (send_msg)))",
	},
	// systemd checks the status of the manager and of each unit that a
	// read names.
	"org.freedesktop.systemd1": {
		"(allow osapi_agent_t init_t (dbus (send_msg)))",
		"(allow init_t osapi_agent_t (dbus (send_msg)))",
		"(allow osapi_agent_t init_t (system (status)))",
		"(allow osapi_agent_t systemd_unit_file_type (service (status)))",
	},
	"org.freedesktop.timedate1": {
		"(allow osapi_agent_t systemd_timedated_t (dbus (send_msg)))",
		"(allow systemd_timedated_t osapi_agent_t (dbus (send_msg)))",
	},
}

// selinuxAgent is the domain of the agent in CIL for rules, and the rules
// that it wrote. Each rule of a type is in an optional block, so a host
// whose policy has no such type loads the rest.
func selinuxAgent(
	rules []Rule,
) ([]string, []Rule, error) {
	blocks, wrote, err := selinuxRules(rules)
	if err != nil {
		return nil, nil, err
	}

	// The domain and daemon attributes give systemd the signals to stop
	// the agent and the journal the read of its /proc, as for each service
	// of the policy.
	lines := make([]string, 0, 4+len(blocks))
	lines = append(lines,
		"(type osapi_agent_t)",
		"(roletype system_r osapi_agent_t)",
		"(optional osapi_agent_daemon"+
			" (typeattributeset domain (osapi_agent_t))"+
			" (typeattributeset daemon (osapi_agent_t)))",
		"(optional osapi_agent_entry"+
			" (allow init_t osapi_agent_t (process (transition)))"+
			" (allow init_t osapi_agent_t (process2 (nnp_transition nosuid_transition)))"+
			" (allow osapi_agent_t bin_t (file (entrypoint execute getattr open read map))))",
	)

	return append(lines, blocks...), wrote, nil
}

// selinuxRules are the rules of the domain osapi_agent_t for rules, sorted,
// and the rules that they wrote. The domain of a unit of a call has the same
// rules, with its own name in place of osapi_agent.
func selinuxRules(
	rules []Rule,
) ([]string, []Rule, error) {
	var blocks []string
	var wrote []Rule
	for _, r := range rules {
		var types []string
		var err error
		switch r.Access {
		case Network, Listen, Bus:
			n, ok := map[Access]map[string][]string{
				Network: networkRules, Listen: listenRules, Bus: busRules,
			}[r.Access][r.Target]
			if !ok {
				return nil, nil, fmt.Errorf(
					"%s %s has no SELinux rule in securitypolicy",
					r.Access,
					r.Target,
				)
			}
			if r.Access == Bus {
				n = append([]string{"(allow osapi_agent_t system_dbusd_t (dbus (send_msg)))"}, n...)
			}
			for _, l := range n {
				blocks = appendNew(blocks, fmt.Sprintf(
					"(optional osapi_agent_%s_%s %s)",
					blockNames[r.Access], strings.ReplaceAll(r.Target, ".", "_"), l,
				))
			}
			wrote = append(wrote, r)

			continue
		case Statfs:
			for _, l := range statfsRules {
				blocks = appendNew(blocks, "(optional osapi_agent_statfs "+l+")")
			}
			wrote = append(wrote, r)

			continue
		case Process:
			blocks = appendNew(blocks, fmt.Sprintf(
				"(allow osapi_agent_t self (process (%s)))", r.Target,
			))
			wrote = append(wrote, r)

			continue
		case Capability:
			class := "capability"
			if slices.Contains(capability2, r.Target) {
				class = "capability2"
			}
			blocks = appendNew(blocks, fmt.Sprintf("(allow osapi_agent_t self (%s (%s)))",
				class, strings.ToLower(strings.TrimPrefix(r.Target, "CAP_"))))
			// CAP_KILL is a signal of each process, which SELinux checks on
			// the domain of the process, and a read of its /proc/<pid>, which
			// has that domain: a step reads the process that it signals.
			if r.Target == "CAP_KILL" {
				blocks = appendNew(blocks,
					"(allow osapi_agent_t domain (process (signal signull sigkill sigstop)))",
					"(allow osapi_agent_t domain (dir (getattr open read search)))",
					"(allow osapi_agent_t domain (file (getattr open read)))",
					"(allow osapi_agent_t domain (lnk_file (getattr read)))")
			}
			wrote = append(wrote, r)

			continue
		case Manage:
			for _, l := range manageRules {
				blocks = appendNew(blocks, "(optional osapi_agent_manage "+l+")")
			}
			wrote = append(wrote, r)

			continue
		case Watch:
			// A host whose policy has no watch drops only this block.
			types, err = labelOf(r.Target)
			if err != nil {
				return nil, nil, err
			}
			for _, t := range types {
				blocks = appendNew(blocks, fmt.Sprintf(
					"(optional osapi_agent_watch_%s (allow osapi_agent_t %s (dir (watch))))",
					t, t,
				))
			}
			wrote = append(wrote, r)

			continue
		case Run:
			types = programLabels[r.Target]
			if types == nil && fromExtension(r) {
				return nil, nil, fmt.Errorf(
					"run %s has no SELinux type in securitypolicy: add it to programLabels",
					r.Target,
				)
			}
			if types == nil {
				types = []string{"bin_t"}
			}
		case Read, Lock, Write, Connect:
			if r.Access == Read && r.Target == AnyPath {
				// osapi_readable_file is each file_type but a secret of the
				// trust. nsfs_t, the namespaces in /proc/<pid>/ns, is the type
				// of a filesystem and not a file_type. A program of systemd
				// compares its namespaces with those of PID 1.
				types = []string{"osapi_readable_file", "nsfs_t"}

				break
			}
			if rest, ok := strings.CutPrefix(r.Target, "~/"); ok && r.Access == Read {
				home, err := homeRules(rest)
				if err != nil {
					return nil, nil, err
				}
				blocks = appendNew(blocks, home...)
				wrote = append(wrote, r)

				continue
			}
			types, err = labelOf(r.Target)
			if err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, fmt.Errorf("%s has no SELinux rule in securitypolicy", r.Access)
		}
		for _, t := range types {
			for _, p := range agentPerms[r.Access] {
				class := strings.Fields(p)[0]
				blocks = appendNew(blocks, fmt.Sprintf(
					"(optional osapi_agent_%s_%s_%s (allow %s %s (%s)))",
					r.Access, t, class, agentType, t, p,
				))
			}
		}
		if r.Access == Connect {
			peers, err := peersOf(r.Target)
			if err != nil {
				return nil, nil, err
			}
			for _, p := range peers {
				blocks = appendNew(blocks, fmt.Sprintf(
					"(optional osapi_agent_connect_%s (allow osapi_agent_t %s (unix_stream_socket (connectto))))",
					p,
					p,
				))
			}
			blocks = appendNew(
				blocks,
				"(allow osapi_agent_t self (unix_stream_socket (create connect getattr read write shutdown)))",
			)
		}
		wrote = append(wrote, r)
	}
	slices.Sort(blocks)

	return blocks, wrote, nil
}

// appendNew appends each of lines that to does not have.
func appendNew(
	to []string,
	lines ...string,
) []string {
	for _, l := range lines {
		if !slices.Contains(to, l) {
			to = append(to, l)
		}
	}

	return to
}
