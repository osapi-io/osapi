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

package behavior_test

import (
	"context"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"golang.org/x/tools/imports"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

const allGo = `// Package all registers every behavior.
package all

import (
	// Each import registers its behavior.
	_ "github.com/osapi-io/osapi/internal/behaviors/sysctl"
)
`

// update rewrites the scaffold's golden files from the current scaffold:
//
//	go test ./internal/behavior -run TestScaffoldPublicTestSuite/TestGolden -update
var update = flag.Bool("update", false, "rewrite the scaffold's golden files")

type ScaffoldPublicTestSuite struct {
	suite.Suite

	// fs is the host's filesystem, where each test makes a checkout and
	// reads what Scaffold wrote.
	fs avfs.VFS
}

// SetupSuite opens the host's filesystem.
func (s *ScaffoldPublicTestSuite) SetupSuite() {
	s.fs = osfs.New()
}

// managedfileDef is the definition of managedfile, which its package
// registers, kept before a test resets the registry.
var managedfileDef = behavior.Lookup(managedfile.Behavior.Name())

// SetupSubTest registers the behaviors a scaffold may require: managedfile,
// as a real behavior's package; chained, whose method lives in this test
// package; and empty, which has no method.
func (s *ScaffoldPublicTestSuite) SetupSubTest() {
	behavior.Register(managedfileDef)
	behavior.Register(behavior.Define("chained", "x", behavior.Read("get", get)))
	behavior.Register(behavior.Define("empty", "x"))
}

func (s *ScaffoldPublicTestSuite) TearDownSubTest() {
	behavior.ResetScaffold()
	behavior.ResetNowFn()
}

// checkout makes a minimal osapi checkout: its go.mod and internal/behaviors/all.
func (s *ScaffoldPublicTestSuite) checkout(
	all string,
) string {
	root := s.T().TempDir()
	s.Require().NoError(s.fs.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module github.com/osapi-io/osapi\n\ngo 1.25\n"), 0o644))
	s.Require().NoError(s.fs.MkdirAll(filepath.Join(root, "internal", "behaviors", "all"), 0o755))
	s.Require().NoError(s.fs.WriteFile(
		filepath.Join(root, "internal", "behaviors", "all", "all.go"), []byte(all), 0o644))

	return root
}

// tutorialPage builds motd from the scaffold, and shows each change as a Go
// block whose title names its file.
const tutorialPage = "../../docs/docs/sidebar/development/your-first-behavior.md"

// tutorialBlock is a Go block of the page and the file that its title names.
var tutorialBlock = regexp.MustCompile(
	"(?s)```go title=\"(internal/behaviors/motd/[^\"]+)\"\n(.*?)\n```",
)

// methodsMark is where the Define block of the page leaves the methods. The
// block of the methods that follows it is no declaration: it goes there.
const methodsMark = "// the methods, below"

// declName is the name of a declaration: Type.Method for a method.
func declName(
	d ast.Decl,
) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			return d.Name.Name
		}
		t := d.Recv.List[0].Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}

		return t.(*ast.Ident).Name + "." + d.Name.Name
	case *ast.GenDecl:
		switch sp := d.Specs[0].(type) {
		case *ast.TypeSpec:
			return sp.Name.Name
		case *ast.ValueSpec:
			return sp.Names[0].Name
		}
	}

	return ""
}

// splice puts the declarations of the blocks in the Go file src: each one in
// place of the declaration of the same name, which keeps its doc, or at the
// end. goimports then drops each import that the file no longer uses.
func splice(
	src []byte,
	blocks []string,
) ([]byte, error) {
	var code []string
	for _, b := range blocks {
		if _, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+b, 0); err != nil &&
			len(code) > 0 && strings.Contains(code[len(code)-1], methodsMark) {
			code[len(code)-1] = strings.Replace(code[len(code)-1], methodsMark, b, 1)

			continue
		}
		code = append(code, b)
	}
	page := "package p\n" + strings.Join(code, "\n")
	pf, err := parser.ParseFile(token.NewFileSet(), "", page, 0)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	at := map[string]ast.Decl{}
	for _, d := range f.Decls {
		at[declName(d)] = d
	}
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	for _, d := range pf.Decls {
		text := page[d.Pos()-1 : d.End()-1]
		if old, ok := at[declName(d)]; ok {
			edits = append(edits, edit{
				fset.Position(old.Pos()).Offset, fset.Position(old.End()).Offset, text,
			})

			continue
		}
		edits = append(edits, edit{len(src), len(src), "\n" + text + "\n"})
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.start - a.start })
	out := string(src)
	for _, e := range edits {
		out = out[:e.start] + e.text + out[e.end:]
	}

	return imports.Process("splice.go", []byte(out), nil)
}

