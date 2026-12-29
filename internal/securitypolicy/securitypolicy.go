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

// Package securitypolicy writes the SELinux policy module and the AppArmor
// profile of osapi from the declarations: the rules that let systemd make
// the units of the root broker, the domain transitions of the programs that
// osapi runs under NoNewPrivileges, the domain and the profile of the agent,
// and the domain and the profile of each unit of a declared call. One model
// of what the agent or a unit does gives both, so that the two policies let
// it do the same things. Both are in enforce mode.
//
//nolint:goconst // the rules of the policy
package securitypolicy

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
)

// Module is the name of the SELinux module of osapi.
const Module = "osapi"

// selinuxPlatforms are the platforms of the hosts where SELinux enforces by
// default: Fedora, RHEL and openSUSE.
var selinuxPlatforms = []behavior.PlatformName{
	behavior.PlatformLinux, behavior.PlatformSUSE, "rhel", "fedora",
}

// class is the SELinux class of a path: a file or a directory.
type class string

const (
	file class = "file"
	dir  class = "dir"
)

// perms are the permissions that systemd needs on a mount point of the
// class: to make it in the tmpfs of the unit, and to mount on it.
var perms = map[class]string{
	file: "create getattr setattr open read mounton",
	dir:  "create getattr setattr search add_name write mounton",
}

// label is the class of a path and its types in the targeted policy of
// each family: /etc/ld.so.cache is ld_so_cache_t on Fedora and etc_t on
// openSUSE.
type label struct {
	class class
	types []string
}

// etcLabels are the labels of each path of /etc that a unit can bind, and
// of each directory above one. A path that has no label here is an error,
// so a new path in the allowlist of the units comes with its label.
var etcLabels = map[string]label{
	"/etc/alternatives":    {dir, []string{"etc_t"}},
	"/etc/ca-certificates": {dir, []string{"etc_t", "cert_t"}},
	"/etc/crypto-policies": {dir, []string{"etc_t"}},
	"/etc/default":         {dir, []string{"etc_t"}},
	"/etc/default/locale":  {file, []string{"etc_t", "locale_t"}},
	"/etc/gai.conf":        {file, []string{"etc_t"}},
	"/etc/group":           {file, []string{"passwd_file_t"}},
	"/etc/host.conf":       {file, []string{"etc_t", "net_conf_t"}},
	"/etc/hostname":        {file, []string{"hostname_etc_t", "etc_t"}},
	"/etc/hosts":           {file, []string{"net_conf_t"}},
	"/etc/iproute2":        {dir, []string{"etc_t", "net_conf_t"}},
	"/etc/ld.so.cache":     {file, []string{"ld_so_cache_t", "etc_t"}},
	"/etc/ld.so.conf":      {file, []string{"etc_t"}},
	"/etc/ld.so.conf.d":    {dir, []string{"etc_t"}},
	"/etc/locale.conf":     {file, []string{"locale_t", "etc_t"}},
	"/etc/localtime":       {file, []string{"locale_t"}},
	"/etc/login.defs":      {file, []string{"etc_t"}},
	"/etc/machine-id":      {file, []string{"machineid_t", "etc_t"}},
	"/etc/netplan":         {dir, []string{"etc_t", "net_conf_t"}},
	"/etc/nsswitch.conf":   {file, []string{"etc_t"}},
	"/etc/os-release":      {file, []string{"etc_t"}},
	"/etc/passwd":          {file, []string{"passwd_file_t"}},
	"/etc/pki":             {dir, []string{"cert_t"}},
	"/etc/pki/ca-trust":    {dir, []string{"cert_t"}},
	"/etc/pki/tls":         {dir, []string{"cert_t"}},
	"/etc/pki/tls/certs":   {dir, []string{"cert_t"}},
	"/etc/pki/trust":       {dir, []string{"cert_t"}},
	"/etc/protocols":       {file, []string{"etc_t", "net_conf_t"}},
	"/etc/resolv.conf":     {file, []string{"net_conf_t"}},
	"/etc/selinux":         {dir, []string{"selinux_config_t"}},
	"/etc/services":        {file, []string{"etc_t", "net_conf_t"}},
	"/etc/ssl":             {dir, []string{"cert_t"}},
	"/etc/ssl/certs":       {dir, []string{"cert_t"}},
	"/etc/ssl/openssl.cnf": {file, []string{"cert_t", "etc_t"}},
	"/etc/systemd":         {dir, []string{"etc_t"}},
	"/etc/systemd/network": {dir, []string{"etc_t", "systemd_networkd_unit_file_t"}},
	"/etc/timezone":        {file, []string{"locale_t", "etc_t"}},
	"/etc/udev":            {dir, []string{"etc_t", "udev_etc_t"}},
}

