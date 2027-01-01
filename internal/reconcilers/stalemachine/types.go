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

package stalemachine

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/internal/controller/admission"
)

// Deps is what the stale-machine reconciler uses.
type Deps struct {
	// Admission deletes a stale machine: the controller's admission
	// watcher. It is nil when controller.pki.delete_after is not above zero,
	// and then the reconciler deletes nothing.
	Admission Deleter
	// Seen tells whether a machine still reports: the controller's job
	// client.
	Seen admission.Seen
	// After is controller.pki.delete_after.
	After time.Duration
	// Names frees the record of a name that no admitted machine has: the
	// controller's admission watcher.
	Names Freer
	// Grace is controller.pki.name_grace_period.
	Grace time.Duration
}

// Deleter deletes an admitted machine that has not reported for after, and
// returns the time until its deadline.
type Deleter interface {
	DeleteStale(
		ctx context.Context,
		seen admission.Seen,
		machineID string,
		after time.Duration,
	) (time.Duration, error)
}

// Freer frees the record of a name, key, that no admitted machine has, when
// the record is older than grace, and returns the time until it is.
type Freer interface {
	FreeStaleName(
		ctx context.Context,
		principal string,
		key string,
		grace time.Duration,
	) (time.Duration, error)
}
