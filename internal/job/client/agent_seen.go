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
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/job"
)

// seenKVPrefix is the key prefix of each agent's last-seen time in the
// state bucket, which has no TTL, so the time outlives the registry entry.
const seenKVPrefix = "seen."

// WriteAgentSeen records now as when the agent with machineID last
// reported.
func (c *Client) WriteAgentSeen(
	ctx context.Context,
	machineID string,
) error {
	if c.stateBucket == "" {
		return fmt.Errorf("agent state bucket not configured")
	}
	data := []byte(time.Now().UTC().Format(time.RFC3339Nano))
	if _, err := c.natsClient.KVPut(ctx, c.stateBucket, seenKVPrefix+machineID, data); err != nil {
		return fmt.Errorf("write last seen: %w", err)
	}

	return nil
}

// AgentsLastSeen returns when each agent last reported, by machine ID. A
// value that does not read is left out.
func (c *Client) AgentsLastSeen(
	ctx context.Context,
) (map[string]time.Time, error) {
	seen := map[string]time.Time{}
	if c.stateBucket == "" {
		return seen, nil
	}
	keys, err := c.natsClient.KVKeys(ctx, c.stateBucket, seenKVPrefix+">")
	if err != nil {
		return nil, fmt.Errorf("list last seen: %w", err)
	}
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.stateBucket, key)
		if err != nil {
			continue
		}
		var t time.Time
		if t.UnmarshalText(entry.Value()) != nil {
			continue
		}
		seen[strings.TrimPrefix(key, seenKVPrefix)] = t
	}

	return seen, nil
}

// AgentLastSeen returns when the agent with machineID last reported. A
// machine that never reported has the zero time, and so has a value that
// does not read.
func (c *Client) AgentLastSeen(
	ctx context.Context,
	machineID string,
) (time.Time, error) {
	if c.stateBucket == "" {
		return time.Time{}, nil
	}
	entry, err := c.natsClient.KVGet(ctx, c.stateBucket, seenKVPrefix+machineID)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read last seen of %s: %w", machineID, err)
	}
	var t time.Time
	if t.UnmarshalText(entry.Value()) != nil {
		return time.Time{}, nil
	}

	return t, nil
}

// AgentRegistered tells whether the agent with machineID is in the
// registry: its heartbeat has not expired.
func (c *Client) AgentRegistered(
	ctx context.Context,
	machineID string,
) (bool, error) {
	if c.registryBucket == "" {
		return false, fmt.Errorf("agent registry not configured")
	}
	_, err := c.natsClient.KVGet(ctx, c.registryBucket, "agents."+job.SanitizeHostname(machineID))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, readError("agent", machineID, err)
	}

	return true, nil
}
