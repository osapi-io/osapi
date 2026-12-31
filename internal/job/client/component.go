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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// listComponents reads the registration of each controller and NATS server
// in the registry. An entry that is gone or does not decode is left out.
func (c *Client) listComponents(
	ctx context.Context,
) ([]job.ComponentRegistration, error) {
	if c.registryBucket == "" {
		return nil, fmt.Errorf("agent registry not configured")
	}
	keys, err := c.natsClient.KVKeys(ctx, c.registryBucket, "controller.>", "nats.>")
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return []job.ComponentRegistration{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the components of the registry: %w", err)
	}
	out := make([]job.ComponentRegistration, 0, len(keys))
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, readError("component", key, err)
		}
		var reg job.ComponentRegistration
		if json.Unmarshal(entry.Value(), &reg) != nil {
			continue
		}
		out = append(out, reg)
	}

	return out, nil
}

// ListComponents is the registration of each controller and NATS server
// in the registry, in a component.list span.
func (c *Client) ListComponents(
	ctx context.Context,
) ([]job.ComponentRegistration, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "component.list")
	defer span.End()
	out, err := c.listComponents(ctx)
	if err == nil {
		span.SetAttributes(attribute.Int("osapi.component.count", len(out)))
	}

	return out, opspan.Status(span, err)
}

// componentTimeline reads the events of the timeline of each controller and
// NATS server, newest first, of the type component and the host hostname, or
// of each one that is "". An event that is gone or does not decode is left out.
func (c *Client) componentTimeline(
	ctx context.Context,
	component string,
	hostname string,
) ([]job.ComponentEvent, error) {
	if c.stateBucket == "" {
		return nil, fmt.Errorf("agent state bucket not configured")
	}
	// Ask the server for the keys of the filter only: the time is in the key,
	// so the bucket keeps each event.
	filter := job.ComponentEventPrefix + cmp.Or(component, "*") + "." +
		cmp.Or(job.SanitizeHostname(hostname), "*") + ".>"
	keys, err := c.natsClient.KVKeys(ctx, c.stateBucket, filter)
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return []job.ComponentEvent{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the timeline of the components: %w", err)
	}
	out := make([]job.ComponentEvent, 0, len(keys))
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.stateBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, readError("component event", key, err)
		}
		var ev job.ComponentEvent
		// The key has the sanitized name, so web.01 and web-01 share a key.
		if json.Unmarshal(entry.Value(), &ev) != nil ||
			(hostname != "" && ev.Hostname != hostname) {
			continue
		}
		out = append(out, ev)
	}
	slices.SortStableFunc(out, func(a, b job.ComponentEvent) int {
		return b.Timestamp.Compare(a.Timestamp)
	})

	return out, nil
}

// ComponentTimeline is the timeline of the controllers and the NATS servers,
// newest first, of the type component and the host hostname, or of each one
// that is "", in a component.timeline span.
func (c *Client) ComponentTimeline(
	ctx context.Context,
	component string,
	hostname string,
) ([]job.ComponentEvent, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "component.timeline",
		trace.WithAttributes(
			attribute.String("osapi.component.type", component),
			attribute.String("osapi.component.hostname", hostname),
		),
	)
	defer span.End()
	out, err := c.componentTimeline(ctx, component, hostname)

	return out, opspan.Status(span, err)
}
