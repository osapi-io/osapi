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

package guide

import (
	"fmt"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// Term is one part of a DSL or format: how it is written, what it makes
// osapi do, and when to use it.
type Term struct {
	// Kind groups the term, as one of the Spec's Kinds names it.
	Kind string `json:"kind" render:"-"`
	// Name is how the term is written, such as Key("field").
	Name string `json:"name"`
	// Does is what the term makes osapi do.
	Does string `json:"does" label:"-"`
	// When is when to use it.
	When string `json:"when" label:"Use"`
}

// Kind is a group of terms, with the title that spec shows above it.
type Kind struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// Section is one kind of a Spec and its terms, as the spec command of a
// group prints them: a section for each kind, a block for each term.
type Section struct {
	Kind  string `json:"kind"  render:"-"`
	Title string `json:"title"`
	Terms []Term `json:"terms"            table:"blocks"`
}

// KindNotYet is the kind of the terms that a spec does not build yet. Its
// section is the last of each spec, and each of its terms tells an agent to
// stop and tell the person.
const KindNotYet = "not-yet"

// NotYet is the kind of the last section of each spec.
var NotYet = Kind{Kind: KindNotYet, Title: "Not supported yet"}

// StopWhen is the When of a term of NotYet.
const StopWhen = "Stop, and tell the person what is missing. Do not build around it."

// Sections are the kinds of s in order, each with its terms. The section of
// NotYet is last, also after a section that a spec appends, such as the
// types of the SDK.
func (s Spec) Sections() []Section {
	out := make([]Section, 0, len(s.Kinds))
	var notYet []Section
	for _, k := range s.Kinds {
		sec := Section{Kind: k.Kind, Title: k.Title, Terms: s.Of(k.Kind)}
		if k.Kind == KindNotYet {
			notYet = append(notYet, sec)

			continue
		}
		out = append(out, sec)
	}

	return append(out, notYet...)
}

// Spec is every term of a DSL or format, in groups.
type Spec struct {
	Kinds []Kind `json:"kinds"`
	Terms []Term `json:"terms"`
}

// Of are the terms of kind, in order.
func (s Spec) Of(
	kind string,
) []Term {
	var out []Term
	for _, t := range s.Terms {
		if t.Kind == kind {
			out = append(out, t)
		}
	}

	return out
}

// Check is one rule that a validate command applies: what is required, and
// how to fix what breaks it.
type Check struct {
	// Rule is the name that a problem reports.
	Rule string `json:"rule"`
	// Requires is what must be true.
	Requires string `json:"requires"`
	// Fix is how to fix what breaks the rule.
	Fix string `json:"fix"`
}

// Checks are the rules of a validate command, in order.
type Checks []Check

// Requires is what rule requires, or "" for a rule without a check. A layer
// that checks another layer's rule states it with these words.
func (c Checks) Requires(
	rule string,
) string {
	for _, k := range c {
		if k.Rule == rule {
			return k.Requires
		}
	}

	return ""
}

// Fix is the fix of rule, or "" for a rule without a check.
func (c Checks) Fix(
	rule string,
) string {
	for _, k := range c {
		if k.Rule == rule {
			return k.Fix
		}
	}

	return ""
}

// Help is the list of checks for the help of a validate command, one item
// for each rule.
func (c Checks) Help() string {
	var sb strings.Builder
	for _, k := range c {
		fmt.Fprintf(&sb, "- `%s`: %s Fix: %s\n", k.Rule, k.Requires, k.Fix)
	}

	return sb.String()
}

// mdxEscapes are the characters that MDX reads as the start of a tag, of an
// expression, of a link or of emphasis: Uses[Deps]() is an empty link to it,
// and the text between two asterisks, as in /etc/a/*, /etc/b/*, is italic.
var mdxEscapes = strings.NewReplacer(
	"<", "&lt;", ">", "&gt;", "{", "&#123;", "}", "&#125;", "[", "\\[", "*", "\\*",
)

// mdLink is a Markdown link with text and a target, such as
// [Configuration](../configuration.md), after the start or a character that
// is not a letter, a digit or _. Uses[Deps]() has no target, and
// Settings[T](h) is a call of a generic function, so neither is one.
var mdLink = pattern.New(`(?:^|[^\w])(\[([^\[\]]+)\]\(([^()\s]+)\))`)

// MDX escapes the characters of s that MDX would parse, outside code spans:
// osapi-<key>.conf is a tag to MDX, {key} an expression and *x* emphasis.
// Inside a code span MDX reads nothing, so the text there stays as it is. A
// Markdown link stays a link: only its text is escaped.
func MDX(
	s string,
) string {
	parts := strings.Split(s, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = escapeOutsideLinks(parts[i])
	}

	return strings.Join(parts, "`")
}

// escapeOutsideLinks is s with mdxEscapes applied, except to the brackets and
// the target of each Markdown link.
func escapeOutsideLinks(
	s string,
) string {
	var b strings.Builder
	last := 0
	for _, m := range mdLink.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(mdxEscapes.Replace(s[last:m[2]]))
		b.WriteString("[" + mdxEscapes.Replace(s[m[4]:m[5]]) + "](" + s[m[6]:m[7]] + ")")
		last = m[1]
	}
	b.WriteString(mdxEscapes.Replace(s[last:]))

	return b.String()
}

// Generated is the first line of the body of each page that a command of
// this binary writes. A writer removes a page with it that it did not write.
const Generated = "<!-- Code generated by osapi dsl docs. DO NOT EDIT. -->"

// Markdown is s as a page of the docs site, at position in its sidebar: the
// title, the intro, then a section for each kind with a heading for each
// term, what the term does, and when to use it.
func (s Spec) Markdown(
	title string,
	intro string,
	position int,
) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "---\ntitle: %s\nsidebar_position: %d\n---\n\n%s\n\n# %s\n\n%s\n",
		title, position, Generated, title, intro)
	for _, sec := range s.Sections() {
		if len(sec.Terms) == 0 {
			continue
		}
		fmt.Fprintf(&sb, "\n## %s\n", MDX(sec.Title))
		for _, t := range sec.Terms {
			fmt.Fprintf(&sb, "\n### %s\n\n%s\n\nUse: %s\n", code(t.Name), MDX(t.Does), MDX(t.When))
		}
	}

	return sb.String()
}

// code is s as a code span, with a longer fence when s holds a backtick.
func code(
	s string,
) string {
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}

	return "`" + s + "`"
}
