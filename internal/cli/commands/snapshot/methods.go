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

package snapshot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/mod/semver"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of save and restore.
const tracerName = "github.com/osapi-io/osapi/internal/cli/commands/snapshot"

// header is the first line of a snapshot file. Each line after it is a
// message, with the messages of each store in the order of Stores.
type header struct {
	Release string   `json:"release"`
	Stores  []string `json:"stores"`
}

// message is a message of a store, as a line of a snapshot file.
type message struct {
	Store   string      `json:"store"`
	Subject string      `json:"subject"`
	Header  nats.Header `json:"header,omitempty"`
	Data    []byte      `json:"data,omitempty"`
}

// store is a store of osapi in NATS: its stream, and the start of the
// subject of each of its messages.
type store struct {
	stream   string
	subjects string
}

// storesOf are the stores of the config that a snapshot copies: the audit
// stream, each KV bucket and each Object Store bucket. The jobs stream and
// its dead letters are not copied: a snapshot has no consumer, so a job
// message that a restore writes would run its job again.
func storesOf(
	cfg config.Config,
) []store {
	ns := cfg.Controller.NATS.Namespace
	var out []store
	if a := cfg.NATS.Audit; a.Stream != "" {
		out = append(out, store{
			stream:   job.ApplyNamespaceToInfraName(ns, a.Stream),
			subjects: job.ApplyNamespaceToSubjects(ns, a.Subject) + ".",
		})
	}
	for _, b := range cfg.NATS.AllKVBuckets() {
		if b.Bucket != "" {
			name := job.ApplyNamespaceToInfraName(ns, b.Bucket)
			out = append(out, store{stream: "KV_" + name, subjects: "$KV." + name + "."})
		}
	}
	for _, b := range cfg.NATS.AllObjectStoreBuckets() {
		if b.Bucket != "" {
			name := job.ApplyNamespaceToInfraName(ns, b.Bucket)
			out = append(out, store{stream: "OBJ_" + name, subjects: "$O." + name + "."})
		}
	}

	return out
}

// skipped tells whether a snapshot leaves out the message of subject: a
// key that is stale after a restore, which a controller or an agent writes
// again. In the reconcile bucket these are a lease and a run request of
// internal/reconciler, the markers of internal/bus, and the record of a
// dead letter, whose stream a snapshot does not copy. In the jobs bucket
// these are the markers of a pending change and of a cut job, whose
// reconcilers would send their jobs again.
func skipped(
	reconcile string,
	jobs string,
	subject string,
) bool {
	if key, ok := strings.CutPrefix(subject, "$KV."+jobs+"."); ok {
		return strings.HasPrefix(key, strings.TrimSuffix(client.PendingMarkers, ">")) ||
			strings.HasPrefix(key, strings.TrimSuffix(client.CutMarkers, ">"))
	}
	key, ok := strings.CutPrefix(subject, "$KV."+reconcile+".")
	if !ok {
		return false
	}

	return strings.HasPrefix(key, "lease.") ||
		strings.HasPrefix(key, "control.") && strings.HasSuffix(key, ".run") ||
		key == bus.JobStoreFullKey ||
		strings.HasPrefix(key, bus.RefusedPrefix) ||
		strings.HasPrefix(key, bus.DeadLetterPrefix)
}

// kept are the headers of NATS that a restore writes again. Each other
// Nats- header tells of the stream that the message came from, such as
// Nats-Sequence, or expects a state of it, such as
// Nats-Expected-Last-Subject-Sequence, which the new store does not have.
var kept = map[string]bool{"Nats-Rollup": true, "Nats-Msg-Id": true, "Nats-TTL": true}

// headers are the headers of h that a restore writes again.
func headers(
	h nats.Header,
) nats.Header {
	var out nats.Header
	for k, v := range h {
		if strings.HasPrefix(k, "Nats-") && !kept[k] {
			continue
		}
		if out == nil {
			out = nats.Header{}
		}
		out[k] = v
	}

	return out
}

