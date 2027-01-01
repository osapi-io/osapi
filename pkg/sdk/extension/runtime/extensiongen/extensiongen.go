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

// Package extensiongen runs the generators of osapi on an extension module. It
// is the main of the program that osapi extension generate builds with the
// extension linked, because a generator sees only the parts that its own
// program links. It runs internal/behavior/gen/behaviorgen and
// internal/controller/endpoint/gen/groupgen, which an extension cannot
// import.
//
// It is for generated code only: the main.go of that program calls Main. An
// author does not call it. It has no promise of compatibility, because an
// extension generates its code again with the osapi that it pins, and the
// SDK catalog does not list it.
package extensiongen

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/gen/behaviorgen"
	// The built-in behaviors register, so a behavior of the extension that
	// requires one resolves.
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/cli/command/gen/filegen"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/gen/groupgen"
	// The built-in groups register, as each binary of osapi has them.
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	// The validators register, which the examples of a behavior check.
	_ "github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// The passes of Main. The second pass reads the endpoint group of each
// behavior, which the gen package of the first pass registers, so the
// program of the second pass links the gen packages too.
const (
	// PassParts writes the gen package of each endpoint group, the
	// endpoint group of each behavior with the test of its routes, and the
	// typed steps of the behaviors in gen/step of the module.
	PassParts = "parts"
	// PassGroups writes the spec, the routes, the decoders and the commands
	// of each behavior.
	PassGroups = "groups"
)

// Parts are the names of the parts that the packages of a module register,
// by kind. The pass of the parts writes them to its standard output, as
// JSON, so osapi extension generate knows a module that registers none.
type Parts struct {
	Behaviors   []string `json:"behaviors"`
	Groups      []string `json:"groups"`
	Reconcilers []string `json:"reconcilers"`
	Sinks       []string `json:"sinks"`
	Vaults      []string `json:"vaults"`
	Migrations  []string `json:"migrations"`
}

// Main runs one pass of the generators on the parts of the module --module,
// in the directory --root, and returns the exit code of the program: 0, 1
// when the pass fails, or 2 for a flag that it does not know. The pass of
// the parts writes the Parts of the module to stdout. Main writes the error
// to stderr. A generated page shows each time in the zone of the process,
// so osapi extension generate runs the program with TZ=UTC: Main changes
// no global of the process, which other goroutines read.
func Main(
	args []string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	flags := flag.NewFlagSet("generate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "the directory of the module")
	module := flags.String("module", "", "the path of the module")
	pass := flags.String("pass", "", "the pass: "+PassParts+" or "+PassGroups)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if err := run(*root, *module, *pass, stdout); err != nil {
		fmt.Fprintln(stderr, "osapi extension generate:", err)

		return 1
	}

	return 0
}

// run runs pass on the parts of module in root.
func run(
	root string,
	module string,
	pass string,
	stdout io.Writer,
) error {
	// A name registered twice, or a behavior that requires one that no
	// package registers, stops the pass, as it stops the start of osapi.
	if err := wiring.Take(); err != nil {
		return err
	}
	w := &filegen.Writer{Root: root}
	switch pass {
	case PassParts:
		if err := behaviorgen.Behaviors(w, module); err != nil {
			return err
		}
		if _, err := groupgen.Write(w, module); err != nil {
			return err
		}
		if err := behaviorgen.Steps(w, module); err != nil {
			return err
		}
		if err := json.NewEncoder(stdout).Encode(partsOf(module)); err != nil {
			return fmt.Errorf("write the parts: %w", err)
		}
	case PassGroups:
		if _, err := behaviorgen.Groups(w, module); err != nil {
			return err
		}
	default:
		return fmt.Errorf("no pass %q: give --pass %s or --pass %s", pass, PassParts, PassGroups)
	}

	return w.Flush()
}

// partsOf are the parts that the packages of module register.
func partsOf(
	module string,
) Parts {
	in := func(pkg string) bool {
		_, ok := filegen.Dir(module, pkg)

		return ok
	}
	out := Parts{
		Behaviors: []string{}, Groups: []string{}, Reconcilers: []string{}, Sinks: []string{},
		Vaults: []string{}, Migrations: []string{},
	}
	for _, b := range behavior.All() {
		if len(b.Methods) > 0 && in(b.Methods[0].In.PkgPath()) {
			out.Behaviors = append(out.Behaviors, b.Name)
		}
	}
	for _, g := range endpoint.All() {
		if g.Deps != nil && in(g.Deps.PkgPath()) {
			out.Groups = append(out.Groups, g.Name)
		}
	}
	for _, d := range reconciler.All() {
		if in(reconciler.RegisteredBy(d.Name)) {
			out.Reconcilers = append(out.Reconcilers, d.Name)
		}
	}
	for _, t := range sink.Types() {
		if in(sink.RegisteredBy(t.Name)) {
			out.Sinks = append(out.Sinks, t.Name)
		}
	}
	for _, t := range vault.Types() {
		if in(vault.RegisteredBy(t.Name)) {
			out.Vaults = append(out.Vaults, t.Name)
		}
	}
	for _, m := range migration.All() {
		if in(m.By) {
			out.Migrations = append(out.Migrations, m.Name)
		}
	}

	return out
}
