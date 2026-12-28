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

package collectors

import (
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/spf13/cobra"
)

// SetListFn replaces List, for a test of a list that fails.
func SetListFn(
	fn func() ([]Spec, error),
) {
	listFn = fn
}

// ResetListFn puts List back.
func ResetListFn() {
	listFn = List
}

// SetNewCommandFn replaces the collector command of gohai that List runs.
func SetNewCommandFn(
	fn func() *cobra.Command,
) {
	newCommandFn = fn
}

// ResetNewCommandFn puts gohai's collector command back.
func ResetNewCommandFn() {
	newCommandFn = NewCommand
}

// SetNewExtensionCommandFn replaces the extension command of gohai that
// Extensions runs.
func SetNewExtensionCommandFn(
	fn func() *cobra.Command,
) {
	newExtensionCommandFn = fn
}

// ResetNewExtensionCommandFn puts gohai's extension command back.
func ResetNewExtensionCommandFn() {
	newExtensionCommandFn = NewExtensionCommand
}

// SetExtensionsFn replaces the gohai extensions that ExtensionProblems
// checks.
func SetExtensionsFn(
	fn func() []collector.Extension,
) {
	extensionsFn = fn
}

// ResetExtensionsFn puts gohai.Extensions back.
func ResetExtensionsFn() {
	extensionsFn = gohai.Extensions
}
