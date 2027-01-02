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
	"github.com/osapi-io/gohai/pkg/gohai/extensiontest"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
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
// or the pass of the program of the generators. The tidy of the module, not
// of the build of a pass, is mod tidy of the module.
func key(
	name string,
	args []string,
) string {
	if name != "go" {
		return "pass " + args[len(args)-1]
	}
	at := ""
	if len(args) >= 2 && args[0] == "-C" {
		at, args = args[1], args[2:]
	}
	switch {
	case args[0] == "mod" && args[1] == "tidy" && at == dir:
		return "mod tidy of the module"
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
	// Only the tidy of the module, after the passes, refuses an import that
	// does not resolve.
	switch k {
	case "mod tidy of the module":
		s.NotContains(args, "-e")
	case "mod tidy":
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
						{Step: "git add each gen directory, go.mod and go.sum, and commit"},
						{Step: "osapi xbuild --with " + module + "=" + dir},
					},
				}, out)
				build := []string{"version", "mod init", "mod edit", "get", "mod tidy", "build"}
				want := append([]string{"list module", "list osapi", "list packages"}, build...)
				want = append(want, "pass parts", "list packages")
				want = append(want, build...)
				s.Equal(append(want, "pass groups", "mod tidy of the module"), s.calls)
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
				s.Contains(s.calls, "mod tidy of the module")
				s.Len(s.linked, 1)
			},
		},
		{
			name: "when the module has only a migration, generate lists it, and there is nothing " +
				"to generate",
			setup: func() {
				s.answers["pass parts"] = `{"behaviors":[],"groups":[],"reconcilers":[],` +
					`"migrations":["acme.move-store"]}`
				s.lists = []string{parts, parts}
			},
			validateFunc: func(out extensioncmd.GenerateOutput) {
				s.Equal(
					[]extensioncmd.Part{{Kind: "migration", Name: "acme.move-store"}},
					out.Parts,
				)
				s.Equal([]string{}, out.Generated)
				s.NotContains(s.calls, "pass groups")
			},
		},
		{
			name: "when the first pass writes the typed steps, the module requires their modules",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll(dir+"/gen/step", 0o755))
				s.Require().NoError(s.fs.WriteFile(dir+"/gen/step/step.go",
					[]byte("package step\n"), 0o644))
			},
			validateFunc: func(out extensioncmd.GenerateOutput) {
				s.Equal([]string{"example.com/acme/hello/gen", "example.com/acme/gen/step"},
					out.Generated)
				s.Equal([]string{"pass groups", "mod tidy of the module"}, s.calls[len(s.calls)-2:])
			},
		},
		{
			name:    "when the module does not get the modules of its code, the run stops",
			setup:   func() { s.fail["mod tidy of the module"] = errors.New("no network") },
			wantErr: "require the modules of the generated code: no network",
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

// raidSpec is the fact of raid, as gohai describes it.
var raidSpec = collectors.Spec{
	Name:   "acme.raid",
	Fields: []collectors.Field{{Name: "level", Type: "int"}},
	Reads: []collectors.Reads{{
		Platform: "debian", Files: []string{"/proc/mdstat"}, Commands: []string{"mdadm --detail"},
	}},
	Privilege: collectors.Privilege{Needs: "/dev/md0 needs root"},
}

// The extensions of the tests: the gohai extension raid, and a part of each
// kind, which registerParts registers.
var (
	raid = types.Extension{
		Name: "acme.raid", Kind: types.ExtensionCollector,
		Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
		Sum: "h1:raid=", SumStatus: types.SumVerified,
	}
	items = []types.Extension{
		raid,
		{Name: "acme.hello", Kind: types.ExtensionBehavior, SumStatus: types.SumDevel},
		{Name: "acme.greet", Kind: types.ExtensionEndpoint, SumStatus: types.SumDevel},
		{Name: "acme.tick", Kind: types.ExtensionReconciler, SumStatus: types.SumDevel},
		{Name: "acme.relay", Kind: types.ExtensionSink, SumStatus: types.SumDevel},
		{Name: "acme.store", Kind: types.ExtensionVault, SumStatus: types.SumDevel},
		{Name: "acme.move-store", Kind: types.ExtensionMigration, SumStatus: types.SumDevel},
	}
)

// registerParts registers a part of each kind of an extension, and a
// built-in behavior, and returns the function that removes them.
func registerParts() func() {
	behavior.Register(behavior.Define("acme.hello", "The greeting", behavior.Node))
	backup := behavior.Define("acme.backup", "The backups", behavior.Node)
	backup.ReadFiles = []string{"/etc/backup.conf"}
	backup.Writes = []string{"/var/backups/*"}
	backup.Runs = []string{"tar"}
	backup.Relaxed = []behavior.Relax{behavior.PrivateDevices}
	backup.GroupNames = []string{"backup"}
	backup.RootCalls = []*behavior.RootCall{
		{
			Program: "mount", WritePaths: []string{"/mnt/backup"}, Caps: []string{"CAP_SYS_ADMIN"},
			Relaxed: []behavior.Relax{behavior.ProtectSystem}, RootEq: true,
		},
		{Program: "fsfreeze", NoWrites: true},
	}
	backup.Steps = []*behavior.PrivilegedStep{{
		Name: "snapshot", RunsPrograms: []string{"lvcreate"}, Caps: []string{"CAP_SYS_ADMIN"},
		WritePaths: []string{"/dev/vg0/*"}, Relaxed: []behavior.Relax{behavior.ProtectHome},
		RootEq: true,
	}}
	backup.Methods = []*behavior.Method{
		{Name: "get", Verb: types.VerbRead},
		{Name: "run", Verb: types.VerbWrite, Action: true},
	}
	behavior.Register(backup)
	safe := behavior.Define("acme.vault", "The vault", behavior.Node)
	safe.GroupNames = []string{"vault"}
	safe.Relaxed = []behavior.Relax{behavior.ProtectSystem}
	safe.RootCalls = []*behavior.RootCall{
		{Name: "wipe", Program: "shred", WritePaths: []string{"/var/vault/*"}},
	}
	safe.Steps = []*behavior.PrivilegedStep{
		{
			Name: "write", WritePaths: []string{"*"},
			Relaxed: []behavior.Relax{behavior.ProtectKernelTunables}, RootEq: true,
		},
		{Name: "status", RunsPrograms: []string{"vault-status"}, ReadOnly: true},
		{Name: "remove", WritePaths: []string{"/var/vault/*"}, RootEq: true},
	}
	behavior.Register(safe)
	seal := behavior.Define("acme.seal", "The seal", behavior.Node)
	seal.Relaxed = []behavior.Relax{behavior.ProtectKernelModules}
	seal.RootCalls = []*behavior.RootCall{{
		Name: "seal", Program: "vaultctl", ReadPaths: []string{"/etc/vault/key"},
		Caps: []string{"CAP_IPC_LOCK"}, Relaxed: []behavior.Relax{behavior.ProtectClock},
		RootEq: true,
	}}
	behavior.Register(seal)
	keeper := behavior.Define("acme.keeper", "The keeper", behavior.Node,
		behavior.UsesSteps(safe, "write"), behavior.UsesCalls(seal, "seal"))
	keeper.Requires = []*behavior.Behavior{safe, seal}
	behavior.Register(keeper)
	behavior.Register(behavior.Define("plain", "A built-in", behavior.Node))
	type in struct{}
	endpoint.Register(endpoint.Define("acme.greet", "The greetings",
		endpoint.Get[in, in]("list"), endpoint.Post[in, in]("open").Action("open").Public()))
	reconciler.Register(reconciler.Define("acme.tick", "Does nothing.",
		func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
			return reconciler.Result{}, nil
		}))
	// The sink type has no doc tag on its field, so validate refuses it.
	type relay struct {
		URL string `mapstructure:"url"`
	}
	sink.RegisterBy(sink.Define(
		"acme.relay",
		"Relays.",
		nil,
		func(relay, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil },
	), "example.com/acme/relay")
	// The vault type has no open, so validate refuses it.
	vault.RegisterBy(vault.Define[struct{}]("acme.store", "Each secret in the store.", nil, nil),
		"example.com/acme/store")
	// The migration has no release, so validate refuses it.
	migration.Register(migration.Define(1, "acme.move-store", "", "Move the store",
		nil, nil, migration.Stops("osapi-controller"), migration.Reads("/var/lib/acme/old.db"),
		migration.Writes("/var/lib/acme/*")))

	return func() {
		migration.Unregister("acme.move-store")
		sink.Unregister("acme.relay")
		vault.Unregister("acme.store")
		behavior.Unregister("acme.hello")
		behavior.Unregister("acme.backup")
		behavior.Unregister("acme.vault")
		behavior.Unregister("acme.seal")
		behavior.Unregister("acme.keeper")
		behavior.Unregister("plain")
		endpoint.Unregister("acme.greet")
		reconciler.Unregister("acme.tick")
	}
}

