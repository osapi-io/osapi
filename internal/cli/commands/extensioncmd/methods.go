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

package extensioncmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/xbuild"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotFound is a name that no extension of the binary has.
var ErrNotFound = errors.New("no such extension")

// List is each extension of this binary.
func List(
	ctx context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	return ListOutput{Items: d.Extensions(ctx)}, nil
}

// Get is the extension of this binary with the name of in.
func Get(
	ctx context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	items := d.Extensions(ctx)
	i := slices.IndexFunc(items, func(it types.Extension) bool { return it.Name == in.Name })
	if i < 0 {
		return GetOutput{}, fmt.Errorf(
			"%w: %s; osapi extension list has each one", ErrNotFound, in.Name)
	}
	it := items[i]
	out := GetOutput{
		Name: it.Name, Kind: it.Kind, Module: it.Module, ModuleVersion: it.ModuleVersion,
		Sum: it.Sum, SumStatus: it.SumStatus, More: []Step{},
	}
	dsl := "osapi dsl " + string(it.Kind)
	switch it.Kind {
	case types.ExtensionCollector:
		specs, err := d.CollectorSpecs()
		if err != nil {
			return GetOutput{}, err
		}
		for _, spec := range specs {
			if spec.Name == it.Name {
				out.Privileged = spec.Privilege.Needs != ""
				out.Fields, out.Reads = spec.Fields, spec.Reads
				out.Powers = collectorPowers(spec)
			}
		}

		return out, nil
	case types.ExtensionBehavior:
		b := behavior.Lookup(it.Name)
		out.Privileged = b.ReachesRoot()
		out.Powers = behaviorPowers(b)
		out.More = append(out.More, Step{Step: dsl + " privileges get --name " + it.Name})
	case types.ExtensionEndpoint:
		out.Powers = groupPowers(endpoint.Lookup(it.Name))
	case types.ExtensionSink:
		// A sink of the type sends the audit log off the controller, so the
		// approval shows it.
		out.Powers = types.ExtensionPowers{SendsAuditLog: []string{it.Name}}
	case types.ExtensionVault:
		// A vault of the type stores the secrets of the fleet in a backend
		// that its sentence names, so the approval shows both.
		t, _ := vault.Lookup(it.Name)
		out.Powers = types.ExtensionPowers{StoresSecrets: []string{it.Name + ": " + t.Doc}}
	case types.ExtensionMigration:
		// The install runs the migration as root, in a transient unit of its
		// own domain, which writes only what it declares.
		m, _ := migration.Lookup(it.Name)
		out.Privileged = true
		out.Powers = migrationPowers(m)
	}
	out.More = append([]Step{{Step: dsl + " get --name " + it.Name}}, out.More...)

	return out, nil
}

// collectorPowers are what the fact of a gohai extension reads: the files
// and the programs of each platform.
func collectorPowers(
	spec collectors.Spec,
) types.ExtensionPowers {
	var p types.ExtensionPowers
	for _, r := range spec.Reads {
		p.ReadsFiles = append(p.ReadsFiles, r.Files...)
		for _, c := range r.Commands {
			p.Runs = append(p.Runs, strings.Fields(c)[0])
		}
	}

	return sortedPowers(p)
}

