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

package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/doc"
	"go/printer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dave/jennifer/jen"
	"golang.org/x/tools/go/packages"
)

// kitDir is the extension kit of the SDK, from the root of the repository.
const kitDir = "pkg/sdk/extension"

// kitDocName is the file of kitDir that kitDocFile writes.
const kitDocName = "packages.gen.go"

// kitDocFile is pkg/sdk/extension/packages.gen.go: Packages, each package of
// the kit under root with its doc and each exported name, its declaration and
// its doc. osapi sdk list and get read it, as they read types.All. A root
// with no kit has none, as in a test of the other files. It fails
// when a declaration of the kit names a type of an internal package, because
// an extension cannot import it: the kit has its own types.
func kitDocFile(
	root string,
) (*jen.File, error) {
	if _, err := hostFS.Stat(filepath.Join(root, kitDir)); os.IsNotExist(err) {
		return nil, nil
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo,
		Dir: root,
	}, "./"+kitDir+"/...")
	if err != nil {
		return nil, err
	}
	var specs []jen.Code
	var leaks []string
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return nil, p.Errors[0]
		}
		// The root holds the catalog, and mocks are for tests. runtime is
		// for generated code only: an author does not call it, and its
		// aliases name the internal types on purpose.
		if p.PkgPath == module+"/"+kitDir || strings.HasSuffix(p.PkgPath, "/mocks") ||
			strings.HasPrefix(p.PkgPath+"/", module+"/"+kitDir+"/runtime/") {
			continue
		}
		leaks = append(leaks, internalNames(p.Types)...)
		specs = append(specs, packageSpec(p))
	}
	if len(leaks) > 0 {
		sort.Strings(leaks)

		return nil, fmt.Errorf("the extension kit names internal types: %s",
			strings.Join(leaks, "; "))
	}
	f := jen.NewFile("extension")
	f.HeaderComment(strings.TrimPrefix(header, "// "))
	f.Comment("Packages is each package of the kit, by name: what it is and its names.")
	f.Func().Id("Packages").Params().Index().Id("PackageSpec").Block(
		jen.Return(jen.Index().Id("PackageSpec").Values(specs...)),
	)

	return f, nil
}

// module is the module of osapi.
const module = "github.com/osapi-io/osapi"

// packageSpec is the PackageSpec of p, as code.
func packageSpec(
	p *packages.Package,
) jen.Code {
	//nolint:errcheck // each file of p is in its fset
	d, _ := doc.NewFromFiles(p.Fset, p.Syntax, p.PkgPath)
	qualify := types.RelativeTo(p.Types)
	var names []jen.Code
	add := func(name, kind, decl, text string) {
		names = append(names, jen.Values(jen.Dict{
			jen.Id("Name"): jen.Lit(name),
			jen.Id("Kind"): jen.Lit(kind),
			jen.Id("Decl"): jen.Lit(decl),
			jen.Id("Doc"):  jen.Lit(oneLine(text)),
		}))
	}
	values := func(vs []*doc.Value, kind string) {
		for _, v := range vs {
			for _, n := range v.Names {
				add(n, kind, valueDecl(p.Types.Scope().Lookup(n), qualify), valueDoc(v, n))
			}
		}
	}
	funcs := func(fs []*doc.Func) {
		for _, fn := range fs {
			add(fn.Name, "func", types.ObjectString(p.Types.Scope().Lookup(fn.Name), qualify),
				fn.Doc)
		}
	}
	values(d.Consts, "const")
	values(d.Vars, "var")
	funcs(d.Funcs)
	for _, t := range d.Types {
		add(t.Name, "type", declText(p.Fset, t.Decl), t.Doc)
		values(t.Consts, "const")
		values(t.Vars, "var")
		funcs(t.Funcs)
		// An alias, such as Step, has no methods of its own.
		named, ok := p.Types.Scope().Lookup(t.Name).Type().(*types.Named)
		if !ok {
			continue
		}
		for _, m := range t.Methods {
			for i := range named.NumMethods() {
				if named.Method(i).Name() == m.Name {
					add(t.Name+"."+m.Name, "method",
						types.ObjectString(named.Method(i), qualify), m.Doc)
				}
			}
		}
	}

	return jen.Values(jen.Dict{
		jen.Id("Name"):     jen.Lit(p.Name),
		jen.Id("Path"):     jen.Lit(p.PkgPath),
		jen.Id("Synopsis"): jen.Lit(d.Synopsis(d.Doc)),
		jen.Id("Doc"):      jen.Lit(strings.TrimSpace(d.Doc)),
		jen.Id("Names"):    jen.Index().Id("NameSpec").Values(names...),
	})
}

