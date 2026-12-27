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
	"slices"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
)

// module and dir are the extension module of the tests.
const (
	module = "example.com/acme"
	dir    = "/work/acme"
)

// parts is the first list of the packages of the module: before the first
// pass, with no gen package. Its last package imports nothing, so its line
// ends with a tab.
const parts = "example.com/acme\tacme\t1\texample.com/acme/hello/gen fmt\n" +
	"example.com/acme/hello\thello\t1\tcontext fmt\n" +
	"example.com/acme/tick\ttick\t1\tcontext\n" +
	"example.com/acme/cmd/acme\tmain\t1\tfmt\n" +
	"example.com/acme/docs\t\t0\t\n" +
	"a line of the wrong shape\n" +
	"example.com/acme/bad\tbad\tmany\t\n" +
	"example.com/acme/plain\tplain\t1\t\n"

// withGen is the list after the first pass, with the gen package of hello.
const withGen = parts + "example.com/acme/hello/gen\tgen\t1\texample.com/acme/hello\n"

type MethodsPublicTestSuite struct {
	suite.Suite

	fs avfs.VFS
	// calls is each run: the command and its words, the -C of go left out.
	calls []string
	// answers is the standard output of each run, by its key, and fail its
	// error. lists are the answers of each list of the packages, in order:
	// a list after the last fails.
	answers map[string]string
	fail    map[string]error
	lists   []string
	// linked is the extensions.go of each build of the program.
	linked []string
	// previous is the tracer provider before the sub-test, and recorder has
	// the spans of the sub-test.
	previous trace.TracerProvider
	recorder *tracetest.SpanRecorder
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll(dir, 0o755))
	s.Require().NoError(s.fs.WriteFile(dir+"/go.mod", []byte("module "+module+"\n"), 0o644))
	s.calls = nil
	s.answers = map[string]string{
		"list module": module + "\t" + dir + "\n",
		"list osapi":  "v1.4.0\t\n",
		"pass parts":  `{"behaviors":["acme.hello"],"groups":[],"reconcilers":["acme.tick"]}`,
	}
	s.fail = map[string]error{}
	s.lists = []string{parts, withGen}
	s.linked = nil
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// key names a run: the subcommand of go, such as list module or mod tidy,
// or the pass of the program of the generators.
func key(
	name string,
	args []string,
) string {
	if name != "go" {
		return "pass " + args[len(args)-1]
	}
	if len(args) >= 2 && args[0] == "-C" {
		args = args[2:]
	}
	switch {
	case args[0] == "list" && slices.Contains(args, "-e"):
		return "list packages"
	case args[0] == "list" && args[len(args)-1] == "github.com/osapi-io/osapi":
		return "list osapi"
	case args[0] == "list":
		return "list module"
	case args[0] == "mod":
		return "mod " + args[1]
	}

	return args[0]
}

// run is the Run of the deps: it keeps each run, and answers as the suite
// says.
func (s *MethodsPublicTestSuite) run(
	_ context.Context,
	env []string,
	name string,
	args ...string,
) ([]byte, error) {
	k := key(name, args)
	s.calls = append(s.calls, k)
	// The program of the generators runs in UTC, and the go command in the
	// zone of the computer.
	if strings.HasPrefix(k, "pass ") {
		s.Equal([]string{"TZ=UTC"}, env)
	} else {
		s.Empty(env)
	}
	if err := s.fail[k]; err != nil {
		return nil, err
	}
	if k == "mod tidy" {
		s.Equal("-e", args[len(args)-1])
	}
	if k == "build" {
		data, err := s.fs.ReadFile(args[1] + "/extensions.go")
		s.Require().NoError(err)
		s.linked = append(s.linked, string(data))
	}
	if k == "list packages" {
		// A list after the last answer fails, as go list does on a module
		// that the pass broke.
		if len(s.lists) == 0 {
			return nil, errors.New("no Go files")
		}
		out := s.lists[0]
		s.lists = s.lists[1:]

		return []byte(out), nil
	}

	return []byte(s.answers[k]), nil
}

func (s *MethodsPublicTestSuite) deps() extensioncmd.Deps {
	return extensioncmd.Deps{
		FS:  s.fs,
		Run: s.run,
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
	}
}

// spans are the name of each span that ended.
func (s *MethodsPublicTestSuite) spans() []string {
	ended := s.recorder.Ended()
	out := make([]string, 0, len(ended))
	for _, sp := range ended {
		out = append(out, sp.Name())
	}

	return out
}

