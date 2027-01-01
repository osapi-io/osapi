// Copyright (c) 2027 John Dewey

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

package behaviorgen

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/dave/jennifer/jen"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/command/gen/filegen"
	"github.com/osapi-io/osapi/internal/controller/endpoint/gen/layout"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	orchestratorPath = "github.com/osapi-io/osapi-orchestrator/pkg/orchestrator"
	clientPath       = Module + "/pkg/sdk/client"
	apicommandPath   = Module + "/pkg/sdk/extension/runtime/apicommand"
)

// The kinds of a step of osapi-orchestrator, by their Go name.
const (
	kindRead        = "Read"
	kindWrite       = "Write"
	kindUnsafeWrite = "UnsafeWrite"
)

// stepDir is the package of the typed steps of a module, under the
// directory of the module. It is under a gen directory, where no part is.
const stepDir = "gen/step"

// Steps writes gen/step of module: a typed step of osapi-orchestrator for
// each method of each behavior of module with an API, with the shape of a
// built-in step. It writes no file when module has no such behavior. The
// root of w is the directory of module.
func Steps(
	w *filegen.Writer,
	module string,
) error {
	return steps(w, module, behavior.All())
}

// steps is Steps over bs.
func steps(
	w *filegen.Writer,
	module string,
	bs []*behavior.Behavior,
) error {
	if err := w.Clean(stepDir); err != nil {
		return err
	}
	f := jen.NewFilePathName(module+"/"+stepDir, "step")
	f.HeaderComment(generated)
	for _, line := range wrap("Package step has a typed step of osapi-orchestrator for each "+
		"method of each behavior of the module. A plan calls it as it calls a built-in step, "+
		"and it sends its request with the client of the plan.", 76) {
		f.PackageComment(line)
	}
	f.ImportName(orchestratorPath, "orchestrator")
	f.ImportName(clientPath, "client")
	f.ImportName(apicommandPath, "apicommand")
	found := false
	for _, b := range bs {
		if !b.API {
			continue
		}
		if _, ok := filegen.Dir(module, pkgPath(b)); !ok {
			continue
		}
		found = true
		for _, m := range b.Methods {
			stepFunc(f, b, m)
		}
	}
	if !found {
		return nil
	}

	return w.Go(stepDir+"/step.go", f)
}

// stepKind is the kind of the step of m: a Read, a Write, or an
// UnsafeWrite for a write that changes the host each time or takes it
// down, which a retry runs again only when the step allows it.
func stepKind(
	m *behavior.Method,
) string {
	switch {
	case m.Verb == types.VerbRead:
		return kindRead
	case m.AlwaysChanges || m.Disruptive:
		return kindUnsafeWrite
	default:
		return kindWrite
	}
}

// stepFunc adds the step of method m of b to f: <Type><Method>, which
// sends the request of m to the hosts of the target, and gives a host
// result for each row. The step of a list also takes the params of the
// list, <Type><Method>Params.
func stepFunc(
	f *jen.File,
	b *behavior.Behavior,
	m *behavior.Method,
) {
	gen := pkgPath(b) + "/gen"
	name := b.TypeName() + title(m.Name)
	kind := stepKind(m)
	row := jen.Qual(gen, b.TypeName()+elemOf(m.Out).Name())
	params := []jen.Code{
		jen.Id("o").Op("*").Qual(orchestratorPath, "Orchestrator"),
		jen.Id("target").String(),
		jen.Id("input").Add(typeOf(m.In)),
	}
	if m.List() {
		listParams(f, name, m)
		params = append(params, jen.Id("params").Id(name+"Params"))
	}
	f.Line()
	comment(f, fmt.Sprintf("%s makes a %s step that runs %s %s on the hosts of target: %s.",
		name, kind, b.Name, m.Name, lowerFirst(strings.TrimSuffix(m.Doc, "."))))
	f.Func().Id(name).Add(layout.Params(params...)).Op("*").Qual(orchestratorPath, "Step").Block(
		jen.Id("call").Op(":=").Func().Add(layout.Params(
			jen.Id("ctx").Qual("context", "Context"),
			jen.Id("hostname").String(),
			jen.Id("in").Add(typeOf(m.In)),
			jen.Id("_").Struct(),
		)).Params(
			jen.Op("*").Qual(clientPath, "Response").Types(
				jen.Qual(clientPath, "Collection").Types(row.Clone()),
			),
			jen.Error(),
		).Block(
			jen.Return(jen.Qual(apicommandPath, "Rows").Types(row.Clone()).Call(
				jen.Id("ctx"), jen.Id("o").Dot("Client").Call(), jen.Qual(gen, "Group"),
				jen.Lit(m.Name), jen.Line().Add(stepRequest(b, m)),
			)),
		),
		jen.Line(),
		jen.Return(jen.Qual(orchestratorPath, "HostStep").Call(
			jen.Id("o"), jen.Lit(m.Name+"-"+b.Name), jen.Qual(orchestratorPath, kind),
			jen.Id("target"), jen.Id("input"), jen.Id("call"),
		)),
	)
}

