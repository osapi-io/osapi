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

package behavior

import (
	"errors"
	"reflect"
	"time"

	"github.com/dave/jennifer/jen"

	"github.com/osapi-io/osapi/internal/facts"
)

// ResetInstruments drops the instruments, so a test can exercise the first
// call falling back to the global meter provider.
func ResetInstruments() {
	instMu.Lock()
	inst = nil
	instMu.Unlock()
}

// scaffoldGo is the scaffold's real sources, put back after a test swaps them.
var scaffoldGo = scaffoldSources

// BreakScaffold makes the scaffold build one file whose code is not Go, for
// testing.
func BreakScaffold() {
	scaffoldSources = func(scaffold) []scaffoldSource {
		f := jen.NewFile("broken")
		f.Op("func {")

		return []scaffoldSource{{"broken.go", f}}
	}
}

// ResetScaffold puts the scaffold's real sources back.
func ResetScaffold() {
	scaffoldSources = scaffoldGo
}

// ExportSchemaNameProblems exposes schemaNameProblems for testing.
var ExportSchemaNameProblems = schemaNameProblems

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

// SetRootOnlyReads replaces the paths that only root can read.
func SetRootOnlyReads(
	paths []string,
) {
	RootOnlyReads = paths
}

// ResetRootOnlyReads puts back what SetRootOnlyReads replaced.
func ResetRootOnlyReads() {
	RootOnlyReads = origRootOnlyReads
}

// origRootOnlyReads is the list of the package, which ResetRootOnlyReads
// puts back.
var origRootOnlyReads = RootOnlyReads

// SetExtensionKeysErr makes the fact keys of the gohai extensions fail with
// err, or, with no err, makes the binary have none.
func SetExtensionKeysErr(
	err error,
) {
	extensionKeysFn = func() ([]facts.ExtensionKey, error) { return nil, err }
}

// ErrExtensionKeys is an error of the fact keys of the gohai extensions.
var ErrExtensionKeys = errors.New("no catalog")

// ResetExtensionKeysErr puts facts.ExtensionKeys back.
func ResetExtensionKeysErr() {
	extensionKeysFn = facts.ExtensionKeys
}

// ExportMissingField is missingField.
func ExportMissingField(
	t reflect.Type,
	path []string,
) string {
	return missingField(t, path)
}
