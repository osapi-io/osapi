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
	"bytes"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/validation"
)

// TemplateData is the data of a template that a behavior renders. A field
// with the rule template=<vars> holds such a template, and the input field
// named <vars> holds its .Vars.
type TemplateData struct {
	// Facts are the facts of the agent that renders the template, by their
	// JSON names, such as architecture. A template reads them only with
	// .Fact "<key>".
	Facts map[string]any
	// Vars are the values that the request gives, from the field that the
	// template tag names.
	Vars map[string]string
	// Hostname is the hostname of the agent.
	Hostname string
}

// fieldFact is the method Fact of view.
const fieldFact = "Fact"

// templateFields are the names that a template can start a field with, the
// fields and the method of view.
var templateFields = []string{fieldFact, "Vars", "Hostname"}

// view is what a template reads of TemplateData: .Fact, .Vars and .Hostname,
// and not the facts by their JSON names, so that a fact has one form.
type view struct {
	Vars     map[string]string
	Hostname string
	facts    map[string]any
}

// Fact is a fact of the agent by the key of its @fact. reference, such as
// {{ .Fact "interface.primary" }} or {{ .Fact "acme.raid.disks" }}, a key of
// a gohai extension: a string as it is, and another value as compact JSON.
func (v view) Fact(
	key string,
) (string, error) {
	return facts.Resolve(key, v.facts, v.Hostname)
}

// Render renders text, a template, with data. A key that data does not have
// is an error, not an empty value.
func Render(
	text string,
	data TemplateData,
) (string, error) {
	t, err := template.New("template").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := t.Execute(
		&buf,
		view{Vars: data.Vars, Hostname: data.Hostname, facts: data.Facts},
	); err != nil {
		return "", fmt.Errorf("render template: %w", err)
	}

	return buf.String(), nil
}

// TemplateField is an input field that holds a template, and the field that
// holds its vars.
type TemplateField struct {
	// Field is the template's field, by its JSON name.
	Field string
	// Vars is the field of the vars, by its JSON name.
	Vars  string
	index []int
	vars  []int
}

// TemplateFields are the fields of t with the rule template=<vars>.
func TemplateFields(
	t reflect.Type,
) []TemplateField {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}

	var out []TemplateField
	for i := range t.NumField() {
		f := t.Field(i)
		vars, ok := templateVars(f)
		if !ok || !f.IsExported() {
			continue
		}
		tf := TemplateField{Field: jsontag.Name(f), Vars: vars, index: f.Index}
		for j := range t.NumField() {
			if v := t.Field(j); jsontag.Name(v) == vars {
				tf.vars = v.Index
			}
		}
		out = append(out, tf)
	}

	return out
}

// templateVars is <vars> of the rule template=<vars> of f, and whether f has
// the rule.
func templateVars(
	f reflect.StructField,
) (string, bool) {
	for r := range strings.SplitSeq(f.Tag.Get("validate"), ",") {
		if vars, ok := strings.CutPrefix(r, validation.RuleTemplate+"="); ok {
			return vars, true
		}
	}

	return "", false
}

// The lookup of the rule template, which validation cannot have: it cannot
// import this package.
func init() {
	validation.RegisterLookup(validation.RuleTemplate, checkTemplate)
}

