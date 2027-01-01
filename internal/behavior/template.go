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
	"io"
	"reflect"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// TemplateData is the data of a template that a behavior renders. A field
// with the rule template=<vars> holds such a template, and the input field
// named <vars> holds its .Vars.
type TemplateData struct {
	// Facts are the facts of the agent that renders the template, nil when
	// it has none. A template reads them only with .Fact "<key>".
	Facts *types.Facts
	// Vars are the values that the request gives, from the field that the
	// template tag names.
	Vars map[string]string
	// Hostname is the hostname of the agent.
	Hostname string
}

// fieldContentType is the JSON name of the field of an input that says
// whether its content is a template.
const fieldContentType = "content_type"

// fieldFact is the method Fact of view.
const fieldFact = "Fact"

// templateFields are the names that a template can start a field with, the
// fields and the method of view.
var templateFields = []string{fieldFact, "Vars", "Hostname"}

// view is what a template reads of TemplateData: .Fact, .Vars and .Hostname,
// and not the facts as a whole, so that a fact has one form.
type view struct {
	Vars     map[string]string
	Hostname string
	facts    *types.Facts
}

// dataType is the type of the data of a template, the dot at its top.
var dataType = reflect.TypeFor[view]()

// Fact is a fact of the agent by the key of its @fact. reference, with the
// Go type of the key: {{ .Fact "cpu.count" }} is an int, and
// {{ range .Fact "interfaces" }}{{ .Name }}{{ end }} reads each interface.
func (v view) Fact(
	key string,
) (any, error) {
	return facts.Typed(key, v.facts, v.Hostname)
}

