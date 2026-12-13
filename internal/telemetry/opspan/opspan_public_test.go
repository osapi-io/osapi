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

package opspan_test

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

type OpSpanPublicTestSuite struct {
	suite.Suite

	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestOpSpanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(OpSpanPublicTestSuite))
}

func (s *OpSpanPublicTestSuite) SetupSubTest() {
	s.recorder = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *OpSpanPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// TestOperation opens an operation's span under the caller's, with its
// attributes, and gives the caller a context whose calls are its children.
func (s *OpSpanPublicTestSuite) TestOperation() {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "when the operation succeeds leaves the status unset", code: codes.Unset},
		{
			name: "when the operation fails marks the span as an error",
			err:  errors.New("kv down"),
			code: codes.Error,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, request := otel.Tracer("test").Start(context.Background(), "GET /api/x")
			opCtx, span := opspan.Start(ctx, "osapi-test", "x.list", attribute.Int("x.count", 2))
			_, child := otel.Tracer("test").Start(opCtx, "kv.keys")
			child.End()
			s.Equal(tc.err, opspan.End(span, tc.err), "End returns the error it was given")
			request.End()

			byName := map[string]sdktrace.ReadOnlySpan{}
			for _, sp := range s.recorder.Ended() {
				byName[sp.Name()] = sp
			}
			op := byName["x.list"]
			s.Require().NotNil(op)
			s.Equal(request.SpanContext().SpanID(), op.Parent().SpanID())
			s.Equal(op.SpanContext().SpanID(), byName["kv.keys"].Parent().SpanID())
			s.Equal("osapi-test", op.InstrumentationScope().Name)
			s.Contains(op.Attributes(), attribute.Int("x.count", 2))
			s.Equal(tc.code, op.Status().Code)
		})
	}
}

