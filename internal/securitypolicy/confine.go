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
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// Kind is what the domain and the profile of a unit let it do.
type Kind int

const (
	// Narrow is a unit that does only what its calls or its step declare.
	Narrow Kind = iota
	// Broad is a unit of a call or a step that is equal to root by design:
	// it is RootEquivalent, writes each file with Writes("*") or
	// Relaxes(ProtectSystem), or runs each program. It does each thing but
	// a read of the secrets of the trust and a write of a file of the trust.
	Broad
	// Trust is the unit of the steps install and uninstall of install: the
	// only unit that writes the files of the trust and loads the policy.
	Trust
)

// String is the name of k, as a comment of the policy has it.
func (k Kind) String() string {
	return [...]string{"narrow", "broad", "trust"}[k]
}

// trustSteps are the steps of install that write the files of the trust:
// the install puts them on the host, and the uninstall removes them.
var trustSteps = map[string]map[string]Kind{
	"install": {"install": Trust, "uninstall": Trust},
}

// trustReaders are the only other steps that read the files of the trust:
// compare of install, a Narrow step that gives the plan the state of each
// one, so the plan, which runs each program, reads none (ADR 0069).
var trustReaders = map[string][]string{
	"install": {"compare"},
}

// Unit is the transient unit of the declared calls of one behavior that run
// one program, or of one privileged step, which its own SELinux domain and
// AppArmor profile confine: what the calls or the step declare that they
// write, run and call, and the capabilities and the settings of the sandbox
// that they have.
type Unit struct {
	behavior.Confinement
	// Owner is the behavior that declares the calls or the step.
	Owner string
	// Program is the program of the calls, or "" for a step.
	Program string
	// Step is the name of the step, or "" for a call.
	Step string
	// Kind is what the unit may do.
	Kind Kind
	// ReadsTrust is a unit of trustReaders, which also reads the secrets of
	// the trust, and writes none of them.
	ReadsTrust bool
	// Writes are the path.Match patterns of each file that the unit writes.
	Writes []string
	// Runs are the programs that a step runs.
	Runs []string
	// Bus are the services of D-Bus that the code of a step calls.
	Bus []string
	// Caps are the capabilities of the calls or of the step, in the bounding
	// set of the unit.
	Caps []string
	// Relaxed are the settings of the sandbox that the behavior, a call or
	// the step turns off.
	Relaxed []behavior.Relax
}

// from is the declaration of u, as a rule of its model names it.
func (u Unit) from() string {
	if u.Step != "" {
		return "step " + u.Owner + " " + u.Step
	}

	return "call " + u.Owner + " " + u.Program
}

// kind is the kind of u, as a comment of its policy names it.
func (u Unit) kind() string {
	if u.ReadsTrust {
		return u.Kind.String() + ", reads the trust"
	}

	return u.Kind.String()
}

// entry is the program that systemd starts in u: the program of the calls,
// or osapi, which runs a step.
func (u Unit) entry() string {
	if u.Step != "" {
		return "osapi"
	}

	return u.Program
}

// kindOf is the kind of a unit that writes writes, runs runs and relaxes
// relaxed: Broad for a unit that is RootEquivalent, that writes or runs
// each, or that relaxes ProtectSystem.
func kindOf(
	rootEq bool,
	writes []string,
	runs []string,
	relaxed []behavior.Relax,
) Kind {
	if rootEq || slices.Contains(writes, AnyPath) || slices.Contains(runs, AnyProgram) ||
		slices.Contains(relaxed, behavior.ProtectSystem) {
		return Broad
	}

	return Narrow
}

