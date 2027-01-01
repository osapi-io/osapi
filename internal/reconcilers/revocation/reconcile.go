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

package revocation

import (
	"context"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the revocation reconciler.
const tracerName = "osapi-revocation"

// Reconcile sends the account with its revocations to the NATS server, in a
// revocation.send span under the span of the reconcile. A failed send runs
// again after a backoff, and the next minute sends again in any case.
func Reconcile(
	ctx context.Context,
	d Deps,
	_ reconciler.Request,
) (reconciler.Result, error) {
	if d.Revoker == nil {
		return reconciler.Result{}, nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "revocation.send")
	defer span.End()

	return reconciler.Result{}, opspan.Status(span, d.Revoker.Send(ctx))
}
