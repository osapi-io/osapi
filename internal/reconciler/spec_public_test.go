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

package reconciler_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
)

type SpecPublicTestSuite struct {
	suite.Suite
}

// notDSL are the exported functions of the package that an author of a
// reconciler does not write: the manager that the controller runs, the
// learning commands and the scaffold.
var notDSL = map[string]bool{
	"New":                  true,
	"NewSteps":             true,
	"Start:Manager":        true,
	"List:Manager":         true,
	"Get:Manager":          true,
	"Results:Manager":      true,
	"Timeline:Manager":     true,
	"Pause:Manager":        true,
	"Run:Manager":          true,
	"Wake:Manager":         true,
	"Stop:Manager":         true,
	"Loops:Manager":        true,
	"Check:Subscription":   true,
	"Stop:Subscription":    true,
	"All":                  true,
	"Lookup":               true,
	"RegisterBy":           true,
	"RegisteredBy":         true,
	"Unregister":           true,
	"Buckets":              true,
	"Modes":                true,
	"Processes":            true,
	"Scaffold":             true,
	"Validate":             true,
	"Principal:Definition": true,
	"Provided:Definition":  true,
}

// TestSpec: each exported function of the package is a term of Spec, or
// is in notDSL, and each term has its kind, what it does and when to use it.
func (s *SpecPublicTestSuite) TestSpec() {
	tests := []struct {
		name string
	}{
		{name: "when the package is read, each part of the DSL has a term"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			entries, err := os.ReadDir(".")
			s.Require().NoError(err)
			var missing []string
			for _, e := range entries {
				if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
					continue
				}
				f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, 0)
				s.Require().NoError(err)
				for _, d := range f.Decls {
					fn, ok := d.(*ast.FuncDecl)
					if !ok || !fn.Name.IsExported() {
						continue
					}
					name := fn.Name.Name
					if fn.Recv != nil {
						recv := fn.Recv.List[0].Type
						if star, ok := recv.(*ast.StarExpr); ok {
							recv = star.X
						}
						name += ":" + recv.(*ast.Ident).Name
					}
					if notDSL[name] || hasTerm(name) {
						continue
					}
					missing = append(missing, name)
				}
			}
			s.Empty(missing)
			for _, t := range reconciler.Spec.Terms {
				s.NotEmpty(t.Kind)
				s.NotEmpty(t.Does)
				s.NotEmpty(t.When)
			}
		})
	}
}

// hasTerm is whether a term of Spec names the function name.
func hasTerm(
	name string,
) bool {
	for _, t := range reconciler.Spec.Terms {
		if strings.Contains(t.Name, name+"(") || strings.Contains(t.Name, name+"[") {
			return true
		}
	}

	return false
}

func TestSpecPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpecPublicTestSuite))
}