// Units are the units of the declared calls and the privileged steps of
// behaviors on a host of platforms, sorted by domain and profile. Each call
// and each step has one. Two behaviors whose calls or steps give one
// domain, such as the rsync call of acme.backup and the backup-rsync call of
// acme, are an error.
func Units(
	behaviors []*behavior.Behavior,
	platforms []behavior.PlatformName,
) ([]Unit, error) {
	var out []Unit
	add := func(n Unit) (*Unit, error) {
		i := slices.IndexFunc(out, func(u Unit) bool {
			return u.Profile == n.Profile || !u.Own && !n.Own && u.Domain == n.Domain
		})
		if i < 0 {
			out = append(out, n)

			return &out[len(out)-1], nil
		}
		u := &out[i]
		if u.Owner != n.Owner || u.Program != n.Program || u.Step != n.Step {
			return nil, fmt.Errorf("the %s and the %s have the domain %s: rename one",
				u.from(), n.from(), u.Domain)
		}
		u.Kind = max(u.Kind, n.Kind)

		return u, nil
	}
	for _, b := range behaviors {
		for _, p := range platforms {
			for _, c := range b.RootCallsOn(p) {
				relaxed := slices.Concat(b.Relaxed, c.Relaxed)
				u, err := add(Unit{
					Confinement: behavior.ConfinementOf(b.Name, c.Program),
					Owner:       b.Name, Program: c.Program,
					Kind: kindOf(c.RootEq, c.WritePaths, nil, relaxed),
				})
				if err != nil {
					return nil, err
				}
				u.merge(c.WritePaths, nil, nil, c.Caps, relaxed)
			}
			for _, s := range b.StepsOn(p) {
				relaxed := slices.Concat(b.Relaxed, s.Relaxed)
				kind := kindOf(s.RootEq, s.WritePaths, s.RunsPrograms, relaxed)
				if k, ok := trustSteps[b.Name][s.Name]; ok {
					kind = k
				}
				u, err := add(Unit{
					Confinement: behavior.StepConfinementOf(b.Name, s.Name),
					Owner:       b.Name, Step: s.Name, Kind: kind,
					ReadsTrust: slices.Contains(trustReaders[b.Name], s.Name),
				})
				if err != nil {
					return nil, err
				}
				u.merge(s.WritePaths, s.RunsPrograms, s.BusNames, s.Caps, relaxed)
			}
		}
	}
	if len(platforms) > 0 {
		out = append(out, migrationUnits()...)
	}
	slices.SortFunc(out, func(a, b Unit) int {
		return cmp.Or(cmp.Compare(a.Domain, b.Domain), cmp.Compare(a.Profile, b.Profile))
	})

	return out, nil
}

