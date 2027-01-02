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

package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// ensure StreamStore implements Store at compile time.
var _ Store = (*StreamStore)(nil)

// marshalJSON is a package-level variable for testing the marshal error path.
var marshalJSON = json.Marshal

// fetchTimeout is the longest wait for one page of a read of the stream.
const fetchTimeout = 5 * time.Second

// readPage is the most entries that one read of the stream asks for. A large
// export is many reads, and each one has its own fetchTimeout.
const readPage = 500

// readRetries is the most times that a read asks again for a page that got
// no responders: a cluster can give that answer to the first request of a
// new consumer, before each server of the cluster knows of the consumer.
const readRetries = 3

// Stream is the access to NATS that StreamStore uses: it publishes each entry
// to the audit stream, and reads the stream back. A *natsclient.Client is one.
type Stream interface {
	Publish(ctx context.Context, subject string, data []byte) error
	StreamInfo(ctx context.Context, name string) (*jetstream.StreamInfo, error)
	StreamLastMsg(ctx context.Context, name string, subject string) (*jetstream.RawStreamMsg, error)
	StreamRead(ctx context.Context, name string, from uint64, count int) ([]jetstream.Msg, error)
}

// StreamStore implements Store backed by a NATS JetStream stream.
type StreamStore struct {
	logger  *slog.Logger
	nc      Stream
	stream  string
	subject string
}

// NewStreamStore creates a new StreamStore.
func NewStreamStore(
	logger *slog.Logger,
	nc Stream,
	stream string,
	subject string,
) *StreamStore {
	return &StreamStore{
		logger:  logger.With(slog.String("subsystem", "controller.audit.store")),
		nc:      nc,
		stream:  stream,
		subject: subject,
	}
}

// Write persists an audit entry by publishing to the stream.
func (s *StreamStore) Write(
	ctx context.Context,
	entry Entry,
) error {
	data, err := marshalJSON(entry)
	if err != nil {
		return fmt.Errorf("marshal audit entry: %w", err)
	}

	subject := s.subject + "." + entry.ID
	if err := s.nc.Publish(ctx, subject, data); err != nil {
		if errors.Is(err, nats.ErrMaxPayload) {
			return fmt.Errorf(
				"publish audit entry of %d bytes: %w: %w",
				len(data),
				ErrPermanent,
				err,
			)
		}

		return fmt.Errorf("publish audit entry: %w", err)
	}

	return nil
}

// Get retrieves a single audit entry by ID.
func (s *StreamStore) get(
	ctx context.Context,
	id string,
) (*Entry, error) {
	subject := s.subject + "." + id

	msg, err := s.nc.StreamLastMsg(ctx, s.stream, subject)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return nil, fmt.Errorf("get audit entry %s: %w: %w", id, ErrNotFound, err)
	}
	if err != nil {
		// A failure of NATS, such as a timeout, is not an entry that is
		// gone: the API answers 500 for it, not 404.
		return nil, fmt.Errorf("get audit entry %s: %w", id, err)
	}

	var entry Entry
	if err := json.Unmarshal(msg.Data, &entry); err != nil {
		return nil, fmt.Errorf("unmarshal audit entry: %w", err)
	}

	return &entry, nil
}

// scan gives each entry of the stream older than the sequence before to
// fn, newest first, until fn returns false, and returns the number that it
// gave. It reads backward from the last entry when it began, or from the
// entry before before, one page of readPage sequences at a time, so it holds
// one page and not the log.
func (s *StreamStore) scan(
	ctx context.Context,
	before uint64,
	fn func(Entry) bool,
) (int, error) {
	info, err := s.nc.StreamInfo(ctx, s.stream)
	if err != nil {
		return 0, fmt.Errorf("get stream info: %w", err)
	}
	if info.State.Msgs == 0 {
		return 0, nil
	}

	first, end := info.State.FirstSeq, info.State.LastSeq
	if before > 0 && before <= end {
		end = before - 1
	}
	if end < first {
		return 0, nil
	}
	given := 0
	for {
		from := first
		if end-first >= readPage {
			from = end - readPage + 1
		}
		page, err := s.read(ctx, from, end, int(end-from+1))
		if err != nil {
			return given, err
		}
		for _, e := range slices.Backward(page) {
			given++
			if !fn(e) {
				return given, nil
			}
		}
		if from == first {
			return given, nil
		}
		end = from - 1
	}
}

