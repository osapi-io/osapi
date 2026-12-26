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
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/labstack/echo/v5"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	_ "github.com/osapi-io/osapi/internal/behaviors/all/gen"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
)

// AllPublicTestSuite checks that every behavior all.go registers is valid
// and that its generated code is imported, so a behavior added without
// running the generator, or whose gen package is missing from
// internal/behaviors/all/gen, fails here.
type AllPublicTestSuite struct {
	suite.Suite
}

func (s *AllPublicTestSuite) TestEveryBehaviorIsValid() {
	for _, b := range behavior.All() {
		s.Run(b.Name, func() {
			s.Empty(behavior.ValidateBehavior(b))
			// The name rule takes <vendor>.<name> for an extension. A
			// built-in has no dot, so the two cannot clash.
			s.NotContains(b.Name, ".")
		})
	}
}

// TestEveryFamilyHasAnExample checks that each method of a served behavior
// has an example that runs on each Linux family where the method runs, by
// the rule of the agent: the integration run on that family runs it, and a
// method with no example there fails the run (osapi-io/osapi#2000). Fedora
// stands for the families with no platform of their own, such as RHEL.
func (s *AllPublicTestSuite) TestEveryFamilyHasAnExample() {
	for _, b := range behavior.All() {
		if !b.CLI {
			continue
		}
		for _, m := range b.Methods {
			for _, family := range behavior.LinuxFamilies() {
				if !b.RunsOnHost(m, family) {
					continue
				}
				s.Run(b.Name+" "+m.Name+" on "+string(family), func() {
					s.True(slices.ContainsFunc(m.Examples, func(ex behavior.Example) bool {
						return b.ExampleRunsOn(ex, family)
					}))
				})
			}
		}
	}
}

// TestOperationsAgreeWithTheSpec checks that the permission of each
// operation, which the catalog endpoint serves from the definitions, is
// what the full spec says.
func (s *AllPublicTestSuite) TestOperationsAgreeWithTheSpec() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the definitions agree with the full spec",
			validateFunc: func() {
				spec, err := os.ReadFile(
					filepath.Join(
						"..",
						"..",
						"..",
						"internal",
						"controller",
						"api",
						"gen",
						"api.yaml",
					),
				)
				s.Require().NoError(err)
				full, err := authtoken.OperationPermissions(spec)
				s.Require().NoError(err)
				s.Equal(full, authtoken.Operations())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *AllPublicTestSuite) TestPermissionsAreDeclared() {
	tests := []struct {
		name string
	}{
		{name: "each permission that a behavior uses is declared"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Empty(authtoken.Check())
		})
	}
}

// TestSDKPermissionsAreCurrent checks that the SDK's permission constants,
// which go generate writes from internal/authtoken, are each permission a
// token can have now, a behavior's included.
func (s *AllPublicTestSuite) TestSDKPermissionsAreCurrent() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the generated permissions of the SDK are current",
			validateFunc: func() {
				got, err := os.ReadFile(filepath.Join("..", "..", "..", authtoken.GoFile))
				s.Require().NoError(err)
				s.Equal(authtoken.Go(), string(got))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *AllPublicTestSuite) TestEveryRouteIsMounted() {
	e := echo.New()
	for _, register := range server.Handler(slog.Default(), nil, nil, dispatch.Deps{}) {
		register(e)
	}
	mounted := map[string]bool{}
	for _, r := range e.Router().Routes() {
		mounted[r.Method+" "+r.Path] = true
	}

	for _, b := range behavior.All() {
		if !b.API {
			continue
		}
		for _, m := range b.Methods {
			g := behavior.GroupOf(b)
			s.Require().
				NotNil(g)
			route := m.HTTPMethod() + " " + server.Path(g, g.Method(m.Name))
			s.Run(route, func() {
				s.True(
					mounted[route],
				)
			})
		}
	}
}

