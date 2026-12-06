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
	"regexp"
	"strings"

	"github.com/osapi-io/osapi/internal/rootpath"
)

// Matches reports whether args match the shape of c exactly: the same
// number of arguments, and each argument matched as a whole by its
// segments, with no glob and no join on a space. NoArgs matches no
// argument. The root broker runs a call only when it matches, and the fake
// host of the tests checks each command line with it.
func (c *RootCall) Matches(
	args []string,
) bool {
	if c.Args == nil {
		return false
	}
	if len(c.Args) == 1 && c.Args[0].None {
		return len(args) == 0
	}
	if len(args) != len(c.Args) {
		return false
	}
	for i, a := range c.Args {
		re, err := a.regexp()
		if err != nil || !re.MatchString(args[i]) {
			return false
		}
	}

	return true
}

// regexp is the anchored regular expression of a: each literal quoted, each
// OneOf an alternation of quoted values, each class its expanded set with
// its lengths.
func (a RootArg) regexp() (*regexp.Regexp, error) {
	if a.None || len(a.Segments) == 0 {
		return nil, fmt.Errorf("the argument has no segment")
	}
	var sb strings.Builder
	sb.WriteString(`\A`)
	for _, s := range a.Segments {
		switch {
		case s.Values != nil:
			quoted := make([]string, len(s.Values))
			for i, v := range s.Values {
				quoted[i] = regexp.QuoteMeta(v)
			}
			sb.WriteString("(?:" + strings.Join(quoted, "|") + ")")
		case s.Class != "":
			set, err := ExpandClass(s.Class)
			if err != nil {
				return nil, err
			}
			// Each character is written as its code point, so that no
			// character, such as '-' or ']', has a meaning in the set.
			sb.WriteString("[")
			for _, r := range set {
				fmt.Fprintf(&sb, `\x{%x}`, r)
			}
			fmt.Fprintf(&sb, "]{%d,%d}", s.Min, s.Max)
		default:
			sb.WriteString(regexp.QuoteMeta(s.Literal))
		}
	}
	sb.WriteString(`\z`)

	return regexp.Compile(sb.String())
}

// Probe is one command line that the shape of a call must, or must not,
// match.
type Probe struct {
	// Name says what the probe tries, such as extra-argument.
	Name string
	// Path and Args are the command line.
	Path string
	Args []string
	// Permit is true for the real command line, which the shape must match.
	Permit bool
}

// Probes are the command lines that test the shape of c on platform: the
// real command line, which it must match, and the command lines that try to
// get past it, which it must not match.
func (c *RootCall) Probes(
	platform PlatformName,
) []Probe {
	path, ok := rootpath.Path(string(platform), c.Program)
	if !ok || c.Args == nil {
		return nil
	}
	base := c.sample()
	out := []Probe{{Name: "real", Path: path, Args: base, Permit: true}}
	add := func(name string, args []string) {
		out = append(out, Probe{Name: name, Path: path, Args: args})
	}
	add("extra-argument", append(clone(base), "x"))
	if len(base) > 0 {
		last := len(base) - 1
		for _, sep := range []string{";", "|", "\n"} {
			a := clone(base)
			a[last] += sep + "x"
			add("separator", a)
		}
	}
	for i, a := range c.Args {
		for j, s := range a.Segments {
			if s.Class == "" {
				continue
			}
			args := clone(base)
			args[i] = c.sampleArg(a, j, "-"+strings.Repeat("a", max(s.Min-1, 0)))
			if j == 0 {
				add("option", args)
			}
			long := clone(base)
			long[i] = c.longArg(a, j)
			add("too-long", long)
			dots := clone(base)
			dots[i] = c.sampleArg(a, j, "../"+strings.Repeat(firstOf(s.Class), max(s.Min-3, 0)))
			add("parent-path", dots)
		}
		for j, s := range a.Segments {
			if s.Literal == "" {
				continue
			}
			args := clone(base)
			args[i] = c.sampleArg(a, j, mutate(s.Literal))
			add("literal", args)
		}
	}
	return out
}

// sample is a command line that the shape of c matches: the first value of
// each OneOf and the shortest run of the first character of each class.
func (c *RootCall) sample() []string {
	var out []string
	for i, a := range c.Args {
		if a.None {
			return nil
		}
		out = append(out, c.sampleArg(c.Args[i], -1, ""))
	}

	return out
}

// sampleArg is a sample of a, with the segment at index j replaced by with.
func (c *RootCall) sampleArg(
	a RootArg,
	j int,
	with string,
) string {
	var sb strings.Builder
	for k, s := range a.Segments {
		switch {
		case k == j:
			sb.WriteString(with)
		case s.Values != nil:
			sb.WriteString(s.Values[0])
		case s.Class != "":
			sb.WriteString(strings.Repeat(firstOf(s.Class), s.Min))
		default:
			sb.WriteString(s.Literal)
		}
	}

	return sb.String()
}

// firstOf is the first character that the class c matches.
func firstOf(
	c string,
) string {
	set, err := ExpandClass(c)
	if err != nil || set == "" {
		return "a"
	}

	return set[:1]
}

// mutate is s with its last character changed.
func mutate(
	s string,
) string {
	b := []byte(s)
	if b[len(b)-1] == 'z' {
		b[len(b)-1] = 'y'
	} else {
		b[len(b)-1] = 'z'
	}

	return string(b)
}

// clone is a copy of s.
func clone(
	s []string,
) []string {
	return append([]string{}, s...)
}

// probeProblems are the probes of each call of b that fail on platform: a
// real command line that the shape does not match, or an attempt that it
// matches.
func probeProblems(
	b *Behavior,
	platform PlatformName,
) []Problem {
	var problems []Problem
	for _, c := range b.RootCallsOn(platform) {
		if len(c.problems()) > 0 {
			continue
		}
		for _, p := range c.Probes(platform) {
			if c.Matches(p.Args) != p.Permit {
				problems = append(problems, Problem{
					Behavior: b.Name,
					Method:   c.Method,
					Rule:     RuleRoot,
					Message: fmt.Sprintf("%s on %s: the probe %s (%q) %s", c.Program, platform,
						p.Name, strings.Join(append([]string{p.Path}, p.Args...), " "),
						map[bool]string{
							true:  "does not match its shape",
							false: "matches its shape",
						}[p.Permit]),
				})
			}
		}
	}

	return problems
}

// longArg is a with each class at its longest, and the class at index j one
// longer: longer than the shape of a matches.
func (c *RootCall) longArg(
	a RootArg,
	j int,
) string {
	var sb strings.Builder
	for k, s := range a.Segments {
		switch {
		case s.Values != nil:
			sb.WriteString(s.Values[0])
		case s.Class != "":
			n := s.Max
			if k == j {
				n++
			}
			sb.WriteString(strings.Repeat(firstOf(s.Class), n))
		default:
			sb.WriteString(s.Literal)
		}
	}

	return sb.String()
}