// read reads at most count entries of the stream, oldest first, from the
// sequence from up to the sequence last: the last of the stream when the
// caller read its info. It reads in pages of readPage. A read that stops
// before last is an error, so an export of part of the log never looks like
// all of it. An entry that does not decode is left out, with a warning.
func (s *StreamStore) read(
	ctx context.Context,
	from uint64,
	last uint64,
	count int,
) ([]Entry, error) {
	entries := make([]Entry, 0, count)
	next := from
	var seen uint64
	retries := 0

	for got := 0; got < count && seen < last; {
		pageCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
		msgs, err := s.nc.StreamRead(pageCtx, s.stream, next, min(count-got, readPage))
		cancel()

		if len(msgs) == 0 && errors.Is(err, nats.ErrNoResponders) && retries < readRetries {
			retries++

			continue
		}

		for _, msg := range msgs {
			meta, merr := msg.Metadata()
			if merr != nil {
				return nil, fmt.Errorf("fetch audit entries: %w", merr)
			}
			seen = meta.Sequence.Stream
			if seen > last {
				break
			}
			got++

			var entry Entry
			if err := json.Unmarshal(msg.Data(), &entry); err != nil {
				s.logger.Warn(
					"failed to unmarshal audit entry",
					slog.Uint64("sequence", seen),
					slog.String("error", err.Error()),
				)

				continue
			}

			entry.Seq = seen
			entries = append(entries, entry)
		}

		if seen >= last {
			break
		}
		if err != nil {
			return nil, fmt.Errorf(
				"fetch audit entries: the read stopped at sequence %d of %d: %w",
				seen, last, err)
		}
		if len(msgs) == 0 {
			return nil, fmt.Errorf(
				"fetch audit entries: the read stopped at sequence %d of %d",
				seen, last)
		}
		next = seen + 1
	}

	return entries, nil
}

// Get returns one audit entry, in an audit.get span.
func (s *StreamStore) Get(
	ctx context.Context,
	id string,
) (*Entry, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "audit.get",
		trace.WithAttributes(
			attribute.String("osapi.audit.id", id),
		),
	)
	defer span.End()
	entry, err := s.get(ctx, id)

	return entry, opspan.Status(span, err)
}

// Scan gives each audit entry to fn, newest first, until fn returns false,
// in an audit.scan span.
func (s *StreamStore) Scan(
	ctx context.Context,
	before uint64,
	fn func(Entry) bool,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "audit.scan")
	defer span.End()
	given, err := s.scan(ctx, before, fn)
	span.SetAttributes(attribute.Int("osapi.audit.count", given))

	return opspan.Status(span, err)
}

// capFull is the part of max_bytes, in percent, at which the stream is at
// its byte cap: with discard old, a stream at the cap stays one entry
// below it.
const capFull = 95

// Capped is why the byte cap of the stream removes entries younger than its
// max age, or "" when it does not: the stream removed an entry, holds
// capFull percent of max_bytes or more, and its oldest entry is younger
// than max_age. An entry that the cap removes is lost before its time, so
// the controller reports it in the condition AuditBehind.
func (s *StreamStore) Capped(
	ctx context.Context,
) (string, error) {
	info, err := s.nc.StreamInfo(ctx, s.stream)
	if err != nil {
		return "", fmt.Errorf("get stream info: %w", err)
	}
	c, st := info.Config, info.State
	if c.MaxBytes <= 0 || c.MaxAge <= 0 || st.FirstSeq <= 1 ||
		st.Bytes*100 < uint64(c.MaxBytes)*capFull {
		return "", nil
	}
	age := time.Since(st.FirstTime)
	if age >= c.MaxAge {
		return "", nil
	}

	return fmt.Sprintf(
		"the audit stream is at its max_bytes of %d, and removes entries younger than its "+
			"max_age of %s: its oldest entry is %s old; raise nats.audit.max_bytes, or add a sink",
		c.MaxBytes, c.MaxAge, age.Round(time.Second),
	), nil
}

// tracerName names the spans of the audit store in a trace.
const tracerName = "osapi-audit"
