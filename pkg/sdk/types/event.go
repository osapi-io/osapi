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

// EventKind is the record of an event of the fleet. It is one of Values.
type EventKind string

// The kinds of an event of the fleet, one for each record that the event
// list reads.
const (
	// EventAgent is an event of the timeline of an agent, such as a drain,
	// an admission or a change of a condition.
	EventAgent EventKind = "agent"
	// EventJob is a job whose status is failed or partial_failure.
	EventJob EventKind = "job"
	// EventReconciler is a key of a reconciler whose last outcome is error
	// or ended.
	EventReconciler EventKind = "reconciler"
	// EventSystem is an entry of the audit log that no request made.
	EventSystem EventKind = "system"
)

// Values are the kinds of an event of the fleet, in their order.
func (EventKind) Values() []EventKind {
	return []EventKind{EventAgent, EventJob, EventReconciler, EventSystem}
}

// Valid reports whether k is one of the kinds.
func (k EventKind) Valid() bool {
	return slices.Contains(k.Values(), k)
}
