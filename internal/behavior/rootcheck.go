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
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/osapi-io/osapi/internal/rootpath"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// AgentUser is the user that the agent runs as, the only peer that the root
// broker answers.
const AgentUser = "osapi"

// classChars are the characters that a class may hold: each printable
// character of ASCII but the space and $. systemd expands $ in the command
// line of a unit. The probes refuse a class that matches a separator such
// as ; or |.
const classChars = "!\"#%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`" +
	"abcdefghijklmnopqrstuvwxyz{|}~"

// denied are the programs that no argument shape makes safe: shells,
// interpreters, editors and pagers, container runtimes, package managers,
// file tools, user and group tools, and programs that start a different
// program. A call of one is a privileged step or is RootEquivalent.
var denied = []string{
	"sh", "bash", "dash", "zsh", "ksh", "csh", "tcsh", "fish",
	"python", "python3", "perl", "ruby", "node", "lua", "php", "awk", "gawk",
	"vi", "vim", "nano", "ed", "emacs", "less", "more", "man",
	"docker", "podman", "nerdctl", "ctr", "crictl",
	"apt", "apt-get", "dpkg", "dnf", "yum", "rpm", "zypper", "pip",
	"chown", "chmod", "cp", "mv", "tee", "install", "dd", "ln", "rm",
	"useradd", "usermod", "userdel", "groupadd", "groupmod", "groupdel",
	"gpasswd", "chpasswd", "passwd", "chsh", "visudo",
	"env", "xargs", "find", "nohup", "nice", "timeout", "sudo", "su", "setsid",
	"strace", "gdb",
}

// Denied reports whether program is on the denylist of root calls.
func Denied(
	program string,
) bool {
	return slices.Contains(denied, program)
}

// PrivilegedArgs are the arguments of osapi that run the step of the
// behavior as root, in the transient unit that the broker starts.
func PrivilegedArgs(
	behaviorName string,
	step string,
) []string {
	return []string{"agent", "privileged", "run", behaviorName, step}
}

// rootProblems are the problems of each declared call of b: the rule of
// osapi dsl behavior spec get, which the Root check of Validate names.
func rootProblems(
	b *Behavior,
) []Problem {
	var problems []Problem
	add := func(method string, format string, args ...any) {
		problems = append(problems, Problem{
			Behavior: b.Name,
			Method:   method,
			Rule:     RuleRoot,
			Message:  fmt.Sprintf(format, args...),
		})
	}
	for _, m := range b.Methods {
		if m.Verb == types.VerbRead && len(m.RootCalls) > 0 {
			add(m.Name, "a read never runs a program as root; only a write or an action does")
		}
	}
	for _, c := range b.EachRootCall() {
		for _, msg := range c.problems() {
			add(c.Method, "%s: %s", c.Program, msg)
		}
		all := slices.Contains(slices.Concat(b.Relaxed, c.Relaxed), ProtectSystem)
		for _, msg := range writeProblems(c.WritePaths, c.NoWrites, all) {
			add(c.Method, "%s: %s", c.Program, msg)
		}
		for _, p := range c.ReadPaths {
			if writes(b.Writes, p) {
				add(c.Method, "%s: it reads %s, which the behavior writes; root would then "+
					"read what the agent chose", c.Program, p)
			}
		}
	}
	for _, msg := range systemdProblems(b) {
		add("", "%s", msg)
	}
	problems = append(problems, adminProblems(b)...)
	seen := map[string]bool{}
	for _, s := range b.Steps {
		if seen[s.Name] {
			add("", "the step %s is declared twice", s.Name)
		}
		seen[s.Name] = true
		for _, msg := range s.problems() {
			add("", "the step %s: %s", s.Name, msg)
		}
		if s.ReadOnly {
			continue
		}
		all := slices.Contains(slices.Concat(b.Relaxed, s.Relaxed), ProtectSystem)
		for _, msg := range writeProblems(s.WritePaths, s.NoWrites, all) {
			add("", "the step %s: %s", s.Name, msg)
		}
	}

	return problems
}

// writeProblems are the problems of what a call or a write step declares
// that it writes: patterns of Writes, none with WritesNothing, or each file
// with all, Relaxes(ProtectSystem). The domain of a call is made from it, so
// a call that declares nothing is an error, not a call that writes nothing.
func writeProblems(
	patterns []string,
	none bool,
	all bool,
) []string {
	var out []string
	switch {
	case len(patterns) == 0 && !none && !all:
		out = append(out, "it declares no writes; name each file that it writes itself "+
			"with .Writes(paths...), or declare .WritesNothing()")
	case len(patterns) > 0 && none:
		out = append(out, "it declares Writes and WritesNothing; keep one")
	}
	for _, p := range patterns {
		if _, err := path.Match(p, "/"); p != "*" && (err != nil || !strings.HasPrefix(p, "/")) {
			out = append(out, fmt.Sprintf("it writes %q, which is not \"*\" or an absolute "+
				"path.Match pattern", p))
		}
	}

	return out
}

// writes reports whether one of patterns covers path or a path under it.
func writes(
	patterns []string,
	path string,
) bool {
	for _, p := range patterns {
		if p == "*" || strings.HasPrefix(p, strings.TrimSuffix(path, "/")+"/") ||
			matchPath(p, path) {
			return true
		}
	}

	return false
}

