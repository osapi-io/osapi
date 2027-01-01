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

package extensioncmd_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
)

type CreatePublicTestSuite struct {
	suite.Suite

	fs avfs.VFS
	// runs is each run of the go command, with its words.
	runs [][]string
	// tidy is the error of go mod tidy.
	tidy error
	// collector is each call of CreateCollector, and collectorErr its error.
	collector    []string
	collectorErr error
	previous     trace.TracerProvider
	recorder     *tracetest.SpanRecorder
}

func (s *CreatePublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/work", 0o755))
	s.Require().NoError(s.fs.Chdir("/work"))
	s.runs, s.tidy, s.collector, s.collectorErr = nil, nil, nil, nil
	extensioncmd.SetGoVersion("go1.27.5")
}

func (s *CreatePublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	extensioncmd.ResetTemplates()
	extensioncmd.ResetGoVersion()
}

func (s *CreatePublicTestSuite) deps() extensioncmd.Deps {
	return extensioncmd.Deps{
		FS: s.fs,
		Run: func(_ context.Context, _ []string, name string, args ...string) ([]byte, error) {
			s.runs = append(s.runs, append([]string{name}, args...))

			return nil, s.tidy
		},
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
		CreateCollector: func(name, dir, module string) ([]string, error) {
			s.collector = append(s.collector, name, dir, module)

			return []string{"go.mod", "raid.go"}, s.collectorErr
		},
		Version: func() string { return "v1.4.0" },
	}
}

// file is the content of a file that create wrote.
func (s *CreatePublicTestSuite) file(
	p string,
) string {
	data, err := s.fs.ReadFile(p)
	s.Require().NoError(err)

	return string(data)
}

// spans are the name of each span that ended.
func (s *CreatePublicTestSuite) spans() []string {
	ended := s.recorder.Ended()
	out := make([]string, 0, len(ended))
	for _, sp := range ended {
		out = append(out, sp.Name())
	}

	return out
}

