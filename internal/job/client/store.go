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

package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/storefull"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// evictShare is the share of the bucket's jobs that one eviction removes,
// of the finished ones, oldest first: a third. One job at a time would
// free room for one write, and the next write would be full again. A third
// takes a full bucket below the 80% at which health status warns, so the
// warning clears after a removal.
const evictShare = 3

// putJob writes a job's record to the jobs bucket. When the bucket is
// full, it asks the job-evict reconciler to remove the oldest finished jobs,
// waits for it, and writes again. When the bucket is still full, or no
// controller removed jobs in the timeout of the client, the error wraps
// job.ErrStoreFull, and the log has the cause.
func (c *Client) putJob(
	ctx context.Context,
	key string,
	value []byte,
) (uint64, error) {
	rev, err := c.natsClient.KVPut(ctx, c.jobsBucket, key, value)
	if !storefull.Is(err) {
		return rev, err
	}
	if c.purger == nil {
		return 0, c.full(ctx, err)
	}
	if err := c.awaitRoom(ctx); err != nil {
		return 0, c.full(ctx, err)
	}

	rev, err = c.natsClient.KVPut(ctx, c.jobsBucket, key, value)
	if storefull.Is(err) {
		return 0, c.full(ctx, err)
	}

	return rev, err
}

// awaitRoom makes the marker bus.JobStoreFullKey in the reconcile bucket
// with a create, and waits until the job-evict reconciler deletes it, for at
// most the timeout of the client. A marker that is there is a removal that a
// different write asked for, also on a different controller, so the writes
// that find the bucket full at once ask for one removal. The watch starts
// after the create, so its first entry is the marker or its delete.
func (c *Client) awaitRoom(
	ctx context.Context,
) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.natsClient.KVCreate(ctx, c.configBucket, bus.JobStoreFullKey,
		[]byte(c.jobsBucket))
	if err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return fmt.Errorf("ask for room: %w", err)
	}
	updates, err := c.natsClient.KVWatch(ctx, c.configBucket, bus.JobStoreFullKey)
	if err != nil {
		return fmt.Errorf("wait for room: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("no controller removed jobs in %s: %w", c.timeout, ctx.Err())
		case entry, ok := <-updates:
			if !ok {
				return errors.New("wait for room: the watch ended")
			}
			if entry.Operation() != jetstream.KeyValuePut {
				return nil
			}
		}
	}
}

// EvictFull removes the oldest finished jobs when key, the marker of a full
// job store, is in the reconcile bucket, and then deletes the marker, so
// each write that waits for it writes again. It returns how many jobs it
// removed. With no marker, it removes nothing. A removal that fails keeps
// the marker. The job-evict reconciler calls it, in the controller that
// holds its lease.
func (c *Client) EvictFull(
	ctx context.Context,
	key string,
) (int, error) {
	_, err := c.natsClient.KVGet(ctx, c.configBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the marker of a full job store: %w", err)
	}
	if c.purger == nil {
		return 0, errors.New("the job client removes no job: it has no purger")
	}
	evicted, err := c.evictFinished(ctx)
	if err != nil {
		return evicted, err
	}
	if err := c.natsClient.KVDelete(ctx, c.configBucket, key); err != nil {
		return evicted, fmt.Errorf("delete the marker of a full job store: %w", err)
	}

	return evicted, nil
}

// full logs a write that the jobs bucket refused, with its cause, and
// returns an error that wraps job.ErrStoreFull.
func (c *Client) full(
	ctx context.Context,
	cause error,
) error {
	c.logger.ErrorContext(
		ctx, "the job store is full",
		slog.String("bucket", c.jobsBucket),
		slog.String("error", cause.Error()),
	)

	return fmt.Errorf("%w: %w", job.ErrStoreFull, cause)
}

// finished reports whether a job with status has ended on every host, so
// removing it loses no work that is in flight.
func finished(
	status types.JobStatus,
) bool {
	switch status {
	case types.JobStatusCompleted,
		types.JobStatusFailed,
		types.JobStatusPartialFailure,
		types.JobStatusSkipped,
		types.JobStatusNotFound:
		return true
	default:
		return false
	}
}

// evictFinished removes the oldest finished jobs, a third of the jobs in
// the bucket, and at least one: each job's record, its status events and
// its responses. A job that is submitted or processing stays. A finished
// job with a status event in the timeout of the client stays too: its
// status counts only the hosts that wrote an event, so a host of a
// broadcast that has not acknowledged it yet can still read it. The index
// of the jobs gives the jobs, oldest first, after it applied the newest
// record and the newest status event of the store. It returns how many
// jobs it removed.
func (c *Client) evictFinished(
	ctx context.Context,
) (int, error) {
	err := c.caughtUp(ctx)
	var jobs []summary
	if err == nil {
		jobs, err = c.jobs(ctx, func(s summary) bool { return s.record })
	}
	if err != nil {
		return 0, fmt.Errorf("list the jobs to remove: %w", err)
	}
	now := nowFn()

	want := max(len(jobs)/evictShare, 1)
	stream := "KV_" + c.jobsBucket
	prefix := "$KV." + c.jobsBucket + "."

	var evicted []string
	defer func() { c.forget(evicted) }()
	for i := len(jobs) - 1; i >= 0 && len(evicted) < want; i-- {
		s := jobs[i]
		if !finished(s.status) || now.Sub(time.Unix(0, s.updated)) < c.timeout {
			continue
		}
		for _, subject := range []string{
			prefix + "status." + s.id + ".>",
			prefix + "responses." + s.id + ".>",
			prefix + "jobs." + s.id,
		} {
			if err := c.purger.StreamPurgeSubject(ctx, stream, subject); err != nil {
				return len(evicted), fmt.Errorf("remove job %s: %w", s.id, err)
			}
		}
		evicted = append(evicted, s.id)
	}

	c.logger.WarnContext(
		ctx, "the job store is full: removed the oldest finished jobs",
		slog.Int("removed", len(evicted)),
		slog.Int("jobs", len(jobs)),
	)

	return len(evicted), nil
}
