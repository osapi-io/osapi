// Copyright (c) 2027 John Dewey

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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// The key prefixes of the records of a machine, each followed by <M>, the
// machine ID as job.MachineKey gives it.
const (
	registrationPrefix = "agents."
	factsPrefix        = "facts."
	timelinePrefix     = "timeline."
)

// The kinds of the records of a machine.
const (
	kindRegistration = "registration"
	kindFacts        = "facts"
	kindSeen         = "seen"
	kindTimeline     = "timeline"
)

// The kinds of the state bucket, which has no TTL. The time last seen can be
// days old, so no age limits it: its sequence guards it. An event of a
// timeline is written one time, and its key has its time, which the
// signature covers. The controller writes events of a machine too.
var (
	seenKind     = recordKind{name: kindSeen, rewritten: true}
	timelineKind = recordKind{name: kindTimeline, controller: true}
)

// maxAgeOf is how old a record of a bucket with ttl can be: ttl and the skew
// of a clock, or 0 for a bucket with no TTL.
func maxAgeOf(
	ttl time.Duration,
) time.Duration {
	if ttl <= 0 {
		return 0
	}

	return ttl + pki.Skew
}

// PutRecord signs value as the record of this client's machine at key of
// bucket, and writes it.
func (c *Client) PutRecord(
	ctx context.Context,
	bucket string,
	key string,
	value []byte,
) error {
	if c.machineID == "" {
		return errors.New("the job client has no machine ID")
	}

	return c.writeRecord(ctx, bucket, key, c.machineID, value)
}

// writeRecord signs value as the record of machineID at key of bucket, with
// the next sequence of this client, and writes it. The controller signs the
// records that it writes under the key of a machine, such as an event of
// its timeline.
func (c *Client) writeRecord(
	ctx context.Context,
	bucket string,
	key string,
	machineID string,
	value []byte,
) error {
	if c.pkiSigner == nil {
		return ErrNoSigner
	}
	sequence, err := c.nextSequence(ctx)
	if err != nil {
		return err
	}
	r := record.Record{
		Bucket:    bucket,
		Key:       key,
		MachineID: machineID,
		Sequence:  sequence,
		Time:      nowFn().UTC(),
		Value:     value,
	}
	if r.Signature, err = c.pkiSigner.SignContext(ctx, r.Signed()); err != nil {
		return fmt.Errorf("sign the record %s: %w", key, err)
	}
	data, err := c.JSONMarshalFn(r)
	if err != nil {
		return fmt.Errorf("marshal the record %s: %w", key, err)
	}
	_, err = c.natsClient.KVPut(ctx, bucket, key, data)

	return err
}

// nextSequence is the sequence of the next record that this client signs.
// The first write sets the floor of the sequence.
func (c *Client) nextSequence(
	ctx context.Context,
) (uint64, error) {
	c.sequenceMu.Lock()
	defer c.sequenceMu.Unlock()
	if !c.sequenceSet {
		floor, err := c.sequenceFloor(ctx)
		if err != nil {
			return 0, err
		}
		c.sequence, c.sequenceSet = floor, true
	}
	c.sequence++

	return c.sequence, nil
}

// sequenceFloor is the time now in unix nanoseconds, or the highest sequence
// of the records of this client's machine that it writes again, when that is
// higher. Only a record that its own key verifies counts, so a forged record
// with a large sequence does not move it. Thus a clock that goes back, or a
// restored VM, does not give a lower sequence.
func (c *Client) sequenceFloor(
	ctx context.Context,
) (uint64, error) {
	floor := uint64(max(nowFn().UnixNano(), 0))
	if c.machineID == "" {
		return floor, nil
	}
	own := []pki.PublicKey{c.pkiSigner.PublicKey()}
	for _, p := range [][2]string{
		{c.stateBucket, seenKVPrefix + c.machineID},
		{c.registryBucket, registrationPrefix + c.machineID},
		{c.factsBucket, factsPrefix + c.machineID},
	} {
		if p[0] == "" {
			continue
		}
		entry, err := c.natsClient.KVGet(ctx, p[0], p[1])
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("read the sequence of %s: %w", p[1], err)
		}
		r, err := record.Open(entry.Value(), p[0], p[1], c.machineID)
		if err == nil && r.Verify(own) == nil {
			floor = max(floor, r.Sequence)
		}
	}

	return floor, nil
}

// OwnRecord is the value of the record of this client's machine at key of
// bucket, verified with the client's own key. The agent reads its last
// registration and facts with it.
func (c *Client) OwnRecord(
	ctx context.Context,
	bucket string,
	key string,
) ([]byte, error) {
	r, _, err := c.readRecord(ctx, bucket, key)
	if err != nil {
		return nil, err
	}

	return r.Value, nil
}

