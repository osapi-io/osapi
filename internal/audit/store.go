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

package audit

import (
	"context"
	"errors"
)

// ErrNotFound means no audit entry exists under the identifier asked for. The
// API answers 404, and it asks by cause rather than by reading the message,
// which is how every other layer here reports a thing that is not there.
var ErrNotFound = errors.New("audit entry not found")

// ErrNoStream is a config with an empty nats.audit.stream. osapi always
// keeps an audit log: the controller does not start with it, and a local
// command says that its change is not in the log.
var ErrNoStream = errors.New(
	"nats.audit.stream is empty: osapi keeps an audit log, so set it, such as to AUDIT",
)

// ErrPermanent is a write that the store refuses for good, such as an entry
// larger than a NATS message: each retry gets the same answer, so a writer
// does not keep the entry to try it again.
var ErrPermanent = errors.New("the audit log refuses the entry for good")

// Store defines the interface for audit log persistence.
type Store interface {
	// Write persists an audit entry.
	Write(
		ctx context.Context,
		entry Entry,
	) error

	// Get retrieves a single audit entry by ID.
	Get(
		ctx context.Context,
		id string,
	) (*Entry, error)

	// Scan gives each audit entry older than the sequence before to fn,
	// newest first, until fn returns false. A before of 0 starts at the
	// newest entry. It reads the log one page at a time, so a read of the
	// whole log holds one page of it.
	Scan(
		ctx context.Context,
		before uint64,
		fn func(Entry) bool,
	) error
}
