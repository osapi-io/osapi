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
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// directive starts a comment that states an exception to a rule:
// //testshape:allow <rule> <reason>. In the doc or the body of a function
// it covers that function. Elsewhere it covers the file.
const directive = "//testshape:allow "

// The rules that a directive names.
const (
	ruleMethod  = "method"
	ruleMessage = "message"
	ruleRunner  = "runner"
	ruleTable   = "table"
	ruleSuite   = "suite"
	ruleEntry   = "entry"
	ruleSetter  = "setter"
	// ruleWarning is a finding that does not fail the check.
	ruleWarning = "warning"
)

// rules are the rules that a directive can name.
var rules = map[string]bool{
	ruleMethod: true, ruleMessage: true, ruleRunner: true, ruleTable: true, ruleSuite: true,
	ruleEntry: true, ruleSetter: true,
}

// httpSuffixes are the suffixes of a test method that tests a function
// through the HTTP stack, which CONTRIBUTING.md names.
var httpSuffixes = []string{"HTTP", "RBACHTTP"}

// arity is the number of arguments of each testify assertion before its
// message, with no testing.T: a call with more has a custom message. Fail
// and FailNow take a message as their argument, so they are not here.
var arity = map[string]int{
	"Condition":           1,
	"Contains":            2,
	"DirExists":           1,
	"ElementsMatch":       2,
	"Empty":               1,
	"Equal":               2,
	"EqualError":          2,
	"EqualExportedValues": 2,
	"EqualValues":         2,
	"Error":               1,
	"ErrorAs":             2,
	"ErrorContains":       2,
	"ErrorIs":             2,
	"Eventually":          3,
	"EventuallyWithT":     3,
	"Exactly":             2,
	"False":               1,
	"FileExists":          1,
	"Greater":             2,
	"GreaterOrEqual":      2,
	"Implements":          2,
	"InDelta":             3,
	"InDeltaMapValues":    3,
	"HTTPBodyContains":    5,
	"HTTPBodyNotContains": 5,
	"HTTPError":           4,
	"HTTPRedirect":        4,
	"HTTPStatusCode":      5,
	"HTTPSuccess":         4,
	"InDeltaSlice":        3,
	"InEpsilon":           3,
	"InEpsilonSlice":      3,
	"IsDecreasing":        1,
	"IsIncreasing":        1,
	"IsNonDecreasing":     1,
	"IsNonIncreasing":     1,
	"IsNotType":           2,
	"IsType":              2,
	"JSONEq":              2,
	"Len":                 2,
	"Less":                2,
	"LessOrEqual":         2,
	"Negative":            1,
	"Never":               3,
	"Nil":                 1,
	"NoDirExists":         1,
	"NoError":             1,
	"NoFileExists":        1,
	"NotContains":         2,
	"NotElementsMatch":    2,
	"NotEmpty":            1,
	"NotEqual":            2,
	"NotEqualValues":      2,
	"NotErrorAs":          2,
	"NotErrorIs":          2,
	"NotImplements":       2,
	"NotNil":              1,
	"NotPanics":           1,
	"NotRegexp":           2,
	"NotSame":             2,
	"NotSubset":           2,
	"NotZero":             1,
	"Panics":              1,
	"PanicsWithError":     2,
	"PanicsWithValue":     2,
	"Positive":            1,
	"Regexp":              2,
	"Same":                2,
	"Subset":              2,
	"True":                1,
	"WithinDuration":      3,
	"WithinRange":         3,
	"YAMLEq":              2,
	"Zero":                1,
}

// testify is the import path of the packages of testify whose functions
// take a testing.T first.
var testify = map[string]string{
	"github.com/stretchr/testify/assert":  "assert",
	"github.com/stretchr/testify/require": "require",
}

// skipDirs are the directories that hold no Go test of the repository.
var skipDirs = map[string]bool{
	"node_modules": true,
	"testdata":     true,
	"vendor":       true,
	"ui":           true,
	"docs":         true,
}

// finding is one break of a rule.
type finding struct {
	pos  token.Position
	rule string
	text string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d: %s", f.pos.Filename, f.pos.Line, f.text)
}