// transitions are the domains that a program enters when it runs, by the
// name of the program. Under NoNewPrivileges SELinux refuses the change of
// domain unless the policy allows it with nnp_transition.
var transitions = map[string]string{
	"chpasswd": "passwd_t",
	"chronyc":  "chronyc_t",
	"dnf":      "rpm_t",
	"docker":   "container_runtime_t",
	"passwd":   "passwd_t",
	"rpm":      "rpm_t",
	"zypper":   "rpm_t",
}

// The domains that run the programs of osapi as root: the root broker and
// the unit of each of its steps run as a service, and a unit of a root call
// runs in the domain of systemd. The agent has its own domain,
// osapi_agent_t, with no transition, so a program that it runs stays in it.
const (
	brokerDomain = "unconfined_service_t"
	unitDomain   = "init_t"
)

// SELinux is the module of osapi for behaviors, the collectors of specs and
// the files of agent, in CIL, which semodule -i
// loads with no compiler on the host. Each rule is in an optional block,
// so a host whose policy has no such type, such as a host with no
// container policy, loads the rest.
func SELinux(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
) (string, error) {
	var b strings.Builder
	b.WriteString(";; The SELinux module of osapi, written by osapi from its behaviors.\n")
	b.WriteString(";; Print it with: osapi agent policy get\n\n")

	rules, err := mountRules(behavior.EtcPaths(behaviors, selinuxPlatforms...))
	if err != nil {
		return "", err
	}
	b.WriteString(";; systemd makes the mount point of each path that a unit of the root\n")
	b.WriteString(";; broker binds into its empty /etc, and mounts on it.\n")
	for _, r := range rules {
		b.WriteString(r)
	}
	b.WriteString("\n;; The programs that change domain under NoNewPrivileges.\n")
	for _, r := range transitionRules(behaviors) {
		b.WriteString(r)
	}
	domain, _, err := selinuxAgent(models(behaviors, specs, agent, selinuxFamilies))
	if err != nil {
		return "", err
	}
	b.WriteString("\n;; The domain of the agent: the kernel refuses each access that the\n")
	b.WriteString(";; domain does not allow, and records it.\n")
	for _, l := range domain {
		b.WriteString(l + "\n")
	}
	units, err := unitPolicy(behaviors, selinuxPlatforms, agent, selinuxUnit)
	if err != nil {
		return "", err
	}
	b.WriteString("\n;; The domain of each unit of a declared call of the root broker: the\n")
	b.WriteString(";; calls of one behavior that run one program share it.\n")
	for _, l := range units {
		b.WriteString(l + "\n")
	}

	return b.String(), nil
}

// AppArmor is the AppArmor profile of the agent for behaviors, in enforce
// mode: the kernel refuses each access that the profile does not allow,
// and records it.
func AppArmor(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
) (string, error) {
	lines, _, err := apparmorAgent(models(behaviors, specs, agent, apparmorFamilies))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# The AppArmor profile of the osapi agent, written by osapi from its\n")
	b.WriteString("# behaviors. Print it with: osapi agent policy get --kind apparmor\n\n")
	b.WriteString("abi <abi/3.0>,\n\ninclude <tunables/global>\n\n")
	// attach_disconnected: the unit gives the agent its own mount
	// namespace, where the path of a file of the host, such as the socket
	// of the broker, is disconnected. AppArmor refuses such a path, unless
	// the profile attaches it to the root.
	b.WriteString("profile " + Profile + " flags=(attach_disconnected) {\n")
	b.WriteString("  include <abstractions/base>\n")
	// On a host such as Ubuntu 26.04, the agent and each program that it
	// runs have the label of the profile stacked on unconfined. base lets
	// the profile signal its own label only. The Go runtime preempts each
	// thread of the agent with SIGURG, and the agent kills the group of a
	// program that it runs.
	b.WriteString("  signal (send) peer=" + Profile + "//&unconfined,\n\n")
	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}
	b.WriteString("}\n")
	units, err := unitPolicy(behaviors, apparmorFamilies, agent, apparmorUnit)
	if err != nil {
		return "", err
	}
	if len(units) > 0 {
		b.WriteString("\n# The profile of each unit of a declared call of the root broker: the\n")
		b.WriteString("# calls of one behavior that run one program share it.\n")
	}
	for _, l := range units {
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}

	return b.String(), nil
}

