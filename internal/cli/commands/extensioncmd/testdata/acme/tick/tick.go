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

// Package tick is the reconciler acme.tick.
package tick

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the definition of acme.tick.
var Reconciler = reconciler.Register(reconciler.Define(
	"acme.tick",
	"Does nothing each minute.",
	Reconcile,
	reconciler.Kind("Tick"),
	reconciler.Every(time.Minute),
	reconciler.NoAudit("changes nothing"),
))

// Deps is what Reconcile uses.
type Deps struct{}

// Reconcile does nothing.
func Reconcile(
	_ context.Context,
	_ Deps,
	_ reconciler.Request,
) (reconciler.Result, error) {
	return reconciler.Result{}, nil
}
