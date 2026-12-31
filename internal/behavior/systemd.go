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

package behavior

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Relax is a setting of the sandbox of the transient unit that a behavior
// turns off for each of its calls and steps. The privileges page names the
// cost of each.
type Relax string

// The sandbox settings that a drop-in can turn off.
const (
	// ProtectKernelTunables lets root write /proc/sys and /sys, as sysctl
	// does.
	ProtectKernelTunables Relax = "ProtectKernelTunables"
	// ProtectHome lets root read and write the home of each user. The osapi
	// user then also reads each file there that other users can read.
	ProtectHome Relax = "ProtectHome"
	// ProtectKernelModules lets root load and remove a kernel module.
	ProtectKernelModules Relax = "ProtectKernelModules"
	// ProtectClock lets root set the clock of the host: the unit keeps
	// CAP_SYS_TIME and CAP_WAKE_ALARM, and has no filter of the calls that
	// set a clock.
	ProtectClock Relax = "ProtectClock"
	// PrivateDevices lets root read and write each device node.
	PrivateDevices Relax = "PrivateDevices"
	// ProtectSystem lets root write each file of the host, as a package
	// manager does. It is for a RootEquivalent behavior only.
	ProtectSystem Relax = "ProtectSystem"
	// NoNewPrivileges lets a program of the unit change its SELinux domain
	// when it runs, as the docker command does to reach the socket of the
	// daemon on Fedora and openSUSE. It is for a RootEquivalent behavior
	// only.
	NoNewPrivileges Relax = "NoNewPrivileges"
)

// relaxes are the settings that Relaxes takes.
var relaxes = []Relax{
	ProtectKernelTunables, ProtectHome, ProtectKernelModules, ProtectClock, PrivateDevices,
	ProtectSystem, NoNewPrivileges,
}

// rootGroups are the groups whose members can get root, or each secret of
// the host, without the broker. Groups refuses them: the agent is in none.
// incus and incus-admin reach the daemon of Incus, and microk8s that of
// MicroK8s, which each run a container as root, as lxd does.
var rootGroups = []string{
	"docker", "disk", "shadow", "root", "lxd", "libvirt", "sudo", "wheel", "admin",
	"incus", "incus-admin", "microk8s",
}

// RootGroups are the groups that give root, which the agent is in none
// of. It is a copy.
func RootGroups() []string {
	return slices.Clone(rootGroups)
}

// RootGroup reports whether the group gives root to its members.
func RootGroup(
	group string,
) bool {
	return slices.Contains(rootGroups, group)
}

// capRE is the form of a capability name, such as CAP_KILL.
var capRE = pattern.New(`^CAP_[A-Z_]+$`)

// groupRE is the form of a group name that the drop-in can hold.
var groupRE = pattern.New(`^[a-z_][a-z0-9_-]{0,31}$`)

// Relaxes declares the settings of the agent's sandbox that the behavior's
// drop-in turns off, such as ProtectKernelTunables for sysctl.
func Relaxes(
	settings ...Relax,
) Option {
	return optionFunc(func(b *Behavior) { b.Relaxed = append(b.Relaxed, settings...) })
}

// Groups declares the groups that the agent joins for the behavior, such as
// systemd-journal to read the logs. The install adds them to the agent's
// unit as SupplementaryGroups when the behavior is enabled. A group is a
// grant that the broker does not see, so a group that gives root is
// refused.
func Groups(
	names ...string,
) Option {
	return optionFunc(func(b *Behavior) { b.GroupNames = append(b.GroupNames, names...) })
}

// IsRootEquivalent reports whether a call or a step that b declares or is
// granted is RootEquivalent, such as the password step of user that
// password names with UsesSteps.
func (b *Behavior) IsRootEquivalent() bool {
	for _, c := range b.EachRootCall() {
		if c.RootEq {
			return true
		}
	}
	for _, s := range b.Steps {
		if s.RootEq {
			return true
		}
	}
	for _, r := range b.requiredClosure() {
		for _, c := range r.EachRootCall() {
			if c.RootEq && b.usesCall(r.Name, c.Name) {
				return true
			}
		}
		for _, st := range r.Steps {
			if st.RootEq && (st.ReadOnly || b.uses(r.Name, st.Name)) {
				return true
			}
		}
	}

	return false
}

