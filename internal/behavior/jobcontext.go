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

package behavior

import (
	"context"
	"time"
)

// jobKey is the key of the job of a method in a context.
type jobKey struct{}

// jobOfContext is the job that WithJob put in a context.
type jobOfContext struct {
	id          string
	requestedBy string
	created     time.Time
}

// WithJob is ctx with the job whose method runs: its ID, the subject of the
// API token that made it, or "" for a job of the controller, and when the
// controller made it. The client of the root broker sends the ID and the
// subject with each request, so the record of the broker names the job and the
// person.
func WithJob(
	ctx context.Context,
	id string,
	requestedBy string,
	created time.Time,
) context.Context {
	return context.WithValue(ctx, jobKey{}, jobOfContext{
		id: id, requestedBy: requestedBy, created: created,
	})
}

// JobOf is the ID and the requester of the job that WithJob put in ctx, or
// two empty strings when no job runs.
func JobOf(
	ctx context.Context,
) (id string, requestedBy string) {
	j, _ := ctx.Value(jobKey{}).(jobOfContext)

	return j.id, j.requestedBy
}

// JobCreated is when the controller made the job that WithJob put in ctx, or
// the zero time when no job runs.
func JobCreated(
	ctx context.Context,
) time.Time {
	j, _ := ctx.Value(jobKey{}).(jobOfContext)

	return j.created
}
