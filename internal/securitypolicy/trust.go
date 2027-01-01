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
	"cmp"
	"fmt"
	"regexp"
	"slices"
)

// The SELinux types of the files of the trust of osapi, which the module
// gives them with a file context. The install labels each one that is
// there after it loads the module.
const (
	// agentKeyType is the keys of the agent, which the agent writes.
	agentKeyType = "osapi_agent_key_t"
	// secretType is each other secret of the trust: the keys of the signer,
	// of the controller and of NATS, the credentials of NATS of the
	// controller, and the store of NATS.
	secretType = "osapi_secret_t"
	// configType is the config of the broker and the policy of osapi.
	configType = "osapi_config_t"
)

// policyTypes are the types of the policy of SELinux itself, which no
// domain but the trust domain writes: the file system of SELinux, the store
// of the modules, and the config of the policy. A host whose policy has no
// such type loads the rest.
var policyTypes = []string{
	"default_context_t", "file_context_t", "policy_config_t", securityType,
	selinuxConfigType, "semanage_store_t",
}

// fileClasses are the classes of SELinux of a file.
var fileClasses = []string{
	"blk_file", "chr_file", "dir", "fifo_file", "file", "lnk_file", "sock_file",
}

// readPerms are the permissions of a read of each class of a file.
var readPerms = map[string]string{
	"blk_file":  permGetattr,
	"chr_file":  permGetattr,
	"dir":       "getattr open read search ioctl lock",
	"fifo_file": permGetattr,
	"file":      "getattr open read map ioctl lock execute execute_no_trans",
	"lnk_file":  "getattr read",
	"sock_file": permGetattr,
}

// broadRules are the rules of osapi_broad_domain, the attribute of each
// Broad domain: each access to each file, file system and device but the
// files of the trust, a read of a file of the trust that is not a secret,
// each capability and each socket, a signal and a read of each process,
// each start and stop of a unit, and each service of D-Bus. It has no
// permission of the class security, so it does not load a policy or change
// its mode, and no ptrace of a process.
var broadRules = []string{
	"(allow osapi_broad_domain self (capability (all)))",
	"(allow osapi_broad_domain self (capability2 (all)))",
	"(allow osapi_broad_domain self (process (all)))",
	"(allow osapi_broad_domain self (fifo_file (all)))",
	"(allow osapi_broad_domain self (unix_stream_socket (all)))",
	"(allow osapi_broad_domain self (unix_dgram_socket (all)))",
	"(allow osapi_broad_domain self (tcp_socket (all)))",
	"(allow osapi_broad_domain self (udp_socket (all)))",
	"(allow osapi_broad_domain self (rawip_socket (all)))",
	"(allow osapi_broad_domain self (icmp_socket (all)))",
	"(allow osapi_broad_domain self (packet_socket (all)))",
	"(allow osapi_broad_domain self (netlink_route_socket (all)))",
	"(allow osapi_broad_domain self (netlink_audit_socket (all)))",
	"(allow osapi_broad_domain self (netlink_kobject_uevent_socket (all)))",
	"(allow osapi_broad_domain self (netlink_generic_socket (all)))",
	"(allow osapi_broad_domain self (netlink_netfilter_socket (all)))",
	"(allow osapi_broad_domain self (key (all)))",
	"(allow osapi_broad_domain port_type (tcp_socket (name_bind name_connect)))",
	"(allow osapi_broad_domain port_type (udp_socket (name_bind)))",
	"(allow osapi_broad_domain node_type (tcp_socket (node_bind)))",
	"(allow osapi_broad_domain node_type (udp_socket (node_bind)))",
	"(allow osapi_broad_domain domain (unix_stream_socket (connectto)))",
	"(allow osapi_broad_domain domain (unix_dgram_socket (sendto)))",
	"(allow osapi_broad_domain domain (process (getattr getpgid getsched getsession signal signull sigkill sigstop sigchld)))",
	"(allow osapi_broad_domain domain (dir (getattr open read search)))",
	"(allow osapi_broad_domain domain (file (getattr open read)))",
	"(allow osapi_broad_domain domain (lnk_file (getattr read)))",
	"(allow osapi_broad_domain domain (fd (use)))",
	"(allow osapi_broad_domain domain (fifo_file (getattr read write append ioctl lock)))",
	"(allow domain osapi_broad_domain (fd (use)))",
	"(allow domain osapi_broad_domain (fifo_file (getattr read write append ioctl lock)))",
	"(allow domain osapi_broad_domain (process (sigchld)))",
	"(allow osapi_broad_domain domain (dbus (send_msg)))",
	"(allow domain osapi_broad_domain (dbus (send_msg)))",
	"(allow osapi_broad_domain filesystem_type (filesystem (getattr)))",
	"(allow osapi_broad_domain security_t (security (check_context compute_av compute_create compute_member compute_relabel compute_user)))",
	// A program asks those through the files of selinuxfs, such as access:
	// useradd and userdel do. A write there loads no policy and changes no
	// mode, which the class security above does not let.
	"(allow osapi_broad_domain security_t (file (getattr open read write)))",
	// useradd makes the home of a user with the SELinux user of the user,
	// such as unconfined_u, which a constraint lets only such a domain do.
	"(optional osapi_broad_identity (typeattributeset can_change_object_identity (osapi_broad_domain)))",
	// chpasswd in passwd_t asks whether the domain that runs it may change
	// a password, as root may.
	"(optional osapi_broad_passwd (allow osapi_broad_domain self (passwd (all))))",
	"(optional osapi_broad_systemd (allow osapi_broad_domain systemd_unit_file_type (service (all))) (allow osapi_broad_domain init_t (system (all))))",
}

