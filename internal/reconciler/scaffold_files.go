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

package reconciler

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/dave/jennifer/jen"
	"golang.org/x/tools/imports"

	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/controller/endpoint/gen/layout"
)

const (
	reconcilerPath = checkout.Module + "/pkg/sdk/extension/reconciler"
	suitePath      = "github.com/stretchr/testify/suite"
)

// scaffoldNow is the clock of the scaffold. A test sets it, so that the
// year in the header of a golden file stays the same.
var scaffoldNow = time.Now

// license heads each file that the scaffold writes. Its year is the year
// that the scaffold writes the file.
func license() string {
	return fmt.Sprintf(licenseText, scaffoldNow().Year())
}

// licenseText is the license header, with a verb for the year.
const licenseText = `// Copyright (c) %d John Dewey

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
// DEALINGS IN THE SOFTWARE.`

// scaffoldSource is one file of a new reconciler: where it goes under its
// directory, and its code.
type scaffoldSource struct {
	rel  string
	file *jen.File
}

// reconcilerScaffold is what a new reconciler is called.
type reconcilerScaffold struct {
	name string
	does string
}

func (sc reconcilerScaffold) pkg() string {
	return checkout.Module + "/internal/reconcilers/" + sc.name
}

// kind is the name in Kind: the name with a capital letter.
func (sc reconcilerScaffold) kind() string {
	return strings.ToUpper(sc.name[:1]) + sc.name[1:]
}

// reconcilerScaffoldGo builds the files of a new reconciler.
func reconcilerScaffoldGo(
	sc reconcilerScaffold,
) []scaffoldSource {
	return []scaffoldSource{
		{sc.name + ".go", sc.definitionFile()},
		{"types.go", sc.typesFile()},
		{"reconcile.go", sc.reconcileFile()},
		{"reconcile_public_test.go", sc.reconcileTestFile()},
	}
}

// scaffoldSources builds the files of a new reconciler; a test swaps it.
var scaffoldSources = reconcilerScaffoldGo

// renderGo renders f as the repository writes Go: goimports groups the
// imports as the standard library, then other modules, then this one.
func renderGo(
	f *jen.File,
) ([]byte, error) {
	var buf bytes.Buffer
	if err := f.Render(&buf); err != nil {
		return nil, err
	}
	imports.LocalPrefix = checkout.Module

	return imports.Process("scaffold.go", buf.Bytes(), &imports.Options{
		Comments: true, TabIndent: true, TabWidth: 8, FormatOnly: true,
	})
}

func (sc reconcilerScaffold) newFile() *jen.File {
	f := jen.NewFilePathName(sc.pkg(), sc.name)
	f.HeaderComment(license())
	f.ImportName(reconcilerPath, "reconciler")

	return f
}

func (sc reconcilerScaffold) definitionFile() *jen.File {
	f := sc.newFile()
	f.PackageComment(fmt.Sprintf("Package %s is the %s reconciler. %s", sc.name, sc.name, sc.does))
	r := func(name string) *jen.Statement { return jen.Qual(reconcilerPath, name) }
	f.Comment("Reconciler is the " + sc.name + " reconciler's definition. osapi dsl reconciler")
	f.Comment("spec get lists every option.")
	f.Var().Id("Reconciler").Op("=").Add(r("Register").Call(r("Define").Add(layout.Multi("(", ")",
		jen.Lit(sc.name),
		jen.Lit(sc.does),
		jen.Id("Reconcile"),
		r("Kind").Call(jen.Lit(sc.kind())),
		// A new reconciler reads its state each minute; the author
		// watches the bucket of the state instead, when it has one.
		r("Every").Call(jen.Qual("time", "Minute")),
		// The handler of a new reconciler changes nothing; the author names
		// each action that it writes with Audits when it does.
		r("NoAudit").Call(jen.Lit("changes nothing yet")),
	))))

	return f
}

func (sc reconcilerScaffold) typesFile() *jen.File {
	f := sc.newFile()
	f.Comment("Deps is what the reconciler uses, such as the job client. Give each one")
	f.Comment("as an interface, so a test can give its mock. While it is empty, the")
	f.Comment("controller needs no wiring; once it has a field, give it with")
	f.Comment("reconciler.Provide in internal/controller/reconcilers.go.")
	f.Type().Id("Deps").Struct()

	return f
}

func (sc reconcilerScaffold) reconcileFile() *jen.File {
	f := sc.newFile()
	f.Comment("Reconcile reads the desired state and the observed state of r.Key, and")
	f.Comment("fixes the difference. A fix on a host is reconciler.Fix.")
	f.Func().Id("Reconcile").Add(layout.Multi("(", ")",
		jen.Id("_").Qual("context", "Context"),
		jen.Id("_").Id("Deps"),
		jen.Id("_").Qual(reconcilerPath, "Request"),
	)).Params(jen.Qual(reconcilerPath, "Result"), jen.Error()).Block(
		jen.Return(jen.Qual(reconcilerPath, "Result").Values(), jen.Nil()),
	)

	return f
}

func (sc reconcilerScaffold) reconcileTestFile() *jen.File {
	f := jen.NewFilePathName(sc.pkg()+"_test", sc.name+"_test")
	f.HeaderComment(license())
	f.ImportName(sc.pkg(), sc.name)
	f.ImportName(reconcilerPath, "reconciler")
	f.ImportName(suitePath, "suite")
	const suite = "ReconcilePublicTestSuite"

	f.Type().Id(suite).Struct(jen.Qual(suitePath, "Suite"))
	f.Line()
	f.Func().Params(jen.Id("s").Op("*").Id(suite)).Id("TestReconcile").Params().Block(
		jen.Id("tests").Op(":=").Index().Struct(
			jen.Id("name").String(),
			jen.Id("key").String(),
		).Add(layout.Multi("{", "}",
			layout.Multi("{", "}",
				jen.Id("name").Op(":").Lit("when the state is the desired state, the key is done"),
				jen.Id("key").Op(":").Qual(reconcilerPath, "Tick"),
			),
		)),
		jen.Line(),
		jen.For(jen.List(jen.Id("_"), jen.Id("tc")).Op(":=").Range().Id("tests")).Block(
			jen.Id("s").Dot("Run").Call(jen.Id("tc").Dot("name"), jen.Func().Params().Block(
				jen.List(jen.Id("res"), jen.Err()).Op(":=").Qual(sc.pkg(), "Reconcile").
					Add(layout.Multi("(", ")",
						jen.Qual("context", "Background").Call(),
						jen.Qual(sc.pkg(), "Deps").Values(),
						jen.Qual(reconcilerPath, "Request").Values(
							jen.Id("Key").Op(":").Id("tc").Dot("key")),
					)),
				jen.Line(),
				jen.Id("s").Dot("Require").Call().Dot("NoError").Call(jen.Err()),
				jen.Id("s").Dot("Zero").Call(jen.Id("res")),
			)),
		),
	)
	f.Line()
	f.Func().Id("Test" + suite).Params(jen.Id("t").Op("*").Qual("testing", "T")).Block(
		jen.Qual(suitePath, "Run").Call(jen.Id("t"), jen.New(jen.Id(suite))),
	)

	return f
}