// tutorial puts the Go blocks of the page in the motd that the scaffold
// wrote under root, as a reader does, and builds its tests in this
// checkout. Then it runs the suite of the definition: behavior validate, and
// the examples through behaviortest.Check. methods_public_test.go needs the
// mocks that go generate writes, so the build leaves it out.
//
//testshape:allow message the file and the output of go test tell what failed
func (s *ScaffoldPublicTestSuite) tutorial(
	root string,
	files []string,
) {
	page, err := s.fs.ReadFile(tutorialPage)
	s.Require().NoError(err)
	blocks := map[string][]string{}
	for _, m := range tutorialBlock.FindAllStringSubmatch(string(page), -1) {
		blocks[m[1]] = append(blocks[m[1]], m[2])
	}
	repo, err := filepath.Abs("../..")
	s.Require().NoError(err)
	overlay := map[string]string{}
	for _, rel := range files {
		if !strings.HasPrefix(rel, "internal/behaviors/motd/") ||
			strings.HasSuffix(rel, "methods_public_test.go") ||
			strings.Contains(rel, "/mocks/") {
			continue
		}
		path := filepath.Join(root, rel)
		if blocks[rel] != nil {
			src, err := s.fs.ReadFile(path)
			s.Require().NoError(err)
			src, err = splice(src, blocks[rel])
			s.Require().NoError(err, rel)
			s.Require().NoError(s.fs.WriteFile(path, src, 0o644))
			delete(blocks, rel)
		}
		overlay[filepath.Join(repo, rel)] = path
	}
	s.Empty(blocks)
	data, err := json.Marshal(map[string]any{"Replace": overlay})
	s.Require().NoError(err)
	overlayFile := filepath.Join(root, "overlay.json")
	s.Require().NoError(s.fs.WriteFile(overlayFile, data, 0o644))

	// go test caches the result on the files that this process opens, and
	// not on the files that the go commands below read. Thus open each
	// directory of the module that the build compiles, and go.mod and
	// go.sum, so that a change there runs this test again.
	list := exec.CommandContext(s.T().Context(), "go", "list", "-deps", "-test",
		"-overlay", overlayFile, "-f", "{{if and .Module .Module.Main}}{{.Dir}}{{end}}",
		"./internal/behaviors/motd/")
	list.Dir = repo
	dirs, err := list.Output()
	s.Require().NoError(err)
	for dir := range strings.Lines(string(dirs)) {
		_, _ = s.fs.ReadDir(strings.TrimSuffix(dir, "\n"))
	}
	_, _ = s.fs.Stat(filepath.Join(repo, "go.mod"))
	_, _ = s.fs.Stat(filepath.Join(repo, "go.sum"))

	// The package is only in the overlay, so its test binary runs in the
	// directory of the files: behaviortest.Check reads them there.
	bin := filepath.Join(root, "motd.test")
	build := exec.CommandContext(s.T().Context(), "go", "test", "-c", "-vet=off",
		"-overlay", overlayFile, "-o", bin, "./internal/behaviors/motd/")
	build.Dir = repo
	out, err := build.CombinedOutput()
	s.Require().NoError(err, string(out))
	run := exec.CommandContext(s.T().Context(), bin, "-test.run", "TestBehaviorPublicTestSuite")
	run.Dir = filepath.Join(root, "internal/behaviors/motd")
	out, err = run.CombinedOutput()
	s.Require().NoError(err, string(out))
}

