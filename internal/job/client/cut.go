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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// CutMarkers is the pattern of the marker of each job that an agent cut at
// its stop, cut.<job>.<machine>, in the jobs bucket. The job-cut reconciler
// watches it.
const CutMarkers = cutPrefix + ">"

// cutPrefix is the prefix of the key of a cut marker.
const cutPrefix = "cut."

// cut is the value of a cut marker: the operation of the job.
type cut struct {
	Operation string `json:"operation"`
}

// WriteCut writes the marker of the job jobID, of operation, which the agent
// of machineID cut at its stop: the agent stopped before the job ended. Its
// span job.cut is a root, because no request starts a stop.
func (c *Client) WriteCut(
	ctx context.Context,
	jobID string,
	machineID string,
	operation string,
) (err error) {
	ctx, span := opspan.Root(ctx, tracerName, "job.cut",
		attribute.String("osapi.job.id", jobID), attribute.String("osapi.job.operation", operation))
	defer func() { err = opspan.End(span, err) }()
	//nolint:errcheck // a struct of a string marshals with no error
	value, _ := json.Marshal(cut{Operation: operation})
	if _, err := c.natsClient.KVPut(
		ctx, c.jobsBucket, cutPrefix+jobID+"."+machineID, value,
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
	ctx, span := opspan.Start(
		ctx,
		tracerName,
		"job.settle_cut",
		attribute.String(
			"osapi.job.id",
			jobID,
		),
		attribute.String("osapi.agent.machine_id", machineID),
	)
	defer func() { err = opspan.End(span, err) }()
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the cut of the job %s: %w", jobID, err)
	}
	var m cut
	//nolint:errcheck // a marker that does not decode has no operation
	_ = json.Unmarshal(entry.Value(), &m)
	span.SetAttributes(attribute.String("osapi.job.operation", m.Operation))
	if err := c.recordChange(ctx, audit.ActorAgent, machineID, "job.cut", jobID,
		http.StatusOK,
		"the agent stopped before the job "+m.Operation+" ended: NATS gives it to the next start",
	); err != nil {
		return fmt.Errorf("audit the cut of the job %s: %w", jobID, err)
	}
	if c.jobsCut != nil {
		c.jobsCut.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", m.Operation)))
	}
	if err := c.natsClient.KVDelete(ctx, c.jobsBucket, key); err != nil {
		return fmt.Errorf("delete the cut of the job %s: %w", jobID, err)
	}

	return nil
}
