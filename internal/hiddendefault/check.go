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
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/pattern"
)

// The rules, by the name that a finding reports.
const (
	// ruleName is a constant or a variable at the level of the package
	// whose name starts with default or fallback, with a constant value.
	ruleName = "name"
	// ruleZero is an if that puts a constant in place of a number that is
	// zero, or zero or less, and a cmp.Or whose last value is a number, a
	// duration or a name of a default.
	ruleZero = "zero"
)

// allow is the comment that keeps a finding, with its reason after it: a
// value that is not a setting, such as the default of a flag, a fact of the
// host or a name.
const allow = "//hiddendefault:allow "

// named is the name of a value that ruleName reads.
var named = pattern.New(`^(?i)(default|fallback)`)

// skipped are the directories that the check does not read: the modules of
// their own, the generated code, the UI and the integration suite.
var skipped = []string{
	".git",
	".worktrees",
	"node_modules",
	"ui",
	"docs",
	"examples",
	"test",
	"testdata",
	"gen",
	"mocks",
}

// finding is one break of a rule.
type finding struct {
	pos  token.Position
	rule string
	what string
}

// String is the finding as one line: its position, its rule and what broke it.
func (f finding) String() string {
	return fmt.Sprintf("%s: %s: %s", f.pos, f.rule, f.what)
}

// run checks each Go file of vfs under root that is not a test or
// generated, and writes each finding to w. It returns 0 when it finds
// nothing, and 1 when it finds a default or cannot read the tree.
func run(
	vfs avfs.VFS,
	root string,
	w io.Writer,
) int {
	found, err := check(vfs, root)
	if err != nil {
		//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
		fmt.Fprintln(w, "hiddendefault:", err)

		return 1
	}
	for _, f := range found {
		//nolint:errcheck // as above
		fmt.Fprintln(w, f.String())
	}
	if len(found) == 0 {
		return 0
	}
	//nolint:errcheck // as above
	fmt.Fprintln(
		w,
		"hiddendefault: give each value a config key, with its default in the owner of its section, "+
			"or delete it. A value that is not a setting takes "+strings.TrimSpace(
			allow,
		)+" <reason>.",
	)

	return 1
}

// check is each finding of the Go files of vfs under root.
func check(
	vfs avfs.VFS,
	root string,
) ([]finding, error) {
	var found []finding
	fset := token.NewFileSet()
	err := vfs.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != root && slices.Contains(skipped, d.Name()):
			return fs.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") ||
			strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".gen.go"):
			return nil
		}
		src, err := avfs.ReadFile(vfs, path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil {
			return err
		}
		if !ast.IsGenerated(f) {
			found = append(found, checkFile(fset, f)...)
		}

		return nil
	})

	return found, err
}

// checkFile is each finding of f that no allow comment keeps.
func checkFile(
	fset *token.FileSet,
	f *ast.File,
) []finding {
	allowed := map[int]bool{}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, allow) &&
				strings.TrimSpace(strings.TrimPrefix(c.Text, allow)) != "" {
				// The comment keeps the line after it, and its own line.
				line := fset.Position(c.Pos()).Line
				allowed[line], allowed[line+1] = true, true
			}
		}
	}
	var found []finding
	add := func(n ast.Node, rule, what string) {
		pos := fset.Position(n.Pos())
		if !allowed[pos.Line] {
			found = append(found, finding{pos: pos, rule: rule, what: what})
		}
	}
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || (g.Tok != token.CONST && g.Tok != token.VAR) {
			continue
		}
		for _, spec := range g.Specs {
			v := spec.(*ast.ValueSpec)
			for i, name := range v.Names {
				if named.MatchString(name.Name) && i < len(v.Values) && literal(v.Values[i]) {
					add(name, ruleName, name.Name+" is a default in the code")
				}
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.IfStmt:
			if x, ok := zeroFallback(n); ok {
				add(n, ruleZero, "a zero "+x+" becomes a value of the code")
			}
		case *ast.CallExpr:
			if orFallback(n) {
				add(n, ruleZero, "cmp.Or puts a value of the code in place of a zero")
			}
		}

		return true
	})

	return found
}

