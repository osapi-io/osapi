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

package privileged

import (
	"context"
	"errors"
	"fmt"
	"unicode"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// checkOrigin checks the job, the person and the trace that the agent
// states in req. Each can be empty. The broker records them, so it
// refuses a value that is not of its form: a job ID that is not a UUID, a
// requester that is long or has a control character, or a traceparent
// that is not W3C Trace Context.
func checkOrigin(
	ctx context.Context,
	req Request,
) error {
	if req.JobID != "" {
		if _, err := uuid.Parse(req.JobID); err != nil {
			return fmt.Errorf("the job ID %q is not a UUID", req.JobID)
		}
	}
	if len(req.RequestedBy) > MaxRequestedBy {
		return fmt.Errorf("the requester has more than %d bytes", MaxRequestedBy)
	}
	for _, r := range req.RequestedBy {
		if unicode.IsControl(r) {
			return errors.New("the requester has a control character")
		}
	}
	if req.Traceparent != "" && traceID(ctx, req.Traceparent) == "" {
		return errors.New("the traceparent is not W3C Trace Context")
	}

	return nil
}

// traceID is the trace ID of the W3C traceparent tp, or "" when tp is not
// a valid one. It reads tp from ctx with no span, so the span of the caller
// is not the answer for a tp that is not valid.
func traceID(
	ctx context.Context,
	tp string,
) string {
	if tp == "" {
		return ""
	}
	ctx = propagation.TraceContext{}.Extract(trace.ContextWithSpanContext(ctx, trace.SpanContext{}),
		propagation.MapCarrier{"traceparent": tp})
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}

	return sc.TraceID().String()
}
