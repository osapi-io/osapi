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
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/job"
)

// CheckDrainFlag is the drain flag of the agent of machineID: "" with no
// flag, job.CordonFlag for the cordon of an upgrade, and else the drain of a
// person. Callers pass a machine ID (hex string, no sanitization needed).
// Only a missing key is "no flag": a read that fails is an error, so a NATS
// outage does not read as an undrain.
func (c *Client) CheckDrainFlag(
	ctx context.Context,
	machineID string,
) (string, error) {
	if c.configBucket == "" {
		return "", nil
	}

	key := bus.DrainPrefix + machineID
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the drain flag of %s: %w", machineID, err)
	}

	return string(entry.Value()), nil
}

// SetDrainFlag writes the drain flag for an agent in the reconcile bucket,
// which only the controller writes.
// The agent-config reconciler of the agent finds the flag and stops the
// intake of jobs.
// Callers pass a machine ID (hex string, no sanitization needed).
func (c *Client) SetDrainFlag(
	ctx context.Context,
	machineID string,
) error {
	if c.configBucket == "" {
		return fmt.Errorf("reconcile bucket not configured")
	}

	key := bus.DrainPrefix + machineID
	_, err := c.natsClient.KVPut(ctx, c.configBucket, key, []byte("1"))
	if err != nil {
		return fmt.Errorf("set drain flag: %w", err)
	}

	c.logger.Debug(
		"set drain flag",
		slog.String("machine_id", machineID),
		slog.String("key", key),
	)

	return nil
}

// DeleteDrainFlag removes the drain flag for an agent from the reconcile
// bucket.
// The agent-config reconciler of the agent finds that it is gone and starts
// the intake of jobs again.
// Callers pass a machine ID (hex string, no sanitization needed).
func (c *Client) DeleteDrainFlag(
	ctx context.Context,
	machineID string,
) error {
	if c.configBucket == "" {
		return fmt.Errorf("reconcile bucket not configured")
	}

	key := bus.DrainPrefix + machineID
	err := c.natsClient.KVDelete(ctx, c.configBucket, key)
	if err != nil {
		return fmt.Errorf("delete drain flag: %w", err)
	}

	c.logger.Debug(
		"deleted drain flag",
		slog.String("machine_id", machineID),
		slog.String("key", key),
	)

	return nil
}

// Cordon cordons the agent of machineID for its upgrade: it writes the drain
// flag with the value job.CordonFlag, when the agent has no flag. The agent
// then takes only the jobs of the system. It is whether the flag is a cordon:
// one that it wrote, or one that an earlier upgrade did not take back. A
// drain of a person stays, and Uncordon does not take it back.
func (c *Client) Cordon(
	ctx context.Context,
	machineID string,
) (bool, error) {
	if c.configBucket == "" {
		return false, fmt.Errorf("reconcile bucket not configured")
	}
	key := bus.DrainPrefix + machineID
	for {
		_, err := c.natsClient.KVCreate(ctx, c.configBucket, key, []byte(job.CordonFlag))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) {
			return false, fmt.Errorf("cordon %s: %w", machineID, err)
		}
		// Read the key, not CheckDrainFlag: a flag with an empty value is
		// there, and is not a cordon, so it does not loop.
		entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			// The flag went between the create and the read: write it again.
			continue
		}
		if err != nil {
			return false, fmt.Errorf("read the drain flag of %s: %w", machineID, err)
		}
		return string(entry.Value()) == job.CordonFlag, nil
	}
}

// Uncordon deletes the drain flag of machineID when it is a cordon, and is
// whether it deleted one. A drain that a person asked for after the cordon
// has another value, and stays.
func (c *Client) Uncordon(
	ctx context.Context,
	machineID string,
) (bool, error) {
	if c.configBucket == "" {
		return false, fmt.Errorf("reconcile bucket not configured")
	}
	key := bus.DrainPrefix + machineID
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("uncordon %s: %w", machineID, err)
	}
	if string(entry.Value()) != job.CordonFlag {
		return false, nil
	}
	// shortcut: a drain that a person asks for between the read and the
	// delete goes too, as the delete takes no revision; add one to KVDelete
	// when a person drains hosts during upgrades.
	if err := c.natsClient.KVDelete(ctx, c.configBucket, key); err != nil {
		return false, fmt.Errorf("uncordon %s: %w", machineID, err)
	}

	return true, nil
}