// requiredClosure are the behaviors that b requires, and those that they
// require, by name.
func (b *Behavior) requiredClosure() map[string]*Behavior {
	required := map[string]*Behavior{}
	var walk func(r *Behavior)
	walk = func(r *Behavior) {
		for _, q := range r.Requires {
			if q != nil && required[q.Name] == nil {
				required[q.Name] = q
				walk(q)
			}
		}
	}
	walk(b)

	return required
}

// WriteDir is the directory that the transient unit opens for pattern: the
// part of it before the first glob character, to its last /. "*" is the
// root.
func WriteDir(
	pattern string,
) string {
	if i := strings.IndexAny(pattern, `*?[\`); i >= 0 {
		pattern = pattern[:i]
		if j := strings.LastIndexByte(pattern, '/'); j >= 0 {
			pattern = pattern[:j]
		}
	} else {
		pattern = path.Dir(pattern)
	}
	if pattern == "" {
		return "/"
	}

	return pattern
}

// MatchWrite reports whether the write pattern of a step holds the clean
// path p: "*" is each path, a pattern that ends in /** is each directory
// that its part before /** matches and each path below one, and another
// pattern is a path.Match pattern.
func MatchWrite(
	pattern string,
	p string,
) bool {
	if pattern == "*" {
		return true
	}
	if dir, ok := strings.CutSuffix(pattern, "/**"); ok {
		for q := p; ; q = path.Dir(q) {
			//nolint:errcheck // a bad pattern matches nothing
			if ok, _ := path.Match(dir, q); ok {
				return true
			}
			if q == "/" || q == "." {
				return false
			}
		}
	}
	//nolint:errcheck // a bad pattern matches nothing
	ok, _ := path.Match(pattern, p)

	return ok
}

// Unit are the properties of the transient unit that the broker starts
// for one call or step of b, which writes writes and needs caps: the host
// read-only but for the directories of writes, the capabilities of caps
// only, no new privileges, no change of a clock, and the sandbox settings
// that b relaxes off.
func (b *Behavior) Unit(
	writes []string,
	caps []string,
	relaxed ...Relax,
) []string {
	all := append(slices.Clone(b.Relaxed), relaxed...)
	on := func(r Relax) string {
		if slices.Contains(all, r) {
			return string(r) + "=no"
		}

		return string(r) + "=yes"
	}
	system := "ProtectSystem=strict"
	if slices.Contains(all, ProtectSystem) {
		system = "ProtectSystem=no"
	}
	var dirs []string
	for _, p := range writes {
		if d := WriteDir(p); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	slices.Sort(dirs)
	lines := make([]string, 0, 1+len(dirs)+12)
	lines = append(lines, system)
	for _, d := range dirs {
		lines = append(lines, "ReadWritePaths=-"+d)
	}
	sorted := slices.Clone(caps)
	clock := !slices.Contains(all, ProtectClock)
	if clock {
		sorted = slices.DeleteFunc(sorted, func(c string) bool {
			return c == "CAP_SYS_TIME" || c == "CAP_WAKE_ALARM"
		})
	}
	slices.Sort(sorted)
	lines = append(lines,
		"CapabilityBoundingSet="+strings.Join(slices.Compact(sorted), " "),
		on(NoNewPrivileges),
		"PrivateTmp=yes",
		// The home of root is not open under ProtectHome, so a program such
		// as docker that reads a config in its home reads the private /tmp.
		"Environment=HOME=/tmp",
		on(ProtectHome),
		on(PrivateDevices),
		on(ProtectKernelTunables),
		on(ProtectKernelModules),
		"ProtectControlGroups=yes",
		"RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
	)
	// These are ProtectClock=yes in a form that systemd 239 of RHEL 8 takes:
	// ProtectClock= needs 245. A call that sets a clock fails with EPERM, as
	// under ProtectClock, and is not killed.
	if clock {
		lines = append(lines, "SystemCallFilter=~@clock", "SystemCallErrorNumber=EPERM")
	}

	return lines
}

// CallUnit are the properties of the transient unit of the call c of b: the
// Unit of its writes, its capabilities and the settings that it relaxes.
// The unit runs as root, or as the User of c. A unit of another user cannot relax
// NoNewPrivileges: systemd sets it for such a unit when the unit has a
// sandbox setting, such as ProtectSystem. Thus a call that is not
// RootEquivalent runs as uid 0 or as its user, and the unit holds back the
// secrets of the host from it with an allowlist: /etc is an empty
// read-only tmpfs, and the unit binds into it only the files that each
// program reads (etcBase), the config of its program (programEtc), and the
// paths that c declares with Reads and Writes. A secret in /etc, such as the
// hashes of the passwords, a TLS key or a WireGuard key, is thus not there
// unless c declares it. The unit also hides hiddenPaths, the secrets outside
// /etc, except one that c declares.
//
// unmountable reports a path that systemd cannot hide on the host: SELinux
// refuses a mount over a file of some types, and the unit would fail. The
// unit leaves such a path open. Nil is no such path. Each call runs in its
// SELinux domain and its AppArmor profile, ConfinementOf. A call that is
// RootEquivalent gets no allowlist of /etc and hides no path: no shape of
// its arguments makes it safe, and its domain holds it from the files of
// the trust of osapi.
func (b *Behavior) CallUnit(
	c *RootCall,
	unmountable func(path string) bool,
) []string {
	lines := b.Unit(c.WritePaths, c.Caps, c.Relaxed...)
	if c.User != "" {
		lines = append(lines, "User="+c.User)
	}
	if !c.RootEq {
		if _, _, open := EtcBinds(c); !open {
			lines = append(lines, etcAllowlist(c)...)
		}
		var hidden []string
		for _, p := range hiddenPaths {
			if !declares(p, c.WritePaths, c.ReadPaths) &&
				(unmountable == nil || !unmountable(p)) {
				hidden = append(hidden, "-"+p)
			}
		}
		if len(hidden) > 0 {
			lines = append(lines, "InaccessiblePaths="+strings.Join(hidden, " "))
		}
	}

	return append(lines, ConfinementOf(b.Name, c.Program).Unit()...)
}

// StepUnit are the properties of the transient unit of the step s of b: the
// Unit of its writes, its capabilities and the settings that it relaxes, in
// its SELinux domain and its AppArmor profile, StepConfinementOf.
func (b *Behavior) StepUnit(
	s *PrivilegedStep,
) []string {
	return append(b.Unit(s.WritePaths, s.Caps, s.Relaxed...),
		StepConfinementOf(b.Name, s.Name).Unit()...)
}

// etcAllowlist are the properties that make /etc an empty read-only tmpfs
// with only the paths of EtcBinds of c bound into it. A path that the host
// does not have is no error.
func etcAllowlist(
	c *RootCall,
) []string {
	ro, rw, _ := EtcBinds(c)
	lines := []string{
		"TemporaryFileSystem=/etc:ro",
		"BindReadOnlyPaths=" + strings.Join(optional(ro), " "),
	}
	if len(rw) > 0 {
		lines = append(lines, "BindPaths="+strings.Join(optional(rw), " "))
	}

	return lines
}

// optional are the paths ps, each with the prefix "-", which tells systemd
// to skip a path that the host does not have.
func optional(
	ps []string,
) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, "-"+p)
	}

	return out
}

// hiddenPaths are the secrets of the host outside /etc that a call that is
// not RootEquivalent cannot open: the home of root.
var hiddenPaths = []string{"/root"}

// declares is whether a path in lists is p, is under p, is a pattern that
// p matches, or is *, each path.
func declares(
	p string,
	lists ...[]string,
) bool {
	for _, list := range lists {
		for _, d := range list {
			//nolint:errcheck // a pattern that does not parse declares nothing: the path stays hidden
			if ok, _ := path.Match(d, p); ok || d == "*" || d == p ||
				strings.HasPrefix(d, p+"/") {
				return true
			}
		}
	}

	return false
}

// systemdProblems are the problems of the groups, the sandbox settings and
// the capabilities of b, under RuleRoot.
func systemdProblems(
	b *Behavior,
) []string {
	var out []string
	rootEq := b.IsRootEquivalent()
	for _, g := range b.GroupNames {
		switch {
		case !groupRE.MatchString(g):
			out = append(out, fmt.Sprintf("the group %q is not a group name", g))
		case RootGroup(g):
			out = append(out, fmt.Sprintf("the group %s gives root without the broker; "+
				"read through a read step instead", g))
		}
	}
	for _, r := range b.Relaxed {
		if !slices.Contains(relaxes, r) {
			out = append(out, fmt.Sprintf("Relaxes(%q) is not a setting that a transient "+
				"unit turns off; use one of %v", string(r), relaxes))
		}
	}
	if slices.Contains(b.Relaxed, ProtectSystem) && !rootEq {
		out = append(out, "Relaxes(ProtectSystem) lets root write each file, so the "+
			"behavior must have a RootEquivalent call or step")
	}
	if slices.Contains(b.Relaxed, NoNewPrivileges) && !rootEq {
		out = append(out, "Relaxes(NoNewPrivileges) lets a program gain privileges, so "+
			"the behavior must have a RootEquivalent call or step")
	}
	for _, s := range b.Steps {
		for _, r := range s.Relaxed {
			switch {
			case !slices.Contains(relaxes, r):
				out = append(out, fmt.Sprintf("the step %s relaxes %q, which is not a "+
					"setting that a transient unit turns off; use one of %v", s.Name,
					string(r), relaxes))
			case (r == ProtectSystem || r == NoNewPrivileges) && !s.RootEq:
				out = append(out, fmt.Sprintf("the step %s relaxes %s, which only a "+
					"RootEquivalent step may relax", s.Name, string(r)))
			}
		}
		for _, c := range s.Caps {
			if !capRE.MatchString(c) {
				out = append(out, fmt.Sprintf("the step %s needs %q, which is not a "+
					"capability name such as CAP_KILL", s.Name, c))
			}
		}
	}
	for _, sc := range b.EachRootCall() {
		for _, c := range sc.Caps {
			if !capRE.MatchString(c) {
				out = append(out, fmt.Sprintf("the call %s needs %q, which is not a "+
					"capability name such as CAP_KILL", sc.Program, c))
			}
		}
	}

	out = append(out, nameProblems(b)...)

	return append(out, usesProblems(b)...)
}

// ReachesRoot reports whether a write of b can reach root: b has a declared
// call or a privileged step, or a behavior that it uses has one.
func (b *Behavior) ReachesRoot() bool {
	return reachesRoot(b, map[*Behavior]bool{})
}

// reachesRoot is ReachesRoot, with the behaviors that it saw.
func reachesRoot(
	b *Behavior,
	seen map[*Behavior]bool,
) bool {
	// A nil behavior is a problem of the rule requires, not of this one.
	if b == nil || seen[b] {
		return false
	}
	seen[b] = true
	if len(b.EachRootCall()) > 0 || len(b.Steps) > 0 {
		return true
	}
	for _, r := range b.Requires {
		if reachesRoot(r, seen) {
			return true
		}
	}

	return false
}

// adminProblems are the writes of b that reach root and are not admin
// only, and that give no reason, under RuleRoot.
func adminProblems(
	b *Behavior,
) []Problem {
	var out []Problem
	// An internal behavior has no permission: the behaviors that use it
	// carry the mark.
	root := b.ReachesRoot() && !b.Internal
	for _, m := range b.Methods {
		msg := ""
		switch {
		case m.Admin && m.NotAdmin != "":
			msg = "a method is .AdminOnly() or .NotAdminOnly(reason), not both"
		case m.NotAdmin != "" && (!root || m.Verb != types.VerbWrite):
			msg = ".NotAdminOnly is for a write that reaches root"
		case root && m.Verb == types.VerbWrite && !m.AdminRole() && m.NotAdmin == "":
			msg = "a write of a behavior that reaches root, through a declared call or a " +
				"privileged step of its own or of a behavior that it uses, is .AdminOnly(), " +
				"or .NotAdminOnly(\"<reason>\") when a person decided that the built-in " +
				"roles keep it"
		}
		if msg != "" {
			out = append(out, Problem{
				Behavior: b.Name, Method: m.Name, Rule: RuleRoot,
				Message: msg,
			})
		}
	}

	return out
}

// GrantedStep is a privileged step that enabling a behavior grants, and
// the behavior that owns it.
type GrantedStep struct {
	Owner string
	From  *Behavior
	Step  *PrivilegedStep
}

// GrantedCall is a declared call that enabling a behavior grants, and the
// behavior that owns it.
type GrantedCall struct {
	Owner string
	From  *Behavior
	Call  *RootCall
}

// Use names write steps and calls of a behavior that a behavior requires,
// which the provider of the behavior that requires it runs.
type Use struct {
	// Owner is the name of the behavior that declares the steps and calls.
	Owner string
	// Steps are the names of the write steps, set with UsesSteps.
	Steps []string
	// Calls are the names of the declared calls, set with UsesCalls.
	Calls []string
}

// UsesSteps declares the write steps of a required behavior that the
// provider of this behavior runs, such as the password step of user that
// password runs. Enabling this behavior grants its own steps, the read
// steps of each behavior that it requires, and only these write steps of
// them.
func UsesSteps(
	b *Behavior,
	steps ...string,
) Option {
	use := Use{Owner: b.Name, Steps: steps}

	return optionFunc(func(r *Behavior) { r.Uses = append(r.Uses, use) })
}

// UsesCalls declares the declared calls of a required behavior that the
// provider of this behavior runs, by the names that Named gives them, such
// as netplan generate and apply that dns runs. Enabling this behavior
// grants its own calls and only these calls of the behaviors it requires.
func UsesCalls(
	b *Behavior,
	calls ...string,
) Option {
	use := Use{Owner: b.Name, Calls: calls}

	return optionFunc(func(r *Behavior) { r.Uses = append(r.Uses, use) })
}

// uses reports whether b declares that it uses the step of the behavior
// owner with UsesSteps.
func (b *Behavior) uses(
	owner string,
	step string,
) bool {
	for _, u := range b.Uses {
		if u.Owner == owner && slices.Contains(u.Steps, step) {
			return true
		}
	}

	return false
}

// usesCall reports whether b declares that it uses the call named name of
// the behavior owner with UsesCalls.
func (b *Behavior) usesCall(
	owner string,
	name string,
) bool {
	for _, u := range b.Uses {
		if u.Owner == owner && name != "" && slices.Contains(u.Calls, name) {
			return true
		}
	}

	return false
}

// usesProblems are the steps that b names with UsesSteps, which are not a
// write step of a behavior that b requires, the calls that it names with
// UsesCalls, which are not a named call of one, and the names that two
// calls of b share.
func usesProblems(
	b *Behavior,
) []string {
	var out []string
	required := b.requiredClosure()
	for _, u := range b.Uses {
		owner := required[u.Owner]
		if owner == nil {
			out = append(out, fmt.Sprintf("%s names %s, which this behavior does "+
				"not require", u.option(), u.Owner))

			continue
		}
		for _, name := range u.Calls {
			i := slices.IndexFunc(owner.EachRootCall(), func(c *RootCall) bool {
				return c.Name == name
			})
			if i < 0 {
				out = append(out, fmt.Sprintf("UsesCalls names %s %s, which is not a "+
					"call that %s names with Named", u.Owner, name, u.Owner))
			}
		}
		for _, name := range u.Steps {
			i := slices.IndexFunc(owner.Steps, func(s *PrivilegedStep) bool {
				return s.Name == name && !s.ReadOnly
			})
			if i < 0 {
				out = append(out, fmt.Sprintf("UsesSteps names %s %s, which is not a "+
					"write step of %s", u.Owner, name, u.Owner))
			}
		}
	}

	return out
}

// option is the option that declared u.
func (u Use) option() string {
	if len(u.Calls) > 0 {
		return "UsesCalls"
	}

	return "UsesSteps"
}

// nameProblems are the names that two declared calls of b share.
func nameProblems(
	b *Behavior,
) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range b.EachRootCall() {
		if c.Name == "" {
			continue
		}
		if seen[c.Name] {
			out = append(out, fmt.Sprintf("two calls are named %s; give each call "+
				"its own name", c.Name))
		}
		seen[c.Name] = true
	}

	return out
}

// requesterKey is the key of the requester in a context.
type requesterKey struct{}

// WithRequester is ctx with the name of the behavior whose method runs, the
// requester of each call and step that runs as root in it. A context that
// has a requester keeps it: a method that runs inside another method runs
// for the outer behavior.
func WithRequester(
	ctx context.Context,
	name string,
) context.Context {
	if RequesterOf(ctx) != "" {
		return ctx
	}

	return context.WithValue(ctx, requesterKey{}, name)
}

// RequesterOf is the name of the behavior whose method runs in ctx, or ""
// when none runs.
func RequesterOf(
	ctx context.Context,
) string {
	name, _ := ctx.Value(requesterKey{}).(string)

	return name
}

// GrantedSteps are the steps that b runs on platform: its own, then each
// read step of a behavior that it uses, and each write step of one that b
// names with UsesSteps. A step of b replaces a step of the same name of a
// behavior that it uses, as a behavior that writes through managedfile
// with its own write and remove steps does.
func (b *Behavior) GrantedSteps(
	platform PlatformName,
) []GrantedStep {
	var out []GrantedStep
	seen := map[string]bool{}
	walked := map[*Behavior]bool{}
	var walk func(r *Behavior, replaced []string)
	walk = func(r *Behavior, replaced []string) {
		if r == nil || walked[r] {
			return
		}
		walked[r] = true
		var own []string
		for _, s := range r.StepsOn(platform) {
			own = append(own, s.Name)
			key := r.Name + " " + s.Name
			if slices.Contains(replaced, s.Name) || seen[key] ||
				(r != b && !s.ReadOnly && !b.uses(r.Name, s.Name)) {
				continue
			}
			seen[key] = true
			out = append(out, GrantedStep{Owner: r.Name, From: r, Step: s})
		}
		for _, q := range r.Requires {
			walk(q, own)
		}
	}
	walk(b, nil)

	return out
}

// GrantedCalls are the declared calls of b on platform, then each call of
// a behavior that it uses, which b names with UsesCalls.
func (b *Behavior) GrantedCalls(
	platform PlatformName,
) []GrantedCall {
	var out []GrantedCall
	seen := map[*Behavior]bool{}
	var walk func(r *Behavior)
	walk = func(r *Behavior) {
		if r == nil || seen[r] {
			return
		}
		seen[r] = true
		for _, c := range r.RootCallsOn(platform) {
			if r != b && !b.usesCall(r.Name, c.Name) {
				continue
			}
			out = append(out, GrantedCall{Owner: r.Name, From: r, Call: c})
		}
		for _, q := range r.Requires {
			walk(q)
		}
	}
	walk(b)

	return out
}

// GrantedGroups are the groups of b and of each behavior that it uses,
// which the install adds to the agent's unit when b is enabled.
func (b *Behavior) GrantedGroups() []string {
	var groups []string
	seen := map[*Behavior]bool{}
	var walk func(r *Behavior)
	walk = func(r *Behavior) {
		if r == nil || seen[r] {
			return
		}
		seen[r] = true
		for _, g := range r.GroupNames {
			if !slices.Contains(groups, g) {
				groups = append(groups, g)
			}
		}
		for _, q := range r.Requires {
			walk(q)
		}
	}
	walk(b)

	return groups
}

// Granted are the names of the behaviors that enabling names grants: each
// of names, and each behavior that one of them uses.
func Granted(
	names []string,
) map[string]bool {
	out := map[string]bool{}
	var walk func(r *Behavior)
	walk = func(r *Behavior) {
		if r == nil || out[r.Name] {
			return
		}
		out[r.Name] = true
		for _, q := range r.Requires {
			walk(q)
		}
	}
	for _, n := range names {
		walk(Lookup(n))
	}

	return out
}

// GroupsOf are the groups of each behavior that enabling names grants,
// sorted: the groups that the agent joins.
func GroupsOf(
	names []string,
) []string {
	var out []string
	for n := range Granted(names) {
		if b := Lookup(n); b != nil {
			out = append(out, b.GroupNames...)
		}
	}
	slices.Sort(out)

	return slices.Compact(out)
}
