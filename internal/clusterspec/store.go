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

package clusterspec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of the store.
const tracerName = "osapi-cluster"

// Key is the key of the spec in its bucket.
const Key = "spec"

// Store keeps the spec in a KV bucket, as the key spec. Each write names
// the revision that it read, so two writers do not lose a change.
type Store struct {
	kv     KV
	bucket string
}

// New is the store of the spec in bucket.
func New(
	kv KV,
	bucket string,
) *Store {
	return &Store{kv: kv, bucket: bucket}
}

// Get is the spec, with when it was written, and its revision. A bucket with no
// spec is an empty spec at revision 0, the revision that the first Put names.
func (s *Store) Get(
	ctx context.Context,
) (spec Spec, revision uint64, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.get")
	defer func() {
		span.SetAttributes(attribute.Int64("osapi.cluster.revision", int64(revision)))
		err = opspan.End(span, err)
	}()
	e, err := s.kv.KVGet(ctx, s.bucket, Key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Spec{}, 0, nil
	}
	if err != nil {
		return Spec{}, 0, fmt.Errorf("read the Cluster spec: %w", err)
	}
	if err := json.Unmarshal(e.Value(), &spec); err != nil {
		return Spec{}, 0, fmt.Errorf("decode the Cluster spec: %w", err)
	}
	spec.Written = e.Created()

	return spec, e.Revision(), nil
}

// Put writes spec in place of the revision that the writer read, 0 for a
// bucket with no spec, and is the new revision. A spec that changed after
// the read is ErrConflict.
func (s *Store) Put(
	ctx context.Context,
	spec Spec,
	read uint64,
) (revision uint64, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.update",
		attribute.Int("osapi.cluster.hosts", len(spec.Hosts)))
	defer func() {
		span.SetAttributes(attribute.Int64("osapi.cluster.revision", int64(revision)))
		err = opspan.End(span, err)
	}()
	// A spec marshals with no error: each field is a string, a list, a map
	// of strings or a value of JSON.
	b, _ := json.Marshal(spec) //nolint:errcheck // see above
	if read == 0 {
		revision, err = s.kv.KVCreate(ctx, s.bucket, Key, b)
	} else {
		revision, err = s.kv.KVUpdate(ctx, s.bucket, Key, b, read)
	}
	if kvconflict.Is(err) {
		return 0, ErrConflict
	}
	if err != nil {
		return 0, fmt.Errorf("write the Cluster spec: %w", err)
	}

	return revision, nil
}

// Delete deletes the spec at the revision that the caller read, 1 or more: NATS
// takes 0 as any revision, so the route refuses it. A spec that changed after
// the read, and a bucket with no spec, are ErrConflict. The next Get is an empty
// spec at revision 0, which the next Put names.
func (s *Store) Delete(
	ctx context.Context,
	read uint64,
) (err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.delete",
		attribute.Int64("osapi.cluster.revision", int64(read)))
	defer func() { err = opspan.End(span, err) }()
	err = s.kv.KVDeleteRevision(ctx, s.bucket, Key, read)
	if kvconflict.Is(err) {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("delete the Cluster spec: %w", err)
	}

	return nil
}
