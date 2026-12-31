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
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// advisory is the max deliveries advisory that NATS writes to the dead
// letter stream: io.nats.jetstream.advisory.v1.max_deliver.
type advisory struct {
	Timestamp  time.Time `json:"timestamp"`
	Consumer   string    `json:"consumer"`
	StreamSeq  uint64    `json:"stream_seq"`
	Deliveries uint64    `json:"deliveries"`
}

// ListDeadLetters is up to limit of the dead letters after the newest
// offset, newest first, each with the job that it carried, and the count of
// them all, in a job.deadletter.list span.
func (c *Client) ListDeadLetters(
	ctx context.Context,
	limit int,
	offset int,
) ([]job.DeadLetter, int, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.deadletter.list",
		trace.WithAttributes(
			attribute.Int("osapi.limit", limit),
			attribute.Int("osapi.offset", offset),
		),
	)
	defer span.End()
	out, total, err := c.listDeadLetters(ctx, limit, offset)
	span.SetAttributes(attribute.Int("osapi.count", len(out)))

	return out, total, opspan.Status(span, err)
}

// listDeadLetters reads the dead letter stream from its last message back.
// A sequence that the stream no longer has, such as one past its max age,
// and an advisory that does not unmarshal, are skipped, and do not count in
// the offset or the total. Thus it reads each message of the stream, which
// nats.dlq.max_age and nats.dlq.max_msgs bound.
func (c *Client) listDeadLetters(
	ctx context.Context,
	limit int,
	offset int,
) ([]job.DeadLetter, int, error) {
	dlq := c.streamName + "-DLQ"
	info, err := c.natsClient.StreamInfo(ctx, dlq)
	if err != nil {
		return nil, 0, fmt.Errorf("read the dead letter stream %s: %w", dlq, err)
	}
	out := []job.DeadLetter{}
	total := 0
	first, last := info.State.FirstSeq, info.State.LastSeq
	for seq := last; seq >= first && seq > 0; seq-- {
		msg, err := c.natsClient.StreamGetMsg(ctx, dlq, seq)
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue
		}
		if err != nil {
			return nil, 0, fmt.Errorf("read dead letter %d: %w", seq, err)
		}
		a, ok := c.unmarshalAdvisory(ctx, seq, msg.Data)
		if !ok {
			continue
		}
		total++
		if total <= offset || len(out) >= limit {
			continue
		}
		dl, err := c.deadLetter(ctx, seq, a)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, dl)
	}

	return out, total, nil
}

// GetDeadLetter is the dead letter seq of the dead letter stream, with the
// job that it carried, in a job.deadletter.get span. A sequence that the
// stream does not have is job.ErrNotFound.
func (c *Client) GetDeadLetter(
	ctx context.Context,
	seq uint64,
) (job.DeadLetter, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.deadletter.get",
		trace.WithAttributes(
			attribute.Int64("osapi.seq", int64(seq)),
		),
	)
	defer span.End()
	dl, err := c.getDeadLetter(ctx, seq)

	return dl, opspan.Status(span, err)
}

// getDeadLetter is the dead letter seq, or job.ErrNotFound.
func (c *Client) getDeadLetter(
	ctx context.Context,
	seq uint64,
) (job.DeadLetter, error) {
	dlq := c.streamName + "-DLQ"
	msg, err := c.natsClient.StreamGetMsg(ctx, dlq, seq)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return job.DeadLetter{}, fmt.Errorf("dead letter %d: %w", seq, job.ErrNotFound)
	}
	if err != nil {
		return job.DeadLetter{}, fmt.Errorf("read dead letter %d: %w", seq, err)
	}
	a, ok := c.unmarshalAdvisory(ctx, seq, msg.Data)
	if !ok {
		return job.DeadLetter{}, fmt.Errorf("dead letter %d: %w", seq, job.ErrNotFound)
	}

	return c.deadLetter(ctx, seq, a)
}

// unmarshalAdvisory is the advisory of the dead letter seq. One that does not
// unmarshal is logged and skipped, so that it does not hide each other dead
// letter.
func (c *Client) unmarshalAdvisory(
	ctx context.Context,
	seq uint64,
	data []byte,
) (advisory, bool) {
	var a advisory
	if err := json.Unmarshal(data, &a); err != nil {
		c.logger.WarnContext(ctx, "skip a dead letter that does not unmarshal",
			slog.Uint64("seq", seq),
			slog.String("error", err.Error()))

		return advisory{}, false
	}

	return a, true
}

// deadLetter is the dead letter seq of the advisory a, with the record of its
// job. With no record, the job's ID is the message of the job stream, and a
// message that the stream no longer has leaves the ID empty. Each other
// error of the read is the error.
func (c *Client) deadLetter(
	ctx context.Context,
	seq uint64,
	a advisory,
) (job.DeadLetter, error) {
	dl := job.DeadLetter{
		Seq: seq, Time: a.Timestamp, Consumer: a.Consumer,
		Deliveries: a.Deliveries, StreamSeq: a.StreamSeq,
	}
	rec, err := c.deadLetterRecord(ctx, seq)
	if err != nil {
		return job.DeadLetter{}, err
	}
	if rec != nil {
		dl.Record, dl.JobID = rec, rec.JobID

		return dl, nil
	}
	orig, err := c.natsClient.StreamGetMsg(ctx, c.streamName, a.StreamSeq)
	switch {
	case err == nil:
		dl.JobID = string(orig.Data)
	case !errors.Is(err, jetstream.ErrMsgNotFound):
		return job.DeadLetter{}, fmt.Errorf("read the job of dead letter %d: %w", seq, err)
	}

	return dl, nil
}