// checkTemplate says why the template in fl does not render on a host, before
// a job is queued: it does not parse, it starts a field with other than
// .Fact, .Vars or .Hostname, it reads a .Fact "<key>" that is not a
// fact key of the binary, or it reads a .Vars.<name> that the field that the
// rule names does not have. The values of the facts are known only
// on each host, so they are not checked here.
func checkTemplate(
	_ context.Context,
	_ string,
	fl validator.FieldLevel,
) (string, error) {
	if fl.Field().Kind() != reflect.String {
		return "is not a template", nil
	}
	parent := reflect.Indirect(fl.Parent())
	self, _ := parent.Type().FieldByName(fl.StructFieldName())
	t, err := template.New(jsontag.Name(self)).Parse(fl.Field().String())
	if err != nil {
		return fmt.Sprintf("is not a template: %v", err), nil
	}

	var given map[string]string
	for i := range parent.NumField() {
		if f := parent.Type().Field(i); f.IsExported() && jsontag.Name(f) == fl.Param() {
			given, _ = parent.Field(i).Interface().(map[string]string)
		}
	}
	for _, field := range readsOf(t.Root, true) {
		switch {
		case !slices.Contains(templateFields, field[0]):
			return fmt.Sprintf(
				"reads .%s; a template reads only .Fact, .Vars and .Hostname",
				strings.Join(field, "."),
			), nil
		case field[0] == fieldFact && len(field) > 1 && !facts.IsKnownKey(field[1]):
			return fmt.Sprintf("reads .Fact %q, which is not a fact key: "+
				"osapi client agent facts list shows the keys", field[1]), nil
		case field[0] == "Vars" && len(field) > 1:
			if _, ok := given[field[1]]; !ok {
				return fmt.Sprintf("reads .Vars.%s, which %s does not have",
					field[1], fl.Param()), nil
			}
		}
	}

	return "", nil
}

// readsOf are the fields that node reads from the template's data, each as
// its path, such as [Vars region]. top is false inside range and with, where
// the dot is no longer the data, so a read of the dot there is not checked;
// a read of $ is, since $ is always the data.
func readsOf(
	node parse.Node,
	top bool,
) [][]string {
	var out [][]string
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, c := range n.Nodes {
			out = append(out, readsOf(c, top)...)
		}
	case *parse.ActionNode:
		out = readsOf(n.Pipe, top)
	case *parse.PipeNode:
		for _, c := range n.Cmds {
			out = append(out, readsOf(c, top)...)
		}
	case *parse.CommandNode:
		// .Fact "x" reads the fact x of a gohai extension.
		if len(n.Args) == 2 {
			field, isField := dataPath(n.Args[0], top)
			key, isKey := n.Args[1].(*parse.StringNode)
			if isField && isKey && slices.Equal(field, []string{fieldFact}) {
				return [][]string{{fieldFact, key.Text}}
			}
		}
		// index .Vars "x" reads the var x, as .Vars.x does.
		if len(n.Args) == 3 {
			fn, isFn := n.Args[0].(*parse.IdentifierNode)
			field, isField := dataPath(n.Args[1], top)
			key, isKey := n.Args[2].(*parse.StringNode)
			if isFn && fn.Ident == "index" && isField && isKey && len(field) == 1 {
				return [][]string{{field[0], key.Text}}
			}
		}
		for _, a := range n.Args {
			out = append(out, readsOf(a, top)...)
		}
	case *parse.FieldNode, *parse.VariableNode:
		if path, ok := dataPath(n, top); ok {
			out = append(out, path)
		}
	case *parse.IfNode:
		out = branch(&n.BranchNode, top, top)
	case *parse.RangeNode:
		out = branch(&n.BranchNode, top, false)
	case *parse.WithNode:
		out = branch(&n.BranchNode, top, false)
	}

	return out
}

// dataPath is the path that node reads from the template's data: .Vars.x
// where the dot is the data, and $.Vars.x anywhere, since $ is always the
// data. A variable that a template declares, such as $k, reads nothing from
// it.
func dataPath(
	node parse.Node,
	top bool,
) ([]string, bool) {
	switch n := node.(type) {
	case *parse.FieldNode:
		return n.Ident, top
	case *parse.VariableNode:
		if len(n.Ident) > 1 && n.Ident[0] == "$" {
			return n.Ident[1:], true
		}
	}

	return nil, false
}

// branch is readsOf for an if, range or with: its pipe, with the dot as it
// was, then its bodies, read only when body is true.
func branch(
	n *parse.BranchNode,
	top bool,
	body bool,
) [][]string {
	out := readsOf(n.Pipe, top)
	out = append(out, readsOf(n.List, body)...)

	return append(out, readsOf(n.ElseList, top)...)
}