func (s *CreatePublicTestSuite) TestCreate() {
	behavior := extensioncmd.CreateInput{Name: "acme.hello", Kind: "behavior"}
	tests := []struct {
		name         string
		in           extensioncmd.CreateInput
		setup        func(d *extensioncmd.Deps)
		wantErr      string
		validateFunc func(out extensioncmd.CreateOutput)
	}{
		{
			name: "when the kind is behavior, it writes the module of this osapi and runs go mod tidy",
			in:   behavior,
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Equal(extensioncmd.CreateOutput{
					Name: "acme.hello", Kind: "behavior",
					Module: "example.com/acme/osapi-hello", Dir: "acme-hello",
					Files: []string{
						".github/workflows/test.yml", "extension.go", "go.mod",
						"hello/hello.go", "hello/hello_public_test.go",
					},
					Next: []extensioncmd.Step{
						{Step: "cd acme-hello && go tool osapi extension generate"},
						{Step: "go test ./..."},
						{Step: "git add each file, and commit"},
						{Step: "osapi xbuild --with example.com/acme/osapi-hello=/work/acme-hello"},
					},
				}, out)
				s.Equal("module example.com/acme/osapi-hello\n\ngo 1.27.5\n\n"+
					"require github.com/osapi-io/osapi v1.4.0\n\n"+
					"tool github.com/osapi-io/osapi\n", s.file("/work/acme-hello/go.mod"))
				s.Contains(s.file("/work/acme-hello/extension.go"),
					`_ "example.com/acme/osapi-hello/hello/gen"`)
				s.Contains(
					s.file("/work/acme-hello/hello/hello.go"),
					`"acme.hello", "The hello of the host"`,
				)
				s.Contains(s.file("/work/acme-hello/hello/hello_public_test.go"),
					"func TestHelloPublicTestSuite(t *testing.T)")
				s.Equal([][]string{{"go", "-C", "acme-hello", "mod", "tidy", "-e"}}, s.runs)
				s.Equal([]string{
					"file.write", "file.write", "file.write", "file.write", "file.write",
					"extension.go", "extension.create",
				}, s.spans())
			},
		},
		{
			name: "when a checkout of osapi is given, the module replaces osapi with it, and xbuild has it",
			in: extensioncmd.CreateInput{
				Name: "acme.greet", Kind: "endpoint", Dir: "/srv/greet",
				Module: "github.com/acme/greet", OSAPIPath: "/src/osapi",
			},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Contains(s.file("/srv/greet/go.mod"),
					"require github.com/osapi-io/osapi v0.0.0\n\n"+
						"replace github.com/osapi-io/osapi => /src/osapi\n")
				s.Contains(s.file("/srv/greet/greet/greet.go"), "`schema:\"AcmeGreetList\"`")
				s.Equal("osapi xbuild --with github.com/osapi-io/osapi=/src/osapi "+
					"--with github.com/acme/greet=/srv/greet", out.Next[3].Step)
			},
		},
		{
			name: "when the checkout is a relative path, the replace and xbuild have its absolute path",
			in: extensioncmd.CreateInput{
				Name: "acme.greet", Kind: "endpoint", OSAPIPath: "./osapi",
			},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Contains(s.file("/work/acme-greet/go.mod"),
					"replace github.com/osapi-io/osapi => /work/osapi\n")
				s.Equal("osapi xbuild --with github.com/osapi-io/osapi=/work/osapi "+
					"--with example.com/acme/osapi-greet=/work/acme-greet", out.Next[3].Step)
			},
		},
		{
			name: "when the checkout has no absolute path, it is the error",
			in: extensioncmd.CreateInput{
				Name: "acme.greet", Kind: "endpoint", OSAPIPath: "./osapi",
			},
			setup: func(d *extensioncmd.Deps) {
				ffs := failfs.New(s.fs)
				s.Require().NoError(ffs.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
						if fn == avfs.FnAbs && p.Path == "./osapi" {
							return errors.New("no working directory")
						}

						return nil
					}))
				d.FS = ffs
			},
			wantErr: "--osapi-path: no working directory",
		},
		{
			name: "when the directory has no absolute path, it is the error",
			in:   extensioncmd.CreateInput{Name: "acme.greet", Kind: "endpoint"},
			setup: func(d *extensioncmd.Deps) {
				ffs := failfs.New(s.fs)
				s.Require().NoError(ffs.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnAbs {
							return errors.New("no working directory")
						}

						return nil
					}))
				d.FS = ffs
			},
			wantErr: "the directory acme-greet: no working directory",
		},
		{
			name: "when the kind is reconciler, the package imports it, for it has no gen package",
			in: extensioncmd.CreateInput{
				Name: "acme.tick", Kind: "reconciler", OSAPIVersion: "v1.3.0",
			},
			setup: func(*extensioncmd.Deps) { extensioncmd.SetGoVersion("devel go1.28-abc") },
			validateFunc: func(_ extensioncmd.CreateOutput) {
				s.Equal("module example.com/acme/osapi-tick\n\n"+
					"require github.com/osapi-io/osapi v1.3.0\n\n"+
					"tool github.com/osapi-io/osapi\n", s.file("/work/acme-tick/go.mod"))
				s.Contains(
					s.file("/work/acme-tick/extension.go"),
					`_ "example.com/acme/osapi-tick/tick"`,
				)
				s.Contains(s.file("/work/acme-tick/tick/tick.go"), `reconciler.Kind("AcmeTick")`)
			},
		},
		{
			name: "when the kind is sink, the package imports it, for it has no gen package",
			in: extensioncmd.CreateInput{
				Name: "acme.relay", Kind: "sink", OSAPIVersion: "v1.3.0",
			},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Contains(
					s.file("/work/acme-relay/extension.go"),
					`_ "example.com/acme/osapi-relay/relay"`,
				)
				s.Contains(s.file("/work/acme-relay/relay/relay.go"), `sink.Register(sink.Define(`)
				s.Contains(
					s.file("/work/acme-relay/relay/relay_public_test.go"),
					"RelayPublicTestSuite",
				)
				s.Contains(out.Files, "relay/relay.go")
			},
		},
		{
			name: "when the kind is vault, the package imports it, for it has no gen package",
			in: extensioncmd.CreateInput{
				Name: "acme.store", Kind: "vault", OSAPIVersion: "v1.3.0",
			},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Contains(
					s.file("/work/acme-store/extension.go"),
					`_ "example.com/acme/osapi-store/store"`,
				)
				s.Contains(
					s.file("/work/acme-store/store/store.go"),
					`vault.Register(vault.Define(`,
				)
				s.Contains(
					s.file("/work/acme-store/store/store_public_test.go"),
					"StorePublicTestSuite",
				)
				s.Contains(out.Files, "store/store.go")
			},
		},
		{
			name: "when the kind is migration, it writes the migration in the file of its " +
				"number with its test, and the package imports it",
			in: extensioncmd.CreateInput{
				Name: "acme.shift", Kind: "migration", OSAPIVersion: "v1.3.0",
			},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Contains(
					s.file("/work/acme-shift/extension.go"),
					`_ "example.com/acme/osapi-shift/shift"`,
				)
				part := s.file("/work/acme-shift/shift/0001_shift.go")
				s.Contains(part, `1, "acme.shift", "v0.1.0",`)
				s.Contains(part, `migration.Writes("/var/lib/acme/shift/*")`)
				s.Contains(
					s.file("/work/acme-shift/shift/0001_shift_test.go"),
					"migrationtest.Check(s.T(), osfs.NewWithNoIdm(), \".\")",
				)
				s.Equal([]string{
					".github/workflows/test.yml", "extension.go", "go.mod",
					"shift/0001_shift.go", "shift/0001_shift_test.go",
				}, out.Files)
			},
		},
		{
			name: "when the kind is collector, gohai writes its module, which pins gohai",
			in:   extensioncmd.CreateInput{Name: "acme.raid", Kind: "collector"},
			validateFunc: func(out extensioncmd.CreateOutput) {
				s.Equal(
					[]string{"acme.raid", "acme-raid", "example.com/acme/gohai-raid"},
					s.collector,
				)
				s.Equal([]string{"go.mod", "raid.go"}, out.Files)
				s.Equal([]extensioncmd.Step{
					{Step: "cd acme-raid && go test ./..."},
					{Step: "osapi xbuild --with example.com/acme/gohai-raid=/work/acme-raid"},
				}, out.Next)
				s.Empty(s.runs)
				s.Equal([]string{"extension.create"}, s.spans())
			},
		},
		{
			name:    "when gohai's create fails, it is the error",
			in:      extensioncmd.CreateInput{Name: "acme.raid", Kind: "collector"},
			setup:   func(*extensioncmd.Deps) { s.collectorErr = errors.New("taken") },
			wantErr: "taken",
		},
		{
			name:    "when the name has no vendor, it is refused",
			in:      extensioncmd.CreateInput{Name: "hello", Kind: "behavior"},
			wantErr: `name "hello" must be <vendor>.<name>: two words of lowercase letters and digits, with one dot`,
		},
		{
			name:    "when the name is a Go keyword, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.type", Kind: "behavior"},
			wantErr: `"type" is a Go keyword, so it cannot be the Go package of the part: choose another name`,
		},
		{
			name:    "when the name is c, the echo context of the gen files of an endpoint, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.c", Kind: "endpoint"},
			wantErr: `the files of a new module use "c", so it cannot be the Go package`,
		},
		{
			name:    "when the name is cmd, the command of the gen files of an endpoint, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.cmd", Kind: "endpoint"},
			wantErr: `the files of a new module use "cmd", so it cannot be the Go package`,
		},
		{
			name:    "when the name is context, which the test of an endpoint imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.context", Kind: "endpoint"},
			wantErr: `the files of a new module use "context", so it cannot be the Go package`,
		},
		{
			name:    "when the name is ctx, a local of the gen files of a behavior, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.ctx", Kind: "behavior"},
			wantErr: `the files of a new module use "ctx", so it cannot be the Go package`,
		},
		{
			name:    "when the name is d, a local of the gen files of a behavior, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.d", Kind: "behavior"},
			wantErr: `the files of a new module use "d", so it cannot be the Go package`,
		},
		{
			name:    "when the name is error, which the test of an endpoint names, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.error", Kind: "endpoint"},
			wantErr: `"error" is a predeclared name of Go`,
		},
		{
			name:    "when the name is extensiontest, which the test of a behavior imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.extensiontest", Kind: "behavior"},
			wantErr: `the files of a new module use "extensiontest", so it cannot be the Go package`,
		},
		{
			name:    "when the name is gen, a package that generate skips, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.gen", Kind: "behavior"},
			wantErr: `the files of a new module use "gen", so it cannot be the Go package`,
		},
		{
			name:    "when the name is in, a local of the gen files of a behavior, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.in", Kind: "behavior"},
			wantErr: `the files of a new module use "in", so it cannot be the Go package`,
		},
		{
			name:    "when the name is init, which no package can import, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.init", Kind: "reconciler"},
			wantErr: `the files of a new module use "init", so it cannot be the Go package`,
		},
		{
			name:    "when the name is main, which no package can import, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.main", Kind: "behavior"},
			wantErr: `the files of a new module use "main", so it cannot be the Go package`,
		},
		{
			name:    "when the name is new, which each test calls, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.new", Kind: "behavior"},
			wantErr: `"new" is a predeclared name of Go`,
		},
		{
			name:    "when the name is bool, a predeclared name that the test of a migration uses, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.bool", Kind: "migration"},
			wantErr: `"bool" is a predeclared name of Go, such as bool or true`,
		},
		{
			name:    "when the name is nil, a predeclared name that the test of a vault uses, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.nil", Kind: "vault"},
			wantErr: `"nil" is a predeclared name of Go`,
		},
		{
			name:    "when the name is migrationtest, which the test of a migration imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.migrationtest", Kind: "migration"},
			wantErr: `the files of a new module use "migrationtest", so it cannot be the Go package`,
		},
		{
			name:    "when the name is reconciler, which the test of a reconciler imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.reconciler", Kind: "reconciler"},
			wantErr: `the files of a new module use "reconciler", so it cannot be the Go package`,
		},
		{
			name:    "when the name is s, which is the receiver of each test, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.s", Kind: "behavior"},
			wantErr: `the files of a new module use "s", so it cannot be the Go package`,
		},
		{
			name:    "when the name is string, which each test names, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.string", Kind: "behavior"},
			wantErr: `"string" is a predeclared name of Go`,
		},
		{
			name:    "when the name is suite, which each test imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.suite", Kind: "behavior"},
			wantErr: `the files of a new module use "suite", so it cannot be the Go package`,
		},
		{
			name:    "when the name is tc, which is the row of each test, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.tc", Kind: "behavior"},
			wantErr: `the files of a new module use "tc", so it cannot be the Go package`,
		},
		{
			name:    "when the name is testing, which each test imports, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.testing", Kind: "behavior"},
			wantErr: `the files of a new module use "testing", so it cannot be the Go package`,
		},
		{
			name:    "when the name is tests, which are the rows of each test, it is refused",
			in:      extensioncmd.CreateInput{Name: "acme.tests", Kind: "behavior"},
			wantErr: `the files of a new module use "tests", so it cannot be the Go package`,
		},
		{
			name:  "when this osapi is a development build and no osapi is given, it is refused",
			in:    behavior,
			setup: func(d *extensioncmd.Deps) { d.Version = func() string { return "" } },
			wantErr: "this osapi is a development build, whose version go get cannot fetch: give " +
				"--osapi-path for a checkout of osapi, or --osapi-version for a release, such as v1.4.0",
		},
		{
			name: "when the directory has one of the files, it writes nothing",
			in:   behavior,
			setup: func(*extensioncmd.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/work/acme-hello", 0o755))
				s.Require().
					NoError(s.fs.WriteFile("/work/acme-hello/go.mod", []byte("module x\n"), 0o644))
			},
			wantErr: "acme-hello has go.mod: create writes a new module",
		},
		{
			name: "when the directory cannot be made, it is the error",
			in:   extensioncmd.CreateInput{Name: "acme.hello", Kind: "behavior", Dir: "/work/file"},
			setup: func(*extensioncmd.Deps) {
				s.Require().NoError(s.fs.WriteFile("/work/file", []byte("x"), 0o644))
			},
			wantErr: "write /work/file/.github/workflows/test.yml",
		},
		{
			name:    "when go mod tidy fails, it says what to run",
			in:      behavior,
			setup:   func(*extensioncmd.Deps) { s.tidy = errors.New("no network") },
			wantErr: "create wrote the files, but go mod tidy failed: in acme-hello, run go mod tidy -e: no network",
		},
		{
			name: "when the tracer does not start, it is the error",
			in:   behavior,
			setup: func(d *extensioncmd.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errors.New("no exporter")
				}
			},
			wantErr: "no exporter",
		},
		{
			name:    "when a template does not parse, it is the error",
			in:      behavior,
			setup:   func(*extensioncmd.Deps) { templates(fstest.MapFS{"template/go.mod.tmpl": {Data: []byte("{{")}}) },
			wantErr: "parse go.mod.tmpl",
		},
		{
			name: "when a template does not render, it is the error",
			in:   behavior,
			setup: func(*extensioncmd.Deps) {
				templates(fstest.MapFS{"template/go.mod.tmpl": {Data: []byte("{{.Nothing}}")}})
			},
			wantErr: "render go.mod.tmpl",
		},
		{
			name: "when a Go file does not format, it is the error",
			in:   behavior,
			setup: func(*extensioncmd.Deps) {
				templates(
					fstest.MapFS{"template/behavior/part.go.tmpl": {Data: []byte("package {")}},
				)
			},
			wantErr: "format hello/hello.go",
		},
		{
			name: "when a template cannot be read, it is the error",
			in:   behavior,
			setup: func(*extensioncmd.Deps) {
				templates(fstest.MapFS{"template/x": {Mode: fs.ModeSymlink, Data: []byte("gone")}})
			},
			wantErr: "template/x",
		},
		{
			name:    "when the templates are not there, it is the error",
			in:      behavior,
			setup:   func(*extensioncmd.Deps) { templates(fstest.MapFS{}) },
			wantErr: "template",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.setup != nil {
				tc.setup(&d)
			}

			out, err := extensioncmd.Create(context.Background(), d, tc.in)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(out)
		})
	}
}

// templates gives create the files of fsys.
func templates(
	fsys fs.FS,
) {
	extensioncmd.SetTemplates(fsys)
}

func TestCreatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(CreatePublicTestSuite))
}
