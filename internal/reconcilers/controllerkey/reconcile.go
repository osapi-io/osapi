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

package controllerkey

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the controller-key reconciler.
const tracerName = "osapi-controllerkey"

// Reconcile steps the rotation of the controller's key, in a
// controller_key.step span under the span of the reconcile. The first step of
// the controller is the load of the record: the key of a switch before this
// start keeps verifying what it signed. A step that fails, the load too, runs
// again after a backoff, and the next tick steps again in any case. No step
// runs before the load worked.
func Reconcile(
	ctx context.Context,
	d Deps,
	_ reconciler.Request,
) (reconciler.Result, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "controller_key.step")
	defer span.End()
	if !*d.loaded {
		if err := d.Rotation.Load(ctx); err != nil {
			return reconciler.Result{}, opspan.Status(span, err)
		}
		*d.loaded = true
	}
	switched, err := d.Rotation.Step(ctx)
	span.SetAttributes(attribute.Bool("osapi.controller_key.switched", switched))

	return reconciler.Result{}, opspan.Status(span, err)
}
