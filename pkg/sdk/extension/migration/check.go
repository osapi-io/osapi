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

package migration

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// The rules of Problems, by the name that a Problem reports.
const (
	RuleNumber = "number"
	RuleName   = "name"
	RuleSince  = "since"
	RuleDoc    = "doc"
	RuleFuncs  = "funcs"
	RulePaths  = "paths"
	RuleTest   = "test"
)

// Rule is one rule of a migration: what it requires, and how to fix what
// breaks it.
type Rule struct {
	Name     string `json:"rule"`
	Requires string `json:"requires"`
	Fix      string `json:"fix"`
}

// Rules are the rules of a migration, in order. osapi dsl migration validate
// prints them.
var Rules = []Rule{
	{
		Name: RuleNumber,
		Requires: "The number is 1 or more, and no other migration or retired migration of " +
			"the module has it.",
		Fix: "Give the migration the next number of its module: just migration-new <name> " +
			"in osapi writes it.",
	},
	{
		Name: RuleName,
		Requires: "The name is lower case letters, digits and hyphens, and starts with a " +
			"letter. A migration of osapi has a name with no dot. A migration of an extension " +
			"is <vendor>.<name>. No other migration or retired migration has the name.",
		Fix: "Name the migration of an extension <vendor>.<name>, such as acme.move-store.",
	},
	{
		Name:     RuleSince,
		Requires: "Since is the release that adds the migration, such as v0.7.0.",
		Fix:      "Give Define the release that adds the migration, such as \"v0.7.0\".",
	},
	{
		Name:     RuleDoc,
		Requires: "Define has what the migration does, in one sentence.",
		Fix:      "Give Define a sentence, such as \"Move the store of Acme to its own directory\".",
	},
	{
		Name:     RuleFuncs,
		Requires: "Define has the plan, which changes nothing, and the apply.",
		Fix:      "Give Define its plan and its apply, such as the two of migration.Move.",
	},
	{
		Name: RulePaths,
		Requires: "Each path given to Reads and Writes is \"*\" or an absolute path.Match " +
			"pattern. The unit of a migration of an extension can write only below them.",
		Fix: "Use a path such as \"/var/lib/acme/old.db\" or \"/var/lib/acme/store/*\".",
	},
	{
		Name: RuleTest,
		Requires: "Each migration has its own file, named by its number, such as " +
			"0005_move_audit_log.go, and a test beside it, 0005_move_audit_log_test.go. " +
			"migrationtest.Check checks it in the test of the package.",
		Fix: "Add the test, which runs migrationtest.Run on the migration.",
	},
}

// Problem is one rule that a migration breaks.
type Problem struct {
	// Migration is the migration it is about.
	Migration string `json:"migration"`
	// Rule is the name of the rule, from Checks.
	Rule string `json:"rule"`
	// Message says what is wrong.
	Message string `json:"message"`
	// Fix is how to fix it, from the check of Rule.
	Fix string `json:"fix" table:"-"`
}

// The names of a migration of osapi, of an extension, and the version of a
// release.
var (
	builtinName   = pattern.New(`^[a-z][a-z0-9-]*$`)
	extensionName = pattern.New(`^[a-z][a-z0-9]*\.[a-z][a-z0-9-]*$`)
	release       = pattern.New(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
)

// Problems is each rule that a migration of ms breaks, with the retired
// migrations of retired: the rules of Checks but test, which a test of the
// package checks.
func Problems(
	ms []*Migration,
	retired []Retirement,
) []Problem {
	var out []Problem
	add := func(m, rule, format string, args ...any) {
		out = append(out, Problem{
			Migration: m, Rule: rule, Message: fmt.Sprintf(format, args...), Fix: fixOf(rule),
		})
	}
	type key struct {
		module string
		number int
	}
	numbers := map[key]string{}
	names := map[string]bool{}
	for _, r := range retired {
		numbers[key{r.Module(), r.Number}] = r.Name + " (retired)"
		names[r.Name] = true
	}
	for _, m := range ms {
		k := key{m.Module(), m.Number}
		switch other, ok := numbers[k]; {
		case m.Number < 1:
			add(m.Name, RuleNumber, "the number is %d", m.Number)
		case ok:
			add(m.Name, RuleNumber, "the number %d is also of %s", m.Number, other)
		default:
			numbers[k] = m.Name
		}
		valid := builtinName
		if m.Module() != Module {
			valid = extensionName
		}
		switch {
		case !valid.MatchString(m.Name) && m.Module() == Module:
			add(m.Name, RuleName, "the name of a migration of osapi has no dot, and is lower "+
				"case letters, digits and hyphens")
		case !valid.MatchString(m.Name):
			add(m.Name, RuleName, "the name of a migration of an extension is <vendor>.<name>")
		case names[m.Name]:
			add(m.Name, RuleName, "a retired migration has the name")
		}
		if !release.MatchString(m.Since) {
			add(m.Name, RuleSince, "since is %q, not a release such as v0.7.0", m.Since)
		}
		if strings.TrimSpace(m.Doc) == "" {
			add(m.Name, RuleDoc, "Define has no sentence of what it does")
		}
		if m.plan == nil || m.apply == nil {
			add(m.Name, RuleFuncs, "Define has no plan or no apply")
		}
		for _, p := range slices.Concat(m.Reads, m.Writes) {
			if _, err := path.Match(p, "/"); p != "*" &&
				(err != nil || !strings.HasPrefix(p, "/")) {
				add(m.Name, RulePaths, "%q is not \"*\" or an absolute path pattern", p)
			}
		}
	}

	return out
}

// fixOf is the fix of the rule name.
func fixOf(
	name string,
) string {
	for _, r := range Rules {
		if r.Name == name {
			return r.Fix
		}
	}

	return ""
}
