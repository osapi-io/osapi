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
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/dave/jennifer/jen"
)

// typesDocFile is pkg/sdk/types/types.gen.go: Doc of each closed set of the
// SDK, a type with Values, from its doc comment, and All, which lists each
// closed set and each struct. A caller reads what the SDK has from All, as
// osapi reads gohai's collectors from gohai.Collectors, and the spec
// describes the type with its Doc, so the comment, the code and the spec
// say the same.
func typesDocFile(
	dir string,
) (*jen.File, error) {
	fset := token.NewFileSet()
	entries, err := hostFS.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			name == typesDocName {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	// NewFromFiles fails only on a file outside fset, and each is in it.
	//nolint:errcheck // each file is in fset
	pkg, _ := doc.NewFromFiles(fset, files, "github.com/osapi-io/osapi/"+typesDir)

	f := jen.NewFile("types")
	f.HeaderComment(strings.TrimPrefix(header, "// "))
	var all []jen.Code
	for _, t := range pkg.Types {
		methods := map[string]bool{}
		for _, m := range t.Methods {
			methods[m.Name] = true
		}
		text := strings.Join(strings.Fields(t.Doc), " ")
		if st := structOf(t); st != nil && !methods["Values"] {
			all = append(all, jen.Values(jen.Dict{
				jen.Id("Name"):   jen.Lit(t.Name),
				jen.Id("Doc"):    jen.Lit(text),
				jen.Id("Fields"): jen.Index().Id("FieldSpec").Values(fieldSpecs(st)...),
			}))

			continue
		}
		if !methods["Values"] || methods["Doc"] {
			continue
		}
		f.Comment("Doc is what " + t.Name + " is, from its doc comment.")
		f.Func().Params(jen.Id(t.Name)).Id("Doc").Params().String().Block(
			jen.Return(jen.Lit(text)),
		)
		f.Line()
		zero := jen.Id(t.Name).Call(jen.Lit(""))
		all = append(all, jen.Values(jen.Dict{
			jen.Id("Name"):   jen.Lit(t.Name),
			jen.Id("Doc"):    zero.Clone().Dot("Doc").Call(),
			jen.Id("Values"): jen.Id("names").Call(zero.Clone().Dot("Values").Call()),
		}))
	}
	if len(all) == 0 {
		return nil, nil
	}
	f.Comment(
		"All is each closed set and each struct of the SDK, by name: what it is, and its values or its fields.",
	)
	f.Func().Id("All").Params().Index().Id("TypeSpec").Block(
		jen.Return(jen.Index().Id("TypeSpec").Values(all...)),
	)

	return f, nil
}

// typesDocName is the file of pkg/sdk/types that typesDocFile writes.
const typesDocName = "types.gen.go"

// structOf is the struct of t, or nil when t is not a struct.
func structOf(
	t *doc.Type,
) *ast.StructType {
	spec, _ := t.Decl.Specs[0].(*ast.TypeSpec)
	st, _ := spec.Type.(*ast.StructType)

	return st
}

// fieldSpecs are the exported fields of st, each with its JSON name, its Go
// type and its doc, as FieldSpec values.
func fieldSpecs(
	st *ast.StructType,
) []jen.Code {
	var out []jen.Code
	for _, f := range st.Fields.List {
		tag := ""
		if f.Tag != nil {
			tag = reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("json")
		}
		jsonName, _, _ := strings.Cut(tag, ",")
		for _, n := range f.Names {
			if !n.IsExported() || jsonName == "-" {
				continue
			}
			name := jsonName
			if name == "" {
				name = n.Name
			}
			out = append(out, jen.Values(jen.Dict{
				jen.Id("Name"): jen.Lit(n.Name),
				jen.Id("JSON"): jen.Lit(name),
				jen.Id("Type"): jen.Lit(types.ExprString(f.Type)),
				jen.Id("Doc"):  jen.Lit(strings.Join(strings.Fields(f.Doc.Text()), " ")),
			}))
		}
	}

	return out
}
