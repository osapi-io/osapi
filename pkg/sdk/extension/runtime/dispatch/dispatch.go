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

// Package dispatch is the dispatch of a method of a behavior, as the
// generated code of a behavior calls it in gen/group.go: the handler that
// sends the method to its hosts as a job, the behavior that it finds by its
// name, the errors of a provider that the group maps to an answer, and the
// registration of the group. It re-exports internal/behavior/dispatch, and
// the names of internal/behavior and internal/job that the handler and the
// group use, which an extension cannot import.
//
// It is for generated code only. An author does not call it. It has no
// promise of compatibility, because an extension generates its code again
// with the osapi that it pins, and the SDK catalog does not list it.
package dispatch

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/job"
)

// Deps is what the handler of a method of a behavior gets from the
// controller.
type Deps = dispatch.Deps

// RowStatusDoc is the doc of the status of the row of a host.
const RowStatusDoc = dispatch.RowStatusDoc

// The errors of a provider that the group of a behavior maps to an answer.
var (
	ErrNotFound     = behavior.ErrNotFound
	ErrNotManaged   = behavior.ErrNotManaged
	ErrNotInstalled = behavior.ErrNotInstalled
	ErrInvalid      = dispatch.ErrInvalid
)

// The functions of the handler and of the group. A function that is not
// generic is a variable that holds the function of osapi.
var (
	Lookup        = behavior.Lookup
	RegisterGroup = behavior.RegisterGroup
	WithList      = job.WithList
)

// Run sends input to method of b on target, and returns the answer as Out.
func Run[Out any](
	ctx context.Context,
	d Deps,
	b *behavior.Behavior,
	method string,
	target string,
	noWait bool,
	input any,
) (Out, error) {
	return dispatch.Run[Out](ctx, d, b, method, target, noWait, input)
}