// TestOutsideATrace opens no span for an operation with no trace around it,
// such as a metrics refresh: it would start a trace of its own each time.
func (s *OpSpanPublicTestSuite) TestOutsideATrace() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the context has no span opens none",
			validateFunc: func() {
				ctx, span := opspan.Start(context.Background(), "osapi-test", "agent.list")
				s.False(span.SpanContext().IsValid())
				s.Equal(context.Background(), ctx)
				s.NoError(opspan.End(span, nil))
				s.Empty(s.recorder.Ended())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRoot opens a span with no trace around it: the root of work that no
// request started, such as a join over NATS or a timer's pass.
func (s *OpSpanPublicTestSuite) TestRoot() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the context has no span opens a root",
			validateFunc: func() {
				_, span := opspan.Root(context.Background(), "osapi-test", "join.receive",
					attribute.String("osapi.x", "y"))
				s.True(span.SpanContext().IsValid())
				s.NoError(opspan.End(span, nil))
				s.Require().Len(s.recorder.Ended(), 1)
				got := s.recorder.Ended()[0]
				s.Equal("join.receive", got.Name())
				s.False(got.Parent().IsValid())
				s.Contains(got.Attributes(), attribute.String("osapi.x", "y"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// opspanPath is the import path of opspan.
const opspanPath = "github.com/osapi-io/osapi/internal/telemetry/opspan"

// repoRoot is the root of the repository, from this package.
const repoRoot = "../../.."

// exceptions are the functions, as file:function, whose span ends in a
// way that the check does not follow, each with the reason.
var exceptions = map[string]string{}

// TestEnds: each span that opspan.Start or opspan.Root opens ends with
// opspan.End, in a defer or on each way out of the block of the span
// (CONTRIBUTING.md, Audit and spans). A function that returns the span
// gives it to its caller, which ends it. spancheck sees only the calls of
// a tracer, so this test checks the callers of opspan.
func (s *OpSpanPublicTestSuite) TestEnds() {
	tests := []struct {
		name         string
		src          string
		validateFunc func(problems []string)
	}{
		{
			name: "when a defer ends the span there is no problem",
			src: `func f(ctx context.Context) (err error) {
	ctx, span := opspan.Start(ctx, "t", "op")
	defer func() { _ = opspan.End(span, err) }()
	return use(ctx)
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when each return ends the span there is no problem",
			src: `func f(ctx context.Context) (int, error) {
	ctx, span := opspan.Root(ctx, "t", "op")
	n, err := use(ctx)
	if err != nil {
		return 0, opspan.End(span, err)
	}
	return n, opspan.End(span, nil)
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when the span ends before the returns there is no problem",
			src: `func f(ctx context.Context) {
	ctx, span := opspan.Start(ctx, "t", "op")
	err := use(ctx)
	_ = opspan.End(span, err)
	if err != nil {
		return
	}
	more()
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when an End in a nested block comes before its return there is no problem",
			src: `func f(ctx context.Context, items []int) {
	ctx, span := opspan.Root(ctx, "t", "op")
	for _, i := range items {
		if err := use(ctx, i); err != nil {
			_ = opspan.End(span, err)
			return
		}
	}
	_ = opspan.End(span, nil)
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when the function returns the span its caller ends it",
			src: `func f(ctx context.Context) (context.Context, trace.Span) {
	ctx, span := opspan.Start(ctx, "t", "op")
	return ctx, span
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when no End ends the span it is a problem",
			src: `func f(ctx context.Context) error {
	ctx, span := opspan.Start(ctx, "t", "op")
	span.SetAttributes()
	return use(ctx)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: no opspan.End ends the span of opspan.Start on each way out",
				}, problems)
			},
		},
		{
			name: "when one return does not end the span it is a problem",
			src: `func f(ctx context.Context) error {
	ctx, span := opspan.Root(ctx, "t", "op")
	if err := use(ctx); err != nil {
		return err
	}
	return opspan.End(span, nil)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: no opspan.End ends the span of opspan.Root on each way out",
				}, problems)
			},
		},
		{
			name: "when the block ends with no End it is a problem",
			src: `func f(ctx context.Context) {
	for range 3 {
		ctx, span := opspan.Root(ctx, "t", "op")
		use(ctx)
	}
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:7:3: f: no opspan.End ends the span of opspan.Root on each way out",
				}, problems)
			},
		},
		{
			name: "when a defer ends a later span of the same name the first is a problem",
			src: `func f(ctx context.Context, ok bool) {
	if ok {
		ctx, span := opspan.Start(ctx, "t", "a")
		use(ctx, span)
	}
	ctx, span := opspan.Start(ctx, "t", "b")
	defer func() { _ = opspan.End(span, nil) }()
	use(ctx)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:7:3: f: no opspan.End ends the span of opspan.Start on each way out",
				}, problems)
			},
		},
		{
			name: "when a defer ends a span of its own with the same name it is a problem",
			src: `func f(ctx context.Context) {
	ctx, span := opspan.Start(ctx, "t", "a")
	defer func() {
		_, span := opspan.Root(context.Background(), "t", "b")
		_ = opspan.End(span, nil)
	}()
	use(ctx)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: no opspan.End ends the span of opspan.Start on each way out",
				}, problems)
			},
		},
		{
			name: "when a return before the return of the span does not end it it is a problem",
			src: `func f(ctx context.Context, bad bool) (context.Context, trace.Span) {
	ctx, span := opspan.Start(ctx, "t", "a")
	if bad {
		return nil, nil
	}
	return ctx, span
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: no opspan.End ends the span of opspan.Start on each way out",
				}, problems)
			},
		},
		{
			name: "when a continue comes before the End it is a problem",
			src: `func f(ctx context.Context) {
	for i := range 3 {
		ctx, span := opspan.Root(ctx, "t", "op")
		if i == 0 {
			continue
		}
		use(ctx)
		_ = opspan.End(span, nil)
	}
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:7:3: f: no opspan.End ends the span of opspan.Root on each way out",
				}, problems)
			},
		},
		{
			name: "when a goto leaves the block before the End it is a problem",
			src: `func f(ctx context.Context) {
	{
		ctx, span := opspan.Root(ctx, "t", "op")
		if use(ctx) {
			goto out
		}
		_ = opspan.End(span, nil)
	}
out:
	more()
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:7:3: f: no opspan.End ends the span of opspan.Root on each way out",
				}, problems)
			},
		},
		{
			name: "when a new span takes the place of one that did not end it is a problem",
			src: `func f(ctx context.Context) {
	ctx, span := opspan.Start(ctx, "t", "a")
	ctx, span = opspan.Start(ctx, "t", "b")
	_ = opspan.End(span, nil)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: no opspan.End ends the span of opspan.Start on each way out",
				}, problems)
			},
		},
		{
			name: "when a break leaves only a loop in the block there is no problem",
			src: `func f(ctx context.Context, items []int) {
	ctx, span := opspan.Root(ctx, "t", "op")
	for _, i := range items {
		if i == 0 {
			break
		}
		switch i {
		case 1:
			continue
		}
	}
	_ = opspan.End(span, nil)
}`,
			validateFunc: func(problems []string) {
				s.Empty(problems)
			},
		},
		{
			name: "when the span is dropped it is a problem",
			src: `func f(ctx context.Context) {
	ctx, _ = opspan.Start(ctx, "t", "op")
	use(ctx)
}`,
			validateFunc: func(problems []string) {
				s.Equal([]string{
					"p.go:6:2: f: the span of opspan.Start is dropped, so nothing ends it",
				}, problems)
			},
		},
		{
			name: "when the source is the repository each span ends",
			validateFunc: func([]string) {
				s.Empty(repoUnended(s.T()))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.src == "" {
				tt.validateFunc(nil)

				return
			}
			src := "package p\n\nimport \"" + opspanPath + "\"\n\n" + tt.src + "\n"
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "p.go", src, 0)
			s.Require().NoError(err)
			tt.validateFunc(unended(fset, f))
		})
	}
}

