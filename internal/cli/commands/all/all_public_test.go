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

package all_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	_ "github.com/osapi-io/osapi/internal/cli/commands/all/gen"
	"github.com/osapi-io/osapi/internal/dsl"
	"github.com/osapi-io/osapi/internal/skills"
)

type AllPublicTestSuite struct {
	suite.Suite
}

// TestValidate holds each registered local group to the rules of a
// definition.
func (s *AllPublicTestSuite) TestValidate() {
	s.NotEmpty(command.All())
	for _, g := range command.All() {
		s.Run(strings.Join(g.CommandPath(), " "), func() {
			s.Empty(command.Validate(g))
		})
	}
}

// TestRefusals runs each input that a method's Fails declares, as the
// generated command does, and expects a usage error: the command exits 2,
// and the handler does not run. Validate makes each rule of an input have
// one, so this covers each rule of each local command.
func (s *AllPublicTestSuite) TestRefusals() {
	count := 0
	for _, g := range command.All() {
		for _, m := range g.Methods {
			for _, r := range m.Refusals() {
				count++
				s.Run(g.Name+" "+m.MethodName()+": "+r.Doc, func() {
					err := command.Run(&cobra.Command{}, g, m.MethodName(), r.Input)

					var ue *command.UsageError
					s.Require().True(errors.As(err, &ue))
					s.NotEmpty(ue.Msg)
					s.True(strings.HasPrefix(ue.Msg, "--"))
				})
			}
		}
	}
	s.NotZero(count)
}

// TestAuditsTested holds each action that a method declares with Audits
// to a test in the package of its handler that runs the handler with a
// mockgen audit Writer and expects the action:
// w.EXPECT().Write(gomock.Any(), audittest.Action("token.generate")). Run
// fails a handler that records an action that it does not declare; this
// fails a declared action that no test expects (osapi-io/osapi#1913).
func (s *AllPublicTestSuite) TestAuditsTested() {
	count := 0
	for _, g := range command.All() {
		for _, m := range g.Methods {
			if len(m.AuditActions()) == 0 {
				continue
			}
			expected := s.expectedActions(handlerDir(m))
			for _, action := range m.AuditActions() {
				count++
				s.Run(g.Path()+" "+m.MethodName()+": "+action, func() {
					s.True(expected[action])
				})
			}
		}
	}
	s.NotZero(count)
}

// TestAuditsDeclared holds each action that a test of a package of
// commands expects of a mock Writer to an Audits of a method whose
// handler is in that package. A test that calls the handler passes with
// an action that no method declares, and Run then refuses each run of
// the command: install recorded install.limits and declared only
// natsauth.copy.
func (s *AllPublicTestSuite) TestAuditsDeclared() {
	declared := map[string]map[string]bool{}
	for _, g := range command.All() {
		for _, m := range g.Methods {
			dir := handlerDir(m)
			if declared[dir] == nil {
				declared[dir] = map[string]bool{}
			}
			for _, action := range m.AuditActions() {
				declared[dir][action] = true
			}
		}
	}
	count := 0
	for dir := range declared {
		for action := range s.expectedActions(dir) {
			count++
			s.Run(filepath.Base(dir)+": "+action, func() {
				s.True(declared[dir][action])
			})
		}
	}
	s.NotZero(count)
}

// handlerDir is the directory, from this one, of the package of the
// handler of m.
func handlerDir(
	m *command.LocalMethod,
) string {
	fn := runtime.FuncForPC(reflect.ValueOf(m.Handler()).Pointer()).Name()

	return filepath.Join("..", path.Base(fn[:strings.LastIndex(fn, ".")]))
}

// expectedActions are the actions that the tests in dir expect of a mock
// Writer: the string of each audittest.Action(...) that is an argument of
// a call of Write on EXPECT().
func (s *AllPublicTestSuite) expectedActions(
	dir string,
) map[string]bool {
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	s.Require().NoError(err)
	out := map[string]bool{}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0)
		s.Require().NoError(err)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isCall(call.Fun, "Write") {
				return true
			}
			recv, ok := call.Fun.(*ast.SelectorExpr).X.(*ast.CallExpr)
			if !ok || !isCall(recv.Fun, "EXPECT") {
				return true
			}
			for _, arg := range call.Args {
				a, ok := arg.(*ast.CallExpr)
				if !ok || !isCall(a.Fun, "Action") || len(a.Args) != 1 {
					continue
				}
				pkg, ok := a.Fun.(*ast.SelectorExpr).X.(*ast.Ident)
				lit, isLit := a.Args[0].(*ast.BasicLit)
				if ok && pkg.Name == "audittest" && isLit {
					if v, err := strconv.Unquote(lit.Value); err == nil {
						out[v] = true
					}
				}
			}

			return true
		})
	}

	return out
}

