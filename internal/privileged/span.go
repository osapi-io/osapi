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
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.

package privileged

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
)

// startSpan opens a span for one request to the broker, named for what it
// runs: privileged.ping, privileged.call or privileged.step. Its attributes
// name the behaviors, the step, and the index and the program of the call,
// with the SELinux domain of its unit when the policy confines it. The
// arguments and the input stay out of the span, because they can hold a
// secret.
func (c *Client) startSpan(
	ctx context.Context,
	req Request,
) (context.Context, trace.Span) {
	name := "privileged.ping"
	attrs := []attribute.KeyValue{
		attribute.String("osapi.privileged.requester", req.Requester),
		attribute.String("osapi.privileged.owner", req.Owner),
	}
	switch {
	case req.Call != nil:
		name = "privileged.call"
		attrs = append(attrs, attribute.Int("osapi.privileged.call", *req.Call))
		if r := behavior.Lookup(req.Requester); r != nil {
			calls := r.GrantedCalls(c.Platform)
			if *req.Call >= 0 && *req.Call < len(calls) {
				g := calls[*req.Call]
				attrs = append(attrs,
					attribute.String("process.executable.name", g.Call.Program),
					attribute.String("osapi.privileged.domain",
						behavior.ConfinementOf(g.Owner, g.Call.Program).Domain))
			}
		}
	case req.Step != "":
		name = "privileged.step"
		attrs = append(attrs, attribute.String("osapi.privileged.step", req.Step),
			attribute.String("osapi.privileged.domain",
				behavior.StepConfinementOf(req.Owner, req.Step).Domain))
	}

	//nolint:spancheck // it returns the span, and its caller ends it
	return otel.Tracer("osapi-privileged").Start(ctx, name, trace.WithAttributes(attrs...))
}

// traceparent is the W3C Trace Context of the span in ctx, or "" when ctx
// has no span that is sampled or valid.
func traceparent(
	ctx context.Context,
) string {
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)

	return carrier["traceparent"]
}

// brokerSpans makes the spans of the broker from the times in resp, as
// children of the span in ctx: privileged.serve, from the read of the
// request to responded, and privileged.unit, the run of the transient
// unit. The broker reads no config and has no exporter, so the agent makes
// them. A response with no times, such as a refusal before the read, has
// no span.
func brokerSpans(
	ctx context.Context,
	resp Response,
	responded time.Time,
) {
	if resp.Received.IsZero() {
		return
	}
	tracer := otel.Tracer("osapi-privileged")
	attrs := []attribute.KeyValue{
		attribute.Int("osapi.privileged.peer_uid", int(resp.PeerUID)),
	}
	if resp.Unit != "" {
		attrs = append(attrs, attribute.String("osapi.privileged.unit", resp.Unit))
	}
	serveCtx, serve := tracer.Start(ctx, "privileged.serve",
		trace.WithTimestamp(resp.Received), trace.WithAttributes(attrs...))
	if !resp.RunStart.IsZero() {
		_, unit := tracer.Start(serveCtx, "privileged.unit",
			trace.WithTimestamp(resp.RunStart),
			trace.WithAttributes(attribute.String("osapi.privileged.unit", resp.Unit)))
		unit.End(trace.WithTimestamp(resp.RunEnd))
	}
	serve.End(trace.WithTimestamp(responded))
}

// endSpan records the exit code of the response, and marks the span as
// failed when the request failed, and ends it.
func endSpan(
	span trace.Span,
	resp Response,
	err error,
) {
	span.SetAttributes(attribute.Int("process.exit.code", resp.Exit))
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}
