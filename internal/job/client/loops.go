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
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// ListLoops is the loops of each agent and of each NATS server, from their
// registrations in the registry, in a loop.list span. The loops of an agent
// are only in the list when its registration is verified, so nothing else
// that can write the registry can tell that a loop works, or that it does not.
// The registration of a NATS server has no signature: its loops are a report.
// An entry that is gone or that does not decode is left out.
func (c *Client) ListLoops(
	ctx context.Context,
) ([]job.ProcessLoops, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "loop.list")
	defer span.End()
	ctx, tally := withTally(ctx)
	out, err := c.listLoops(ctx)
	tally.annotate(span)
	if err == nil {
		loops := 0
		for _, p := range out {
			loops += len(p.Loops)
		}
		span.SetAttributes(attribute.Int("osapi.loop.count", loops))
	}

	return out, opspan.Status(span, err)
}

func (c *Client) listLoops(
	ctx context.Context,
) ([]job.ProcessLoops, error) {
	if c.registryBucket == "" {
		return nil, errors.New("agent registry not configured")
	}
	keys, err := c.natsClient.KVKeys(ctx, c.registryBucket, registrationPrefix+">", "nats.>")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, fmt.Errorf("list the processes of the registry: %w", err)
	}
	out := make([]job.ProcessLoops, 0, len(keys))
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the registration %s: %w", key, err)
		}
		if strings.HasPrefix(key, "nats.") {
			var reg job.ComponentRegistration
			if json.Unmarshal(entry.Value(), &reg) == nil {
				out = append(out, job.ProcessLoops{
					Process: "nats", Hostname: reg.Hostname, Loops: reg.Loops,
				})
			}

			continue
		}
		reg, admitted, err := c.registration(ctx, key, entry.Value())
		if err != nil {
			continue
		}
		var info job.AgentInfo
		c.applyRegistrationTrust(ctx, reg, admitted, &info)
		if info.Verified {
			out = append(out, job.ProcessLoops{
				Process: "agent", Hostname: reg.Hostname, Loops: reg.Loops,
			})
		}
	}

	return out, nil
}
