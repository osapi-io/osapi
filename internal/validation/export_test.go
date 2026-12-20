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

package validation

import "crypto/fips140"

// ExportTargetsOf is the keys of targetsOf: each agent of list by its
// hostname and by its machine ID.
func ExportTargetsOf(
	list []AgentTarget,
) (map[string][]AgentTarget, map[string][]AgentTarget) {
	t := targetsOf(list)

	return t.byHostname, t.byMachineID
}

// ExportRegister is register.
var ExportRegister = register

// SetFIPSOnly makes the rules see FIPS 140-3 only mode as on or off.
func SetFIPSOnly(
	on bool,
) {
	fipsOnly = func() bool { return on }
}

// ResetFIPSOnly makes the rules read the mode of the process again.
func ResetFIPSOnly() {
	fipsOnly = fips140.Enforced
}
