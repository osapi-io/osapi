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

package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// CutMarkers is the pattern of the marker of each job that an agent cut at
// its stop, cut.<job>.<machine>, in the jobs bucket. The job-cut reconciler
// watches it.
const CutMarkers = cutPrefix + ">"

// cutPrefix is the prefix of the key of a cut marker.
const cutPrefix = "cut."

// WriteCut writes the marker of the job jobID, of operation, which the agent
// of machineID cut at its stop: the agent stopped before the job ended. The
// value of the marker is the operation. Its span job.cut is a root, because
// no request starts a stop.
func (c *Client) WriteCut(
	ctx context.Context,
	jobID string,
	machineID string,
	operation string,
) (err error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "job.cut",
		trace.WithAttributes(
			attribute.String("osapi.job.id", jobID),
			attribute.String("osapi.job.operation", operation),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	if _, err := c.natsClient.KVPut(
		ctx, c.jobsBucket, cutPrefix+jobID+"."+machineID, []byte(operation),
	); err != nil {
		return fmt.Errorf("write the cut of the job %s: %w", jobID, err)
	}

	return nil
}

// SettleCut writes the audit entry job.cut of the marker key, with the
// actor agent and the machine ID of the agent as the user, counts it in
// jobs_cut_total, and deletes the marker. A marker that is gone is settled.
// A marker whose entry does not write stays, and the reconcile runs again.
func (c *Client) SettleCut(
	ctx context.Context,
	key string,
) (err error) {
	jobID, machineID, _ := strings.Cut(strings.TrimPrefix(key, cutPrefix), ".")
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.settle_cut",
		trace.WithAttributes(
			attribute.String("osapi.job.id", jobID),
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the cut of the job %s: %w", jobID, err)
	}
	operation := string(entry.Value())
	span.SetAttributes(attribute.String("osapi.job.operation", operation))
	if err := c.recordChange(ctx, audit.ActorAgent, machineID, "job.cut", jobID,
		http.StatusOK,
		"the agent stopped before the job "+operation+" ended: NATS gives it to the next start",
	); err != nil {
		return fmt.Errorf("audit the cut of the job %s: %w", jobID, err)
	}
	if c.jobsCut != nil {
		c.jobsCut.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", operation)))
	}
	if err := c.natsClient.KVDelete(ctx, c.jobsBucket, key); err != nil {
		return fmt.Errorf("delete the cut of the job %s: %w", jobID, err)
	}

	return nil
}