// extensionDeps are the deps of the commands that read the extensions of
// the binary: items, and the fact of raid.
func extensionDeps(
	items ...types.Extension,
) extensioncmd.Deps {
	return extensioncmd.Deps{
		Extensions:        func(context.Context) []types.Extension { return items },
		CollectorSpecs:    func() ([]collectors.Spec, error) { return []collectors.Spec{raidSpec}, nil },
		CollectorProblems: func() []extensiontest.Problem { return nil },
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		deps         extensioncmd.Deps
		validateFunc func(out extensioncmd.ListOutput, err error)
	}{
		{
			name: "when the binary has extensions, each is an item with the status of its hash",
			deps: extensionDeps(items...),
			validateFunc: func(out extensioncmd.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal(items, out.Items)
			},
		},
		{
			name: "when the binary has none, the list is empty",
			deps: extensionDeps(),
			validateFunc: func(out extensioncmd.ListOutput, err error) {
				s.Require().NoError(err)
				s.Empty(out.Items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(
				extensioncmd.List(context.Background(), tc.deps, extensioncmd.ListInput{}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		deps         func() extensioncmd.Deps
		in           string
		validateFunc func(out extensioncmd.GetOutput, err error)
	}{
		{
			name: "when the extension is a collector, it has its fact, and root for a read",
			in:   "acme.raid",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(extensioncmd.GetOutput{
					Name: "acme.raid", Kind: types.ExtensionCollector,
					Module: raid.Module, ModuleVersion: raid.ModuleVersion,
					Sum: raid.Sum, SumStatus: types.SumVerified,
					Privileged: true, Fields: raidSpec.Fields, Reads: raidSpec.Reads,
					Powers: types.ExtensionPowers{
						ReadsFiles: []string{"/proc/mdstat"}, Runs: []string{"mdadm"},
					},
					More: []extensioncmd.Step{},
				}, out)
			},
		},
		{
			name: "when the behavior declares powers, they are its files, its programs, the " +
				"domain and the profile of a call that the policy confines, its " +
				"capabilities, its relaxed settings, its groups, its steps, its root-equivalent " +
				"calls and steps, and the route and the permission of each method",
			in: "acme.backup",
			deps: func() extensioncmd.Deps {
				return extensionDeps(types.Extension{
					Name: "acme.backup", Kind: types.ExtensionBehavior,
				})
			},
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Privileged)
				s.Equal(types.ExtensionPowers{
					ReadsFiles:      []string{"/etc/backup.conf"},
					Writes:          []string{"/dev/vg0/*", "/mnt/backup", "/var/backups/*"},
					Runs:            []string{"tar"},
					RunsAsRoot:      []string{"fsfreeze", "lvcreate", "mount"},
					Capabilities:    []string{"CAP_SYS_ADMIN"},
					Relaxes:         []string{"PrivateDevices", "ProtectHome", "ProtectSystem"},
					Groups:          []string{"backup"},
					PrivilegedSteps: []string{"snapshot"},
					RootEquivalent:  []string{"mount", "snapshot"},
					// Each call and each step has a domain and a profile.
					Confined: []string{
						"fsfreeze: osapi_call_acme_backup_fsfreeze_t, osapi-call-acme.backup-fsfreeze",
						"mount: osapi_call_acme_backup_mount_t, osapi-call-acme.backup-mount",
						"snapshot: osapi_step_acme_backup_snapshot_t, osapi-step-acme.backup-snapshot",
					},
					Routes: []string{
						"GET /api/node/{hostname}/acme.backup",
						"POST /api/node/{hostname}/acme.backup/run",
					},
					Permissions: []string{"acme.backup:execute", "acme.backup:read"},
				}, out.Powers)
			},
		},
		{
			name: "when the behavior requires a behavior, the powers have its groups, its read " +
				"steps, and the steps and the calls that the behavior uses, with their owner and the " +
				"settings that the owner relaxes",
			in: "acme.keeper",
			deps: func() extensioncmd.Deps {
				return extensionDeps(types.Extension{
					Name: "acme.keeper", Kind: types.ExtensionBehavior,
				})
			},
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Privileged)
				s.Equal(types.ExtensionPowers{
					ReadsFiles:   []string{"/etc/vault/key"},
					Writes:       []string{"*"},
					RunsAsRoot:   []string{"vault-status", "vaultctl"},
					Capabilities: []string{"CAP_IPC_LOCK"},
					Relaxes: []string{
						"ProtectClock",
						"ProtectKernelModules",
						"ProtectKernelTunables",
						"ProtectSystem",
					},
					Groups:          []string{"vault"},
					PrivilegedSteps: []string{"acme.vault/status", "acme.vault/write"},
					RootEquivalent:  []string{"acme.vault/write", "vaultctl"},
					Confined: []string{
						"acme.vault/status: osapi_step_acme_vault_status_t, osapi-step-acme.vault-status",
						"acme.vault/write: osapi_step_acme_vault_write_t, osapi-step-acme.vault-write",
						"vaultctl: osapi_call_acme_seal_vaultctl_t, osapi-call-acme.seal-vaultctl",
					},
				}, out.Powers)
			},
		},
		{
			name: "when the extension is a behavior, the commands show its definition and its root",
			in:   "acme.hello",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionBehavior, out.Kind)
				s.False(out.Privileged)
				s.Equal([]extensioncmd.Step{
					{Step: "osapi dsl behavior get --name acme.hello"},
					{Step: "osapi dsl behavior privileges get --name acme.hello"},
				}, out.More)
			},
		},
		{
			name: "when the extension is a group or a reconciler, the command of its DSL shows it",
			in:   "acme.greet",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]extensioncmd.Step{{Step: "osapi dsl endpoint get --name acme.greet"}},
					out.More,
				)
				s.Equal(types.ExtensionPowers{
					Routes:      []string{"GET /api/acme.greet", "POST /api/acme.greet/open"},
					Permissions: []string{"acme.greet:read"},
				}, out.Powers)
				out, err = extensioncmd.Get(context.Background(), extensionDeps(items...),
					extensioncmd.GetInput{Name: "acme.tick"})
				s.Require().NoError(err)
				s.Equal(
					[]extensioncmd.Step{{Step: "osapi dsl reconciler get --name acme.tick"}},
					out.More,
				)
			},
		},
		{
			name: "when the extension is a sink type, it sends the audit log, and osapi dsl sink get shows it",
			in:   "acme.relay",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionSink, out.Kind)
				s.Equal(types.ExtensionPowers{SendsAuditLog: []string{"acme.relay"}}, out.Powers)
				s.Equal(
					[]extensioncmd.Step{{Step: "osapi dsl sink get --name acme.relay"}},
					out.More,
				)
			},
		},
		{
			name: "when the extension is a vault type, it stores the secrets in the backend that it names",
			in:   "acme.store",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionVault, out.Kind)
				s.Equal(types.ExtensionPowers{
					StoresSecrets: []string{"acme.store: Each secret in the store."},
				}, out.Powers)
				s.Equal(
					[]extensioncmd.Step{{Step: "osapi dsl vault get --name acme.store"}},
					out.More,
				)
			},
		},
		{
			name: "when the extension is a migration, it writes the files that it reads, as its unit does",
			in:   "acme.move-store",
			validateFunc: func(out extensioncmd.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionMigration, out.Kind)
				s.True(out.Privileged)
				s.Equal(types.ExtensionPowers{
					ReadsFiles:   []string{"/var/lib/acme/old.db"},
					Writes:       []string{"/var/lib/acme/*", "/var/lib/acme/old.db"},
					Stops:        []string{"osapi-controller"},
					Capabilities: []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER"},
					Confined: []string{
						"migrate: osapi_call_acme_move_store_migrate_t, " +
							"osapi-call-acme.move-store-migrate",
					},
				}, out.Powers)
				s.Equal(
					[]extensioncmd.Step{{Step: "osapi dsl migration get --name acme.move-store"}},
					out.More,
				)
			},
		},
		{
			name: "when no extension has the name, it is ErrNotFound",
			in:   "acme.none",
			validateFunc: func(_ extensioncmd.GetOutput, err error) {
				s.ErrorIs(err, extensioncmd.ErrNotFound)
				s.ErrorContains(err, "acme.none; osapi extension list has each one")
			},
		},
		{
			name: "when the facts of the gohai extensions fail, it is the error",
			in:   "acme.raid",
			deps: func() extensioncmd.Deps {
				d := extensionDeps(items...)
				d.CollectorSpecs = func() ([]collectors.Spec, error) { return nil, errors.New("no facts") }

				return d
			},
			validateFunc: func(_ extensioncmd.GetOutput, err error) {
				s.EqualError(err, "no facts")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer registerParts()()
			d := extensionDeps(items...)
			if tc.deps != nil {
				d = tc.deps()
			}
			tc.validateFunc(
				extensioncmd.Get(context.Background(), d, extensioncmd.GetInput{Name: tc.in}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func(out extensioncmd.SpecOutput, err error)
	}{
		{
			name: "it has the parts, the names, the steps and the checks, then what is not built",
			validateFunc: func(out extensioncmd.SpecOutput, err error) {
				s.Require().NoError(err)
				kinds := make([]string, 0, len(out.Kinds))
				for _, k := range out.Kinds {
					kinds = append(kinds, k.Kind)
					s.NotEmpty(k.Terms)
				}
				s.Equal([]string{"part", "name", "step", "check", guide.KindNotYet}, kinds)
				parts := make([]string, 0, len(out.Kinds[0].Terms))
				for _, t := range out.Kinds[0].Terms {
					parts = append(parts, t.Name)
				}
				s.Equal(
					[]string{
						"behavior", "endpoint", "reconciler", "sink", "vault", "migration",
						"collector",
					},
					parts,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(
				extensioncmd.Spec(
					context.Background(),
					extensioncmd.Deps{},
					extensioncmd.SpecInput{},
				),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		register     bool
		deps         func() extensioncmd.Deps
		validateFunc func(out extensioncmd.ValidateOutput, err error)
	}{
		{
			name: "when each extension passes each rule, it is valid",
			validateFunc: func(out extensioncmd.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(extensioncmd.ValidateOutput{Extensions: 1, Valid: true}, out)
			},
		},
		{
			name:     "when an extension of each kind breaks a rule, each is a problem, and it fails",
			register: true,
			deps: func() extensioncmd.Deps {
				d := extensionDeps(items...)
				d.CollectorProblems = func() []extensiontest.Problem {
					return []extensiontest.Problem{
						{
							Extension: "acme.raid",
							Rule:      "fact",
							Message:   "no fact.",
							Fix:       "Give a fact.",
						},
					}
				}

				return d
			},
			validateFunc: func(out extensioncmd.ValidateOutput, err error) {
				s.ErrorIs(err, command.Fail())
				s.False(out.Valid)
				s.Equal(7, out.Extensions)
				kinds := map[string]bool{}
				for _, p := range out.Problems {
					kinds[p.Kind] = true
					s.Equal(out.Fixes[p.Kind+" "+p.Rule], p.Fix)
				}
				s.Equal(map[string]bool{
					"collector": true, "behavior": true, "endpoint": true, "reconciler": true,
					"sink": true, "vault": true, "migration": true,
				}, kinds)
				s.Equal(extensioncmd.Problem{
					Extension: "acme.raid", Kind: "collector", Rule: "fact",
					Message: "no fact.", Fix: "Give a fact.",
				}, out.Problems[0])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.register {
				defer registerParts()()
			}
			d := extensionDeps(raid)
			if tc.deps != nil {
				d = tc.deps()
			}
			tc.validateFunc(
				extensioncmd.Validate(context.Background(), d, extensioncmd.ValidateInput{}),
			)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
