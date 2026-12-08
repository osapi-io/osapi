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
	"/.dockerenv":                      {"root_t"},
	"/.dockerinit":                     {"root_t"},
	"/boot":                            {"boot_t"},
	"/dev":                             {"device_t"},
	"/etc":                             {"etc_t"},
	"/etc/group":                       {"passwd_file_t"},
	"/etc/hosts":                       {"net_conf_t"},
	"/etc/localtime":                   {"locale_t"},
	"/etc/machine-id":                  {"machineid_t", "etc_t"},
	"/etc/passwd":                      {"passwd_file_t"},
	"/etc/pki":                         {"cert_t"},
	"/etc/resolv.conf":                 {"net_conf_t"},
	"/etc/selinux":                     {"selinux_config_t"},
	"/etc/ssh":                         {"sshd_key_t", "etc_t"},
	"/etc/ssl":                         {"cert_t"},
	"/etc/timezone":                    {"locale_t", "etc_t"},
	"/opt":                             {"usr_t"},
	"/proc":                            {"proc_t"},
	"/proc/1":                          {"init_t"},
	"/proc/mdstat":                     {"proc_mdstat_t"},
	"/proc/self":                       {"self"},
	"/proc/sys":                        {"sysctl_t"},
	"/proc/sys/crypto":                 {"sysctl_crypto_t"},
	"/proc/sys/kernel":                 {"sysctl_kernel_t"},
	"/proc/xen":                        {"proc_xen_t"},
	"/run":                             {"var_run_t"},
	"/run/docker.sock":                 {"container_var_run_t"},
	"/run/systemd":                     {"init_var_run_t"},
	"/run/systemd/resolve":             {"systemd_resolved_var_run_t"},
	"/run/user":                        {"user_tmp_t"},
	"/sys":                             {"sysfs_t"},
	"/sys/fs/selinux":                  {"security_t"},
	"/usr":                             {"usr_t"},
	"/usr/bin":                         {"bin_t"},
	"/usr/lib/os-release":              {"etc_t", "usr_t"},
	"/usr/local/share/ca-certificates": {"cert_t", "usr_t"},
	"/usr/sbin":                        {"bin_t"},
	"/usr/share/ca-certificates":       {"cert_t", "usr_t"},
	"/usr/share/pki":                   {"cert_t"},
	"/var":                             {"var_t"},
	"/var/lib":                         {"var_lib_t"},
	"/var/lib/dbus":                    {"system_dbusd_var_lib_t"},
	"/var/lib/dhcp":                    {"dhcpc_state_t"},
	"/var/run":                         {"var_run_t"},
	"/var/run/docker.sock":             {"container_var_run_t"},
}

// programLabels are the SELinux types of the programs that the agent runs,
// by name, where the type is not bin_t.
var programLabels = map[string][]string{
	// A program that a caller names, as command exec runs, can be of each
	// type of a program. It runs in the domain of the agent, so the domain
	// still limits what it reads and writes.
	AnyProgram: {"exec_type"},
	"docker":   {"container_runtime_exec_t"},
	"hostname": {"hostname_exec_t"},
	"rpm":      {"rpm_exec_t"},
	"sshd":     {"sshd_exec_t"},
	"tc":       {"ifconfig_exec_t"},
	"virsh":    {"virsh_exec_t"},
}

// labelOf are the types of p, from its longest entry in pathLabels.
func labelOf(
	p string,
) ([]string, error) {
	for q := p; q != "/" && q != "."; q = dirOf(q) {
		if t, ok := pathLabels[q]; ok {
			return t, nil
		}
	}

	return nil, fmt.Errorf(
		"%s has no SELinux label in securitypolicy: add it to pathLabels",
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
		"file (getattr open read map)",
		"lnk_file (getattr read)",
	},
	Write: {
		"dir (getattr open read search write add_name remove_name create rmdir setattr)",
		"file (getattr open read write append create unlink rename setattr lock map)",
	},
	Run:     {"file (getattr open read execute execute_no_trans map)"},
	Connect: {"sock_file (getattr write)"},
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
	"netlink": {
		"(allow osapi_agent_t self (netlink_route_socket (create bind getattr setopt read write nlmsg_read)))",
	},
}

// selinuxAgent is the domain of the agent in CIL for rules, and the rules
// that it wrote. Each rule of a type is in an optional block, so a host
// whose policy has no such type loads the rest.
func selinuxAgent(
	rules []Rule,
) ([]string, []Rule, error) {
	var blocks []string
	var wrote []Rule
	for _, r := range rules {
		var types []string
		var err error
		switch r.Access {
		case Network:
			n, ok := networkRules[r.Target]
			if !ok {
				return nil, nil, fmt.Errorf(
					"network %s has no SELinux rule in securitypolicy",
					r.Target,
				)
			}
			for _, l := range n {
				blocks = appendNew(
					blocks,
					fmt.Sprintf("(optional osapi_agent_net_%s %s)", r.Target, l),
				)
			}
			wrote = append(wrote, r)

			continue
		case Run:
			types = programLabels[r.Target]
			if types == nil {
				types = []string{"bin_t"}
			}
		case Read, Write, Connect:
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
			blocks = appendNew(
				blocks,
				"(optional osapi_agent_connect_init_t (allow osapi_agent_t init_t (unix_stream_socket (connectto))))",
				"(allow osapi_agent_t self (unix_stream_socket (create connect getattr read write shutdown)))",
			)
		}
		wrote = append(wrote, r)
	}
	slices.Sort(blocks)

	// typepermissive lets the agent do what the domain does not allow, but
	// not what other domains do to it. The domain and daemon attributes
	// give systemd the signals to stop the agent and the journal the read
	// of its /proc, as for each service of the policy.
	lines := make([]string, 0, 5+len(blocks))
	lines = append(lines,
		"(type osapi_agent_t)",
		"(roletype system_r osapi_agent_t)",
		"(typepermissive osapi_agent_t)",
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