// valueDecl is the declaration of the var or the const obj, a const with
// its value and with its type when it has one.
func valueDecl(
	obj types.Object,
	qualify types.Qualifier,
) string {
	c, ok := obj.(*types.Const)
	if !ok {
		return types.ObjectString(obj, qualify)
	}
	typ := ""
	if b, basic := c.Type().(*types.Basic); !basic || b.Info()&types.IsUntyped == 0 {
		typ = " " + types.TypeString(c.Type(), qualify)
	}

	return "const " + c.Name() + typ + " = " + c.Val().ExactString()
}

// valueDoc is the doc of the name n of v: the comment above its line, or the
// comment of its group.
func valueDoc(
	v *doc.Value,
	n string,
) string {
	for _, s := range v.Decl.Specs {
		spec, ok := s.(*ast.ValueSpec)
		if !ok || spec.Doc == nil {
			continue
		}
		for _, id := range spec.Names {
			if id.Name == n {
				return spec.Doc.Text()
			}
		}
	}

	return v.Doc
}

// declText is decl as go doc prints it: tabs at the start of a line, and
// spaces that line up the rest.
func declText(
	fset *token.FileSet,
	decl any,
) string {
	var b bytes.Buffer
	cfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}
	//nolint:errcheck // a write to a buffer does not fail
	_ = cfg.Fprint(&b, fset, decl)

	return b.String()
}

// oneLine is text with its lines joined.
func oneLine(
	text string,
) string {
	return strings.Join(strings.Fields(text), " ")
}

// internalNames are the exported names of pkg whose declarations name a type
// of an internal package, each with that type.
func internalNames(
	pkg *types.Package,
) []string {
	var out []string
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		where := pkg.Name() + "." + name
		if _, isType := obj.(*types.TypeName); !isType {
			out = append(out, leaks(where, obj.Type(), map[types.Type]bool{})...)

			continue
		}
		named, ok := obj.Type().(*types.Named)
		if !ok {
			out = append(out, leaks(where, obj.Type(), map[types.Type]bool{})...)

			continue
		}
		out = append(out, leaks(where, named.Underlying(), map[types.Type]bool{})...)
		for i := range named.NumMethods() {
			if m := named.Method(i); m.Exported() {
				out = append(out, leaks(where+"."+m.Name(), m.Type(), map[types.Type]bool{})...)
			}
		}
	}

	return out
}

// leaks are the internal types that t names, as a reader of where sees them.
// A named type outside the package is a leak when its package is internal,
// and the walk does not go into it.
func leaks(
	where string,
	t types.Type,
	seen map[types.Type]bool,
) []string {
	if seen[t] {
		return nil
	}
	seen[t] = true
	var out []string
	walk := func(t types.Type) { out = append(out, leaks(where, t, seen)...) }
	switch t := t.(type) {
	case *types.Named:
		if p := t.Obj().Pkg(); p != nil && strings.Contains(p.Path()+"/", "/internal/") {
			return []string{where + " names " + p.Path() + "." + t.Obj().Name()}
		}
		for i := range t.TypeArgs().Len() {
			walk(t.TypeArgs().At(i))
		}
	case *types.Alias:
		walk(types.Unalias(t))
	case *types.Pointer:
		walk(t.Elem())
	case *types.Slice:
		walk(t.Elem())
	case *types.Array:
		walk(t.Elem())
	case *types.Map:
		walk(t.Key())
		walk(t.Elem())
	case *types.Chan:
		walk(t.Elem())
	case *types.Signature:
		for _, tuple := range []*types.Tuple{t.Params(), t.Results()} {
			for i := range tuple.Len() {
				walk(tuple.At(i).Type())
			}
		}
		for i := range t.TypeParams().Len() {
			walk(t.TypeParams().At(i).Constraint())
		}
	case *types.Struct:
		for i := range t.NumFields() {
			if t.Field(i).Exported() {
				walk(t.Field(i).Type())
			}
		}
	case *types.Interface:
		for i := range t.NumExplicitMethods() {
			if t.ExplicitMethod(i).Exported() {
				walk(t.ExplicitMethod(i).Type())
			}
		}
		for i := range t.NumEmbeddeds() {
			walk(t.EmbeddedType(i))
		}
	}

	return out
}