// readRecord is the record at key of bucket when the reader takes it, as
// openRecord tells.
func (c *Client) readRecord(
	ctx context.Context,
	bucket string,
	key string,
) (*record.Record, *AgentKey, error) {
	entry, err := c.natsClient.KVGet(ctx, bucket, key)
	if err != nil {
		return nil, nil, err
	}
	r, admitted, err := c.openRecord(ctx, bucket, key, entry.Value())
	if err != nil {
		return nil, nil, err
	}

	return r, admitted, nil
}

// openRecord is the record of data, read at key of bucket, and the admitted
// record of its machine when its admitted key signed it. The record is of
// the machine of its key. The admitted key of the machine, with its grace
// period, signed it, or for a kind that the controller writes too, a
// controller key. For the agent, which has no key store, its own key signed
// the records of its own machine. A registration or facts is not older than
// the TTL of its bucket and pki.Skew, and a record of a key that the machine
// writes again has a higher sequence than the last one that this client
// took there.
//
// Each other record is ErrRecordIgnored, with its cause. A record that the
// reader cannot check, because its machine is not admitted or the key store
// cannot be read, is ErrRecordIgnored with the record: it is not verified,
// and only a registration is shown so. Each record that the reader ignores
// is counted.
func (c *Client) openRecord(
	ctx context.Context,
	bucket string,
	key string,
	data []byte,
) (*record.Record, *AgentKey, error) {
	kind, machineID, err := c.kindOf(bucket, key)
	if err != nil {
		return nil, nil, err
	}
	admitted, keyErr := c.admittedKey(ctx, machineID)
	r, err := c.checkRecord(kind, bucket, key, machineID, data, admitted, keyErr)
	c.note(ctx, kind, machineID, admitted, bucket+"/"+key, data, err)
	if err != nil {
		return r, nil, fmt.Errorf("%w: the %s %s: %w", ErrRecordIgnored, kind.name, key, err)
	}

	return r, admitted, nil
}

// kindOf is the kind of the record at key of bucket, and the machine of the
// record, which its key holds.
func (c *Client) kindOf(
	bucket string,
	key string,
) (recordKind, string, error) {
	switch {
	case bucket == c.registryBucket && strings.HasPrefix(key, registrationPrefix):
		return c.registrationKind, strings.TrimPrefix(key, registrationPrefix), nil
	case bucket == c.factsBucket && strings.HasPrefix(key, factsPrefix):
		return c.factsKind, strings.TrimPrefix(key, factsPrefix), nil
	case bucket == c.stateBucket && strings.HasPrefix(key, seenKVPrefix):
		return seenKind, strings.TrimPrefix(key, seenKVPrefix), nil
	case bucket == c.stateBucket && strings.HasPrefix(key, timelinePrefix):
		// The key is timeline.<M>.<event>.<unix nanoseconds>.
		if parts := strings.Split(key, "."); len(parts) >= 4 {
			return timelineKind, parts[1], nil
		}
	}

	return recordKind{}, "", fmt.Errorf("%s of %s is not a record of a machine", key, bucket)
}

// admittedKey is the admitted record of machineID, or the cause of a record
// of the machine that the reader cannot check: record.ErrNotAdmitted for a
// machine with no admitted key, and record.ErrKeyStoreUnavailable for a
// store that cannot be read. A client with no store checks only the records
// of its own machine, with its own key.
func (c *Client) admittedKey(
	ctx context.Context,
	machineID string,
) (*AgentKey, error) {
	if c.agentKeyStore == nil {
		if machineID == c.machineID && c.pkiSigner != nil {
			return nil, nil
		}

		return nil, record.ErrKeyStoreUnavailable
	}
	admitted, err := c.agentKeyStore.LookupAgentKey(ctx, machineID)
	switch {
	case errors.Is(err, ErrResponseKeyUnknown):
		return nil, record.ErrNotAdmitted
	case err != nil:
		return nil, fmt.Errorf("%w: %w", record.ErrKeyStoreUnavailable, err)
	}

	return admitted, nil
}