// template is a scaffold of one template, for the cases a template is wrong.
func (s *ScaffoldPublicTestSuite) TestScaffold() {
	tests := []struct {
		name         string
		setup        func() string
		bname        string
		goPackage    string
		doc          string
		requires     []string
		wantErr      string
		validateFunc func(root string, files []string)
	}{
		{
			name:    "when the name is a Go keyword and no package is named",
			setup:   func() string { return s.checkout(allGo) },
			bname:   "package",
			doc:     "The packages on the host",
			wantErr: `"package" is a Go keyword, so it cannot be the Go package: pass --package`,
		},
		{
			name:      "when the package is not a Go package name",
			setup:     func() string { return s.checkout(allGo) },
			bname:     "package",
			goPackage: "pkg-s",
			doc:       "The packages on the host",
			wantErr:   `package "pkg-s" must be lowercase letters and digits`,
		},
		{
			name:      "when a package is named, the code lives there and the name stays",
			setup:     func() string { return s.checkout(allGo) },
			bname:     "package",
			goPackage: "packages",
			doc:       "The packages on the host",
			validateFunc: func(root string, files []string) {
				s.Contains(files, "internal/behaviors/packages/behavior.go")
				def, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/packages/behavior.go"),
				)
				s.Require().NoError(err)
				s.Contains(string(def), "package packages")
				s.Contains(string(def), `"package", "The packages on the host",`)
				test, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/packages/behavior_public_test.go"))
				s.Require().NoError(err)
				s.Contains(string(test), "package packages_test")
				all, err := s.fs.ReadFile(filepath.Join(root, "internal/behaviors/all/all.go"))
				s.Require().NoError(err)
				s.Contains(string(all), `"github.com/osapi-io/osapi/internal/behaviors/packages"`)
			},
		},
		{
			name:  "when the description ends in a period, the package comment has one",
			setup: func() string { return s.checkout(allGo) },
			bname: "ntpconf",
			doc:   "The NTP config.",
			validateFunc: func(root string, _ []string) {
				def, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/ntpconf/behavior.go"),
				)
				s.Require().NoError(err)
				s.Contains(
					string(def),
					"// Package ntpconf is the ntpconf behavior: The NTP config.\n",
				)
				s.NotContains(string(def), "config..")
			},
		},
		{
			name:  "when the name is free, it writes the layout and registers it",
			setup: func() string { return s.checkout(allGo) },
			bname: "motd",
			doc:   `The "message" shown at login`,
			validateFunc: func(root string, files []string) {
				s.Equal([]string{
					"internal/behaviors/motd/behavior.go",
					"internal/behaviors/motd/behavior_public_test.go",
					"internal/behaviors/motd/linux.go",
					"internal/behaviors/motd/linux_public_test.go",
					"internal/behaviors/motd/methods.go",
					"internal/behaviors/motd/methods_public_test.go",
					"internal/behaviors/motd/mocks/generate.go",
					"internal/behaviors/motd/provider.go",
					"internal/behaviors/motd/settings.go",
					"internal/behaviors/motd/types.go",
					"internal/behaviors/all/all.go",
				}, files)

				def, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/motd/behavior.go"),
				)
				s.Require().NoError(err)
				s.Contains(string(def), `"motd", "The \"message\" shown at login",`)
				s.Contains(string(def), "package motd")

				settings, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/motd/settings.go"),
				)
				s.Require().NoError(err)
				s.Contains(string(settings), "OSAPI_BEHAVIORS_MOTD_<FIELD>")

				all, err := s.fs.ReadFile(filepath.Join(root, "internal/behaviors/all/all.go"))
				s.Require().NoError(err)
				s.Contains(string(all), "import (\n"+
					"\t// Each import registers its behavior.\n"+
					"\t_ \"github.com/osapi-io/osapi/internal/behaviors/motd\"\n"+
					"\t_ \"github.com/osapi-io/osapi/internal/behaviors/sysctl\"\n)")
			},
		},
		{
			name:     "when a behavior is required, it writes the wiring of each",
			setup:    func() string { return s.checkout(allGo) },
			bname:    "motd",
			doc:      "x",
			requires: []string{"managedfile", "chained"},
			validateFunc: func(root string, _ []string) {
				def, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/motd/behavior.go"),
				)
				s.Require().NoError(err)
				s.Contains(string(def),
					"behavior.Requires(managedfile.Behavior, behavior_test.Behavior),")
				linux, err := s.fs.ReadFile(
					filepath.Join(root, "internal/behaviors/motd/linux.go"))
				s.Require().NoError(err)
				s.Contains(string(linux),
					"if managedfileProvider == nil ||\n\t\tbehavior_testProvider == nil {")
			},
		},
		{
			name:         "when the code of your-first-behavior.md goes in, it passes its checks",
			setup:        func() string { return s.checkout(allGo) },
			bname:        "motd",
			doc:          "The message shown at login",
			requires:     []string{"managedfile"},
			validateFunc: s.tutorial,
		},
		{
			name:     "when a required behavior is not registered",
			setup:    func() string { return s.checkout(allGo) },
			bname:    "motd",
			doc:      "x",
			requires: []string{"nosuch"},
			wantErr: `requires "nosuch", which is not a registered behavior: ` +
				"osapi dsl behavior list names each one",
		},
		{
			name:     "when a required behavior is named twice",
			setup:    func() string { return s.checkout(allGo) },
			bname:    "motd",
			doc:      "x",
			requires: []string{"managedfile", "managedfile"},
			wantErr:  `requires "managedfile" twice`,
		},
		{
			name:     "when a required behavior has no method",
			setup:    func() string { return s.checkout(allGo) },
			bname:    "motd",
			doc:      "x",
			requires: []string{"empty"},
			wantErr:  `requires "empty", which has no method to call`,
		},
		{
			name:    "when the name is not a Go package name",
			setup:   func() string { return s.checkout(allGo) },
			bname:   "Mo-td",
			doc:     "x",
			wantErr: "lowercase letters and digits",
		},
		{
			name:    "when the description is empty",
			setup:   func() string { return s.checkout(allGo) },
			bname:   "motd",
			wantErr: "description must be one line",
		},
		{
			name:    "when the description is two lines",
			setup:   func() string { return s.checkout(allGo) },
			bname:   "motd",
			doc:     "one\ntwo",
			wantErr: "description must be one line",
		},
		{
			name:    "when root has no go.mod",
			setup:   func() string { return s.T().TempDir() },
			bname:   "motd",
			doc:     "x",
			wantErr: `is not an osapi checkout: the first line of its go.mod must be "module github.com/osapi-io/osapi"`,
		},
		{
			name: "when root is another module",
			setup: func() string {
				root := s.checkout(allGo)
				s.Require().NoError(s.fs.WriteFile(filepath.Join(root, "go.mod"),
					[]byte("module example.com/other\n"), 0o644))

				return root
			},
			bname:   "motd",
			doc:     "x",
			wantErr: `is not an osapi checkout: the first line of its go.mod must be "module github.com/osapi-io/osapi"`,
		},
		{
			name:    "when the behavior exists",
			setup:   func() string { return s.checkout(allGo) },
			bname:   "all",
			doc:     "x",
			wantErr: "internal/behaviors/all already exists",
		},
		{
			name: "when internal/behaviors/all is missing",
			setup: func() string {
				root := s.checkout(allGo)
				s.Require().
					NoError(s.fs.RemoveAll(filepath.Join(root, "internal", "behaviors", "all")))

				return root
			},
			bname:   "motd",
			doc:     "x",
			wantErr: "no such file",
		},
		{
			name:    "when all.go has no import block",
			setup:   func() string { return s.checkout("package all\n") },
			bname:   "motd",
			doc:     "x",
			wantErr: "has no import block",
		},
		{
			name:    "when all.go does not parse",
			setup:   func() string { return s.checkout("package all\n\nimport (\n\tbroken\n)\n") },
			bname:   "motd",
			doc:     "x",
			wantErr: "missing import path",
		},
		{
			name: "when the behavior's directory cannot be made",
			setup: func() string {
				root := s.checkout(allGo)
				dir := filepath.Join(root, "internal", "behaviors")
				s.Require().NoError(s.fs.Chmod(dir, 0o555))
				s.T().Cleanup(func() { s.NoError(s.fs.Chmod(dir, 0o755)) })

				return root
			},
			bname:   "motd",
			doc:     "x",
			wantErr: "permission denied",
		},
		{
			name: "when the registration cannot be written, nothing is left",
			setup: func() string {
				root := s.checkout(allGo)
				// all.go is written through a temp file in its directory,
				// so the directory, not the file, is what refuses it.
				dir := filepath.Join(root, "internal", "behaviors", "all")
				s.Require().NoError(s.fs.Chmod(dir, 0o555))
				s.T().Cleanup(func() { s.NoError(s.fs.Chmod(dir, 0o755)) })

				return root
			},
			bname:   "motd",
			doc:     "x",
			wantErr: "permission denied",
			validateFunc: func(root string, files []string) {
				s.Nil(files)
				s.NoDirExists(filepath.Join(root, "internal", "behaviors", "motd"))
				all, err := s.fs.ReadFile(
					filepath.Join(root, "internal", "behaviors", "all", "all.go"))
				s.Require().NoError(err)
				s.Equal(allGo, string(all))
			},
		},
		{
			name:      "when the name is registered under another package",
			setup:     func() string { return s.checkout(allGo) },
			bname:     "chained",
			goPackage: "other",
			doc:       "x",
			wantErr:   `behavior "chained" is already registered`,
			validateFunc: func(root string, _ []string) {
				s.NoDirExists(filepath.Join(root, "internal", "behaviors", "other"))
			},
		},
		{
			name: "when all.go already imports the package",
			setup: func() string {
				return s.checkout(strings.Replace(allGo, "behaviors/sysctl", "behaviors/motd", 1))
			},
			bname:   "motd",
			doc:     "x",
			wantErr: "already imports",
			validateFunc: func(root string, _ []string) {
				s.NoDirExists(filepath.Join(root, "internal", "behaviors", "motd"))
			},
		},
		{
			name: "when a generated file is not Go",
			setup: func() string {
				behavior.BreakScaffold()

				return s.checkout(allGo)
			},
			bname:   "motd",
			doc:     "x",
			wantErr: "expected",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			root := tc.setup()

			files, err := behavior.Scaffold(
				context.Background(),
				root, tc.bname, tc.goPackage, tc.doc, tc.requires)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				if tc.validateFunc != nil {
					tc.validateFunc(root, files)
				}

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(root, files)
		})
	}
}

