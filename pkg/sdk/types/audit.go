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

package types

import "slices"

// LocalAction is the action of an entry of a run of osapi cluster, which
// the run keeps on the computer that ran it and gives to POST
// /api/audit/local, or of a migration that the install of a host ran.
type LocalAction string

// The values of LocalAction: the runs of osapi cluster that change a
// cluster.
const (
	// LocalActionClusterApply is a run of osapi cluster apply.
	LocalActionClusterApply LocalAction = "cluster.apply"
	// LocalActionClusterReset is a run of osapi cluster reset.
	LocalActionClusterReset LocalAction = "cluster.reset"
	// LocalActionInstallMigrate is a migration that osapi install ran on a
	// host, which osapi cluster apply gives to the controller.
	LocalActionInstallMigrate LocalAction = "install.migrate"
)

// Values are the actions of the runs of osapi cluster.
func (LocalAction) Values() []LocalAction {
	return []LocalAction{
		LocalActionClusterApply, LocalActionClusterReset, LocalActionInstallMigrate,
	}
}

// Valid reports whether a is one of the values.
func (a LocalAction) Valid() bool {
	return slices.Contains(a.Values(), a)
}