// checkRecord is openRecord with no count: the record of data, or its cause.
// For a record that the reader cannot check, it is the record and keyErr.
func (c *Client) checkRecord(
	kind recordKind,
	bucket string,
	key string,
	machineID string,
	data []byte,
	admitted *AgentKey,
	keyErr error,
) (*record.Record, error) {
	r, err := record.Open(data, bucket, key, machineID)
	if err != nil {
		return nil, err
	}
	keys := admitted.AcceptableKeys(nowFn())
	if c.agentKeyStore == nil && keyErr == nil {
		keys = append(keys, c.pkiSigner.PublicKey())
	}
	if kind.controller && c.pkiSigner != nil {
		keys = append(keys, c.pkiSigner.StoredRecordKeys()...)
	}
	if err := r.Verify(keys); err != nil {
		if keyErr != nil {
			return r, keyErr
		}

		return nil, err
	}
	if kind.maxAge > 0 && nowFn().Sub(r.Time) > kind.maxAge {
		return nil, record.ErrTooOld
	}
	if kind.rewritten {
		if err := c.guard.Take(bucket+"/"+key, r, data); err != nil {
			return nil, err
		}
	}

	return r, nil
}

// note puts the result of the read of the record at place on the span of
// ctx, or on the tally of a read of many keys, and counts an ignored
// record: by kind and reason in the metric, and by machine too for an
// admitted machine. The span has the result and the reason, and never the
// value, the signature or a key.
func (c *Client) note(
	ctx context.Context,
	kind recordKind,
	machineID string,
	admitted *AgentKey,
	place string,
	data []byte,
	err error,
) {
	reason := record.Reason(err)
	if t, ok := ctx.Value(tallyKey{}).(*recordTally); ok {
		t.add(reason, err == nil)
	} else {
		span := trace.SpanFromContext(ctx)
		span.SetAttributes(attribute.Bool("osapi.record.verified", err == nil))
		if err != nil {
			span.SetAttributes(attribute.String("osapi.record.reason", reason))
		}
	}
	hostname := ""
	if admitted != nil {
		hostname = admitted.Hostname
	}
	if !c.ignored.add(place, sha256.Sum256(data), machineID, hostname, kind.name, reason, err) ||
		c.recordsIgnored == nil {
		return
	}
	c.recordsIgnored.Add(ctx, 1, metric.WithAttributes(
		attribute.String("kind", kind.name), attribute.String("reason", reason),
	))
}

// add counts the record with sum at place, which the reader ignored for
// err, and is true when it is a record that the reader did not ignore
// before. A machine with no hostname is not admitted, and has no count of
// its own. A nil err is a record that the reader took, and clears place.
func (r *ignoredRecords) add(
	place string,
	sum [32]byte,
	machineID string,
	hostname string,
	kind string,
	reason string,
	err error,
) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		delete(r.last, place)

		return false
	}
	if last, ok := r.last[place]; ok && last == sum {
		return false
	}
	if r.last == nil {
		r.last = map[string][32]byte{}
		r.counts = map[ignoredKey]*job.IgnoredRecord{}
	}
	r.last[place] = sum
	if hostname == "" {
		return true
	}
	k := ignoredKey{machineID: machineID, kind: kind, reason: reason}
	if r.counts[k] == nil {
		r.counts[k] = &job.IgnoredRecord{
			MachineID: machineID, Hostname: hostname, Kind: kind, Reason: reason,
		}
	}
	r.counts[k].Hostname = hostname
	r.counts[k].Count++

	return true
}

// IgnoredRecords is each count of the records of an admitted machine that
// this client ignored since it started, by hostname, kind and reason.
func (c *Client) IgnoredRecords() []job.IgnoredRecord {
	c.ignored.mu.Lock()
	defer c.ignored.mu.Unlock()
	out := make([]job.IgnoredRecord, 0, len(c.ignored.counts))
	for _, n := range c.ignored.counts {
		out = append(out, *n)
	}
	slices.SortFunc(out, func(a, b job.IgnoredRecord) int {
		return cmp.Or(
			cmp.Compare(a.Hostname, b.Hostname),
			cmp.Compare(a.MachineID, b.MachineID),
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Reason, b.Reason),
		)
	})

	return out
}

// withTally is ctx with a new tally of the records of a read of many keys.
func withTally(
	ctx context.Context,
) (context.Context, *recordTally) {
	t := &recordTally{}

	return context.WithValue(ctx, tallyKey{}, t), t
}

// add counts one record of the read: taken, or ignored for reason.
func (t *recordTally) add(
	reason string,
	taken bool,
) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if taken {
		t.verified++

		return
	}
	t.ignored++
	if t.reasons == nil {
		t.reasons = map[string]struct{}{}
	}
	t.reasons[reason] = struct{}{}
}