// TestGolden compares each file that the scaffold writes with its copy
// under testdata/scaffold. The scaffold builds its files with jen, so the
// copies are where a reader sees them, and a change to the scaffold shows in
// the diff of its golden files.
func (s *ScaffoldPublicTestSuite) TestGolden() {
	golden := func(name string) func(root string, files []string) {
		return func(root string, files []string) {
			for _, rel := range files {
				got, err := s.fs.ReadFile(filepath.Join(root, rel))
				s.Require().NoError(err)
				golden := filepath.Join("testdata", "scaffold", name, rel+".golden")
				if *update {
					s.Require().NoError(s.fs.MkdirAll(filepath.Dir(golden), 0o755))
					s.Require().NoError(s.fs.WriteFile(golden, got, 0o644))
				}
				want, err := s.fs.ReadFile(golden)
				s.Require().NoError(err)
				s.Equal(string(want), string(got))
			}
		}
	}

	tests := []struct {
		name         string
		bname        string
		doc          string
		requires     []string
		year         int
		validateFunc func(root string, files []string)
	}{
		{
			name:         "motd",
			bname:        "motd",
			doc:          `The "message" shown at login`,
			year:         2026,
			validateFunc: golden("motd"),
		},
		{
			name:         "ntpconf",
			bname:        "ntpconf",
			doc:          "The NTP config",
			requires:     []string{"managedfile"},
			year:         2026,
			validateFunc: golden("ntpconf"),
		},
		{
			name:  "a new file has the year that the scaffold writes it",
			bname: "motd",
			doc:   "The message shown at login",
			year:  2031,
			validateFunc: func(root string, files []string) {
				got, err := s.fs.ReadFile(filepath.Join(root, files[0]))
				s.Require().NoError(err)
				s.Equal(
					"// Copyright (c) 2031 John Dewey",
					strings.SplitN(string(got), "\n", 2)[0],
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			behavior.SetNowFn(func() time.Time {
				return time.Date(tc.year, time.January, 1, 0, 0, 0, 0, time.UTC)
			})
			root := s.checkout(allGo)

			files, err := behavior.Scaffold(
				context.Background(),
				root,
				tc.bname,
				"",
				tc.doc,
				tc.requires,
			)
			s.Require().NoError(err)

			tc.validateFunc(root, files)
		})
	}
}

func TestScaffoldPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ScaffoldPublicTestSuite))
}
