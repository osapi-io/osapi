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

package command

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/dave/jennifer/jen"
	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// groupScaffoldGo is the scaffold's real sources, put back after a test
// swaps them.
var groupScaffoldGo = scaffoldSources

// BreakScaffold makes the scaffold build one file whose code is not Go, for
// testing.
func BreakScaffold() {
	scaffoldSources = func(groupScaffold) []scaffoldSource {
		f := jen.NewFile("broken")
		f.Op("func {")

		return []scaffoldSource{{"broken.go", f}}
	}
}

// ResetScaffold puts the scaffold's real sources back.
func ResetScaffold() {
	scaffoldSources = groupScaffoldGo
}

// SetNowFn replaces the clock of the scaffold, for testing.
func SetNowFn(
	fn func() time.Time,
) {
	now = fn
}

// ResetNowFn puts the real clock of the scaffold back.
func ResetNowFn() {
	now = time.Now
}

// registry is the state of the registries of the package after each init,
// which ResetRegistry restores.
type registry struct {
	registered   []entry
	printers     []GroupPrinter
	locals       map[string]*LocalGroup
	localBy      map[string]string
	origins      map[*cobra.Command]Group
	areas        map[*cobra.Command]types.Area
	placeholders map[*cobra.Command]bool
	deps         Deps
}

var (
	initialOnce sync.Once
	initial     registry
)

// ResetRegistry gives the registries of the package the state that they had
// when the first test ran, so a test that registers a group can run again
// in one process, as with -count=2. Each suite calls it from SetupTest.
func ResetRegistry() {
	initialOnce.Do(func() {
		initial = registry{
			registered:   slices.Clone(registered),
			printers:     slices.Clone(printers),
			locals:       maps.Clone(locals),
			localBy:      maps.Clone(localBy),
			origins:      maps.Clone(origins),
			areas:        maps.Clone(areas),
			placeholders: maps.Clone(placeholders),
			deps:         deps,
		}
	})
	localMu.Lock()
	defer localMu.Unlock()
	registered = slices.Clone(initial.registered)
	printers = slices.Clone(initial.printers)
	locals = maps.Clone(initial.locals)
	localBy = maps.Clone(initial.localBy)
	origins = maps.Clone(initial.origins)
	areas = maps.Clone(initial.areas)
	placeholders = maps.Clone(initial.placeholders)
	deps = initial.deps
}

// SetHostFS replaces the filesystem of the generator.
func SetHostFS(
	fs avfs.VFS,
) {
	hostFS = fs
}

// ResetHostFS puts back the filesystem of the host.
func ResetHostFS() {
	hostFS = osfs.NewWithNoIdm()
}