// Problems are the rules of the model of behaviors, the collectors that
// list gives and agent that the SELinux domain or the AppArmor profile
// cannot have, such as a read that a gohai extension declares under a path
// with no SELinux label. Each names its declaration and its target, so the
// author of an extension finds it before osapi install refuses the policy.
// osapi dsl behavior validate prints them.
func Problems(
	behaviors []*behavior.Behavior,
	list func() ([]collectors.Spec, error),
	agent Agent,
) []behavior.Problem {
	problem := func(msg string) behavior.Problem {
		return behavior.Problem{
			Rule:    behavior.RulePolicy,
			Message: msg,
			Fix:     behavior.Checks.Fix(behavior.RulePolicy),
		}
	}
	specs, err := list()
	if err != nil {
		return []behavior.Problem{problem("list the collectors: " + err.Error())}
	}
	var out []behavior.Problem
	for _, p := range []struct {
		families []behavior.PlatformName
		render   func([]Rule) ([]string, []Rule, error)
	}{
		{selinuxFamilies, selinuxAgent},
		{apparmorFamilies, apparmorAgent},
	} {
		for _, r := range models(behaviors, specs, agent, p.families) {
			if _, _, err := p.render([]Rule{r}); err != nil {
				out = append(out, problem(r.From+": "+err.Error()))
			}
		}
	}

	return append(out, unitProblems(behaviors, agent, problem)...)
}

// mountRules are the rules of the mount points of paths and of each
// directory above one, one for each type and class, sorted.
func mountRules(
	paths []string,
) ([]string, error) {
	var all []string
	for _, p := range paths {
		for ; p != "/etc"; p = path.Dir(p) {
			if !slices.Contains(all, p) {
				all = append(all, p)
			}
		}
	}
	var rules []string
	for _, p := range all {
		l, ok := etcLabels[p]
		if !ok {
			return nil, fmt.Errorf(
				"%s has no SELinux label in securitypolicy: add it to etcLabels",
				p,
			)
		}
		for _, t := range l.types {
			r := fmt.Sprintf(
				"(optional osapi_mount_%s_%s (allow %s %s (%s (%s))))\n",
				t, l.class, unitDomain, t, l.class, perms[l.class],
			)
			if !slices.Contains(rules, r) {
				rules = append(rules, r)
			}
		}
	}
	slices.Sort(rules)

	return rules, nil
}

// transitionRules are the nnp_transition rules of each program that
// behaviors run as root, in a unit of a root call or in a step of the
// broker, that changes domain, sorted.
func transitionRules(
	behaviors []*behavior.Behavior,
) []string {
	var rules []string
	add := func(from string, programs []string) {
		for _, p := range programs {
			to, ok := transitions[path.Base(p)]
			if !ok {
				continue
			}
			r := fmt.Sprintf(
				"(optional osapi_nnp_%s_%s (allow %s %s (process2 (nnp_transition nosuid_transition))))\n",
				from,
				to,
				from,
				to,
			)
			if !slices.Contains(rules, r) {
				rules = append(rules, r)
			}
		}
	}
	for _, b := range behaviors {
		for _, p := range selinuxPlatforms {
			root, _ := b.Programs(p)
			add(unitDomain, root)
			for _, s := range b.StepsOn(p) {
				add(brokerDomain, s.RunsPrograms)
			}
		}
	}
	slices.Sort(rules)

	return rules
}