// deadLetterKey is the key of the record of the dead letter seq in the
// reconcile bucket.
func deadLetterKey(
	seq uint64,
) string {
	return bus.DeadLetterPrefix + strconv.FormatUint(seq, 10)
}

// deadLetterRecord is the record of the job of the dead letter seq, or nil
// when the controller kept none.
func (c *Client) deadLetterRecord(
	ctx context.Context,
	seq uint64,
) (*job.DeadLetterRecord, error) {
	if c.configBucket == "" {
		return nil, nil
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, deadLetterKey(seq))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the record of dead letter %d: %w", seq, err)
	}
	var rec job.DeadLetterRecord
	if err := json.Unmarshal(entry.Value(), &rec); err != nil {
		c.logger.WarnContext(ctx, "skip a record of a dead letter that does not unmarshal",
			slog.Uint64("seq", seq), slog.String("error", err.Error()))

		return nil, nil
	}

	return &rec, nil
}

// deadLetters is what RecordDeadLetters keeps between its runs. mu lets one
// run at a time read the stream.
type deadLetters struct {
	mu sync.Mutex
	// read is the last sequence of the dead letter stream that a run read.
	read uint64
	// first is the first sequence of the stream at the last run that
	// removed the records before it.
	first uint64
}

// RecordDeadLetters writes the record of the job of each dead letter that has
// none, while the job stream and the job store still have the job, in a
// job.deadletter.record span with the count of the records that it wrote.
// The job and its message go at nats.kv.ttl, and the dead letter stays for
// nats.dlq.max_age, so the record keeps what the dead letter carried. It
// reads the dead letter stream after the last sequence that it read, and
// removes the record of each dead letter that the stream does not have any
// more. The dead-letters reconciler runs it in each controller. A record is a
// create, so two controllers write one. It changes no state that a person or
// an agent set, so it writes no audit entry.
func (c *Client) RecordDeadLetters(
	ctx context.Context,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.deadletter.record")
	defer span.End()
	n, err := c.recordDeadLetters(ctx)
	span.SetAttributes(attribute.Int("osapi.count", n))

	return opspan.Status(span, err)
}

// recordDeadLetters writes the records of the new dead letters, and returns
// how many it wrote.
func (c *Client) recordDeadLetters(
	ctx context.Context,
) (int, error) {
	if c.configBucket == "" {
		return 0, nil
	}
	dlq := c.streamName + "-DLQ"
	info, err := c.natsClient.StreamInfo(ctx, dlq)
	if err != nil {
		return 0, fmt.Errorf("read the dead letter stream %s: %w", dlq, err)
	}
	x := &c.deadLetters
	x.mu.Lock()
	defer x.mu.Unlock()
	first, last := info.State.FirstSeq, info.State.LastSeq
	if err := c.forgetDeadLetters(ctx, first); err != nil {
		return 0, err
	}
	written := 0
	for seq := max(first, x.read+1); seq <= last && seq > 0; seq++ {
		ok, err := c.recordDeadLetter(ctx, dlq, seq)
		if err != nil {
			return written, err
		}
		if ok {
			written++
		}
		x.read = seq
	}

	return written, nil
}

// recordDeadLetter writes the record of the dead letter seq, and reports
// whether it wrote one. A dead letter that has a record, that the stream no
// longer has, or whose message the job stream no longer has, gets none.
func (c *Client) recordDeadLetter(
	ctx context.Context,
	dlq string,
	seq uint64,
) (bool, error) {
	key := deadLetterKey(seq)
	_, err := c.natsClient.KVGet(ctx, c.configBucket, key)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return false, fmt.Errorf("read the record of dead letter %d: %w", seq, err)
	}
	msg, err := c.natsClient.StreamGetMsg(ctx, dlq, seq)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read dead letter %d: %w", seq, err)
	}
	a, ok := c.unmarshalAdvisory(ctx, seq, msg.Data)
	if !ok {
		return false, nil
	}
	orig, err := c.natsClient.StreamGetMsg(ctx, c.streamName, a.StreamSeq)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the job of dead letter %d: %w", seq, err)
	}
	rec := job.DeadLetterRecord{JobID: string(orig.Data)}
	qj, err := c.jobStatus(ctx, rec.JobID)
	switch {
	case err == nil:
		rec.Target, rec.Error = qj.Target, qj.Error
		rec.Operation, _ = qj.Operation["type"].(string)
	case !errors.Is(err, job.ErrNotFound):
		return false, err
	}
	data, _ := json.Marshal(rec)
	if _, err := c.natsClient.KVCreate(ctx, c.configBucket, key, data); err != nil &&
		!errors.Is(err, jetstream.ErrKeyExists) {
		return false, fmt.Errorf("write the record of dead letter %d: %w", seq, err)
	}

	return true, nil
}

// forgetDeadLetters removes the record of each dead letter before first, the
// first sequence of the stream, when first moved since the last run: the
// stream removed those dead letters at nats.dlq.max_age or
// nats.dlq.max_msgs.
func (c *Client) forgetDeadLetters(
	ctx context.Context,
	first uint64,
) error {
	x := &c.deadLetters
	if first <= x.first {
		return nil
	}
	keys, err := c.natsClient.KVKeys(ctx, c.configBucket, bus.DeadLetterPrefix+">")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return fmt.Errorf("list the records of the dead letters: %w", err)
	}
	for _, key := range keys {
		seq, err := strconv.ParseUint(strings.TrimPrefix(key, bus.DeadLetterPrefix), 10, 64)
		if err != nil || seq >= first {
			continue
		}
		if err := c.natsClient.KVDelete(ctx, c.configBucket, key); err != nil {
			return fmt.Errorf("remove the record of dead letter %d: %w", seq, err)
		}
	}
	x.first = first

	return nil
}
