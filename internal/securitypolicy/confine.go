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
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
)

// Unit is the transient unit of the declared calls of one behavior that run
// one program, which its own SELinux domain and AppArmor profile confine:
// what the calls declare that they write, and the capabilities and the
// settings of the sandbox that they have.
type Unit struct {
	behavior.Confinement
	// Owner is the behavior that declares the calls.
	Owner string
	// Program is the program of the calls.
	Program string
	// Writes are the path.Match patterns of each file that the calls write.
	Writes []string
	// Caps are the capabilities of the calls, in the bounding set of the
	// unit.
	Caps []string
	// Relaxed are the settings of the sandbox that the behavior or a call
	// turns off.
	Relaxed []behavior.Relax
}

// from is the declaration of u, as a rule of its model names it.
func (u Unit) from() string {
	return "call " + u.Owner + " " + u.Program
}

// Units are the units of the declared calls of behaviors on a host of
// platforms that behavior.Confines, sorted by domain. Two behaviors whose
// calls give one domain, such as the rsync call of acme.backup and the
// backup-rsync call of acme, are an error.
func Units(
	behaviors []*behavior.Behavior,
	platforms []behavior.PlatformName,
) ([]Unit, error) {
	var out []Unit
	for _, b := range behaviors {
		for _, p := range platforms {
			for _, c := range b.RootCallsOn(p) {
				if !b.Confines(c) {
					continue
				}
				conf := behavior.ConfinementOf(b.Name, c.Program)
				i := slices.IndexFunc(out, func(u Unit) bool {
					return u.Domain == conf.Domain || u.Profile == conf.Profile
				})
				if i < 0 {
					out = append(out, Unit{Confinement: conf, Owner: b.Name, Program: c.Program})
					i = len(out) - 1
				}
				u := &out[i]
				if u.Owner != b.Name || u.Program != c.Program {
					return nil, fmt.Errorf("the calls of %s by %s and of %s by %s have the "+
						"domain %s: rename one", u.Program, u.Owner, c.Program, b.Name, u.Domain)
				}
				relaxed := slices.Concat(b.Relaxed, c.Relaxed)
				u.Writes = appendNew(u.Writes, c.WritePaths...)
				for _, cp := range c.Caps {
					// The unit keeps the capabilities of a clock only when it
					// relaxes ProtectClock, as behavior.Unit does.
					if (cp == "CAP_SYS_TIME" || cp == "CAP_WAKE_ALARM") &&
						!slices.Contains(relaxed, behavior.ProtectClock) {
						continue
					}
					u.Caps = appendNew(u.Caps, cp)
				}
				for _, r := range relaxed {
					if !slices.Contains(u.Relaxed, r) {
						u.Relaxed = append(u.Relaxed, r)
					}
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b Unit) int { return cmp.Compare(a.Domain, b.Domain) })

	return out, nil
}

// rootNeeds is what a program does as root in the unit of a call, past its
// programNeeds. The needs of a program that it runs come with it.
var rootNeeds = map[string][]Rule{
	// ip changes and removes a link through netlink.
	"ip": {{Access: Network, Target: "netlink-admin"}},
	// netplan apply has udev read the links again, restarts
	// systemd-networkd and has it read its config again. It renames links
	// and sets their state with ip.
	"netplan": {
		{Access: Run, Target: "ethtool"},
		{Access: Run, Target: "ip"},
		{Access: Run, Target: "systemctl"},
		{Access: Run, Target: "udevadm"},
		{Access: Manage, Target: "systemd"},
	},
	// systemctl as root asks systemd on its private socket, not on the bus.
	"systemctl": {
		{Access: Connect, Target: "/run/systemd/private"},
		{Access: Manage, Target: "systemd"},
	},
	// udevadm of a newer systemd, such as on Ubuntu 26.04, asks udev on its
	// Varlink socket. Its net_setup_link sets a link through an inet
	// datagram socket.
	"udevadm": {
		{Access: Connect, Target: "/run/udev/control"},
		{Access: Connect, Target: "/run/udev/io.systemd.Udev"},
		{Access: Network, Target: "udp"},
	},
}

// relaxWrites are the trees that a setting of the sandbox opens for a write,
// when a behavior or a call relaxes it.
var relaxWrites = map[behavior.Relax][]string{
	behavior.ProtectKernelTunables: {"/proc/sys", "/sys"},
	behavior.PrivateDevices:        {"/dev"},
	behavior.ProtectHome:           {"/home"},
}

// UnitModel is what the unit u does: it reads each file that its sandbox
// shows it, runs its program and what that program needs, writes the files
// that its calls declare, its private /tmp, its streams and the trees that
// a relaxed setting opens, and has the capabilities of its calls and the
// sockets of its sandbox. Each rule is there once, sorted by access and
// target.
func UnitModel(
	u Unit,
	agent Agent,
) []Rule {
	var rules []Rule
	add := func(a Access, target, from string) {
		if target == "" || slices.ContainsFunc(
			rules,
			func(r Rule) bool { return r.Access == a && r.Target == target },
		) {
			return
		}
		rules = append(rules, Rule{Access: a, Target: target, From: from})
	}
	from := u.from()
	add(Read, AnyPath, from+", which reads each file that its unit shows it")
	add(Run, u.Program, from)
	for _, w := range u.Writes {
		add(Write, w, from)
	}
	for _, c := range u.Caps {
		add(Capability, c, from)
	}
	add(Write, "/tmp", "the private /tmp of the unit of "+from)
	add(Write, agent.Streams, "the standard input, output and error of the unit of "+from)
	add(Network, "unix", "the sockets of the unit of "+from)
	add(Network, "netlink", "the sockets of the unit of "+from)
	for _, r := range u.Relaxed {
		for _, t := range relaxWrites[r] {
			add(Write, t, "Relaxes("+string(r)+") of "+from)
		}
	}
	// A need can be the run of another program, such as systemctl for
	// netplan, so the loop reads the rules that it adds too. A read of a
	// program is in the read of each file.
	for i := 0; i < len(rules); i++ {
		r := rules[i]
		if r.Access != Run {
			continue
		}
		for _, n := range slices.Concat(programNeeds[r.Target], rootNeeds[r.Target]) {
			if n.Access == Read {
				continue
			}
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

// programTypes are the SELinux types of the file of program: its entry in
// programLabels, or bin_t.
func programTypes(
	program string,
) []string {
	if t := programLabels[program]; t != nil {
		return t
	}

	return []string{"bin_t"}
}

// selinuxUnit is the domain of the unit u in CIL for rules, and the rules
// that it wrote. systemd starts the program of the unit in the domain, as
// its SELinuxContext= names it, so the type of the program is the entry of
// the domain. The domain has the rules of selinuxRules, with its name in
// place of osapi_agent.
func selinuxUnit(
	u Unit,
	rules []Rule,
) ([]string, []Rule, error) {
	blocks, wrote, err := selinuxRules(rules)
	if err != nil {
		return nil, nil, err
	}
	d := u.Domain
	prefix := strings.TrimSuffix(d, "_t")
	// The domain and daemon attributes give the unit what each service of
	// the policy has, such as the libraries, and systemd the signals to stop
	// it. systemd opens the streams of the unit, so the unit uses its
	// descriptors.
	lines := []string{
		"(type " + d + ")",
		"(roletype system_r " + d + ")",
		fmt.Sprintf("(optional %s_daemon (typeattributeset domain (%s))"+
			" (typeattributeset daemon (%s)))", prefix, d, d),
		fmt.Sprintf("(optional %s_entry (allow init_t %s (process (transition)))"+
			" (allow init_t %s (process2 (nnp_transition nosuid_transition)))"+
			" (allow %s init_t (fd (use))))", prefix, d, d, d),
	}
	for _, t := range programTypes(u.Program) {
		lines = append(lines, fmt.Sprintf("(optional %s_entry_%s"+
			" (allow %s %s (file (entrypoint execute getattr open read map))))", prefix, t, d, t))
	}
	for _, l := range blocks {
		lines = append(lines, strings.ReplaceAll(l, "osapi_agent_", prefix+"_"))
	}

	return lines, wrote, nil
}

// apparmorUnit is the AppArmor profile of the unit u for rules, and the
// rules that it wrote. systemd starts the program of the unit in the
// profile, as its AppArmorProfile= names it.
func apparmorUnit(
	u Unit,
	rules []Rule,
) ([]string, []Rule, error) {
	lines, wrote, err := apparmorRules(rules, true)
	if err != nil {
		return nil, nil, err
	}
	out := make([]string, 0, 6+len(lines))
	out = append(out,
		"profile "+u.Profile+" flags=(attach_disconnected) {",
		"  include <abstractions/base>",
		"  signal (send) peer="+u.Profile+"//&unconfined,",
		"",
	)
	for _, l := range lines {
		out = append(out, "  "+l)
	}

	return append(out, "}"), wrote, nil
}

// unitPolicy is the policy of each unit of behaviors on platforms, in the
// syntax of render, with a blank line between two units.
func unitPolicy(
	behaviors []*behavior.Behavior,
	platforms []behavior.PlatformName,
	agent Agent,
	render func(Unit, []Rule) ([]string, []Rule, error),
) ([]string, error) {
	units, err := Units(behaviors, platforms)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range units {
		lines, _, err := render(u, UnitModel(u, agent))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u.from(), err)
		}
		out = append(append(out, ""), lines...)
	}

	return out, nil
}

// unitProblems are the rules of the model of each unit of behaviors that its
// domain or its profile cannot have, as Problems gives them for the agent.
func unitProblems(
	behaviors []*behavior.Behavior,
	agent Agent,
	problem func(string) behavior.Problem,
) []behavior.Problem {
	var out []behavior.Problem
	for _, p := range []struct {
		platforms []behavior.PlatformName
		render    func(Unit, []Rule) ([]string, []Rule, error)
	}{
		{selinuxPlatforms, selinuxUnit},
		{apparmorFamilies, apparmorUnit},
	} {
		units, err := Units(behaviors, p.platforms)
		if err != nil {
			return append(out, problem(err.Error()))
		}
		for _, u := range units {
			for _, r := range UnitModel(u, agent) {
				if _, _, err := p.render(u, []Rule{r}); err != nil {
					out = append(out, problem(r.From+": "+err.Error()))
				}
			}
		}
	}

	return out
}