func (s *MethodsPublicTestSuite) TestGenerate() {
	tests := []struct {
		name         string
		setup        func()
		deps         func(d extensioncmd.Deps) extensioncmd.Deps
		wantErr      string
		validateFunc func(out extensioncmd.GenerateOutput)
	}{
		{
			name: "when the module requires a version of osapi, two passes run with it",
			validateFunc: func(out extensioncmd.GenerateOutput) {
				s.Equal(extensioncmd.GenerateOutput{
					Module: module,
					Dir:    dir,
					OSAPI:  "v1.4.0",
					Parts: []extensioncmd.Part{
						{Kind: "behavior", Name: "acme.hello"},
						{Kind: "reconciler", Name: "acme.tick"},
					},
					Generated: []string{"example.com/acme/hello/gen"},
					Next: []extensioncmd.Step{
						{Step: "go test ./..."},
						{Step: "git add each gen directory, and commit"},
						{Step: "osapi xbuild --with " + module + "=" + dir},
					},
				}, out)
				build := []string{"version", "mod init", "mod edit", "get", "mod tidy", "build"}
				want := append([]string{"list module", "list osapi", "list packages"}, build...)
				want = append(want, "pass parts", "list packages")
				want = append(want, build...)
				s.Equal(append(want, "pass groups"), s.calls)
				// The first pass links the packages that import no gen
				// package, and the second the gen packages too.
				s.Require().Len(s.linked, 2)
				for i, pkgs := range [][]string{
					{"example.com/acme/hello", "example.com/acme/tick", "example.com/acme/plain"},
					{"example.com/acme/hello", "example.com/acme/tick", "example.com/acme/plain", "example.com/acme/hello/gen"},
				} {
					for _, p := range pkgs {
						s.Contains(s.linked[i], `_ "`+p+`"`)
					}
					s.NotContains(s.linked[i], `_ "example.com/acme"`)
					s.NotContains(s.linked[i], "cmd/acme")
					s.NotContains(s.linked[i], "docs")
				}
				s.NotContains(s.linked[0], "hello/gen")
				s.Contains(s.spans(), "extension.generate")
				s.Contains(s.spans(), "extension.pass")
				s.Contains(s.spans(), "extension.go")
			},
		},
		{
			name: "when the module replaces osapi with a directory, the passes build from it",
			setup: func() {
				s.answers["list osapi"] = "v0.0.0\t/src/osapi\n"
				s.Require().NoError(s.fs.MkdirAll("/src/osapi", 0o755))
				s.Require().NoError(s.fs.WriteFile("/src/osapi/go.mod",
					[]byte("module github.com/osapi-io/osapi\n"), 0o644))
			},
			validateFunc: func(out extensioncmd.GenerateOutput) {
				s.Equal("/src/osapi", out.OSAPI)
				s.NotContains(s.calls, "get")
			},
		},
		{
			name: "when the module has only a reconciler, there is nothing to generate",
			setup: func() {
				s.answers["pass parts"] = `{"behaviors":[],"groups":[],"reconcilers":["acme.tick"]}`
				s.lists = []string{parts, parts}
			},
			validateFunc: func(out extensioncmd.GenerateOutput) {
				s.Equal([]extensioncmd.Part{{Kind: "reconciler", Name: "acme.tick"}}, out.Parts)
				s.Equal([]string{}, out.Generated)
				s.Equal([]extensioncmd.Step{
					{Step: "osapi xbuild --with " + module + "=" + dir},
				}, out.Next)
				s.NotContains(s.calls, "pass groups")
				s.Len(s.linked, 1)
			},
		},
		{
			name:    "when the module registers no part, the run refuses it",
			setup:   func() { s.answers["pass parts"] = `{"behaviors":[],"groups":[],"reconcilers":[]}` },
			wantErr: "the module example.com/acme registers no part of osapi",
		},
		{
			name:    "when the pass of the parts does not give its parts, the run stops",
			setup:   func() { s.answers["pass parts"] = "acme.hello" },
			wantErr: "read the parts of the pass parts",
		},
		{
			name: "when the tracer does not start, the run stops",
			deps: func(d extensioncmd.Deps) extensioncmd.Deps {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errors.New("no exporter")
				}

				return d
			},
			wantErr: "no exporter",
		},
		{
			name: "when the directory is not in a module, the run says where to run it",
			// Outside a module, go list -m exits 0 with this.
			setup:   func() { s.answers["list module"] = "command-line-arguments\t\n" },
			wantErr: "is not in a Go module",
		},
		{
			name:    "when the go command cannot read the module, the run stops",
			setup:   func() { s.fail["list module"] = errors.New("go.mod:1: unknown directive") },
			wantErr: "read the module of .: go.mod:1: unknown directive",
		},
		{
			name:    "when the module is osapi, the run says to run go generate",
			setup:   func() { s.answers["list module"] = "github.com/osapi-io/osapi\t/src/osapi\n" },
			wantErr: "this is the osapi module",
		},
		{
			name:    "when the module does not require osapi, the run says how to add it",
			setup:   func() { s.fail["list osapi"] = errors.New("not a known dependency") },
			wantErr: "go get -tool github.com/osapi-io/osapi",
		},
		{
			name:    "when the packages cannot be listed, the run stops",
			setup:   func() { s.fail["list packages"] = errors.New("bad pattern") },
			wantErr: "list the packages of the module",
		},
		{
			name:    "when no package can link, the run says why",
			setup:   func() { s.lists = []string{"example.com/acme/hello/gen\tgen\t1\t\n"} },
			wantErr: "has no package to generate from",
		},
		{
			name:    "when the build directory cannot be made, the run stops",
			setup:   func() { s.Require().NoError(s.fs.RemoveAll("/tmp")) },
			wantErr: "make the build directory",
		},
		{
			name:    "when the program does not build, the run stops at the first pass",
			setup:   func() { s.fail["build"] = errors.New("undefined: x") },
			wantErr: "build the generators for the pass parts",
		},
		{
			name:    "when a pass fails, the run stops with its error",
			setup:   func() { s.fail["pass parts"] = errors.New("acme.hello: no examples") },
			wantErr: "the pass parts: acme.hello: no examples",
		},
		{
			name:    "when the packages cannot be listed after the first pass, the run stops",
			setup:   func() { s.lists = []string{parts} },
			wantErr: "list the packages of the module",
		},
		{
			name:    "when the second pass fails, the run stops with its error",
			setup:   func() { s.fail["pass groups"] = errors.New("acme.hello has no endpoint group") },
			wantErr: "the pass groups: acme.hello has no endpoint group",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			d := s.deps()
			if tc.deps != nil {
				d = tc.deps(d)
			}

			out, err := extensioncmd.Generate(context.Background(), d,
				extensioncmd.GenerateInput{Dir: "."})

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(out)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
