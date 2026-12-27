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
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/runtime/extensiongen"
)

// tracerName names the spans of osapi extension.
const tracerName = "osapi-extension"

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
// that it requires. The run is a root span extension.generate. It writes no
// audit entry: it changes no host and no store of osapi.
func Generate(
	ctx context.Context,
	d Deps,
	in GenerateInput,
) (out GenerateOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return GenerateOutput{}, err
	}
	//nolint:errcheck // the run is done: a flush that fails loses only its spans
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "extension.generate",
		attribute.String("osapi.dir", in.Dir))
	defer func() { err = opspan.End(span, err) }()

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
		//nolint:errcheck // a program left in the temporary directory changes nothing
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
				"group or a reconciler in the init of a package of the module", module)
	}
	xbuildStep := Step{Step: "osapi xbuild --with " + module + "=" + dir}
	if pkgs, err = packages(ctx, r, dir); err != nil {
		return GenerateOutput{}, err
	}
	out.Generated = generated(pkgs, module)
	// A reconciler, or a behavior with no API and no CLI, has no generated
	// code.
	if len(out.Generated) == 0 {
		out.Next = []Step{xbuildStep}

		return out, nil
	}
	if _, err := p.run(ctx, extensiongen.PassGroups, append(parts, out.Generated...)); err != nil {
		return GenerateOutput{}, err
	}
	out.Next = []Step{
		{Step: "go test ./..."},
		{Step: "git add each gen directory, and commit"},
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
		{"behavior", found.Behaviors},
		{"endpoint group", found.Groups},
		{"reconciler", found.Reconcilers},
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
	ctx, span := opspan.Start(ctx, tracerName, "extension.pass",
		attribute.String("osapi.pass", name))
	defer func() { err = opspan.End(span, err) }()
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
	ctx, span := opspan.Start(ctx, tracerName, "extension.go",
		attribute.String("osapi.subcommand", strings.Join(words[:min(len(words), 1)], " ")))
	defer func() { err = opspan.End(span, err) }()
	// The tests of a linked package can import a gen package of the module,
	// such as a test of the routes of a group, which the first pass has not
	// written yet. go mod tidy loads them, so it runs with -e, and the build
	// compiles no test.
	if len(words) == 2 && words[0] == "mod" && words[1] == "tidy" {
		args = append(slices.Clone(args), "-e")
	}

	return r.run(ctx, nil, name, args...)
}