// isCall is true for fun, the function of a call, that is a selector of
// name, such as w.EXPECT.
func isCall(
	fun ast.Expr,
	name string,
) bool {
	sel, ok := fun.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == name
}

// TestEachPackageRegistered holds that each package of commands is in the
// binary: all.go imports it, and gen.go imports its generated commands. A
// package that neither imported, such as agentservice at its merge, had
// tests that passed and no command in the binary.
func (s *AllPublicTestSuite) TestEachPackageRegistered() {
	all, err := os.ReadFile("all.go")
	s.Require().NoError(err)
	gen, err := os.ReadFile(filepath.Join("gen", "gen.go"))
	s.Require().NoError(err)
	dirs, err := os.ReadDir("..")
	s.Require().NoError(err)
	checked := 0
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == "all" {
			continue
		}
		files, err := filepath.Glob(filepath.Join("..", d.Name(), "*.go"))
		s.Require().NoError(err)
		registers := false
		for _, f := range files {
			data, err := os.ReadFile(f)
			s.Require().NoError(err)
			if !strings.HasSuffix(f, "_test.go") &&
				strings.Contains(string(data), "command.Register(") {
				registers = true
			}
		}
		if !registers {
			continue
		}
		checked++
		pkg := "github.com/osapi-io/osapi/internal/cli/commands/" + d.Name()
		s.Contains(string(all), `"`+pkg+`"`)
		s.Contains(
			string(gen),
			`"`+pkg+`/gen"`,
		)
	}
	s.NotZero(checked)
}

// TestEveryDSLHasTheSharedParts holds each DSL to the contract that they
// share: each shared command under the command of its group, unless it says
// why the command does not apply, its skill in the binary, and its docs page.
// A change that reaches one DSL and not the others fails here.
func (s *AllPublicTestSuite) TestEveryDSLHasTheSharedParts() {
	paths := map[string]bool{}
	for _, g := range command.All() {
		for _, m := range g.Methods {
			words := slices.Clone(g.CommandPath())
			if sub := m.SubPath(); sub != "" && sub != m.CommandName() {
				words = append(words, sub)
			}
			paths[strings.Join(append(words, m.CommandName()), " ")] = true
		}
	}

	all := dsl.All()
	names := make([]string, 0, len(all))
	for _, d := range all {
		names = append(names, d.Name)
		s.Run(d.Name, func() {
			for _, c := range dsl.Commands() {
				path := strings.Join(d.Command, " ") + " " + c
				why, without := d.Without[c]
				if without {
					s.NotEmpty(why)
					s.False(
						paths[path],
					)

					continue
				}
				s.True(
					paths[path],
				)
			}
			for c := range d.Without {
				s.Contains(
					dsl.Commands(),
					c,
				)
			}
			_, openapi := d.Without[dsl.CommandOpenAPI]
			s.Equal(d.ServesAPI(), !openapi)
			s.Equal(d.ServesAPI(), d.Operations != nil)

			_, err := fs.Stat(skills.Dev(), d.Skill+"/SKILL.md")
			s.NoError(err)
			_, err = os.Stat(filepath.Join(
				"..", "..", "..", "..", "docs", "docs", "sidebar", "development", "dsl", d.Page))
			s.NoError(err)
		})
	}
	s.Equal(
		[]string{"behavior", "chain", "command", "endpoint", "reconciler", "sink", "vault"},
		names,
	)
}

// packageDoc is a comment line that starts the doc of a package.
var packageDoc = regexp.MustCompile(`^// Package (\w+) `)

// TestEachPackageDocNamesItsPackage fails when a file of a local group has a
// "// Package x" comment for a package that is not its own. A copy of the
// token group's comment once headed each file of config, skill and version,
// and go doc joined it to each package's doc (osapi-io/osapi#1251).
func (s *AllPublicTestSuite) TestEachPackageDocNamesItsPackage() {
	files, err := filepath.Glob(filepath.Join("..", "*", "*.go"))
	s.Require().NoError(err)
	s.Require().NotEmpty(files)

	for _, f := range files {
		parsed, err := parser.ParseFile(
			token.NewFileSet(),
			f,
			nil,
			parser.ParseComments|parser.PackageClauseOnly,
		)
		s.Require().NoError(err)
		data, err := os.ReadFile(f)
		s.Require().NoError(err)
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "package ") {
				break
			}
			if m := packageDoc.FindStringSubmatch(line); m != nil {
				pkg := strings.TrimSuffix(parsed.Name.Name, "_test")
				s.Equal(pkg, m[1])
			}
		}
	}
}

func TestAllPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AllPublicTestSuite))
}