// check reads each test file under root and returns each break of the
// rules, in the order of the files and their lines. The file names are
// relative to root.
func check(
	root string,
) ([]finding, error) {
	dirs := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (skipDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}

			return nil
		}
		if strings.HasSuffix(path, ".go") {
			dirs[filepath.Dir(path)] = append(dirs[filepath.Dir(path)], path)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []finding
	for _, files := range dirs {
		found, err := checkDir(root, files)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].pos.Filename != out[j].pos.Filename {
			return out[i].pos.Filename < out[j].pos.Filename
		}

		return out[i].pos.Line < out[j].pos.Line
	})

	return out, nil
}

// checkDir checks the test files of one directory against the names of the
// functions of its other files.
func checkDir(
	root string,
	files []string,
) ([]finding, error) {
	fset := token.NewFileSet()
	funcs := map[string]bool{}
	var tests []*ast.File
	for _, path := range files {
		f, err := parser.ParseFile(
			fset,
			path,
			nil,
			parser.ParseComments|parser.SkipObjectResolution,
		)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(path, "_test.go") {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					funcs[exported(fd.Name.Name)] = true
					// A test of a method may name its type too.
					if t := recvType(fd); t != "" {
						funcs[exported(t)+exported(fd.Name.Name)] = true
					}
				}
			}

			continue
		}
		tests = append(tests, f)
	}
	var out []finding
	for _, f := range tests {
		out = append(out, checkFile(fset, f, funcs)...)
	}
	for i := range out {
		// Each path is under root, so it has a relative path.
		//nolint:errcheck // see above
		rel, _ := filepath.Rel(root, out[i].pos.Filename)
		out[i].pos.Filename = filepath.ToSlash(rel)
	}

	return out, nil
}

// recvType is the name of the type of the receiver of fd, or empty for a
// function.
func recvType(
	fd *ast.FuncDecl,
) string {
	if fd.Recv == nil {
		return ""
	}
	t := fd.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if idx, ok := t.(*ast.IndexExpr); ok {
		t = idx.X
	}
	if idx, ok := t.(*ast.IndexListExpr); ok {
		t = idx.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}

	return ""
}

// exported is name with its first letter in upper case, as the name of
// its test method has it.
func exported(
	name string,
) string {
	r := []rune(name)
	r[0] = unicode.ToUpper(r[0])

	return string(r)
}

// checkFile returns the breaks of the rules in one test file.
func checkFile(
	fset *token.FileSet,
	f *ast.File,
	funcs map[string]bool,
) []finding {
	allowed, warnings := exceptions(fset, f)
	pkgs := map[string]bool{}
	for _, imp := range f.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		name, ok := testify[path]
		if !ok {
			continue
		}
		if imp.Name != nil {
			name = imp.Name.Name
		}
		pkgs[name] = true
	}
	fields, others := assertionFields(f, pkgs)
	// A first pass finds each field that a function sets to an asserter,
	// such as s.r = s.Require() in SetupTest, which the other functions
	// read.
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
			messages(fd, pkgs, fields, others)
		}
	}
	out := warnings
	if !allowed.file[ruleSuite] {
		if second := secondSuite(f); second != nil {
			out = append(out, finding{
				pos:  fset.Position(second.Pos()),
				rule: ruleSuite,
				text: fmt.Sprintf("%s is a second suite in the file: put it in a test file of "+
					"its own, named for what it tests", second.Name),
			})
		}
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		if !allowed.covers(ruleEntry, fd) && isTest(fd) &&
			fset.Position(fd.Type.Func).Line != fset.Position(fd.Body.Lbrace).Line {
			out = append(out, finding{
				pos:  fset.Position(fd.Name.Pos()),
				rule: ruleEntry,
				text: fmt.Sprintf("%s is on more than one line: write a test entry point on "+
					"one line, as go test shows it", fd.Name.Name),
			})
		}
		if !allowed.covers(ruleSetter, fd) &&
			strings.HasSuffix(
				fset.Position(f.Package).Filename,
				"export_test.go",
			) && givesRestore(fd) {
			out = append(out, finding{
				pos:  fset.Position(fd.Name.Pos()),
				rule: ruleSetter,
				text: fmt.Sprintf("%s gives back a func that puts the value back: return nothing, "+
					"add Reset%s, and call it from TearDownSubTest or TearDownTest",
					fd.Name.Name, strings.TrimPrefix(fd.Name.Name, "Set")),
			})
		}
		if !allowed.covers(ruleRunner, fd) && notRunner(fd) {
			out = append(out, finding{
				pos:  fset.Position(fd.Name.Pos()),
				rule: ruleRunner,
				text: fmt.Sprintf("%s is not a suite runner: put its cases in a table of a "+
					"method of a suite, and run the suite with suite.Run", fd.Name.Name),
			})
		}
		if !allowed.covers(ruleTable, fd) && noTable(fd) {
			out = append(out, finding{
				pos:  fset.Position(fd.Name.Pos()),
				rule: ruleTable,
				text: fmt.Sprintf("%s has no table: put its cases in a table, with "+
					"validateFunc rows", fd.Name.Name),
			})
		}
		if !allowed.covers(ruleMethod, fd) {
			if text := methodName(fd, funcs); text != "" {
				out = append(
					out,
					finding{pos: fset.Position(fd.Name.Pos()), rule: ruleMethod, text: text},
				)
			}
		}
		if allowed.covers(ruleMessage, fd) {
			continue
		}
		for _, call := range messages(fd, pkgs, fields, others) {
			out = append(out, finding{
				pos:  fset.Position(call.Pos()),
				rule: ruleMessage,
				text: "a custom assertion message: remove it, the name of the test or of its row tells what failed",
			})
		}
	}

	return out
}