// repoUnended is each problem of unended in the Go files of the repository
// that are not tests, but the exceptions.
func repoUnended(
	t *testing.T,
) []string {
	var problems []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "testdata" ||
				strings.HasPrefix(d.Name(), ".") && p != repoRoot {
				return filepath.SkipDir
			}

			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		for _, problem := range unended(fset, f) {
			//nolint:errcheck // a path under the root of the repository has a relative path
			rel, _ := filepath.Rel(repoRoot, problem[:strings.Index(problem, ":")])
			fn := strings.SplitN(problem, ": ", 3)[1]
			if _, ok := exceptions[filepath.ToSlash(rel)+":"+fn]; !ok {
				problems = append(problems, problem)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return problems
}

// unended is each span in f that opspan.Start or opspan.Root opens and
// that no opspan.End ends on each way out of the block of the span. A
// defer that ends it counts from where it is. A return that gives the span
// to the caller ends it there. The span is the object of its name, which
// the parser resolves, not the name.
func unended(
	fset *token.FileSet,
	f *ast.File,
) []string {
	local := ""
	for _, imp := range f.Imports {
		//nolint:errcheck // the parser gives a quoted import path
		if p, _ := strconv.Unquote(imp.Path.Value); p == opspanPath {
			local = "opspan"
			if imp.Name != nil {
				local = imp.Name.Name
			}
		}
	}
	if local == "" {
		return nil
	}
	var problems []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body != nil {
				problems = append(problems, spans(fset, local, fn.Name.Name, fn.Body)...)
			}
		case *ast.FuncLit:
			problems = append(problems, spans(fset, local, "func literal", fn.Body)...)
		}

		return true
	})

	return problems
}

// spans checks each span that body opens, outside its function literals.
func spans(
	fset *token.FileSet,
	local string,
	name string,
	body *ast.BlockStmt,
) []string {
	var problems []string
	eachList(body, func(list []ast.Stmt) {
		for i, stmt := range list {
			opener, span, ok := opens(local, stmt)
			if !ok {
				continue
			}
			pos := fset.Position(stmt.Pos())
			if span.Name == "_" {
				problems = append(problems, fmt.Sprintf(
					"%s:%d:%d: %s: the span of %s.%s is dropped, so nothing ends it",
					pos.Filename, pos.Line, pos.Column, name, local, opener))

				continue
			}
			c := &check{local: local, span: span, labels: labels(list[i+1:])}
			if !c.ends(list[i+1:]) {
				problems = append(problems, fmt.Sprintf(
					"%s:%d:%d: %s: no %s.End ends the span of %s.%s on each way out",
					pos.Filename, pos.Line, pos.Column, name, local, local, opener))
			}
		}
	})

	return problems
}