// listParams adds the params of the step name of the list m to f: the
// match when the items of m have a field that the match reads, and the
// limit. The zero value of each leaves it out of the query.
func listParams(
	f *jen.File,
	name string,
	m *behavior.Method,
) {
	var fields []jen.Code
	field := func(name string, doc string, t *jen.Statement) {
		text := fmt.Sprintf("%s is the %s of the query: %s. The zero value leaves it out.",
			name, strings.ToLower(name), lowerFirst(doc))
		for _, line := range wrap(text, 72) {
			fields = append(fields, jen.Comment(line))
		}
		fields = append(fields, jen.Id(name).Add(t))
	}
	if m.MatchKey() != "" {
		field("Match", m.MatchDoc(), jen.String())
	}
	field("Limit", behavior.LimitDoc, jen.Int())
	f.Line()
	comment(f, fmt.Sprintf("%sParams are the params of %s that a plan can leave out.", name, name))
	f.Type().Id(name + "Params").Struct(fields...)
}

// lowerFirst is text with its first letter in lower case, unless the
// first word is an acronym, such as DNS.
func lowerFirst(
	text string,
) string {
	if text == "" || len(text) > 1 && unicode.IsUpper(rune(text[1])) {
		return text
	}

	return strings.ToLower(text[:1]) + text[1:]
}

// stepRequest is the request of method m of b that the step sends to the
// host hostname, made from its input in: the key in the path, and the
// rest in the query of a read or the body of a write, as input is the
// reverse of it. A list also sends the match and the limit of params.
func stepRequest(
	b *behavior.Behavior,
	m *behavior.Method,
) *jen.Statement {
	gen := pkgPath(b) + "/gen"
	values := []jen.Code{jen.Id("Hostname").Op(":").Id("hostname")}
	if m.MatchKey() != "" {
		values = append(values, jen.Id("Match").Op(":").Id("params").Dot("Match"))
	}
	if m.List() {
		values = append(values, jen.Id("Limit").Op(":").Id("params").Dot("Limit"))
	}
	var body []jen.Code
	for i := range m.In.NumField() {
		fld := m.In.Field(i)
		name := jsontag.Name(fld)
		if !fld.IsExported() || name == "" || behavior.SetByBefore(fld) {
			continue
		}
		value := jen.Id(fld.Name).Op(":").Id("in").Dot(fld.Name)
		if m.InPath(name) || m.Verb == types.VerbRead {
			values = append(values, value)

			continue
		}
		body = append(body, value)
	}
	if len(body) > 0 {
		values = append(values, jen.Id("Body").Op(":").
			Qual(gen, b.TypeName()+title(m.Name)+"Request").Values(body...))
	}

	return jen.Qual(gen, title(m.Name)+"Request").Values(values...)
}