// zeroFallback is the name of what s sets, and true, when s is
// if x == 0 { x = c } or if x <= 0 { x = c }, with c a constant.
func zeroFallback(
	s *ast.IfStmt,
) (string, bool) {
	cond, ok := s.Cond.(*ast.BinaryExpr)
	if !ok || s.Init != nil || s.Else != nil || len(s.Body.List) != 1 ||
		(cond.Op != token.EQL && cond.Op != token.LEQ) {
		return "", false
	}
	if zero, ok := cond.Y.(*ast.BasicLit); !ok || zero.Value != "0" {
		return "", false
	}
	set, ok := s.Body.List[0].(*ast.AssignStmt)
	if !ok || set.Tok != token.ASSIGN || len(set.Lhs) != 1 || len(set.Rhs) != 1 {
		return "", false
	}
	x := nameOf(cond.X)
	if x == "" || x != nameOf(set.Lhs[0]) || !constant(set.Rhs[0]) {
		return "", false
	}

	return x, true
}

// orFallback reports whether call is cmp.Or with a last value that is a
// number, a duration or a name of a default, such as cmp.Or(limit, 20).
func orFallback(
	call *ast.CallExpr,
) bool {
	if nameOf(call.Fun) != "cmp.Or" || len(call.Args) < 2 {
		return false
	}
	switch last := call.Args[len(call.Args)-1].(type) {
	case *ast.BasicLit:
		return last.Kind == token.INT || last.Kind == token.FLOAT
	case *ast.Ident:
		return named.MatchString(last.Name)
	case *ast.SelectorExpr:
		return named.MatchString(last.Sel.Name) || literal(last)
	case *ast.BinaryExpr:
		return literal(last)
	}

	return false
}

// nameOf is e as text when it is a name or a field, such as a.b, or "".
func nameOf(
	e ast.Expr,
) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x := nameOf(e.X); x != "" {
			return x + "." + e.Sel.Name
		}
	}

	return ""
}

// literal reports whether e is a value that the code writes out: a number,
// a text, a unit of time such as time.Minute, a conversion of one, or an
// operation on them.
func literal(
	e ast.Expr,
) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.SelectorExpr:
		pkg, ok := e.X.(*ast.Ident)

		return ok && pkg.Name == "time"
	case *ast.ParenExpr:
		return literal(e.X)
	case *ast.UnaryExpr:
		return literal(e.X)
	case *ast.BinaryExpr:
		return literal(e.X) && literal(e.Y)
	case *ast.CallExpr:
		return len(e.Args) == 1 && conversion(e.Fun) && literal(e.Args[0])
	}

	return false
}

// constant is literal, or a name of a constant, such as DefaultLimit or
// exec.DefaultTimeout, or an operation on them.
func constant(
	e ast.Expr,
) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name != "nil" && e.Name != "true" && e.Name != "false"
	case *ast.SelectorExpr:
		return nameOf(e) != ""
	case *ast.ParenExpr:
		return constant(e.X)
	case *ast.BinaryExpr:
		return constant(e.X) && constant(e.Y)
	case *ast.CallExpr:
		return len(e.Args) == 1 && conversion(e.Fun) && constant(e.Args[0])
	}

	return literal(e)
}

// conversion reports whether fun is a type that a number converts to, such
// as int or time.Duration.
func conversion(
	fun ast.Expr,
) bool {
	switch fun := fun.(type) {
	case *ast.Ident:
		return slices.Contains(
			[]string{"int", "int32", "int64", "uint", "uint32", "uint64", "float64"},
			fun.Name,
		)
	case *ast.SelectorExpr:
		return nameOf(fun) == "time.Duration"
	}

	return false
}
