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

package vault

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/pattern"
)

// The rules of Validate, by the name that a Problem reports.
const (
	RuleName   = "name"
	RuleDoc    = "doc"
	RuleOpen   = "open"
	RuleConfig = "config"
)

// Checks are the rules of a type, with what each requires and its fix.
// osapi dsl vault validate prints them.
var Checks = guide.Checks{
	{
		Rule: RuleName,
		Requires: "The name is lower case letters, digits and hyphens, and starts with a letter. " +
			"The name of the type of an extension is <vendor>.<name>: a vendor of lower case " +
			"letters and digits, a dot, and such a name. A built-in name has no dot.",
		Fix: "Name the type <vendor>.<name>, such as acme.store.",
	},
	{
		Rule: RuleDoc,
		Requires: "Define has one sentence that names the backend of the type, which the " +
			"approval of its extension shows.",
		Fix: "Give Define a sentence, such as \"Each secret in the store of Acme.\"",
	},
	{
		Rule:     RuleOpen,
		Requires: "Define has the function that opens one vault of the type.",
		Fix: "Give Define its open: func(ctx context.Context, cfg Config, env vault.Env) " +
			"(vault.Vault, error).",
	},
	{
		Rule: RuleConfig,
		Requires: "The config of the type is a struct. Each exported field has a mapstructure " +
			"name and a doc tag, so osapi dsl vault get and the docs describe the key.",
		Fix: "Give Define a struct as its config, and give each field a mapstructure name and a " +
			"doc tag, such as `mapstructure:\"address\" doc:\"The address of the store.\"`.",
	},
}

// Problem is one rule that a type breaks.
type Problem struct {
	// Type is the type it is about.
	Type string `json:"type"`
	// Rule is the name of the rule, from Checks.
	Rule string `json:"rule"`
	// Message says what is wrong.
	Message string `json:"message"`
	// Fix is how to fix it, from the check of Rule.
	Fix string `json:"fix" table:"-"`
}

// validName is the name of a type: a built-in name, or the name of an
// extension, <vendor>.<name>.
var validName = pattern.New(`^(?:[a-z][a-z0-9]*\.)?[a-z][a-z0-9-]*$`)

// Validate is each rule that t breaks: its name, its sentence, its open,
// and the struct of its config block, whose each field has a mapstructure
// name and a doc tag, so the docs and osapi dsl vault get describe it.
func Validate(
	t Type,
) []Problem {
	var out []Problem
	add := func(rule string, format string, args ...any) {
		out = append(out, Problem{
			Type: t.Name, Rule: rule, Message: fmt.Sprintf(format, args...), Fix: Checks.Fix(rule),
		})
	}
	if !validName.MatchString(t.Name) {
		add(RuleName, "the name %q is not lower case letters, digits and hyphens", t.Name)
	}
	if strings.TrimSpace(t.Doc) == "" {
		add(RuleDoc, "the type %s names no backend", t.Name)
	}
	if t.build == nil {
		add(RuleOpen, "the type %s has no open", t.Name)
	}
	if t.Config == nil || t.Config.Kind() != reflect.Struct {
		add(RuleConfig, "the config of the type %s is not a struct", t.Name)

		return out
	}
	for i := range t.Config.NumField() {
		f := t.Config.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Tag.Get("mapstructure") == "" || f.Tag.Get("doc") == "" {
			add(RuleConfig, "the field %s of the type %s has no mapstructure name or no doc tag",
				f.Name, t.Name)
		}
	}

	return out
}
