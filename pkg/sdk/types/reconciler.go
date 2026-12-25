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

// ReconcilerOutcome is the outcome of one reconcile of a key.
type ReconcilerOutcome string

// The values of ReconcilerOutcome.
const (
	// ReconcilerDone is a key that is done until it changes or the resync.
	ReconcilerDone ReconcilerOutcome = "done"
	// ReconcilerRequeue is a key that runs again after a time.
	ReconcilerRequeue ReconcilerOutcome = "requeue"
	// ReconcilerError is a key that failed, and runs again after a backoff.
	ReconcilerError ReconcilerOutcome = "error"
	// ReconcilerEnded is a key that cannot succeed, and runs again when it
	// changes.
	ReconcilerEnded ReconcilerOutcome = "ended"
)

// Values are the outcomes of a reconcile.
func (ReconcilerOutcome) Values() []ReconcilerOutcome {
	return []ReconcilerOutcome{ReconcilerDone, ReconcilerRequeue, ReconcilerError, ReconcilerEnded}
}

// Valid reports whether o is one of the values.
func (o ReconcilerOutcome) Valid() bool {
	return slices.Contains(o.Values(), o)
}

// ReconcilerState is the state of a reconciler in one word.
type ReconcilerState string

// The values of ReconcilerState.
const (
	// ReconcilerHealthy is a reconciler that runs, with no last error.
	ReconcilerHealthy ReconcilerState = "healthy"
	// ReconcilerPaused is a reconciler that a person paused.
	ReconcilerPaused ReconcilerState = "paused"
	// ReconcilerFailing is a reconciler that runs, with a last error.
	ReconcilerFailing ReconcilerState = "error"
)

// Values are the states of a reconciler.
func (ReconcilerState) Values() []ReconcilerState {
	return []ReconcilerState{ReconcilerHealthy, ReconcilerPaused, ReconcilerFailing}
}

// Valid reports whether st is one of the values.
func (st ReconcilerState) Valid() bool {
	return slices.Contains(st.Values(), st)
}