// Save copies each message of each store of osapi, in order, to a new
// file, with the release of this osapi. A save that fails keeps the file
// that was at the path.
func Save(
	ctx context.Context,
	d Deps,
	in SaveInput,
) (out Output, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return Output{}, err
	}
	// The tracer sends the spans of the run also after ctx ends.
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "snapshot.save",
		trace.WithAttributes(attribute.String("file.path", in.File)))
	defer span.End()
	out = Output{File: in.File, Release: d.Version()}
	defer func() { err = finish(ctx, d, span, "snapshot.save", out, err) }()

	js, done, err := d.Dial(ctx, d.Config.Controller.NATS)
	if err != nil {
		return out, err
	}
	defer done()

	stores := storesOf(d.Config)
	h := header{Release: out.Release}
	for _, s := range stores {
		h.Stores = append(h.Stores, s.stream)
	}
	reconcile := bus.ReconcileKV(d.Config.Controller.NATS.Namespace, d.Config.NATS.Reconcile).Bucket
	jobs := job.ApplyNamespaceToInfraName(
		d.Config.Controller.NATS.Namespace,
		d.Config.NATS.KV.Bucket,
	)
	// A read error is the error of the save, without the name of the
	// temporary file that atomicfile adds to an error of fill.
	var readErr error
	err = atomicfile.Stream(ctx, d.FS, in.File, 0, 0o600, func(f io.Writer) error {
		w := bufio.NewWriter(f)
		enc := json.NewEncoder(w)
		// bufio keeps an error of the write, and Flush below returns it.
		_ = enc.Encode(h)
		for _, s := range stores {
			n, err := saveStore(ctx, js, enc, s.stream, reconcile, jobs)
			out.Stores = append(out.Stores, Store{Name: s.stream, Messages: n})
			if err != nil {
				readErr = err

				return err
			}
		}

		return w.Flush()
	})
	if readErr != nil {
		return out, readErr
	}

	return out, err
}

// saveStore writes each message of the stream name to enc, in order, and
// returns their count.
func saveStore(
	ctx context.Context,
	js JetStream,
	enc *json.Encoder,
	name string,
	reconcile string,
	jobs string,
) (n int, err error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "snapshot.save.store",
		trace.WithAttributes(attribute.String("osapi.snapshot.store", name)))
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.snapshot.messages", n))
		err = opspan.Status(span, err)
	}()
	for from := uint64(0); ; {
		msgs, err := js.StreamRead(ctx, name, from, natsclient.MaxStreamReadCount)
		if err != nil {
			return n, fmt.Errorf("read %s: %w", name, err)
		}
		if len(msgs) == 0 {
			return n, nil
		}
		for _, m := range msgs {
			meta, err := m.Metadata()
			if err != nil {
				return n, fmt.Errorf("read %s: %w", name, err)
			}
			from = meta.Sequence.Stream + 1
			if skipped(reconcile, jobs, m.Subject()) {
				continue
			}
			if err := enc.Encode(message{
				Store:   name,
				Subject: m.Subject(),
				Header:  headers(m.Headers()),
				Data:    m.Data(),
			}); err != nil {
				return n, fmt.Errorf("write %s: %w", name, err)
			}
			n++
		}
	}
}

// Restore writes each message of a snapshot file again to its store. It
// reads the whole file once before it connects, and refuses a snapshot of a
// newer release, a store or a subject that is not of osapi in the config, a
// line that does not decode, and a message out of the order of the stores.
// Then it reads the file again and writes.
func Restore(
	ctx context.Context,
	d Deps,
	in RestoreInput,
) (out Output, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return Output{}, err
	}
	// The tracer sends the spans of the run also after ctx ends.
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "snapshot.restore",
		trace.WithAttributes(attribute.String("file.path", in.File)))
	defer span.End()
	out = Output{File: in.File}
	defer func() { err = finish(ctx, d, span, "snapshot.restore", out, err) }()

	h, err := read(d, in.File, nil)
	out.Release = h.Release
	if err != nil {
		return out, err
	}

	js, done, err := d.Dial(ctx, d.Config.Controller.NATS)
	if err != nil {
		return out, err
	}
	defer done()
	for _, name := range h.Stores {
		if _, err := js.StreamInfo(ctx, name); err != nil {
			return out, fmt.Errorf(
				"open %s: %w: start osapi on this cluster first, so that it makes each store",
				name,
				err,
			)
		}
	}
	_, err = read(d, in.File, func(dec *json.Decoder, chk *checker) error {
		var next *message
		for _, name := range h.Stores {
			n, err := restoreStore(ctx, js, dec, chk, name, &next)
			out.Stores = append(out.Stores, Store{Name: name, Messages: n})
			if err != nil {
				return err
			}
		}

		return nil
	})

	return out, err
}