// allowed are the exceptions that a file states: the rules that cover the
// whole file, and the ones that cover each span of a function.
type allowed struct {
	file  map[string]bool
	funcs []span
}

type span struct {
	rule string
	pos  token.Pos
}

// covers is whether an exception covers rule in fd.
func (a allowed) covers(
	rule string,
	fd *ast.FuncDecl,
) bool {
	if a.file[rule] {
		return true
	}
	for _, s := range a.funcs {
		if s.rule == rule && s.pos == fd.Pos() {
			return true
		}
	}

	return false
}

// exceptions reads each directive of f. A directive with no rule that it
// knows, or with no reason, states no exception.
func exceptions(
	fset *token.FileSet,
	f *ast.File,
) (allowed, []finding) {
	a := allowed{file: map[string]bool{}}
	var warnings []finding
	for _, g := range f.Comments {
		for _, c := range g.List {
			rest, ok := strings.CutPrefix(c.Text, directive)
			if !ok {
				continue
			}
			rule, reason, _ := strings.Cut(strings.TrimSpace(rest), " ")
			if !rules[rule] || strings.TrimSpace(reason) == "" {
				continue
			}
			if fd := enclosing(f, c.Pos()); fd != nil {
				a.funcs = append(a.funcs, span{rule: rule, pos: fd.Pos()})
				continue
			}
			a.file[rule] = true
			// A directive for the whole file is before the package clause.
			// One after it is most often the doc of a function that a blank
			// line cut off.
			if c.Pos() > f.Package {
				warnings = append(warnings, finding{
					pos:  fset.Position(c.Pos()),
					rule: ruleWarning,
					text: "the exception covers the whole file: to cover one function, " +
						"put it in the doc of the function, with no blank line; to cover " +
						"the file, put it before the package clause",
				})
			}
		}
	}

	return a, warnings
}

// enclosing is the function whose doc or body holds pos, or nil.
func enclosing(
	f *ast.File,
	pos token.Pos,
) *ast.FuncDecl {
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		start := fd.Pos()
		if fd.Doc != nil {
			start = fd.Doc.Pos()
		}
		if pos >= start && pos < fd.End() {
			return fd
		}
	}

	return nil
}

// secondSuite is the second type of f that embeds suite.Suite, or nil.
func secondSuite(
	f *ast.File,
) *ast.Ident {
	n := 0
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, sp := range gd.Specs {
			ts, ok := sp.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || !embedsSuite(st) {
				continue
			}
			if n++; n == 2 {
				return ts.Name
			}
		}
	}

	return nil
}