// problems are the problems of c against the rule.
func (c *RootCall) problems() []string {
	var out []string
	if !rootpath.Known(c.Program) {
		out = append(out, "osapi has no path for it; add it to internal/rootpath")
	}
	if Denied(c.Program) && !c.RootEq {
		out = append(out, "it is on the denylist; run it in a privileged step, or mark the "+
			"call RootEquivalent()")
	}
	out = append(out, c.badArgs...)
	out = append(out, c.relaxProblems()...)
	if slices.Contains(c.WritePaths, "*") && !c.RootEq {
		// Its unit could write each file, with no domain and no profile.
		out = append(out, `it writes "*", which only a RootEquivalent call may write; `+
			"name each file that it writes")
	}
	switch {
	case c.User == "root":
		out = append(out, `As("root") is the default; remove it`)
	case c.User != "" && !groupRE.MatchString(c.User):
		out = append(out, fmt.Sprintf("the user %q is not a user name", c.User))
	}
	if c.Args == nil {
		// No exception: a RootEquivalent call has a shape too.
		out = append(out, "it declares no arguments; give the exact shape of its arguments, "+
			"or NoArgs, or run it in a privileged step that builds its arguments")

		return out
	}
	for i, a := range c.Args {
		if a.None && len(c.Args) != 1 {
			out = append(out, fmt.Sprintf("NoArgs is the whole argument list, not "+
				"argument %d", i+1))

			continue
		}
		if a.None {
			continue
		}
		out = append(out, argProblems(i+1, a)...)
	}

	return out
}

// argProblems are the problems of the argument number n.
func argProblems(
	n int,
	a RootArg,
) []string {
	if len(a.Segments) == 0 {
		return []string{fmt.Sprintf("argument %d is empty", n)}
	}
	var out []string
	for j, s := range a.Segments {
		switch {
		case s.Class != "":
			set, err := ExpandClass(s.Class)
			if err != nil {
				out = append(out, fmt.Sprintf("argument %d: %v", n, err))

				continue
			}
			if j == 0 && strings.Contains(set, "-") {
				out = append(out, fmt.Sprintf("argument %d starts with the class %s, which "+
					"holds -, so the argument can be an option", n, s.Class))
			}
			if (j == 0 && s.Min < 1) || s.Min < 0 || s.Max < s.Min || s.Max < 1 {
				out = append(out, fmt.Sprintf("argument %d: the class %s needs a length of "+
					"at least 1, or 0 after the first segment", n, s.Class))
			}
		case s.Values != nil:
			if len(s.Values) == 0 {
				out = append(out, fmt.Sprintf("argument %d: OneOf has no value", n))
			}
			for _, v := range s.Values {
				out = append(out, literalProblems(n, v)...)
			}
		default:
			out = append(out, literalProblems(n, s.Literal)...)
		}
	}

	return out
}

// literalProblems are the problems of the literal s of argument n.
func literalProblems(
	n int,
	s string,
) []string {
	if s == "" {
		return []string{fmt.Sprintf("argument %d has an empty literal", n)}
	}
	if !utf8.ValidString(s) {
		return []string{fmt.Sprintf("argument %d: the literal %q is not UTF-8", n, s)}
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return []string{fmt.Sprintf("argument %d: the literal %q holds a control "+
				"character", n, s)}
		}
	}

	return nil
}

// ExpandClass is the set of characters that the bracket class set matches
// in the C locale, such as "0123456789abcdef" for [0-9a-f]. It refuses a
// negated class, a class with ] or \, and a set that holds a space, $ or a
// character that is not printable ASCII.
func ExpandClass(
	set string,
) (string, error) {
	if len(set) < 3 || set[0] != '[' || set[len(set)-1] != ']' {
		return "", fmt.Errorf("the class %q is not a bracket class such as [0-9a-f]", set)
	}
	body := set[1 : len(set)-1]
	if body[0] == '!' || body[0] == '^' {
		return "", fmt.Errorf("the class %s is negated", set)
	}
	if strings.ContainsAny(body, `]\[`) {
		return "", fmt.Errorf("the class %s holds ], [ or \\", set)
	}
	var out []byte
	for i := 0; i < len(body); i++ {
		lo := body[i]
		hi := lo
		if i+2 < len(body) && body[i+1] == '-' {
			hi = body[i+2]
			i += 2
		}
		if hi < lo {
			return "", fmt.Errorf("the class %s has the range %c-%c, which is empty", set, lo, hi)
		}
		for c := lo; ; c++ {
			if !strings.ContainsRune(string(out), rune(c)) {
				out = append(out, c)
			}
			if c == hi {
				break
			}
		}
	}
	for _, c := range out {
		if !strings.ContainsRune(classChars, rune(c)) {
			return "", fmt.Errorf("the class %s holds %q, which an argument must not hold",
				set, c)
		}
	}

	return string(out), nil
}

// matchPath reports whether the path.Match pattern p matches name.
func matchPath(
	p string,
	name string,
) bool {
	ok, err := path.Match(p, name)

	return err == nil && ok
}

// relaxProblems are the problems of the settings that c relaxes.
func (c *RootCall) relaxProblems() []string {
	var out []string
	for _, r := range c.Relaxed {
		switch {
		case !slices.Contains(relaxes, r):
			out = append(out, fmt.Sprintf("it relaxes %q, which is not a setting that a "+
				"transient unit turns off; use one of %v", string(r), relaxes))
		case (r == ProtectSystem || r == NoNewPrivileges) && !c.RootEq:
			out = append(out, fmt.Sprintf("it relaxes %s, which only a RootEquivalent "+
				"call may relax", string(r)))
		}
	}
	return out
}
