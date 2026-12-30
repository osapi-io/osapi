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

package cluster

import (
	"maps"
	"time"

	"github.com/osapi-io/osapi/internal/clusterspec"
)

// SetRestartWait sets how long a reconcile waits for the new process of an
// agent, and how often it reads the registry.
func SetRestartWait(
	wait time.Duration,
	every time.Duration,
) {
	restartWait, restartEvery = wait, every
}

// ResetRestartWait puts back what SetRestartWait replaced.
func ResetRestartWait() {
	restartWait, restartEvery = origRestartWait, origRestartEvery
}

// The values that SetRestartWait replaces, as the package has them.
var (
	origRestartWait  = restartWait
	origRestartEvery = restartEvery
)

// SetNow sets the clock of the rollout.
func SetNow(
	fn func() time.Time,
) {
	now = fn
}

// ResetNow puts back what SetNow replaced.
func ResetNow() {
	now = time.Now
}

// SetGate makes kind a kind of gate, with its check g.
func SetGate(
	kind clusterspec.GateKind,
	g Gate,
) {
	gates[kind] = g
}

// ResetGates puts back the kinds of gate that the package has.
func ResetGates() {
	gates = maps.Clone(origGates)
}

// origGates are the kinds of gate, as the package has them.
var origGates = maps.Clone(gates)