// embedsSuite is whether st embeds suite.Suite.
func embedsSuite(
	st *ast.StructType,
) bool {
	for _, field := range st.Fields.List {
		sel, ok := field.Type.(*ast.SelectorExpr)
		if ok && len(field.Names) == 0 && sel.Sel.Name == "Suite" {
			return true
		}
	}

	return false
}

// givesRestore is whether fd is a setter, a function whose name starts
// with Set, that gives back a func() that puts the value back.
func givesRestore(
	fd *ast.FuncDecl,
) bool {
	if fd.Recv != nil || !strings.HasPrefix(fd.Name.Name, "Set") || fd.Type.Results == nil ||
		len(fd.Type.Results.List) != 1 {
		return false
	}
	ft, ok := fd.Type.Results.List[0].Type.(*ast.FuncType)

	return ok && ft.Params.NumFields() == 0 && ft.Results == nil
}

// isTest is whether fd is an entry point that go test calls: a function
// whose name starts with Test, TestMain too.
func isTest(
	fd *ast.FuncDecl,
) bool {
	return fd.Recv == nil && strings.HasPrefix(fd.Name.Name, "Test")
}

// notRunner is whether fd is a test function, which go test runs, that
// does more than run a suite: suite.Run, after t.Parallel() or not.
// TestMain is not a test.
func notRunner(
	fd *ast.FuncDecl,
) bool {
	if !isTest(fd) || fd.Name.Name == "TestMain" {
		return false
	}
	stmts := fd.Body.List
	if len(stmts) == 2 && isCall(stmts[0], "Parallel") {
		stmts = stmts[1:]
	}

	return len(stmts) != 1 || !isCall(stmts[0], "Run")
}

// isCall is whether st is a call of a method or a function named name.
func isCall(
	st ast.Stmt,
	name string,
) bool {
	es, ok := st.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == name
}

// noTable is whether fd is a test method of a suite with no table: no
// range, and no call that takes a slice of cases, as the runner of the
// generated HTTP tests does. A method that ranges over a registry or a
// tree has no input of its own, and passes.
func noTable(
	fd *ast.FuncDecl,
) bool {
	if fd.Recv == nil || !strings.HasPrefix(fd.Name.Name, "Test") ||
		fd.Type.Params.NumFields() != 0 || !isSuite(fd.Recv.List[0].Type) {
		return false
	}
	table := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.RangeStmt:
			table = true
		case *ast.CallExpr:
			for _, a := range n.Args {
				cl, ok := a.(*ast.CompositeLit)
				if !ok {
					continue
				}
				if at, ok := cl.Type.(*ast.ArrayType); ok && at.Len == nil && len(cl.Elts) > 0 {
					table = true
				}
			}
		}

		return !table
	})

	return !table
}

// methodName is why a test method of a suite is a second method for one
// function, or empty when it is not: its name is Test, the name of a
// function of the package and a suffix, and no function has its full name.
func methodName(
	fd *ast.FuncDecl,
	funcs map[string]bool,
) string {
	if fd.Recv == nil || fd.Type.Params.NumFields() != 0 {
		return ""
	}
	name, ok := strings.CutPrefix(fd.Name.Name, "Test")
	if !ok || name == "" || funcs[name] {
		return ""
	}
	for _, suffix := range httpSuffixes {
		if base, ok := strings.CutSuffix(name, suffix); ok && funcs[base] {
			return ""
		}
	}
	base := ""
	for f := range funcs {
		rest, ok := strings.CutPrefix(name, f)
		if !ok || rest == "" || len(f) <= len(base) {
			continue
		}
		if r := []rune(rest)[0]; unicode.IsUpper(r) || unicode.IsDigit(r) || r == '_' {
			base = f
		}
	}
	if base == "" {
		return ""
	}

	return fmt.Sprintf(
		"%s is a second test method for %s: make each of its cases a row of the table of Test%s",
		fd.Name.Name, base, base,
	)
}

