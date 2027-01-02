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
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// WriteAgentTimelineEvent writes an append-only timeline event for an
// agent state transition, under the agent's machine ID, which a rename does
// not change. The event keeps the hostname that the agent had then, and
// actor, who made it. It is a record of the machine that this client
// signs: the agent with its key, and the controller with its own.
func (c *Client) WriteAgentTimelineEvent(
	ctx context.Context,
	machineID, hostname, event, message string,
	actor job.Actor,
) error {
	if c.stateBucket == "" {
		return fmt.Errorf("agent state bucket not configured")
	}

	now := time.Now()
	m := job.MachineKey(machineID)
	key := fmt.Sprintf("%s%s.%s.%d", timelinePrefix, m, event, now.UnixNano())

	data, err := c.JSONMarshalFn(job.TimelineEvent{
		Timestamp: now,
		Event:     event,
		Actor:     actor,
		Hostname:  hostname,
		Message:   message,
	})
	if err != nil {
		return fmt.Errorf("marshal timeline event: %w", err)
	}

	if err := c.writeRecord(ctx, c.stateBucket, key, m, data); err != nil {
		return fmt.Errorf("write timeline event: %w", err)
	}

	c.logger.Debug(
		"wrote agent timeline event",
		slog.String(keyHostname, hostname),
		slog.String(keyEvent, event),
		slog.String("key", key),
	)

	return nil
}

// agentTimeline returns the sorted timeline events of the agent with
// machineID. hostname names the agent in an error.
func (c *Client) agentTimeline(
	ctx context.Context,
	machineID string,
	hostname string,
) ([]job.TimelineEvent, error) {
	if c.stateBucket == "" {
		return nil, fmt.Errorf("agent state bucket not configured")
	}

	// Ask the server for this agent's timeline keys only: the bucket holds
	// each agent's drain, config, seen and timeline keys, and the timeline
	// keys are never removed.
	filter := timelinePrefix + job.MachineKey(machineID) + ".>"

	keys, err := c.natsClient.KVKeys(ctx, c.stateBucket, filter)
	if err != nil {
		// An empty bucket has no keys and no error, so it is an empty
		// timeline. An error is a bucket that could not be read, and
		// reporting that as "no events" tells an operator the agent has no
		// history when the truth is that nobody knows.
		return nil, fmt.Errorf("list timeline keys for %q: %w", hostname, err)
	}

	events := []job.TimelineEvent{}
	for _, key := range keys {
		r, _, err := c.readRecord(ctx, c.stateBucket, key)
		if err != nil {
			continue
		}

		var te job.TimelineEvent
		if err := json.Unmarshal(r.Value, &te); err != nil {
			continue
		}

		events = append(events, te)
	}

	// Sort by timestamp
	sort.Slice(events, func(i, j int) bool {
		return events[i].Timestamp.Before(events[j].Timestamp)
	})

	return events, nil
}

// GetAgentTimeline returns the timeline of an agent, in an agent.timeline
// span.
func (c *Client) GetAgentTimeline(
	ctx context.Context,
	machineID string,
	hostname string,
) ([]job.TimelineEvent, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.timeline",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
			attribute.String("osapi.agent.hostname", hostname),
		),
	)
	defer span.End()
	ctx, tally := withTally(ctx)
	events, err := c.agentTimeline(ctx, machineID, hostname)
	tally.annotate(span)

	return events, opspan.Status(span, err)
}

// TimelineEvents gives fn each event of the timelines of the agents, newest
// first, until fn returns false: each event older than before, in unix
// nanoseconds, or each event when before is 0. The key of an event has its
// time, so it reads the value of an event only when fn can take it. Each
// event has the machine ID of its key. It is an agent.timeline span with no
// machine ID.
func (c *Client) TimelineEvents(
	ctx context.Context,
	before int64,
	fn func(job.TimelineEvent) bool,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.timeline")
	defer span.End()
	ctx, tally := withTally(ctx)
	err := c.timelineEvents(ctx, before, fn)
	tally.annotate(span)

	return opspan.Status(span, err)
}

// timelineEvents is TimelineEvents with no span.
func (c *Client) timelineEvents(
	ctx context.Context,
	before int64,
	fn func(job.TimelineEvent) bool,
) error {
	if c.stateBucket == "" {
		return fmt.Errorf("agent state bucket not configured")
	}
	keys, err := c.natsClient.KVKeys(ctx, c.stateBucket, timelinePrefix+">")
	if err != nil {
		return fmt.Errorf("list the timeline keys: %w", err)
	}

	type timed struct {
		key       string
		machineID string
		at        int64
	}
	events := make([]timed, 0, len(keys))
	for _, key := range keys {
		// The key is timeline.<machine ID>.<event>.<unix nanoseconds>.
		parts := strings.Split(key, ".")
		at, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
		if len(parts) < 4 || err != nil || before > 0 && at >= before {
			continue
		}
		events = append(events, timed{key: key, machineID: parts[1], at: at})
	}
	slices.SortStableFunc(events, func(a, b timed) int { return cmp.Compare(b.at, a.at) })

	for _, e := range events {
		entry, err := c.natsClient.KVGet(ctx, c.stateBucket, e.key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read the timeline event %s: %w", e.key, err)
		}
		r, _, err := c.openRecord(ctx, c.stateBucket, e.key, entry.Value())
		if err != nil {
			continue
		}
		var te job.TimelineEvent
		if err := json.Unmarshal(r.Value, &te); err != nil {
			continue
		}
		te.MachineID = e.machineID
		if !fn(te) {
			return nil
		}
	}

	return nil
}