// behaviorPowers are what enabling b grants on each platform, as the policy
// of the agent and the root broker read it: the files that b reads and
// writes, the programs that it runs, and the groups of b and of each
// behavior that it requires. Then, of each root call and step that b is
// granted, its own and those of a required behavior: the files, the programs
// as root, the capabilities, the sandbox settings that it and its owner
// relax, as the unit of the root broker has them, and whether it is
// root-equivalent, or else the domain and the profile that confine it. Then
// the route and the permission of each method. A step
// of a required behavior has the name of its owner, such as
// managedfile/write.
func behaviorPowers(
	b *behavior.Behavior,
) types.ExtensionPowers {
	root, runs := b.Programs(behavior.EveryPlatform)
	p := types.ExtensionPowers{
		ReadsFiles: b.ReadFiles, Writes: b.Writes, Runs: runs, RunsAsRoot: root,
		Relaxes: relaxed(b.Relaxed), Groups: b.GrantedGroups(),
	}
	for _, g := range b.GrantedCalls(behavior.EveryPlatform) {
		c := g.Call
		p.ReadsFiles = append(p.ReadsFiles, c.ReadPaths...)
		p.Writes = append(p.Writes, c.WritePaths...)
		p.RunsAsRoot = append(p.RunsAsRoot, c.Program)
		p.Capabilities = append(p.Capabilities, c.Caps...)
		p.Relaxes = append(p.Relaxes, relaxed(slices.Concat(g.From.Relaxed, c.Relaxed))...)
		if c.RootEq {
			p.RootEquivalent = append(p.RootEquivalent, c.Program)
		}
		conf := behavior.ConfinementOf(g.Owner, c.Program)
		p.Confined = append(p.Confined, c.Program+": "+conf.Domain+", "+conf.Profile)
	}
	for _, g := range b.GrantedSteps(behavior.EveryPlatform) {
		st, name := g.Step, g.Step.Name
		if g.Owner != b.Name {
			name = g.Owner + "/" + name
		}
		p.PrivilegedSteps = append(p.PrivilegedSteps, name)
		p.Writes = append(p.Writes, st.AllWrites()...)
		p.RunsAsRoot = append(p.RunsAsRoot, st.RunsPrograms...)
		p.Capabilities = append(p.Capabilities, st.Caps...)
		p.Relaxes = append(p.Relaxes, relaxed(slices.Concat(g.From.Relaxed, st.Relaxed))...)
		if st.RootEq {
			p.RootEquivalent = append(p.RootEquivalent, name)
		}
		conf := behavior.StepConfinementOf(g.Owner, st.Name)
		p.Confined = append(p.Confined, name+": "+conf.Domain+", "+conf.Profile)
	}
	for _, m := range b.Methods {
		p.Routes = append(p.Routes, m.HTTPMethod()+" "+b.Path(m))
		p.Permissions = append(p.Permissions, string(b.Permission(m.PermissionVerb())))
	}

	return sortedPowers(p)
}

// relaxed are the names of settings.
func relaxed(
	settings []behavior.Relax,
) []string {
	out := make([]string, 0, len(settings))
	for _, r := range settings {
		out = append(out, string(r))
	}

	return out
}

// groupPowers are the route and the permission of each method of g, which
// runs in the controller.
func groupPowers(
	g *endpoint.Group,
) types.ExtensionPowers {
	var p types.ExtensionPowers
	for _, m := range g.Methods {
		p.Routes = append(p.Routes, m.HTTPMethod()+" "+g.Path(m))
		if perm := g.Permission(m); perm != "" {
			p.Permissions = append(p.Permissions, string(perm))
		}
	}

	return sortedPowers(p)
}

// migrationPowers are what the migration m of an extension declares: the
// files that it reads and writes and the units that it stops, with the
// capabilities, the domain and the profile of its unit. Writes are the
// writes of its unit, so they include each file of Reads.
func migrationPowers(
	m *migration.Migration,
) types.ExtensionPowers {
	c := securitypolicy.MigrationConfinement(m.Name)

	return sortedPowers(types.ExtensionPowers{
		ReadsFiles: m.Reads, Writes: securitypolicy.MigrationWrites(m), Stops: m.Stops,
		Capabilities: securitypolicy.MigrationCaps(),
		Confined:     []string{"migrate: " + c.Domain + ", " + c.Profile},
	})
}

// sortedPowers is p with each list sorted, each item once.
func sortedPowers(
	p types.ExtensionPowers,
) types.ExtensionPowers {
	for _, l := range []*[]string{
		&p.ReadsFiles, &p.Writes, &p.Runs, &p.RunsAsRoot, &p.Capabilities,
		&p.Relaxes, &p.Groups, &p.PrivilegedSteps, &p.RootEquivalent, &p.Confined, &p.Routes,
		&p.Permissions, &p.SendsAuditLog, &p.StoresSecrets, &p.Stops,
	} {
		*l = slices.Compact(slices.Sorted(slices.Values(*l)))
	}

	return p
}

// Spec is each part of an extension, by kind.
func Spec(
	_ context.Context,
	_ Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: extensionSpec.Sections()}, nil
}