// annotate puts the counts of the read on span: how many records it took
// and ignored, and each reason of a record that it ignored.
func (t *recordTally) annotate(
	span trace.Span,
) {
	t.mu.Lock()
	defer t.mu.Unlock()
	span.SetAttributes(
		attribute.Int("osapi.record.verified", t.verified),
		attribute.Int("osapi.record.ignored", t.ignored),
	)
	if len(t.reasons) > 0 {
		reasons := make([]string, 0, len(t.reasons))
		for r := range t.reasons {
			reasons = append(reasons, r)
		}
		slices.Sort(reasons)
		span.SetAttributes(attribute.StringSlice("osapi.record.reason", reasons))
	}
}

// AgentRegistration is the registration at key of the registry, and whether
// the admitted key of its machine signed it. A registration of a machine
// that is not admitted, or that the key store cannot check, is not signed.
// A registration that the reader ignores is ErrRecordIgnored.
func (c *Client) AgentRegistration(
	ctx context.Context,
	key string,
) (*job.AgentRegistration, bool, error) {
	if c.registryBucket == "" {
		return nil, false, errors.New("agent registry not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.registryBucket, key)
	if err != nil {
		return nil, false, err
	}
	reg, admitted, err := c.registration(ctx, key, entry.Value())
	if err != nil {
		return nil, false, err
	}

	return reg, admitted != nil, nil
}

// registration is the registration of data at key of the registry, and the
// admitted record of its machine when its admitted key signed it. A
// registration that the reader cannot check is not verified, and has no
// record: thus a machine that waits for admission is in the list. Each other
// record that the reader ignores is the error.
func (c *Client) registration(
	ctx context.Context,
	key string,
	data []byte,
) (*job.AgentRegistration, *AgentKey, error) {
	r, admitted, err := c.openRecord(ctx, c.registryBucket, key, data)
	if r == nil {
		return nil, nil, err
	}
	var reg job.AgentRegistration
	if err := json.Unmarshal(r.Value, &reg); err != nil {
		return nil, nil, fmt.Errorf("decode the registration %s: %w", key, err)
	}

	return &reg, admitted, nil
}

// SweepRecords deletes each key under timeline. and seen. of the state
// bucket whose value is not a signed record: a record from before the
// signature, which no reader takes, of any machine part. It leaves each
// other key of the bucket. The controller runs it at its start, after its
// key store is ready and before its reconcilers. A second run deletes
// nothing. It writes the audit entry record.sweep when it deleted a record,
// and is the span record.sweep. A sweep that fails is logged: the records
// that stay are records that the readers ignore, and the next start sweeps
// them.
func (c *Client) SweepRecords(
	ctx context.Context,
) {
	if err := c.sweepRecords(ctx); err != nil {
		c.logger.WarnContext(ctx, "the records with no signature stay",
			slog.String("error", err.Error()))
	}
}

// sweepRecords is SweepRecords, with the error.
func (c *Client) sweepRecords(
	ctx context.Context,
) (err error) {
	// The start of the controller is no request: the span has no parent.
	ctx, span := otel.Tracer(tracerName).Start(ctx, "record.sweep")
	defer span.End()
	deleted := 0
	defer func() {
		span.SetAttributes(attribute.Int("osapi.record.deleted", deleted))
		c.auditSweep(ctx, deleted, err)
		err = opspan.Status(span, err)
	}()
	if c.stateBucket == "" {
		return nil
	}
	keys, err := c.natsClient.KVKeys(ctx, c.stateBucket, timelinePrefix+">", seenKVPrefix+">")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return fmt.Errorf("list the records of the agents: %w", err)
	}
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.stateBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read the record %s: %w", key, err)
		}
		if _, err := record.Parse(entry.Value()); err == nil {
			continue
		}
		if err := c.natsClient.KVDelete(ctx, c.stateBucket, key); err != nil {
			return fmt.Errorf("delete the record %s: %w", key, err)
		}
		deleted++
	}

	return nil
}

// auditSweep writes the audit entry record.sweep of a sweep that deleted
// records, with the count, and the error of a sweep that stopped.
func (c *Client) auditSweep(
	ctx context.Context,
	deleted int,
	err error,
) {
	if deleted == 0 || c.auditLog == nil {
		return
	}
	code, summary := http.StatusOK, "deleted "+strconv.Itoa(deleted)+" records with no signature"
	if err != nil {
		code, summary = http.StatusInternalServerError, summary+", then stopped: "+err.Error()
	}
	if werr := c.auditLog.Write(context.WithoutCancel(ctx), audit.Change(
		ctx, audit.ActorSystem, "controller", "record.sweep", c.stateBucket, code, summary,
	)); werr != nil {
		c.logger.WarnContext(ctx, "failed to write an audit entry",
			slog.String("action", "record.sweep"), slog.String("error", werr.Error()))
	}
}