// merge adds what a call or a step declares to u, each one time.
func (u *Unit) merge(
	writes []string,
	runs []string,
	bus []string,
	caps []string,
	relaxed []behavior.Relax,
) {
	u.Writes = appendNew(u.Writes, writes...)
	u.Runs = appendNew(u.Runs, runs...)
	u.Bus = appendNew(u.Bus, bus...)
	for _, cp := range caps {
		// The unit keeps the capabilities of a clock only when it relaxes
		// ProtectClock, as behavior.Unit does.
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

// MigrationProgram is the program of the unit of a migration of an
// extension: osapi, which runs the migration.
const MigrationProgram = "osapi"

// migrationCaps are the capabilities of the unit of a migration: a move
// reads and removes a file of another user, and gives the new file its owner.
var migrationCaps = []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER"}

// MigrationConfinement is the SELinux domain and the AppArmor profile of the
// migration name of an extension, which the install runs in a transient unit.
func MigrationConfinement(
	name string,
) behavior.Confinement {
	return behavior.ConfinementOf(name, "migrate")
}

// MigrationCaps are the capabilities of the unit of a migration.
func MigrationCaps() []string {
	return slices.Clone(migrationCaps)
}

// MigrationWrites are the paths that the unit of the migration m writes:
// Writes, and Reads, because a move removes the old file that it reads. The
// domain, the unit and the approval all use them.
func MigrationWrites(
	m *migration.Migration,
) []string {
	return slices.Concat(m.Reads, m.Writes)
}

// migrationUnits are the units of the migrations of the extensions of the
// build, each in a domain of its own that writes only what it declares. A
// migration of osapi runs in the trust domain of the install.
func migrationUnits() []Unit {
	var out []Unit
	for _, m := range migration.All() {
		if m.Module() == migration.Module {
			continue
		}
		out = append(out, Unit{
			Confinement: MigrationConfinement(m.Name),
			Owner:       m.Name,
			Program:     MigrationProgram,
			Kind:        kindOf(false, MigrationWrites(m), nil, nil),
			Writes:      MigrationWrites(m),
			Caps:        MigrationCaps(),
		})
	}

	return out
}

// rootNeeds is what a program does as root in the unit of a call or of a
// step, past its programNeeds. The needs of a program that it runs come
// with it.
var rootNeeds = map[string][]Rule{
	// docker as root asks dockerd on its socket.
	"docker": {{Access: Connect, Target: "/run/docker.sock"}},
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
	// shutdown is systemctl. With a time, it asks logind to shut the host
	// down then.
	"shutdown": {
		{Access: Run, Target: "systemctl"},
		{Access: Bus, Target: "org.freedesktop.login1"},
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
// when a behavior, a call or a step relaxes it.
var relaxWrites = map[behavior.Relax][]string{
	behavior.ProtectKernelTunables: {"/proc/sys", "/sys"},
	behavior.PrivateDevices:        {"/dev"},
	behavior.ProtectHome:           {"/home"},
}

// tempFile is the pattern of the end of the name of the temporary file that
// atomicfile writes beside a path: <path>.osapi-<pid>-<n>-<hex>.
const tempFile = ".osapi-*"

// UnitModel is what the unit u declares: it reads each file that its
// sandbox shows it, runs its program, the programs of its step and what
// each program needs, writes the files that it declares, its private /tmp,
// its streams and the trees that a relaxed setting opens, calls the
// services of D-Bus of its step, and has its capabilities and the sockets
// of its sandbox. Each rule is there once, sorted by access and target. The
// domain and the profile of a Narrow unit let it do only these; those of a
// Broad and of a Trust unit let it do more.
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
	add(Run, u.entry(), from)
	for _, p := range u.Runs {
		add(Run, path.Base(p), from)
		// The exec of osapi runs each program in its own process group.
		add(Process, "setpgid", "the process group of each program of "+from)
	}
	for _, w := range u.Writes {
		add(Write, w, from)
		// A step writes a path through atomicfile, as its filesystem lets it:
		// the temporary file beside the path, then a rename over it. A tree
		// and each path have their temporary files in them.
		if u.Step != "" && w != AnyPath && !strings.HasSuffix(w, "/**") {
			add(Write, w+tempFile, "the temporary file beside "+w+" of "+from)
		}
	}
	for _, c := range u.Caps {
		add(Capability, c, from)
	}
	for _, b := range u.Bus {
		add(Bus, b, from)
		add(Connect, busSocket, from)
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

// ownDomainsOf are the programs that u runs that have their own SELinux
// domain, sorted: each such program of its step, or each one for a unit
// that runs each program.
func ownDomainsOf(
	u Unit,
) []string {
	var out []string
	for _, p := range u.Runs {
		switch {
		case p == AnyProgram:
			out = appendNew(out, behavior.OwnPrograms()...)
		case behavior.OwnDomain(p) != "":
			out = appendNew(out, path.Base(p))
		}
	}
	slices.Sort(out)

	return out
}

// selinuxUnit is the domain of the unit u in CIL for rules, and the rules
// that it wrote. systemd starts the program of the unit in the domain, as
// its SELinuxContext= names it, so the type of the program is the entry of
// the domain. A Narrow domain has the rules of selinuxRules, with its name
// in place of osapi_agent. A Broad domain is in osapi_broad_domain, whose
// rules selinuxTrust writes, and a Trust domain is unconfined. The domain
// of a unit that ReadsTrust also reads the secrets. A program
// that has its own domain changes to it when the unit runs it. A unit of a
// call of such a program gets no domain: systemd runs the program, and the
// policy of the host changes its domain.
func selinuxUnit(
	u Unit,
	rules []Rule,
	_ Agent,
) ([]string, []Rule, error) {
	if u.Own {
		return nil, rules, nil
	}
	var blocks []string
	wrote := rules
	if u.Kind == Narrow {
		var err error
		blocks, wrote, err = selinuxRules(rules)
		if err != nil {
			return nil, nil, err
		}
	}
	d := u.Domain
	prefix := strings.TrimSuffix(d, "_t")
	// The domain and daemon attributes give the unit what each service of
	// the policy has, such as the libraries, and systemd the signals to stop
	// it. systemd opens the streams of the unit, so the unit uses its
	// descriptors.
	lines := []string{
		";; " + u.from() + ": " + u.kind(),
		"(type " + d + ")",
		"(roletype system_r " + d + ")",
		fmt.Sprintf("(optional %s_daemon (typeattributeset domain (%s))"+
			" (typeattributeset daemon (%s)))", prefix, d, d),
		fmt.Sprintf("(optional %s_entry (allow init_t %s (process (transition)))"+
			" (allow init_t %s (process2 (nnp_transition nosuid_transition)))"+
			" (allow %s init_t (fd (use))))", prefix, d, d, d),
	}
	for _, t := range programTypes(u.entry()) {
		lines = append(lines, fmt.Sprintf("(optional %s_entry_%s"+
			" (allow %s %s (file (entrypoint execute getattr open read map))))", prefix, t, d, t))
	}
	switch u.Kind {
	case Broad:
		lines = append(lines, "(typeattributeset osapi_broad_domain ("+d+"))")
	case Trust:
		lines = append(lines, fmt.Sprintf(
			"(optional %s_unconfined (typeattributeset unconfined_domain_type (%s)))", prefix, d))
	}
	if u.ReadsTrust {
		for _, c := range fileClasses {
			// A read of a secret runs none of them.
			perms := strings.TrimSuffix(readPerms[c], " execute execute_no_trans")
			lines = append(lines,
				fmt.Sprintf("(allow %s osapi_secret_file (%s (%s)))", d, c, perms))
		}
	}
	if u.Kind != Trust {
		for _, p := range ownDomainsOf(u) {
			to := behavior.OwnDomain(p)
			for _, t := range programTypes(p) {
				lines = append(lines, fmt.Sprintf("(optional %s_own_%s_%s"+
					" (typetransition %s %s process %s)"+
					" (allow %s %s (file (getattr open read execute map)))"+
					" (allow %s %s (process (transition)))"+
					" (allow %s %s (process2 (nnp_transition nosuid_transition)))"+
					" (allow %s %s (fd (use)))"+
					" (allow %s %s (fifo_file (getattr read write append ioctl lock)))"+
					" (allow %s %s (process (sigchld))))",
					prefix, to, t, d, t, to, d, t, d, to, d, to, to, d, to, d, to, d))
			}
		}
	}
	for _, l := range blocks {
		lines = append(lines, strings.ReplaceAll(l, "osapi_agent_", prefix+"_"))
	}

	return lines, wrote, nil
}

// apparmorUnit is the AppArmor profile of the unit u for rules, and the
// rules that it wrote. systemd starts the program of the unit in the
// profile, as its AppArmorProfile= names it. A Narrow profile has the rules
// of apparmorRules, and a Broad profile lets each thing but what trust
// denies: it writes the trees that the sandbox of its unit opens, or each
// path. Each profile but the profile of a Trust unit denies the files of
// the trust, the profile of a unit that ReadsTrust denies only their write,
// and a Trust profile is unconfined.
func apparmorUnit(
	u Unit,
	rules []Rule,
	trust Agent,
) ([]string, []Rule, error) {
	if u.Kind == Trust {
		return []string{
			"# " + u.from() + ": trust",
			"profile " + u.Profile + " flags=(unconfined) {",
			"}",
		}, rules, nil
	}
	var lines []string
	wrote := rules
	switch u.Kind {
	case Narrow:
		var err error
		lines, wrote, err = apparmorRules(rules, true)
		if err != nil {
			return nil, nil, err
		}
	case Broad:
		lines = apparmorBroad(u, rules)
	}
	out := make([]string, 0, 8+len(lines))
	out = append(out,
		"# "+u.from()+": "+u.kind(),
		"profile "+u.Profile+" flags=(attach_disconnected) {",
		"  include <abstractions/base>",
		"  signal (send) peer="+u.Profile+"//&unconfined,",
		"",
	)
	for _, l := range append(lines, apparmorDeny(trust, u.ReadsTrust)...) {
		out = append(out, "  "+l)
	}

	return append(out, "}"), wrote, nil
}

// apparmorBroad are the rules of the profile of a Broad unit u: each
// capability, socket, signal and service of D-Bus, a read and a run of each
// file, a read of each process, a connect to each socket in /run, and a
// write of each tree that the sandbox of the unit opens. The sandbox opens
// each path when the unit writes each file or relaxes ProtectSystem.
func apparmorBroad(
	u Unit,
	rules []Rule,
) []string {
	lines := []string{
		"capability,", "dbus,", "network,", "ptrace (read),", "signal,", "unix,",
		"/{,**} mrlkix,",
	}
	if slices.Contains(u.Writes, AnyPath) || slices.Contains(u.Relaxed, behavior.ProtectSystem) {
		return append(lines, "/{,**} w,")
	}
	// A declared write, and the temporary file beside it, opens its
	// directory, as behavior.Unit does. The other writes of the model, such
	// as the private /tmp, are trees. A connect to a socket is a write of its
	// path to AppArmor, and the sandbox does not refuse one, so the profile
	// writes the sockets of the host in /run, such as the private socket of
	// systemd. The sandbox keeps /run read-only but for the trees that it
	// opens.
	dirs := []string{"/run/** w,"}
	for _, r := range rules {
		switch {
		case r.Access != Write:
		case slices.Contains(u.Writes, strings.TrimSuffix(r.Target, tempFile)):
			dirs = appendNew(dirs, tree(behavior.WriteDir(r.Target))+" w,")
		default:
			dirs = appendNew(dirs, tree(r.Target)+" w,")
		}
	}
	slices.Sort(dirs)

	return append(lines, dirs...)
}

// apparmorDeny are the rules that deny the files of the trust of agent: no
// read or write of a secret, or no write of it when read, no write of a
// config, and no change of the policy of AppArmor in the kernel.
func apparmorDeny(
	agent Agent,
	read bool,
) []string {
	secret := " rwlk,"
	if read {
		secret = " wl,"
	}
	var lines []string
	for _, p := range slices.Concat([]string{agent.Keys}, agent.Secrets) {
		if p != "" {
			lines = append(lines, "deny "+tree(p)+secret)
		}
	}
	for _, p := range agent.Configs {
		lines = append(lines, "deny "+tree(p)+" wl,")
	}

	return append(lines, "deny /sys/kernel/security/{,**} w,")
}

// unitPolicy is the policy of each unit of behaviors on platforms, in the
// syntax of render, with a blank line between two units.
func unitPolicy(
	behaviors []*behavior.Behavior,
	platforms []behavior.PlatformName,
	agent Agent,
	render func(Unit, []Rule, Agent) ([]string, []Rule, error),
) ([]string, error) {
	units, err := Units(behaviors, platforms)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range units {
		lines, _, err := render(u, UnitModel(u, agent), agent)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u.from(), err)
		}
		if len(lines) > 0 {
			out = append(append(out, ""), lines...)
		}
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
		render    func(Unit, []Rule, Agent) ([]string, []Rule, error)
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
				if _, _, err := p.render(u, []Rule{r}, agent); err != nil {
					out = append(out, problem(r.From+": "+err.Error()))
				}
			}
		}
	}

	return out
}

// Unconfined are the problems of the rule policy of the calls and the steps
// of behaviors that a policy does not confine, each one time: module, the
// SELinux module, has no type of the domain of each call and step of the
// SELinux platforms, but of a call of a program with its own domain, and
// profiles, the file of the AppArmor profiles, has no profile of each one of
// Debian. Each names its behavior.
func Unconfined(
	behaviors []*behavior.Behavior,
	module string,
	profiles string,
) []behavior.Problem {
	var out []string
	check := func(platforms []behavior.PlatformName, missing func(behavior.Confinement) string) {
		for _, b := range behaviors {
			for _, p := range platforms {
				for _, c := range b.RootCallsOn(p) {
					if m := missing(behavior.ConfinementOf(b.Name, c.Program)); m != "" {
						out = appendNew(out, "call "+b.Name+" "+c.Program+" has no "+m)
					}
				}
				for _, s := range b.StepsOn(p) {
					if m := missing(behavior.StepConfinementOf(b.Name, s.Name)); m != "" {
						out = appendNew(out, "step "+b.Name+" "+s.Name+" has no "+m)
					}
				}
			}
		}
	}
	check(selinuxPlatforms, func(c behavior.Confinement) string {
		if c.Own || strings.Contains(module, "(type "+c.Domain+")\n") {
			return ""
		}

		return "SELinux domain " + c.Domain
	})
	check(apparmorFamilies, func(c behavior.Confinement) string {
		if strings.Contains(profiles, "profile "+c.Profile+" flags=(") {
			return ""
		}

		return "AppArmor profile " + c.Profile
	})
	problems := make([]behavior.Problem, 0, len(out))
	for _, m := range out {
		problems = append(problems, behavior.Problem{
			Rule:    behavior.RulePolicy,
			Message: m + ": the policy confines each call and each step",
			Fix:     behavior.Checks.Fix(behavior.RulePolicy),
		})
	}

	return problems
}
