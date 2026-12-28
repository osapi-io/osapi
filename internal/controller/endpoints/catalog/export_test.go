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

package catalog

import "github.com/osapi-io/osapi/internal/behavior/collectors"

// SetChains replaces the runs of the examples, and builds the behaviors of
// the catalog again on the next Get.
func SetChains(
	r Runs,
) {
	chains = r
	built = nil
}

// ResetChains puts back what SetChains replaced.
func ResetChains() {
	chains = origChains
	built = nil
}

// SetCollectorSpecs replaces the gohai extensions of the binary.
func SetCollectorSpecs(
	fn func() ([]collectors.Spec, error),
) {
	collectorSpecs = fn
}

// ResetCollectorSpecs puts back what SetCollectorSpecs replaced.
func ResetCollectorSpecs() {
	collectorSpecs = origCollectorSpecs
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origChains         = chains
	origCollectorSpecs = collectorSpecs
)