// read opens the snapshot file, reads and checks its header, and runs each,
// if it is not nil, with the decoder of the messages and their checker.
// Then it checks each message that each did not read.
func read(
	d Deps,
	file string,
	each func(dec *json.Decoder, chk *checker) error,
) (header, error) {
	f, err := d.FS.Open(file)
	if err != nil {
		return header{}, fmt.Errorf("read %s: %w", file, err)
	}
	defer func() { _ = f.Close() }()
	dec := json.NewDecoder(bufio.NewReader(f))
	var h header
	if err := dec.Decode(&h); err != nil {
		return h, fmt.Errorf("read %s: it is not a snapshot: %w", file, err)
	}
	// A build that is not a release has no version to compare.
	if v := d.Version(); semver.IsValid(v) && semver.Compare(h.Release, v) > 0 {
		return h, fmt.Errorf(
			"the snapshot is of osapi %s, which is newer than this osapi %s: restore it with osapi %s or newer",
			h.Release,
			v,
			h.Release,
		)
	}
	chk := &checker{stores: h.Stores, subjects: map[string]string{}}
	for _, s := range storesOf(d.Config) {
		chk.subjects[s.stream] = s.subjects
	}
	for _, name := range h.Stores {
		if _, ok := chk.subjects[name]; !ok {
			return h, fmt.Errorf(
				"the snapshot has the store %s, which is not a store of the config",
				name,
			)
		}
	}
	if each != nil {
		if err := each(dec, chk); err != nil {
			return h, err
		}
	}
	for {
		if m, err := chk.decode(dec); m == nil || err != nil {
			return h, err
		}
	}
}

// checker checks each message of a snapshot, in order, against its header.
type checker struct {
	stores   []string
	subjects map[string]string
	at       int
}

// decode reads the next message of dec, or nil at the end of the file. It
// refuses a line that does not decode, a message of a store that is before
// the store of the message before it in the order of the header, and a
// subject that is not of its store.
func (c *checker) decode(
	dec *json.Decoder,
) (*message, error) {
	m := &message{}
	if err := dec.Decode(m); errors.Is(err, io.EOF) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("read the snapshot: %w", err)
	}
	for c.at < len(c.stores) && c.stores[c.at] != m.Store {
		c.at++
	}
	if c.at == len(c.stores) {
		return nil, fmt.Errorf(
			"the snapshot has a message of %s out of the order of its stores",
			m.Store,
		)
	}
	if !strings.HasPrefix(m.Subject, c.subjects[m.Store]) {
		return nil, fmt.Errorf(
			"the snapshot has the subject %q in %s, which is not of the store",
			m.Subject,
			m.Store,
		)
	}

	return m, nil
}

// restoreStore writes each message of the store name from dec, up to the
// first message of a different store, which it keeps in next.
func restoreStore(
	ctx context.Context,
	js JetStream,
	dec *json.Decoder,
	chk *checker,
	name string,
	next **message,
) (n int, err error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "snapshot.restore.store",
		trace.WithAttributes(attribute.String("osapi.snapshot.store", name)))
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.snapshot.messages", n))
		err = opspan.Status(span, err)
	}()
	for {
		m := *next
		*next = nil
		if m == nil {
			if m, err = chk.decode(dec); m == nil || err != nil {
				return n, err
			}
		}
		if m.Store != name {
			*next = m

			return n, nil
		}
		if err := js.PublishMsg(
			ctx,
			&nats.Msg{Subject: m.Subject, Header: m.Header, Data: m.Data},
		); err != nil {
			return n, fmt.Errorf("write %s to %s: %w", m.Subject, name, err)
		}
		n++
	}
}

// finish ends a run: it gives its span the counts, and writes its audit
// entry, with the release and the counts, or the error.
func finish(
	ctx context.Context,
	d Deps,
	span trace.Span,
	action string,
	out Output,
	err error,
) error {
	total := 0
	for _, s := range out.Stores {
		total += s.Messages
	}
	span.SetAttributes(
		attribute.Int("osapi.snapshot.stores", len(out.Stores)),
		attribute.Int("osapi.snapshot.messages", total),
	)
	summary := fmt.Sprintf("release=%s stores=%d messages=%d", out.Release, len(out.Stores), total)
	if err != nil {
		audit.RecordLocalFailure(ctx, d.Audit, action, out.File, summary, err)
	} else {
		audit.RecordLocal(ctx, d.Audit, action, out.File, summary)
	}

	return opspan.Status(span, err)
}