// Validate is each problem of each extension of this binary, by the rules
// of its kind. It fails when one breaks a rule.
func Validate(
	ctx context.Context,
	d Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	items := d.Extensions(ctx)
	var problems []Problem
	for _, p := range d.CollectorProblems() {
		problems = append(problems, Problem{
			Extension: p.Extension,
			Kind:      kindCollector,
			Rule:      p.Rule,
			Message:   p.Message,
			Fix:       p.Fix,
		})
	}
	for _, p := range items {
		switch p.Kind {
		case types.ExtensionCollector:
		case types.ExtensionBehavior:
			for _, b := range behavior.ValidateBehavior(behavior.Lookup(p.Name)) {
				problems = append(problems, Problem{
					Extension: p.Name, Kind: string(p.Kind), Method: b.Method,
					Rule: b.Rule, Message: b.Message, Fix: b.Fix,
				})
			}
		case types.ExtensionEndpoint:
			for _, g := range endpoint.Validate(endpoint.Lookup(p.Name)) {
				problems = append(problems, Problem{
					Extension: p.Name, Kind: string(p.Kind), Method: g.Method,
					Rule: g.Rule, Message: g.Message, Fix: g.Fix,
				})
			}
		case types.ExtensionSink:
			t, _ := sink.Lookup(p.Name)
			for _, r := range sink.Validate(t) {
				problems = append(problems, Problem{
					Extension: p.Name, Kind: string(p.Kind),
					Rule: r.Rule, Message: r.Message, Fix: r.Fix,
				})
			}
		case types.ExtensionMigration:
			m, _ := migration.Lookup(p.Name)
			for _, r := range migration.Problems([]*migration.Migration{m}, migration.Retired()) {
				problems = append(problems, Problem{
					Extension: p.Name, Kind: string(p.Kind),
					Rule: r.Rule, Message: r.Message, Fix: r.Fix,
				})
			}
		case types.ExtensionVault:
			t, _ := vault.Lookup(p.Name)
			for _, r := range vault.Validate(t) {
				problems = append(problems, Problem{
					Extension: p.Name, Kind: string(p.Kind),
					Rule: r.Rule, Message: r.Message, Fix: r.Fix,
				})
			}
		default:
			for _, r := range reconciler.Validate(reconciler.Lookup(p.Name)) {
				problems = append(problems, Problem{
					Extension: p.Name,
					Kind:      string(p.Kind),
					Rule:      r.Rule,
					Message:   r.Message,
					Fix:       r.Fix,
				})
			}
		}
	}
	out := ValidateOutput{Extensions: len(items), Problems: problems, Valid: len(problems) == 0}
	if out.Valid {
		return out, nil
	}
	// Two kinds can have a rule of one name, such as methods, with a fix of
	// each kind.
	out.Fixes = map[string]any{}
	for _, p := range problems {
		out.Fixes[p.Kind+" "+p.Rule] = p.Fix
	}

	return out, command.Fail()
}

// tracerName names the spans of osapi extension.
const tracerName = "osapi-extension"

// goTest is the step that runs the tests of a module.
const goTest = "go test ./..."

// osapiModule is the module of osapi, which the program of the generators
// builds from.
const osapiModule = "github.com/osapi-io/osapi"

// mainFile is the main.go of the program of the generators.
const mainFile = `// Command generate runs the generators of osapi on an extension module,
// which osapi extension generate built.
package main

import (
	"os"

	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen"
)

func main() {
	os.Exit(extensiongen.Main(os.Args[1:], os.Stdout, os.Stderr))
}
`

// pkg is a package of the module, as go list gives it.
type pkg struct {
	path  string
	name  string
	files int
	deps  []string
}