// eachList calls visit with each list of statements in body, outside its
// function literals.
func eachList(
	body *ast.BlockStmt,
	visit func([]ast.Stmt),
) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch b := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BlockStmt:
			visit(b.List)
		case *ast.CaseClause:
			visit(b.Body)
		case *ast.CommClause:
			visit(b.Body)
		}

		return true
	})
}

// opens reports whether stmt keeps the span of a call of opspan.Start or
// opspan.Root, with the opener and the name of the span.
func opens(
	local string,
	stmt ast.Stmt,
) (string, *ast.Ident, bool) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
		return "", nil, false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return "", nil, false
	}
	opener, ok := callOf(local, call)
	if !ok || opener != "Start" && opener != "Root" {
		return "", nil, false
	}
	span, ok := assign.Lhs[1].(*ast.Ident)
	if !ok {
		return "", nil, false
	}

	return opener, span, true
}

// callOf is the name of the function of opspan that call calls.
func callOf(
	local string,
	call *ast.CallExpr,
) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok || x.Name != local {
		return "", false
	}

	return sel.Sel.Name, true
}

// labels are the labels in stmts, outside their function literals: a
// branch to one of them stays in the block.
func labels(
	stmts []ast.Stmt,
) map[string]bool {
	out := map[string]bool{}
	for _, stmt := range stmts {
		ast.Inspect(stmt, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if l, ok := n.(*ast.LabeledStmt); ok {
				out[l.Label.Name] = true
			}

			return true
		})
	}

	return out
}

// check follows one span through the statements after it opens.
type check struct {
	local  string
	span   *ast.Ident
	labels map[string]bool
}

// is reports whether id is the span: the same object, or the same name
// when the parser resolved none.
func (c *check) is(
	id *ast.Ident,
) bool {
	if c.span.Obj != nil {
		return id.Obj == c.span.Obj
	}

	return id.Name == c.span.Name
}

// endsIn reports whether n calls opspan.End on the span. With lits, it
// looks in the function literals of n too, as a defer runs them.
func (c *check) endsIn(
	n ast.Node,
	lits bool,
) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok && !lits {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name, ok := callOf(c.local, call); ok && name == "End" && len(call.Args) > 0 {
			if arg, ok := call.Args[0].(*ast.Ident); ok && c.is(arg) {
				found = true
			}
		}

		return true
	})

	return found
}

// endsAt reports whether stmt ends the span from where it is: a statement
// that calls opspan.End, a defer that does, or an if or a switch whose init
// does.
func (c *check) endsAt(
	stmt ast.Stmt,
) bool {
	switch st := stmt.(type) {
	case *ast.ExprStmt, *ast.AssignStmt, *ast.DeclStmt:
		return c.endsIn(st, false)
	case *ast.DeferStmt:
		return c.endsIn(st.Call, true)
	}
	if init := initOf(stmt); init != nil {
		return c.endsIn(init, false)
	}

	return false
}

// reopens reports whether stmt puts a new span in the span, which loses the
// one that it held.
func (c *check) reopens(
	stmt ast.Stmt,
) bool {
	_, span, ok := opens(c.local, stmt)

	return ok && c.is(span)
}

// returnEnds reports whether r ends the span: it calls opspan.End on it, or
// gives it to the caller.
func (c *check) returnEnds(
	r *ast.ReturnStmt,
) bool {
	if c.endsIn(r, false) {
		return true
	}
	for _, res := range r.Results {
		if id, ok := res.(*ast.Ident); ok && c.is(id) {
			return true
		}
	}

	return false
}

// leaves reports whether the branch b goes out of the block of the span:
// a goto, break or continue to a label that is not in it, or a break or
// continue with no label that no loop, switch or select in the block takes.
func (c *check) leaves(
	b *ast.BranchStmt,
	inLoop bool,
	inBreak bool,
) bool {
	switch {
	case b.Tok == token.FALLTHROUGH:
		return false
	case b.Label != nil:
		return !c.labels[b.Label.Name]
	case b.Tok == token.CONTINUE:
		return !inLoop
	case b.Tok == token.BREAK:
		return !inBreak
	}

	return true
}

