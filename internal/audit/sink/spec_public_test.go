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

package sink_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
)

type SpecPublicTestSuite struct {
	suite.Suite
}

// notDSL are the exported functions that an author of a sink type does not
// call: the registry that the controller and the config check read, and the
// name of a defined type, which the kit gives a test.
var notDSL = map[string]bool{
	"RegisterBy":   true,
	"Unregister":   true,
	"Lookup":       true,
	"RegisteredBy": true,
	"Types":        true,
	"TypeOf":       true,
	"Decode:Type":  true,
	"Check:Type":   true,
	"Open:Type":    true,
	"Validate":     true,
	"Name:Sink":    true,
}

// TestSpec: each exported function of this package and of the kit,
// pkg/sdk/extension/sink, is a term of Spec, or is in notDSL, and each term
// has its kind, what it does and when to use it.
func (s *SpecPublicTestSuite) TestSpec() {
	tests := []struct {
		name string
		dirs []string
		// validateFunc gets the functions of dirs that have no term.
		validateFunc func(missing []string)
	}{
		{
			name: "when the package and the kit are read, each part of the DSL has a term",
			dirs: []string{".", filepath.Join("..", "..", "..", "pkg", "sdk", "extension", "sink")},
			validateFunc: func(missing []string) {
				s.Empty(missing)
				for _, t := range sink.Spec.Terms {
					s.NotEmpty(t.Kind)
					s.NotEmpty(t.Does)
					s.NotEmpty(t.When)
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var missing []string
			for _, dir := range tc.dirs {
				missing = append(missing, untermed(s, dir)...)
			}

			tc.validateFunc(missing)
		})
	}
}

// untermed are the exported functions of the Go files of dir that no term
// of Spec names and that are not in notDSL.
func untermed(
	s *SpecPublicTestSuite,
	dir string,
) []string {
	entries, err := os.ReadDir(dir)
	s.Require().NoError(err)
	var out []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, 0)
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
			if !notDSL[name] && !hasTerm(name) {
				out = append(out, name)
			}
		}
	}

	return out
}

// hasTerm is whether a term of Spec names the function name.
func hasTerm(
	name string,
) bool {
	for _, t := range sink.Spec.Terms {
		if strings.Contains(t.Name, name+"(") || strings.Contains(t.Name, name+"[") {
			return true
		}
	}

	return false
}

func TestSpecPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpecPublicTestSuite))
}
