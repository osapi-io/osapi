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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type KitDocTestSuite struct {
	suite.Suite

	dir string
}

func (s *KitDocTestSuite) SetupTest() {
	s.dir = s.T().TempDir()
	s.put("go.mod", "module "+module+"\n\ngo 1.27\n")
	s.put("internal/thing/thing.go", `package thing

type T struct{}

type C interface{ ~int }

type E interface{ Do() }
`)
}

// put writes text to the file rel of the module.
func (s *KitDocTestSuite) put(
	rel string,
	text string,
) {
	path := filepath.Join(s.dir, rel)
	s.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o750))
	s.Require().NoError(os.WriteFile(path, []byte(text), 0o600))
}

// TestKitDocFile writes Packages from the packages of the kit, with the
// internal types that each name names, which osapi sdk validate fails on, and
// Runtime from the packages under runtime/.
func (s *KitDocTestSuite) TestKitDocFile() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(string, error)
	}{
		{
			name: "when the kit has its own types, Packages lists each name with its doc",
			setup: func() {
				s.put(kitDir+"/spec.go", "// Package extension is the kit.\npackage extension\n")
				s.put(kitDir+"/good/good.go", `// Package good is a part of the kit.
package good

import (
	"fmt"

	"github.com/osapi-io/osapi/internal/thing"
)

// The limits.
const (
	// Max is the most.
	Max = 3
	Min = 1
)

// Level is a level.
type Level string

// High is high.
const High Level = "high"

// ErrNo is no.
var ErrNo = fmt.Errorf("no")

// Box holds a value.
type Box struct {
	// V is the value.
	V int
	in thing.T
}

// New is a Box.
func New() *Box { return &Box{} }

// Get is the value.
func (b *Box) Get() int { return b.V }

// Step is a function.
type Step = func() error

// Run runs.
func Run() {}
`)
				s.put(kitDir+"/good/mocks/mocks.go", "package mocks\n")
				s.put(
					kitDir+"/runtime/server/server.go",
					`// Package server is for generated code only.
package server

import "github.com/osapi-io/osapi/internal/thing"

type A = thing.T
`,
				)
			},
			validateFunc: func(text string, err error) {
				s.Require().NoError(err)
				text = strings.Join(strings.Fields(text), " ")
				for _, want := range []string{
					`Name: "good"`,
					`Path: "github.com/osapi-io/osapi/pkg/sdk/extension/good"`,
					`Doc: "Package good is a part of the kit."`,
					`Synopsis: "Package good is a part of the kit."`,
					`Decl: "const Max = 3"`,
					`Doc: "Max is the most."`,
					`Doc: "The limits."`,
					`Decl: "const High Level = \"high\""`,
					`Decl: "var ErrNo error"`,
					`Decl: "func New() *Box"`,
					`Decl: "func (*Box).Get() int"`,
					`Name: "Box.Get"`,
					`Decl: "type Step = func() error"`,
					`Decl: "func Run()"`,
					"contains filtered or unexported fields",
				} {
					s.Contains(text, want)
				}
				s.NotContains(text, "mocks")
				s.Contains(text, `Doc: "Package server is for generated code only.", `+
					`Name: "server", Path: "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/server"`)
				s.NotContains(text, `Name: "A"`)
				s.NotContains(text, "Internal")
			},
		},
		{
			name: "when a declaration names an internal type, its name has the type in Internal",
			setup: func() {
				s.put(kitDir+"/bad/bad.go", `package bad

import "github.com/osapi-io/osapi/internal/thing"

type Box[T any] struct{ V T }

type S struct {
	P      *thing.T
	L      []thing.T
	A      [2]thing.T
	M      map[string]thing.T
	C      chan thing.T
	F      func(thing.T) error
	B      Box[thing.T]
	hidden thing.T
}

type I interface {
	thing.E
	Run(t thing.T)
	hidden(t thing.T)
}

type A = thing.T

var V thing.T

func G[X thing.C]() {}

func (s S) Me() *S { return &s }
`)
			},
			validateFunc: func(text string, err error) {
				s.Require().NoError(err)
				text = strings.Join(strings.Fields(text), " ")
				thing := `"github.com/osapi-io/osapi/internal/thing.`
				for _, want := range []string{
					`Internal: []string{` + thing + `T"}, Kind: "type", Name: "S"`,
					`Internal: []string{` + thing + `E", ` + thing + `T"}, Kind: "type", Name: "I"`,
					`Internal: []string{` + thing + `T"}, Kind: "type", Name: "A"`,
					`Internal: []string{` + thing + `T"}, Kind: "var", Name: "V"`,
					`Internal: []string{` + thing + `C"}, Kind: "func", Name: "G"`,
				} {
					s.Contains(text, want)
				}
				s.Equal(5, strings.Count(text, "Internal:"))
			},
		},
		{
			name:  "when the root has no kit, there is no file",
			setup: func() { s.Require().NoError(os.RemoveAll(filepath.Join(s.dir, "pkg"))) },
			validateFunc: func(text string, err error) {
				s.NoError(err)
				s.Empty(text)
			},
		},
		{
			name: "when a package of the kit does not compile, it is the error",
			setup: func() {
				s.put(
					kitDir+"/broken/broken.go",
					"package broken\n\nfunc F() int { return \"x\" }\n",
				)
			},
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "broken.go")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.setup()
			f, err := kitDocFile(s.dir)
			text := ""
			if f != nil {
				text = fmt.Sprintf("%#v", f)
			}
			tc.validateFunc(text, err)
		})
	}
}

func TestKitDocTestSuite(t *testing.T) {
	suite.Run(t, new(KitDocTestSuite))
}