// messages are the testify assertions in fd that have a custom message:
// more arguments than the assertion takes, or its f form.
//
// others are the fields of the file whose type is not an asserter, so a
// field of that name is not one.
func messages(
	fd *ast.FuncDecl,
	pkgs map[string]bool,
	fields map[string]bool,
	others map[string]bool,
) []*ast.CallExpr {
	asserters := suiteNames(fd.Recv, fd.Type, pkgs)
	isA := func(x ast.Expr) bool { return isAsserter(x, asserters, fields, others, pkgs) }
	var out []*ast.CallExpr
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			// r := s.Require(), r := require.New(t), and h.r = s.Require().
			for i, rhs := range n.Rhs {
				if !isA(rhs) {
					continue
				}
				switch lhs := n.Lhs[i].(type) {
				case *ast.Ident:
					asserters[lhs.Name] = true
				case *ast.SelectorExpr:
					fields[lhs.Sel.Name] = true
				}
			}
		case *ast.ValueSpec:
			// var r = s.Require(), and var r *require.Assertions.
			for i, name := range n.Names {
				if isAssertions(n.Type, pkgs) || (i < len(n.Values) && isA(n.Values[i])) {
					asserters[name.Name] = true
				}
			}
		case *ast.FuncLit:
			// func(r *require.Assertions) and func(s *PSuite).
			for name := range suiteNames(nil, n.Type, pkgs) {
				asserters[name] = true
			}
		case *ast.KeyValueExpr:
			// helper{r: s.Require()}.
			if key, ok := n.Key.(*ast.Ident); ok && isA(n.Value) {
				fields[key.Name] = true
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || n.Ellipsis.IsValid() {
				return true
			}
			name := sel.Sel.Name
			base, fForm := strings.CutSuffix(name, "f")
			want, known := arity[name]
			if !known && fForm {
				_, known = arity[base]
			}
			if !known {
				return true
			}
			switch {
			case isPkg(sel.X, pkgs):
				want++
			case isA(sel.X):
			default:
				return true
			}
			if (fForm && arity[name] == 0) || len(n.Args) > want {
				out = append(out, n)
			}
		}

		return true
	})

	return out
}

// suiteNames are the receiver recv and the parameters of ft whose type is
// an asserter: a suite, whose type name ends in Suite, or the Assertions of
// testify.
func suiteNames(
	recv *ast.FieldList,
	ft *ast.FuncType,
	pkgs map[string]bool,
) map[string]bool {
	names := map[string]bool{}
	var fields []*ast.Field
	if recv != nil {
		fields = append(fields, recv.List...)
	}
	fields = append(fields, ft.Params.List...)
	for _, f := range fields {
		if !isSuite(f.Type) && !isAssertions(f.Type, pkgs) {
			continue
		}
		for _, n := range f.Names {
			names[n.Name] = true
		}
	}

	return names
}

// isSuite is whether t is a suite: a type, or a pointer to one, whose name
// ends in Suite.
func isSuite(
	t ast.Expr,
) bool {
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	var typeName string
	switch t := t.(type) {
	case *ast.Ident:
		typeName = t.Name
	case *ast.SelectorExpr:
		typeName = t.Sel.Name
	}

	return strings.HasSuffix(typeName, "Suite")
}

// isPkg is whether x names a package of testify whose functions take a
// testing.T first.
func isPkg(
	x ast.Expr,
	pkgs map[string]bool,
) bool {
	id, ok := x.(*ast.Ident)

	return ok && pkgs[id.Name]
}

// assertionFields are the fields of the structs of f whose type is the
// Assertions of testify, and the others: the fields whose type is neither
// that nor a suite.
func assertionFields(
	f *ast.File,
	pkgs map[string]bool,
) (map[string]bool, map[string]bool) {
	fields := map[string]bool{}
	others := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if st, ok := n.(*ast.StructType); ok {
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					switch {
					case isAssertions(field.Type, pkgs):
						fields[name.Name] = true
					case !isSuite(field.Type):
						others[name.Name] = true
					}
				}
			}
		}

		return true
	})

	return fields, others
}

// isAssertions is whether t is *assert.Assertions or *require.Assertions.
func isAssertions(
	t ast.Expr,
	pkgs map[string]bool,
) bool {
	star, ok := t.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == "Assertions" && isPkg(sel.X, pkgs)
}