// Generate runs the generators of osapi on the extension module in in.Dir,
// in two passes, each with a program that links the module and the osapi
// that it requires. Then it runs go mod tidy in the module, because the
// first pass writes or removes the typed steps, gen/step, which import
// osapi-orchestrator. The run is a root span
// extension.generate. It writes no audit entry: it changes no host and no
// store of osapi.
func Generate(
	ctx context.Context,
	d Deps,
	in GenerateInput,
) (out GenerateOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return GenerateOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "extension.generate",
		trace.WithAttributes(
			attribute.String("osapi.dir", in.Dir),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()

	r := runner{run: d.Run}
	module, dir, err := moduleOf(ctx, r, in.Dir)
	if err != nil {
		return GenerateOutput{}, err
	}
	program, from, err := osapiOf(ctx, r, dir)
	if err != nil {
		return GenerateOutput{}, err
	}
	pkgs, err := packages(ctx, r, dir)
	if err != nil {
		return GenerateOutput{}, err
	}
	parts := linkable(pkgs, module)
	if len(parts) == 0 {
		return GenerateOutput{}, fmt.Errorf(
			"the module %s has no package to generate from: a package of a part "+
				"imports no gen package of the module", module)
	}
	tmp, err := d.FS.MkdirTemp("", "osapi-extension-generate-")
	if err != nil {
		return GenerateOutput{}, fmt.Errorf("make the build directory: %w", err)
	}
	defer func() {
		_ = d.FS.RemoveAll(tmp)
	}()
	bin := filepath.Join(tmp, "generate")
	p := pass{d: d, r: r, program: program, bin: bin, dir: dir, module: module}
	text, err := p.run(ctx, extensiongen.PassParts, parts)
	if err != nil {
		return GenerateOutput{}, err
	}
	var found extensiongen.Parts
	if err := json.Unmarshal(text, &found); err != nil {
		return GenerateOutput{}, fmt.Errorf("read the parts of the pass parts: %w", err)
	}
	out = GenerateOutput{Module: module, Dir: dir, OSAPI: from, Parts: partsOf(found)}
	if len(out.Parts) == 0 {
		return GenerateOutput{}, fmt.Errorf(
			"the module %s registers no part of osapi: register a behavior, an endpoint "+
				"group, a reconciler, a sink type, a vault type or a migration in the init of a "+
				"package of the module", module)
	}
	xbuildStep := Step{Step: "osapi xbuild --with " + module + "=" + dir}
	if pkgs, err = packages(ctx, r, dir); err != nil {
		return GenerateOutput{}, err
	}
	out.Generated = generated(pkgs, module)
	// A reconciler, or a behavior with no API and no CLI, has no generated
	// code.
	if len(out.Generated) > 0 {
		if _, err := p.run(
			ctx,
			extensiongen.PassGroups,
			append(parts, out.Generated...),
		); err != nil {
			return GenerateOutput{}, err
		}
	}
	// The first pass writes gen/step, which imports osapi-orchestrator, or
	// removes it, so the module then requires what its code imports. Each gen
	// package is there now, so the tidy has no -e: an import that does not
	// resolve is the error.
	strict := runner{run: d.Run, strict: true}
	if _, err := strict.Execute(ctx, "go", "-C", dir, "mod", "tidy"); err != nil {
		return GenerateOutput{}, fmt.Errorf("require the modules of the generated code: %w", err)
	}
	if _, err := d.FS.Stat(filepath.Join(dir, "gen", "step", "step.go")); err == nil {
		out.Generated = append(out.Generated, module+"/gen/step")
	}
	if len(out.Generated) == 0 {
		out.Next = []Step{xbuildStep}

		return out, nil
	}
	out.Next = []Step{
		{Step: goTest},
		{Step: "git add each gen directory, go.mod and go.sum, and commit"},
		xbuildStep,
	}

	return out, nil
}

// partsOf are the parts of found, by kind.
func partsOf(
	found extensiongen.Parts,
) []Part {
	out := []Part{}
	for _, k := range []struct {
		kind  string
		names []string
	}{
		{kindBehavior, found.Behaviors},
		{kindEndpoint, found.Groups},
		{kindReconciler, found.Reconcilers},
		{kindSink, found.Sinks},
		{kindVault, found.Vaults},
		{kindMigration, found.Migrations},
	} {
		for _, n := range k.names {
			out = append(out, Part{Kind: k.kind, Name: n})
		}
	}

	return out
}

// moduleOf is the path and the directory of the module that dir is in.
func moduleOf(
	ctx context.Context,
	r runner,
	dir string,
) (string, string, error) {
	text, err := r.Execute(ctx, "go", "-C", dir, "list", "-m", "-f", "{{.Path}}\t{{.Dir}}")
	if err != nil {
		return "", "", fmt.Errorf("read the module of %s: %w", dir, err)
	}
	module, modDir, _ := strings.Cut(strings.TrimSpace(string(text)), "\t")
	// Outside a module, go list -m exits 0 with command-line-arguments and
	// no directory.
	if modDir == "" {
		return "", "", fmt.Errorf(
			"%s is not in a Go module: run osapi extension generate in the module "+
				"of the extension", dir)
	}
	if module == osapiModule {
		return "", "", errors.New(
			"this is the osapi module: run go generate ./... in osapi, not osapi extension generate",
		)
	}

	return module, modDir, nil
}

// osapiOf is the osapi that the module in dir requires, as the program of
// the generators builds from it, and how the output names it: its version,
// or the directory of a replace with a directory.
func osapiOf(
	ctx context.Context,
	r runner,
	dir string,
) (xbuild.With, string, error) {
	text, err := r.Execute(ctx, "go", "-C", dir, "list", "-m", "-f",
		"{{.Version}}\t{{with .Replace}}{{if not .Version}}{{.Dir}}{{end}}{{end}}", osapiModule)
	if err != nil {
		return xbuild.With{}, "", fmt.Errorf(
			"the module does not require %s: run go get -tool %s: %w",
			osapiModule,
			osapiModule,
			err,
		)
	}
	version, replace, _ := strings.Cut(strings.TrimSpace(string(text)), "\t")
	if replace != "" {
		return xbuild.With{Package: osapiModule, Dir: replace}, replace, nil
	}

	return xbuild.With{Package: osapiModule, Version: version}, version, nil
}

// packages are the packages of the module in dir, as go list gives them. A
// package whose import is missing, such as a gen package that the
// generators have not written, is in the list too.
func packages(
	ctx context.Context,
	r runner,
	dir string,
) ([]pkg, error) {
	text, err := r.Execute(
		ctx,
		"go",
		"-C",
		dir,
		"list",
		"-e",
		"-f",
		`{{.ImportPath}}{{"\t"}}{{.Name}}{{"\t"}}{{len .GoFiles}}{{"\t"}}{{join .Deps " "}}`,
		"./...",
	)
	if err != nil {
		return nil, fmt.Errorf("list the packages of the module: %w", err)
	}
	var out []pkg
	// A package that imports nothing ends its line with a tab, which a trim
	// of the whole text would cut.
	for line := range strings.Lines(string(text)) {
		fields := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(fields) != 4 {
			continue
		}
		files, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		out = append(out, pkg{
			path:  fields[0],
			name:  fields[1],
			files: files,
			deps:  strings.Fields(fields[3]),
		})
	}

	return out, nil
}

// linkable are the packages of pkgs that the first pass links: each package
// of module with Go files, that is not a main package or a gen package, and
// that imports no gen package of module, which the first pass writes.
func linkable(
	pkgs []pkg,
	module string,
) []string {
	var out []string
	for _, p := range pkgs {
		if p.name == "main" || p.files == 0 || isGen(p.path, module) ||
			slices.ContainsFunc(p.deps, func(dep string) bool { return isGen(dep, module) }) {
			continue
		}
		out = append(out, p.path)
	}

	return out
}

// generated are the gen packages of module in pkgs that have Go files.
func generated(
	pkgs []pkg,
	module string,
) []string {
	out := []string{}
	for _, p := range pkgs {
		if p.files > 0 && isGen(p.path, module) {
			out = append(out, p.path)
		}
	}

	return out
}

// isGen reports whether path is a gen package of module: the generators
// write the code of a part in the gen package under it.
func isGen(
	path string,
	module string,
) bool {
	return strings.HasPrefix(path, module+"/") && strings.HasSuffix(path, "/gen")
}

// pass builds the program of the generators and runs one of its passes.
type pass struct {
	d       Deps
	r       runner
	program xbuild.With
	bin     string
	dir     string
	module  string
}

// run builds the program with pkgs of the module, runs the pass name, and
// returns its standard output.
func (p pass) run(
	ctx context.Context,
	name string,
	pkgs []string,
) (out []byte, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.pass",
		trace.WithAttributes(
			attribute.String("osapi.pass", name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	o := xbuild.Options{
		Module: osapiModule,
		Main:   []byte(mainFile),
		With:   []xbuild.With{p.program},
		Output: p.bin,
	}
	for _, path := range pkgs {
		o.With = append(o.With, xbuild.With{Package: path, Dir: p.dir})
	}
	if err := xbuild.Build(ctx, p.d.FS, p.r, o); err != nil {
		return nil, fmt.Errorf("build the generators for the pass %s: %w", name, err)
	}
	// A generated page shows each time in UTC, so it does not change with the
	// time zone of the computer that writes it.
	out, err = p.d.Run(ctx, []string{"TZ=UTC"}, p.bin,
		"--root", p.dir, "--module", p.module, "--pass", name)
	if err != nil {
		return nil, fmt.Errorf("the pass %s: %w", name, err)
	}

	return out, nil
}

// runner is the source.Runner of the go command: each run is a span
// extension.go with its subcommand.
type runner struct {
	run func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	// strict runs go mod tidy with no -e.
	strict bool
}

// Execute runs name with args through r.run.
func (r runner) Execute(
	ctx context.Context,
	name string,
	args ...string,
) (out []byte, err error) {
	// The builder and this command run go -C <dir> <subcommand> ...
	at := 0
	if len(args) >= 2 && args[0] == "-C" {
		at = 2
	}
	words := args[at:]
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.go",
		trace.WithAttributes(
			attribute.String("osapi.subcommand", strings.Join(words[:min(len(words), 1)], " ")),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	// The tests of a linked package can import a gen package of the module,
	// such as a test of the routes of a group, which the first pass has not
	// written yet. go mod tidy loads them, so it runs with -e, and the build
	// compiles no test.
	if !r.strict && len(words) == 2 && words[0] == "mod" && words[1] == "tidy" {
		args = append(slices.Clone(args), "-e")
	}

	return r.run(ctx, nil, name, args...)
}
