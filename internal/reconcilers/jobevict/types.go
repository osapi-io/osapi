// Copyright (c) 2027 John Dewey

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

package jobevict

import (
	"context"

	"github.com/osapi-io/osapi/internal/audit"
)

// Deps is what the job-evict reconciler uses.
type Deps struct {
	// Jobs removes the oldest finished jobs: the controller's job client.
	Jobs Evictor
	// Bucket is the jobs bucket, the target of the audit entry.
	Bucket string
	// Audit is the audit log of the controller, or nil when it keeps none.
	Audit audit.Writer
}

// Evictor removes the oldest finished jobs of a full job store.
type Evictor interface {
	// EvictFull removes the oldest finished jobs when key, the marker of a
	// full job store, is there, deletes the marker, and returns how many
	// jobs it removed.
	EvictFull(ctx context.Context, key string) (int, error)
}
