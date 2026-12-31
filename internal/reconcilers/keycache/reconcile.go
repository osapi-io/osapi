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

package keycache

import (
	"context"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the keycache reconciler.
const tracerName = "osapi-keycache"

// Reconcile drops the cached key of the machine whose record in the
// enrollment bucket is r.Key, in a keycache.forget span under the span of
// the reconcile. The next lookup of the machine reads its record again, or
// finds none. A drop of a key that the cache had changes the state of the
// controller, so it writes an audit entry; a key that the cache did not
// have, such as each key at the start of the watch, writes none.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	machineID, ok := strings.CutPrefix(r.Key, admission.AcceptedKVPrefix)
	if !ok {
		return reconciler.Result{}, nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "keycache.forget",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()
	dropped := d.Keys.ForgetAgentKey(machineID)
	span.SetAttributes(attribute.Bool("osapi.keycache.dropped", dropped))
	if !dropped || d.Audit == nil {
		return reconciler.Result{}, nil
	}
	err := d.Audit.Write(ctx, audit.Change(ctx, audit.ActorReconciler, "reconciler:"+name,
		"agent.key.forget", machineID, http.StatusOK, r.Key+": dropped the cached key"))

	return reconciler.Result{}, opspan.Status(span, err)
}
