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

	"github.com/dave/jennifer/jen"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/sdk/gen/sdkmodel"
)

// RenderTestSuite covers the types of pkg/sdk/types, which the client refers
// to and does not write, and the constants of an enum that it writes.
type RenderTestSuite struct {
	genSuite
}

func (s *RenderTestSuite) TearDownTest() {
	shared = map[string]bool{}
}

func (s *RenderTestSuite) TestDeclaredTypes() {
	tests := []struct {
		name    string
		setup   func() string
		want    map[string]*goType
		wantErr string
	}{
		{
			name:  "when the directory does not exist, it declares none",
			setup: func() string { return filepath.Join(s.root, "none") },
			want:  map[string]*goType{},
		},
		{
			name: "when the directory has Go files, a test and a directory",
			setup: func() string {
				s.write(typesDir+"/a.go", `package types

type Step struct {
	Behavior string `+"`json:\"behavior\"`"+`
	Changed  *bool  `+"`json:\"changed,omitempty\"`"+`
	Hidden   string `+"`json:\"-\"`"+`
	Plain, Other int
}

type (
	Mode string
	Kind = string
)

const (
	ModeRaw      Mode = "raw"
	ModeTemplate Mode = "template"
	KindOne      Kind = "one"
	Untyped           = "untyped"
	Number       Mode = 1
	Count        int  = 2
	Steps        Step = Step{}
)

var Other = "other"

func f() {}
`)
				s.write(typesDir+"/a_test.go", "package types\n\ntype Hidden struct{}\n")
				s.write(typesDir+"/notes.txt", "")
				s.Require().NoError(os.MkdirAll(filepath.Join(s.root, typesDir, "dir.go"), 0o755))

				return filepath.Join(s.root, typesDir)
			},
			want: map[string]*goType{
				"Step": {Struct: true, Names: []string{"Other", "Plain", "behavior", "changed"}},
				"Mode": {Names: []string{"raw", "template"}},
				"Kind": {Names: []string{"one"}},
			},
		},
		{
			name: "when a Go file does not parse",
			setup: func() string {
				s.write(typesDir+"/bad.go", "package types\n\ntype {\n")

				return filepath.Join(s.root, typesDir)
			},
			wantErr: "expected",
		},
		{
			name: "when the path is a file, not a directory",
			setup: func() string {
				s.write("file.go", "package types\n")

				return filepath.Join(s.root, "file.go")
			},
			wantErr: "not a directory",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			got, err := declaredTypes(tc.setup())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *RenderTestSuite) TestPagesKnowTheSharedTypes() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the pages know the types of the shared package",
			validateFunc: func() {
				s.write(typesDir+"/types.go", "package types\n\ntype ContentType string\n")
				s.write(
					pageDir+"/"+indexPage,
					"# Client\n\n<!-- osapi:sdk-services -->\n<!-- /osapi:sdk-services -->\n",
				)

				s.Require().NoError(generate(s.root, true))

				s.True(shared["ContentType"])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RenderTestSuite) TestTypeCode() {
	shared = map[string]bool{"Step": true}

	tests := []struct {
		name string
		typ  string
		want string
	}{
		{
			name: "when the type is shared, it is of the types package",
			typ:  "Step",
			want: "types.Step",
		},
		{name: "when the type is not shared, it is of this package", typ: "Mode", want: "Mode"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, fmt.Sprintf(
				"%#v",
				jen.Null().Add(typeCode(&sdkmodel.TypeRef{Kind: sdkmodel.Named, Name: tc.typ})),
			))
		})
	}
}

func (s *RenderTestSuite) TestWriteEnum() {
	tests := []struct {
		name string
		typ  *sdkmodel.Type
		want []string
	}{
		{
			name: "when the type has values, each is a constant",
			typ: &sdkmodel.Type{
				Name:   "Mode",
				Scalar: "string",
				Enum:   []string{"raw", "partial_failure"},
			},
			want: []string{
				"type Mode string",
				`ModeRaw            Mode = "raw"`,
				`ModePartialFailure Mode = "partial_failure"`,
			},
		},
		{
			name: "when the type has no values, it has no constants",
			typ:  &sdkmodel.Type{Name: "Mode", Scalar: "string"},
			want: []string{"type Mode string"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := jen.NewFile("client")
			writeType(f, tc.typ)
			got := fmt.Sprintf("%#v", f)

			for _, w := range tc.want {
				s.Contains(got, w)
			}
			if len(tc.typ.Enum) == 0 {
				s.False(strings.Contains(got, "const"))
			}
		})
	}
}

func (s *RenderTestSuite) TestNamedValue() {
	named := &sdkmodel.TypeRef{Kind: sdkmodel.Named, Name: "ContentType"}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the type is shared, the value is of the types package",
			validateFunc: func() {
				shared = map[string]bool{"ContentType": true}
				code, err := value(named, "raw")
				s.Require().NoError(err)
				s.Equal(`types.ContentType("raw")`, fmt.Sprintf("%#v", code))
			},
		},
		{
			name: "when the type is not shared, the value is of the client package",
			validateFunc: func() {
				shared = map[string]bool{}
				code, err := value(named, "raw")
				s.Require().NoError(err)
				s.Equal(`client.ContentType("raw")`, fmt.Sprintf("%#v", code))
			},
		},
		{
			name: "when the value is not a string, it has no literal",
			validateFunc: func() {
				_, err := value(named, 3)
				s.ErrorContains(err, "has no literal")
			},
		},
		{
			name: "the zero JSON of a named type is empty",
			validateFunc: func() {
				s.Empty(zeroJSON(named))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RenderTestSuite) TestPathCode() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a parameter of a named type is a string in the path",
			validateFunc: func() {
				mode := &sdkmodel.Param{
					Name:    "mode",
					ArgName: "mode",
					Type:    &sdkmodel.TypeRef{Kind: sdkmodel.Named, Name: "Mode"},
				}
				m := &sdkmodel.Method{Path: "/api/x/{mode}", PathParams: []*sdkmodel.Param{mode}}

				s.Equal(
					`"/api/x/" + url.PathEscape(string(mode))`,
					fmt.Sprintf("%#v", jen.Null().Add(pathCode(m))),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RenderTestSuite) TestSetQuery() {
	tests := []struct {
		name string
		typ  *sdkmodel.TypeRef
		want string
	}{
		{
			name: "when a parameter is one value, it is set",
			typ:  &sdkmodel.TypeRef{Kind: sdkmodel.Scalar, Name: "bool"},
			want: `q.Set("p", strconv.FormatBool(v))`,
		},
		{
			name: "when a parameter is a list, it is added once for each item",
			typ: &sdkmodel.TypeRef{
				Kind: sdkmodel.Slice, Elem: &sdkmodel.TypeRef{Kind: sdkmodel.Named, Name: "Part"},
			},
			want: "for _, item := range v {\n\tq.Add(\"p\", string(item))\n}",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p := &sdkmodel.Param{Name: "p", Type: tc.typ}

			s.Equal(tc.want, fmt.Sprintf("%#v", jen.Null().Add(setQuery(p, jen.Id("v")))))
		})
	}
}

func TestRenderTestSuite(t *testing.T) {
	suite.Run(t, new(RenderTestSuite))
}
