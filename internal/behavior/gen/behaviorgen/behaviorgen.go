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

// Package behaviorgen writes the gen package of each behavior of a module:
// the endpoint group and the test of its routes, with Behaviors, then the
// spec, the routes, the decoders, the commands and the test of the commands,
// with Groups. Groups reads the group that the gen package of Behaviors
// registers, so a program runs each in its own build: internal/behavior/gen
// and internal/behavior/gen/group for osapi, and osapi extension generate for
// an extension. The Go files are built with jen and formatted the way the
// repository's own are.
package behaviorgen

import (
	"fmt"
	"path/filepath"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/command/gen/filegen"
)

// Module is the module of osapi.
const Module = "github.com/osapi-io/osapi"

// Behaviors cleans the gen directory of each behavior of module with an API
// or a CLI, and writes its endpoint group and the test of its routes. The
// root of w is the directory of module.
func Behaviors(
	w *filegen.Writer,
	module string,
) error {
	for _, b := range behavior.All() {
		if !b.API && !b.CLI {
			continue
		}
		rel, ok := filegen.Dir(module, pkgPath(b))
		if !ok {
			continue
		}
		gen := filepath.Join(rel, "gen")
		if err := w.Clean(gen); err != nil {
			return err
		}
		if err := writeBehavior(w, b, rel); err != nil {
			return fmt.Errorf("%s: %w", b.Name, err)
		}
	}

	return nil
}

// Registry writes internal/behaviors/all/gen of osapi, which imports the gen
// package of each behavior with an API or a CLI, so a binary gets the
// commands and the routes of each behavior with one import.
func Registry(
	w *filegen.Writer,
) error {
	return w.Registry("internal/behaviors/all/gen", generated, wrap("Package gen imports the "+
		"generated code of every behavior with an API or a CLI: its commands and its routes.", 76),
		served(behavior.All()))
}

// writeBehavior writes the gen directory of b, whose package is the
// directory rel of its module.
func writeBehavior(
	w *filegen.Writer,
	b *behavior.Behavior,
	rel string,
) error {
	if !b.API {
		// The commands, gen/cli.go and its test, come from the group:
		// Groups writes them with the endpoint layer's command writer.
		return nil
	}
	gen := filepath.Join(rel, "gen")
	// The behavior's endpoint group, which Groups makes the behavior's spec
	// from, once this file compiles.
	g, err := groupFile(b, rel)
	if err != nil {
		return fmt.Errorf("group: %w", err)
	}
	if err := w.Go(filepath.Join(gen, "group.go"), g); err != nil {
		return err
	}
	// The routes and the decoders, gen/api.go and gen/decode.go, come from
	// the group too: Groups writes them with the endpoint layer's route
	// writer. gen/api.go's test is one file, named for it, with one suite:
	// the routes, then the tests of each method.
	t := apiTestFile(b, rel)
	for _, m := range b.Methods {
		if err := apiMethodTests(t, b, m); err != nil {
			return err
		}
	}

	return w.Go(filepath.Join(gen, "api_public_test.go"), t)
}