// Render renders text, a template, with data. A key that data does not have
// is an error, not an empty value.
func Render(
	text string,
	data TemplateData,
) (string, error) {
	var buf bytes.Buffer
	if err := RenderTo(&buf, text, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

// RenderTo renders text, a template, with data to w, as Render does. A
// writer with a limit stops the render at its error.
func RenderTo(
	w io.Writer,
	text string,
	data TemplateData,
) error {
	t, err := template.New("template").Option("missingkey=error").Parse(text)
	if err != nil {
		return fmt.Errorf("parse template: %w", err)
	}
	if err := t.Execute(
		w,
		view{Vars: data.Vars, Hostname: data.Hostname, facts: data.Facts},
	); err != nil {
		return fmt.Errorf("render template: %w", err)
	}

	return nil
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
// fact key of the binary, it reads a field that the type of a fact does not
// have, such as .Nmae in a range over .Fact "interfaces", or it reads a
// .Vars.<name> that the field that the rule names does not have. The values
// of the facts are known only on each host, so they are not checked here.
// The field is text or bytes, such as a file to upload. When its input has
// a content_type, the field is a template only when it is template. The
// rule with no <vars>, on a file that a later request deploys with its vars,
// does not check the vars.
func checkTemplate(
	_ context.Context,
	_ string,
	fl validator.FieldLevel,
) (string, error) {
	var text string
	switch v := fl.Field().Interface().(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		return "is not a template", nil
	}
	parent := reflect.Indirect(fl.Parent())
	var given map[string]string
	for i := range parent.NumField() {
		f := parent.Type().Field(i)
		name := jsontag.Name(f)
		if f.IsExported() && name == fieldContentType &&
			parent.Field(i).String() != string(types.ContentTemplate) {
			return "", nil
		}
		if f.IsExported() && name == fl.Param() {
			given, _ = parent.Field(i).Interface().(map[string]string)
		}
	}
	self, _ := parent.Type().FieldByName(fl.StructFieldName())
	t, err := template.New(jsontag.Name(self)).Parse(text)
	if err != nil {
		return fmt.Sprintf("is not a template: %v", err), nil
	}
	// The agent resolves an @fact. reference in the text before it renders.
	if p := facts.ReferencesProblem(text, true); p != "" {
		return p, nil
	}

	for _, r := range readsOf(t.Root, dataType) {
		if r.on != dataType {
			if msg := missingField(r.on, r.path); msg != "" {
				return msg, nil
			}

			continue
		}
		field := r.path
		switch {
		case !slices.Contains(templateFields, field[0]):
			return fmt.Sprintf(
				"reads .%s; a template reads only .Fact, .Vars and .Hostname",
				strings.Join(field, "."),
			), nil
		case field[0] == fieldFact && len(field) > 1 && !facts.IsKnownKey(field[1]):
			return fmt.Sprintf("reads .Fact %q, which is not a fact key: "+
				"osapi client agent facts list shows the keys", field[1]), nil
		case field[0] == "Vars" && len(field) > 1 && fl.Param() != "":
			if _, ok := given[field[1]]; !ok {
				return fmt.Sprintf("reads .Vars.%s, which %s does not have",
					field[1], fl.Param()), nil
			}
		}
	}

	return "", nil
}

// read is a field that a template reads: its path, such as [Vars region],
// and the type that it reads the path on, dataType for the template's data.
type read struct {
	path []string
	on   reflect.Type
}

// readsOf are the fields that node reads where dot is the type of the dot:
// dataType at the top, the type of a fact in the body of a range or a with
// over .Fact "<key>", and nil where the type is not known, where a read is
// not checked. A read of $ is of the data, since $ is always the data.
func readsOf(
	node parse.Node,
	dot reflect.Type,
) []read {
	var out []read
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, c := range n.Nodes {
			out = append(out, readsOf(c, dot)...)
		}
	case *parse.ActionNode:
		out = readsOf(n.Pipe, dot)
	case *parse.PipeNode:
		for _, c := range n.Cmds {
			out = append(out, readsOf(c, dot)...)
		}
	case *parse.CommandNode:
		// .Fact "x" reads the fact x.
		if key, ok := factKey(n, dot); ok {
			return []read{{[]string{fieldFact, key}, dataType}}
		}
		// index .Vars "x" reads the var x, as .Vars.x does.
		if len(n.Args) == 3 {
			fn, isFn := n.Args[0].(*parse.IdentifierNode)
			r, isField := dataPath(n.Args[1], dot)
			key, isKey := n.Args[2].(*parse.StringNode)
			if isFn && fn.Ident == "index" && isField && r.on == dataType && isKey &&
				len(r.path) == 1 {
				return []read{{[]string{r.path[0], key.Text}, dataType}}
			}
		}
		for _, a := range n.Args {
			out = append(out, readsOf(a, dot)...)
		}
	case *parse.FieldNode, *parse.VariableNode:
		if r, ok := dataPath(n, dot); ok {
			out = append(out, r)
		}
	case *parse.IfNode:
		out = branch(&n.BranchNode, dot, dot)
	case *parse.RangeNode:
		out = branch(&n.BranchNode, dot, elem(pipeType(n.Pipe, dot)))
	case *parse.WithNode:
		out = branch(&n.BranchNode, dot, pipeType(n.Pipe, dot))
	case *parse.ChainNode:
		// (.Fact "x").Field reads Field on the type of the fact x.
		out = readsOf(n.Node, dot)
		if p, isPipe := n.Node.(*parse.PipeNode); isPipe {
			if t := pipeType(p, dot); t != nil {
				out = append(out, read{n.Field, t})
			}
		}
	}

	return out
}

// dataPath is the read of node: .x of the dot where its type is known, and
// $.Vars.x anywhere, since $ is always the data. A variable that a template
// declares, such as $k, is not read.
func dataPath(
	node parse.Node,
	dot reflect.Type,
) (read, bool) {
	switch n := node.(type) {
	case *parse.FieldNode:
		return read{n.Ident, dot}, dot != nil
	case *parse.VariableNode:
		if len(n.Ident) > 1 && n.Ident[0] == "$" {
			return read{n.Ident[1:], dataType}, true
		}
	}

	return read{}, false
}

// factKey is the key of n, a command .Fact "<key>" of the data, and whether
// n is one.
func factKey(
	n *parse.CommandNode,
	dot reflect.Type,
) (string, bool) {
	if len(n.Args) != 2 {
		return "", false
	}
	r, isField := dataPath(n.Args[0], dot)
	key, isKey := n.Args[1].(*parse.StringNode)
	if !isField || !isKey || r.on != dataType || !slices.Equal(r.path, []string{fieldFact}) {
		return "", false
	}

	return key.Text, true
}

// pipeType is the type of the value of pipe when it is .Fact "<key>" of a
// fact key of the binary, or index of one, such as
// index (.Fact "interfaces") 0, or nil: the type of another pipe is not
// known.
func pipeType(
	pipe *parse.PipeNode,
	dot reflect.Type,
) reflect.Type {
	if len(pipe.Cmds) != 1 {
		return nil
	}
	cmd := pipe.Cmds[0]
	if key, ok := factKey(cmd, dot); ok {
		t, _ := facts.Type(key)

		return t
	}
	if len(cmd.Args) != 3 {
		return nil
	}
	fn, isFn := cmd.Args[0].(*parse.IdentifierNode)
	of, isPipe := cmd.Args[1].(*parse.PipeNode)
	if !isFn || fn.Ident != "index" || !isPipe {
		return nil
	}

	return elem(pipeType(of, dot))
}

// elem is the type of the dot in the body of a range over a value of type
// t: an item of a list or a value of a map, or nil when it is not known.
func elem(
	t reflect.Type,
) reflect.Type {
	if t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Map) {
		return t.Elem()
	}

	return nil
}

// missingField says why a template cannot read path on a value of type t,
// or "" when it can: each name is a field or a method of a struct, or a key
// of a map. A read on an interface is not checked, since its type is known
// only on the host.
func missingField(
	t reflect.Type,
	path []string,
) string {
	for _, name := range path {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if _, isMethod := reflect.PointerTo(t).MethodByName(name); isMethod {
			return ""
		}
		switch t.Kind() {
		case reflect.Interface:
			return ""
		case reflect.Map:
			t = t.Elem()

			continue
		case reflect.Struct:
			if f, ok := t.FieldByName(name); ok && f.IsExported() {
				t = f.Type

				continue
			}
		}
		msg := fmt.Sprintf(
			"reads .%s on %s, which has no field %s",
			strings.Join(path, "."),
			t,
			name,
		)
		// A listing of the facts shows the JSON name of a field: name the
		// field that a template reads in its place.
		for _, f := range facts.Fields(t) {
			if f.Name == name {
				msg += fmt.Sprintf(": the field of the JSON name %s is .%s", name, f.Template)
			}
		}

		return msg
	}

	return ""
}

// branch is readsOf for an if, range or with: its pipe, with the dot as it
// was, then its body with the dot of body, and its else with the dot as it
// was.
func branch(
	n *parse.BranchNode,
	dot reflect.Type,
	body reflect.Type,
) []read {
	out := readsOf(n.Pipe, dot)
	out = append(out, readsOf(n.List, body)...)

	return append(out, readsOf(n.ElseList, dot)...)
}