// ends reports whether each way out of stmts, the statements after the
// span opens, ends the span, and the list ends the span or never ends.
func (c *check) ends(
	stmts []ast.Stmt,
) bool {
	if !c.exitsEnd(stmts, false, false) {
		return false
	}
	for _, stmt := range stmts {
		if c.endsAt(stmt) {
			return true
		}
	}

	return len(stmts) > 0 && terminates(stmts[len(stmts)-1])
}

// exitsEnd reports whether each way out of the block of the span in stmts,
// and in the lists in them, comes after the span ends. inLoop and inBreak
// tell whether a loop, or a switch or a select, in the block takes a branch
// with no label.
func (c *check) exitsEnd(
	stmts []ast.Stmt,
	inLoop bool,
	inBreak bool,
) bool {
	for _, stmt := range stmts {
		if c.endsAt(stmt) {
			return true
		}
		if c.reopens(stmt) {
			return false
		}
		switch st := stmt.(type) {
		case *ast.ReturnStmt:
			if !c.returnEnds(st) {
				return false
			}
		case *ast.BranchStmt:
			if c.leaves(st, inLoop, inBreak) {
				return false
			}
		}
		for _, child := range childLists(stmt) {
			if !c.exitsEnd(child.stmts, inLoop || child.loop, inBreak || child.breaks) {
				return false
			}
		}
	}

	return true
}

// child is a list of statements in a statement: loop is true in a loop,
// which takes continue and break, and breaks in a switch or a select, which
// take break.
type child struct {
	stmts  []ast.Stmt
	loop   bool
	breaks bool
}

// childLists are the lists of statements directly in stmt.
func childLists(
	stmt ast.Stmt,
) []child {
	switch st := stmt.(type) {
	case *ast.BlockStmt:
		return []child{{stmts: st.List}}
	case *ast.LabeledStmt:
		return []child{{stmts: []ast.Stmt{st.Stmt}}}
	case *ast.IfStmt:
		lists := []child{{stmts: st.Body.List}}
		if st.Else != nil {
			lists = append(lists, child{stmts: []ast.Stmt{st.Else}})
		}

		return lists
	case *ast.ForStmt:
		return []child{{stmts: st.Body.List, loop: true, breaks: true}}
	case *ast.RangeStmt:
		return []child{{stmts: st.Body.List, loop: true, breaks: true}}
	case *ast.SwitchStmt:
		return clauses(st.Body)
	case *ast.TypeSwitchStmt:
		return clauses(st.Body)
	case *ast.SelectStmt:
		return clauses(st.Body)
	}

	return nil
}

// clauses are the lists of the cases of the body of a switch or a select.
func clauses(
	body *ast.BlockStmt,
) []child {
	var lists []child
	for _, c := range body.List {
		switch cl := c.(type) {
		case *ast.CaseClause:
			lists = append(lists, child{stmts: cl.Body, breaks: true})
		case *ast.CommClause:
			lists = append(lists, child{stmts: cl.Body, breaks: true})
		}
	}

	return lists
}

// terminates reports whether stmt never ends normally: a return, a branch,
// or an if with an else whose branches both end so.
func terminates(
	stmt ast.Stmt,
) bool {
	switch st := stmt.(type) {
	case *ast.ReturnStmt, *ast.BranchStmt:
		return true
	case *ast.BlockStmt:
		return len(st.List) > 0 && terminates(st.List[len(st.List)-1])
	case *ast.IfStmt:
		return st.Else != nil && terminates(st.Body) && terminates(st.Else)
	}

	return false
}

// initOf is the init statement of an if or a switch, or nil.
func initOf(
	stmt ast.Stmt,
) ast.Stmt {
	switch st := stmt.(type) {
	case *ast.IfStmt:
		return st.Init
	case *ast.SwitchStmt:
		return st.Init
	case *ast.TypeSwitchStmt:
		return st.Init
	}

	return nil
}
