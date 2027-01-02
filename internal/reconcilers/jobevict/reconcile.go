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
	"errors"
	"fmt"
	"net/http"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the job-evict reconciler.
const tracerName = "osapi-jobevict"

// Reconcile removes the oldest finished jobs for the marker r.Key, in a
// job.evict span under the span of the reconcile. A removal changes the job
// store, so it writes the audit entry job.evict, with 500 when a purge failed
// after some jobs went. A run that removes no job writes none. A removal that
// fails keeps the marker, and runs again after a backoff.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.evict")
	defer span.End()
	removed, err := d.Jobs.EvictFull(ctx, r.Key)
	span.SetAttributes(attribute.Int("osapi.job.removed", removed))
	if removed == 0 || d.Audit == nil {
		return reconciler.Result{}, opspan.Status(span, err)
	}
	code, summary := http.StatusOK, fmt.Sprintf("removed the %d oldest finished jobs", removed)
	if err != nil {
		code, summary = http.StatusInternalServerError, summary+": "+err.Error()
	}
	err = errors.Join(err, d.Audit.Write(ctx, audit.Change(ctx, audit.ActorReconciler,
		"reconciler:"+name, "job.evict", d.Bucket, code, summary)))

	return reconciler.Result{}, opspan.Status(span, err)
}