// selinuxTrust is the part of the module of the files of the trust of
// agent: their types, the attributes that hold them, their file contexts,
// the access of the agent to its own keys and to the config of the broker,
// and the rules of osapi_broad_domain and of osapi_trust_domain.
func selinuxTrust(
	agent Agent,
) []string {
	var lines []string
	// A file context needs the role object_r of its type.
	for _, t := range []string{agentKeyType, secretType, configType} {
		lines = append(lines, "(type "+t+")", "(roletype object_r "+t+")")
	}
	lines = append(lines,
		"(typeattributeset file_type ("+agentKeyType+" "+secretType+" "+configType+"))",
		"(typeattribute osapi_secret_file)",
		"(typeattributeset osapi_secret_file ("+agentKeyType+" "+secretType+"))",
		"(typeattribute osapi_trust_file)",
		"(typeattributeset osapi_trust_file ("+agentKeyType+" "+secretType+" "+configType+"))",
	)
	for _, t := range policyTypes {
		lines = append(lines, fmt.Sprintf(
			"(optional osapi_trust_%s (typeattributeset osapi_trust_file (%s)))", t, t))
	}
	lines = append(
		lines,
		// A read of each file that a unit shows is a read of each file but a
		// secret.
		"(typeattribute osapi_readable_file)",
		"(typeattributeset osapi_readable_file (and (file_type) (not (osapi_secret_file))))",
		"(typeattribute osapi_any_file)",
		"(typeattributeset osapi_any_file (file_type filesystem_type sysctl_type device_node))",
		// The files of /proc, such as /proc/pressure, which the plan of
		// install reads, and the keys of proc_security_t, which sysctl
		// --system reads.
		"(optional osapi_any_proc (typeattributeset osapi_any_file (proc_type)))",
		"(typeattribute osapi_broad_file)",
		"(typeattributeset osapi_broad_file (and (osapi_any_file) (not (osapi_trust_file))))",
		"(typeattribute osapi_broad_readable_file)",
		"(typeattributeset osapi_broad_readable_file (and (osapi_any_file) (not (osapi_secret_file))))",
	)
	for _, f := range trustFiles(agent) {
		lines = append(lines, fmt.Sprintf(
			"(filecon \"%s(/.*)?\" any (system_u object_r %s ((s0) (s0))))",
			regexp.QuoteMeta(f.path), f.label))
	}
	for _, t := range []string{agentKeyType} {
		for _, p := range agentPerms[Write] {
			lines = append(lines, fmt.Sprintf("(allow %s %s (%s))", agentType, t, p))
		}
	}
	for _, p := range agentPerms[Read] {
		lines = append(lines, fmt.Sprintf("(allow %s %s (%s))", agentType, configType, p))
	}
	// systemd binds a directory of the trust into the namespace of a unit
	// that writes it, such as /var/lib/osapi/nats for NATS, at each start.
	lines = append(lines,
		fmt.Sprintf("(allow %s osapi_trust_file (dir (getattr search mounton)))", unitDomain),
		fmt.Sprintf("(allow %s osapi_trust_file (file (getattr mounton)))", unitDomain),
		"(typeattribute osapi_broad_domain)")
	for _, c := range fileClasses {
		lines = append(lines,
			fmt.Sprintf("(allow osapi_broad_domain osapi_broad_file (%s (all)))", c),
			fmt.Sprintf("(allow osapi_broad_domain osapi_broad_readable_file (%s (%s)))",
				c, readPerms[c]))
	}

	lines = append(lines, broadRules...)
	// A Trust domain is in osapi_broad_domain and in osapi_trust_domain, which
	// writes each file of the trust and loads the policy, as semodule in the
	// domain does.
	lines = append(lines, "(typeattribute osapi_trust_domain)")
	for _, c := range fileClasses {
		lines = append(
			lines,
			fmt.Sprintf("(allow osapi_trust_domain osapi_trust_file (%s (all)))", c),
		)
	}

	return append(lines,
		"(allow osapi_trust_domain "+securityType+" (security (load_policy)))",
		"(optional osapi_trust_load (typeattributeset can_load_policy (osapi_trust_domain)))")
}

// trustFile is a file of the trust, and its type.
type trustFile struct {
	path  string
	label string
}

// trustFiles are the files of the trust of agent with their types, sorted
// by path. An empty path is no file.
func trustFiles(
	agent Agent,
) []trustFile {
	out := []trustFile{}
	add := func(label string, paths ...string) {
		for _, p := range paths {
			if p != "" {
				out = append(out, trustFile{path: p, label: label})
			}
		}
	}
	add(agentKeyType, agent.Keys)
	add(secretType, agent.Secrets...)
	add(configType, agent.Configs...)
	slices.SortFunc(out, func(a, b trustFile) int { return cmp.Compare(a.path, b.path) })

	return out
}