func (s *AllPublicTestSuite) TestEveryCommandIsAttached() {
	// osapi client, with node for the served behaviors and next node for
	// those still beside a hand-written domain, as cmd builds it.
	root := &cobra.Command{Use: "client"}
	node := &cobra.Command{Use: "node"}
	next := &cobra.Command{Use: "next"}
	nextNode := &cobra.Command{Use: "node"}
	root.AddCommand(node, next)
	next.AddCommand(nextNode)
	s.Require().NoError(clicommand.Attach(root, clicommand.Deps{}))

	for _, b := range behavior.All() {
		if !b.CLI {
			continue
		}
		for _, m := range b.Methods {
			line := b.Command(m)
			s.Run(line, func() {
				args := strings.Fields(strings.TrimPrefix(line, "osapi client "))
				cmd, _, err := root.Find(args)
				s.Require().NoError(err)
				s.Equal(
					m.Name,
					cmd.Name(),
				)
			})
		}
	}
}

// execImports are the packages that run a program around h.Exec, and
// execCalls the functions that do, by the path of their package.
var (
	execImports = []string{"os/exec", "github.com/osapi-io/osapi/internal/exec"}
	execCalls   = map[string][]string{
		"syscall":               {"Exec", "ForkExec", "StartProcess"},
		"golang.org/x/sys/unix": {"Exec"},
		"os":                    {"StartProcess"},
	}
)

// programsAroundExec is each Go file under dir, not a test, a mock, a
// generated file or test data, that imports a package of execImports or
// calls a function of execCalls, with what it does.
func (s *AllPublicTestSuite) programsAroundExec(
	dir string,
) []string {
	var problems []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (d.Name() == "testdata" && p != dir || d.Name() == "mocks" ||
			d.Name() == "gen"):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go"):
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		s.Require().NoError(err)
		names := map[string]string{}
		for _, imp := range f.Imports {
			ip, err := strconv.Unquote(imp.Path.Value)
			s.Require().NoError(err)
			name := path.Base(ip)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			names[name] = ip
			if slices.Contains(execImports, ip) {
				problems = append(problems, rel+" imports "+ip)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok &&
				slices.Contains(execCalls[names[x.Name]], sel.Sel.Name) {
				problems = append(problems, rel+" calls "+x.Name+"."+sel.Sel.Name)
			}

			return true
		})

		return nil
	})
	s.Require().NoError(err)

	return problems
}

// TestEachProgramRunsThroughHExec fails a behavior that runs a program
// around h.Exec. The fake host sees only the programs of h.Exec, so the
// runs check of behaviortest cannot find one that goes around it.
func (s *AllPublicTestSuite) TestEachProgramRunsThroughHExec() {
	tests := []struct {
		name string
		dir  string
		want []string
	}{
		{name: "when each behavior runs its programs through h.Exec", dir: ".."},
		{
			name: "when a package runs a program around h.Exec",
			dir:  "testdata/exec",
			want: []string{
				"runner/runner.go imports os/exec",
				"runner/runner.go imports github.com/osapi-io/osapi/internal/exec",
				"runner/runner.go calls syscall.Exec",
				"runner/runner.go calls syscall.ForkExec",
				"runner/runner.go calls syscall.StartProcess",
				"runner/runner.go calls unix.Exec",
				"runner/runner.go calls os.StartProcess",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var want []string
			for _, w := range tc.want {
				want = append(want, behavior.TestFailure(behavior.TestExec, filepath.FromSlash(w)))
			}
			var got []string
			for _, p := range s.programsAroundExec(tc.dir) {
				got = append(got, behavior.TestFailure(behavior.TestExec, p))
			}
			s.Equal(want, got)
		})
	}
}

func TestAllPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AllPublicTestSuite))
}

// repoRoot is the repository root, from this package's directory.
const repoRoot = "../../.."

// TestSpec loads every spec the behaviors' endpoint groups produced, each
// behavior's gen/api.yaml, with kin-openapi, the library
// oapi-codegen reads specs with, and validates it, references to the shared
// spec included.
func (s *AllPublicTestSuite) TestSpec() {
	var specs []string
	for _, pattern := range []string{
		"internal/behaviors/*/gen/api*.yaml",
		"internal/behaviors/*/*/gen/api*.yaml",
	} {
		found, err := filepath.Glob(filepath.Join(repoRoot, pattern))
		s.Require().NoError(err)
		specs = append(specs, found...)
	}
	s.Require().NotEmpty(specs)

	for _, spec := range specs {
		s.Run(spec, func() {
			loader := openapi3.NewLoader()
			loader.IsExternalRefsAllowed = true
			doc, err := loader.LoadFromFile(spec)
			s.Require().NoError(err)
			s.NoError(doc.Validate(context.Background()))
		})
	}
}