// isAsserter is whether x is a value whose methods are the assertions: a
// suite, its Require or Assert, what require.New or assert.New makes, or a
// field that holds one of them.
func isAsserter(
	x ast.Expr,
	asserters map[string]bool,
	fields map[string]bool,
	others map[string]bool,
	pkgs map[string]bool,
) bool {
	switch x := x.(type) {
	case *ast.Ident:
		return asserters[x.Name]
	case *ast.SelectorExpr:
		return fields[x.Sel.Name] && !others[x.Sel.Name]
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		switch sel.Sel.Name {
		case "Require", "Assert":
			return len(x.Args) == 0 && isAsserter(sel.X, asserters, fields, others, pkgs)
		case "New":
			return isPkg(sel.X, pkgs)
		}
	}

	return false
}

// known are the breaks of the rules that the repository had when the check
// came, which their issues remove: the number of custom messages of each
// file, and each second test method, as "method <file> <name>".
type known struct {
	messages map[string]int
	methods  map[string]bool
}

// parseKnown reads the known list: a line is "message <file> <count>" or
// "method <file> <name>", and a line that starts with # is a comment.
func parseKnown(
	text string,
) (known, error) {
	k := known{messages: map[string]int{}, methods: map[string]bool{}}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return known{}, fmt.Errorf("known.txt:%d: want <rule> <file> <value>", i+1)
		}
		switch fields[0] {
		case ruleMessage:
			n, err := strconv.Atoi(fields[2])
			if err != nil || n < 1 {
				return known{}, fmt.Errorf("known.txt:%d: the count is not a number above 0", i+1)
			}
			k.messages[fields[1]] = n
		case ruleMethod:
			k.methods[line] = true
		default:
			return known{}, fmt.Errorf("known.txt:%d: no rule %q", i+1, fields[0])
		}
	}

	return k, nil
}

// methodOf is the name of the test method of a finding of the method rule.
func methodOf(
	f finding,
) string {
	name, _, _ := strings.Cut(f.text, " ")

	return name
}

// run checks the repository under root and writes to w each finding that
// the known list does not hold, and each entry of the list that no finding
// matches. It returns the exit code.
func run(
	root string,
	list string,
	w io.Writer,
) int {
	k, err := parseKnown(list)
	if err != nil {
		//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
		fmt.Fprintln(w, "testshape:", err)

		return 1
	}
	found, err := check(root)
	if err != nil {
		//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
		fmt.Fprintln(w, "testshape:", err)

		return 1
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	var bad, warnings []string
	for _, f := range found {
		switch {
		case f.rule == ruleWarning:
			warnings = append(warnings, "warning: "+f.String())
		case f.rule == ruleMessage && k.messages[f.pos.Filename] > 0:
			counts[f.pos.Filename]++
		case k.methods[f.rule+" "+f.pos.Filename+" "+methodOf(f)]:
			seen[f.rule+" "+f.pos.Filename+" "+methodOf(f)] = true
		default:
			bad = append(bad, f.String())
		}
	}
	for file, n := range k.messages {
		switch m := counts[file]; {
		case m > n:
			bad = append(bad, fmt.Sprintf(
				"%s has %d custom messages, and known.txt holds %d: remove the message that you added",
				file,
				m,
				n,
			))
		case m == 0:
			bad = append(bad, fmt.Sprintf(
				"%s has no custom message, and known.txt holds %d: remove its line", file, n))
		case m < n:
			bad = append(bad, fmt.Sprintf(
				"%s has %d custom messages, and known.txt holds %d: lower the count to %d",
				file, m, n, m))
		}
	}
	for m := range k.methods {
		if seen[m] {
			continue
		}
		_, name, _ := strings.Cut(m, " ")
		bad = append(bad, fmt.Sprintf(
			"known.txt has the method %s, and it is not a second test method: remove the line",
			name,
		))
	}
	for _, wn := range warnings {
		//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
		fmt.Fprintln(w, wn)
	}
	if len(bad) == 0 {
		return 0
	}
	sort.Strings(bad)
	for _, b := range bad {
		//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
		fmt.Fprintln(w, b)
	}
	//nolint:errcheck // a write of the report that fails has nothing to tell, and the exit code tells the result
	fmt.Fprintln(w, "See Test file conventions in CONTRIBUTING.md. A file states an exception "+
		"with "+strings.TrimSpace(directive)+" <rule> <reason>.")

	return 1
}
