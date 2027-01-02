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

package agentcache

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// tracerName is the tracer of the agent-cache reconciler.
const tracerName = "osapi-agentcache"

// Reconcile reads the registration r.Key through the job client, and drops
// the cached agent list when the list does not have it, in an
// agent_cache.forget span under the span of the reconcile. A registration
// that the job client ignores is none, as the agent list leaves it out. A drop of a list that the cache had changes
// the state of the controller, so it writes an audit entry.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	machineID, ok := strings.CutPrefix(r.Key, registrationPrefix)
	if !ok {
		return reconciler.Result{}, nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent_cache.forget",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()
	reg, _, err := d.Registry.AgentRegistration(ctx, r.Key)
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound), errors.Is(err, client.ErrRecordIgnored):
		reg = &job.AgentRegistration{}
	case err != nil:
		return reconciler.Result{}, opspan.Status(span,
			fmt.Errorf("read the registration %s: %w", r.Key, err))
	case reg.MachineID != "":
		machineID = reg.MachineID
	}
	dropped := d.Cache.ForgetAgent(machineID, reg.Hostname, reg.MachineID != "")
	span.SetAttributes(attribute.Bool("osapi.agent_cache.dropped", dropped))
	if !dropped || d.Audit == nil {
		return reconciler.Result{}, nil
	}
	err = d.Audit.Write(ctx, audit.Change(
		ctx,
		audit.ActorReconciler,
		"reconciler:"+name,
		"agent.list.forget",
		machineID,
		http.StatusOK,
		r.Key+": dropped the cached list of the agents",
	))

	return reconciler.Result{}, opspan.Status(span, err)
}
