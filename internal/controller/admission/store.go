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

package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// rejectedKVPrefix and revokedKVPrefix are the key prefixes of the records
// that a decision against a machine leaves, so a machine that requests
// again is flagged with what was decided before.
const (
	rejectedKVPrefix = "rejected."
	revokedKVPrefix  = "revoked."
)

var (
	// ErrFingerprintMismatch is the answer to an admit whose fingerprint is
	// not the one the machine requested with: the operator is not looking
	// at the machine that asked.
	ErrFingerprintMismatch = errors.New("fingerprint does not match the request")

	// ErrNotFound is the answer to a get for a machine that osapi has no
	// record of.
	ErrNotFound = errors.New("no admission record")

	// errUnreadable is a record whose value does not decode. List leaves
	// it out; a read of the one machine is an error.
	errUnreadable = errors.New("the admission record does not decode")
)

// statePrecedence orders the records of one machine: a request waiting for
// a decision comes first, then the key in force, then the decisions
// against it.
var statePrecedence = map[types.AdmissionState]int{
	types.AdmissionPending:  0,
	types.AdmissionAdmitted: 1,
	types.AdmissionRejected: 2,
	types.AdmissionRevoked:  3,
}

// Record is one machine's admission: its identity, its state, and when it
// got there. A pending record carries the state and the fingerprint of the
// machine's earlier record, when it had one, so a returning machine, or one
// whose key changed, is a decision, not a surprise.
type Record struct {
	MachineID   string `json:"machine_id"`
	Hostname    string `json:"hostname"`
	Fingerprint string `json:"fingerprint"`
	// EncryptionKey is the machine's public P-256 key, which the
	// fingerprint covers.
	EncryptionKey string               `json:"encryption_key,omitempty"`
	State         types.AdmissionState `json:"state"`
	RequestedAt   time.Time            `json:"requested_at,omitempty"`
	AdmittedAt    time.Time            `json:"admitted_at,omitempty"`
	// DecidedAt is when a machine was rejected or revoked.
	DecidedAt time.Time `json:"decided_at,omitempty"`
	// Reason is why a machine was rejected.
	Reason string `json:"reason,omitempty"`
	// JoinToken is the ID of the join token that admitted the machine, on
	// an admitted record that a join made.
	JoinToken string `json:"join_token,omitempty"`
	// JoinLabels are the labels of that join token.
	JoinLabels map[string]string `json:"join_labels,omitempty"`
	// Previous is the state of the machine's earlier record, on a pending
	// record; PreviousFingerprint is that record's fingerprint.
	Previous            types.AdmissionState `json:"previous,omitempty"`
	PreviousFingerprint string               `json:"previous_fingerprint,omitempty"`
	// Records are each record of the machine that Merge made this one from,
	// by statePrecedence. They can have different hostnames.
	Records []Record `json:"-"`
}

// List returns each machine's admission record, one per machine, in
// hostname order, in an admission.list span.
func (w *Watcher) List(
	ctx context.Context,
) ([]Record, error) {
	ctx, span := opspan.Start(ctx, tracerName, "admission.list")
	records, err := w.list(ctx)
	if err == nil {
		span.SetAttributes(attribute.Int("osapi.admission.count", len(records)))
	}

	return records, opspan.End(span, err)
}

// Get returns the admission record of a machine, or ErrNotFound, in an
// admission.get span.
func (w *Watcher) Get(
	ctx context.Context,
	machineID string,
) (Record, error) {
	ctx, span := opspan.Start(ctx, tracerName, "admission.get",
		attribute.String("osapi.agent.machine_id", machineID),
	)
	record, err := w.get(ctx, machineID)

	return record, opspan.End(span, err)
}

// Admit admits a pending machine, in an admission.admit span. fingerprint
// must be the one the machine requested with, which the operator reads on
// the machine itself: a mismatch is ErrFingerprintMismatch, and nothing is
// admitted. An earlier rejection or revocation of the machine is cleared.
func (w *Watcher) Admit(
	ctx context.Context,
	machineID string,
	fingerprint string,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "admission.admit",
		attribute.String("osapi.agent.machine_id", machineID),
	)

	hostname := w.hostnameOf(ctx, machineID)
	if err := w.admit(ctx, machineID, fingerprint); err != nil {
		return opspan.End(span, err)
	}
	w.event(ctx, machineID, hostname, "admitted", "admitted by an operator")

	return opspan.End(span, nil)
}

// Reject rejects a pending machine with a reason, in an admission.reject
// span, and keeps a record of it.
func (w *Watcher) Reject(
	ctx context.Context,
	machineID string,
	reason string,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "admission.reject",
		attribute.String("osapi.agent.machine_id", machineID),
	)

	hostname := w.hostnameOf(ctx, machineID)
	if err := w.reject(ctx, machineID, reason); err != nil {
		return opspan.End(span, err)
	}
	w.event(ctx, machineID, hostname, "rejected", "rejected by an operator: "+reason)

	return opspan.End(span, nil)
}

// Revoke removes an admitted machine's key, in an admission.revoke span,
// and keeps a record of it. Nothing the machine signs verifies afterwards;
// to return, it requests admission again.
func (w *Watcher) Revoke(
	ctx context.Context,
	machineID string,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "admission.revoke",
		attribute.String("osapi.agent.machine_id", machineID),
	)

	hostname := w.hostnameOf(ctx, machineID)
	if err := w.revoke(ctx, machineID); err != nil {
		return opspan.End(span, err)
	}
	w.event(ctx, machineID, hostname, "revoked", "revoked by an operator")

	return opspan.End(span, nil)
}

// list reads every record of the bucket and keeps, for each machine, the
// first by statePrecedence.
func (w *Watcher) list(
	ctx context.Context,
) ([]Record, error) {
	keys, err := w.enrollmentKV.KVKeys(ctx, w.enrollmentBucket)
	if err != nil {
		return nil, fmt.Errorf("list admission keys: %w", err)
	}

	byMachine := map[string][]Record{}
	for _, key := range keys {
		r, ok, err := w.read(ctx, key)
		if errors.Is(err, errUnreadable) {
			w.logger.Warn("admission record left out of the list",
				slog.String("key", key), slog.String("error", err.Error()))

			continue
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		byMachine[r.MachineID] = append(byMachine[r.MachineID], r)
	}

	records := make([]Record, 0, len(byMachine))
	for _, rs := range byMachine {
		records = append(records, Merge(rs))
	}
	sort.Slice(records, func(a, b int) bool {
		if records[a].Hostname != records[b].Hostname {
			return records[a].Hostname < records[b].Hostname
		}

		return records[a].MachineID < records[b].MachineID
	})

	return records, nil
}

// get reads the records of one machine.
func (w *Watcher) get(
	ctx context.Context,
	machineID string,
) (Record, error) {
	var rs []Record
	for _, prefix := range []string{kvPrefix, AcceptedKVPrefix, rejectedKVPrefix, revokedKVPrefix} {
		r, ok, err := w.read(ctx, prefix+machineID)
		if err != nil {
			return Record{}, err
		}
		if ok {
			rs = append(rs, r)
		}
	}
	if len(rs) == 0 {
		return Record{}, fmt.Errorf("%w: %s", ErrNotFound, machineID)
	}

	return Merge(rs), nil
}

// Merge is a machine's record from rs, its records, of which there is at
// least one: the first by statePrecedence, and, when that one is pending, the
// state and the fingerprint of the next.
func Merge(
	rs []Record,
) Record {
	sort.Slice(rs, func(a, b int) bool {
		return statePrecedence[rs[a].State] < statePrecedence[rs[b].State]
	})
	r := rs[0]
	if r.State == types.AdmissionPending && len(rs) > 1 {
		r.Previous = rs[1].State
		r.PreviousFingerprint = rs[1].Fingerprint
	}
	r.Records = rs

	return r
}

// read reads one key of the bucket as a record. A key of no known prefix,
// or a key that is not there, is no record. A read that fails, and a value
// that does not decode (errUnreadable), are errors: an outage is not an
// answer that the machine has no record.
func (w *Watcher) read(
	ctx context.Context,
	key string,
) (Record, bool, error) {
	var state types.AdmissionState
	switch {
	case strings.HasPrefix(key, kvPrefix):
		state = types.AdmissionPending
	case strings.HasPrefix(key, AcceptedKVPrefix):
		state = types.AdmissionAdmitted
	case strings.HasPrefix(key, rejectedKVPrefix):
		state = types.AdmissionRejected
	case strings.HasPrefix(key, revokedKVPrefix):
		state = types.AdmissionRevoked
	default:
		return Record{}, false, nil
	}

	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("read the admission record %s: %w", key, err)
	}
	unreadable := fmt.Errorf("%w: %s", errUnreadable, key)

	switch state {
	case types.AdmissionPending:
		var p PendingAgent
		if unmarshalFn(entry.Value(), &p) != nil {
			return Record{}, false, unreadable
		}

		// The fingerprint of the keys the request carries, which are the
		// keys that admitting stores; the request's own fingerprint is what
		// the machine says of itself.
		return Record{
			MachineID:     p.MachineID,
			Hostname:      p.Hostname,
			Fingerprint:   pki.FingerprintOfKeys(p.PublicKey, p.EncryptionKey),
			EncryptionKey: p.EncryptionKey,
			State:         types.AdmissionPending,
			RequestedAt:   p.RequestedAt,
		}, true, nil
	case types.AdmissionAdmitted:
		var a AcceptedAgent
		if unmarshalFn(entry.Value(), &a) != nil {
			return Record{}, false, unreadable
		}

		return Record{
			MachineID:     a.MachineID,
			Hostname:      a.Hostname,
			Fingerprint:   a.Fingerprint,
			EncryptionKey: a.EncryptionKey,
			State:         types.AdmissionAdmitted,
			AdmittedAt:    a.AcceptedAt,
			JoinToken:     a.JoinToken,
			JoinLabels:    a.JoinLabels,
		}, true, nil
	default:
		var r Record
		if unmarshalFn(entry.Value(), &r) != nil {
			return Record{}, false, unreadable
		}
		r.State = state

		return r, true, nil
	}
}

// admit checks the fingerprint against the key of the request, admits the
// machine, and clears an earlier rejection or revocation.
func (w *Watcher) admit(
	ctx context.Context,
	machineID string,
	fingerprint string,
) error {
	r, ok, err := w.read(ctx, kvPrefix+machineID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoPendingAgent, machineID)
	}
	if fingerprint == "" || fingerprint != r.Fingerprint {
		return fmt.Errorf("%w: %s", ErrFingerprintMismatch, machineID)
	}
	if err := w.AcceptAgent(ctx, machineID); err != nil {
		return err
	}
	w.clearDecisions(ctx, machineID, rejectedKVPrefix, revokedKVPrefix)

	return nil
}

// clearDecisions deletes the records of machineID under each prefix, after
// an admit. The machine is admitted, so a delete that fails is not the error
// of the admit. It is logged, because the old record stays in the bucket.
func (w *Watcher) clearDecisions(
	ctx context.Context,
	machineID string,
	prefixes ...string,
) {
	for _, prefix := range prefixes {
		err := w.enrollmentKV.KVDelete(ctx, w.enrollmentBucket, prefix+machineID)
		if err != nil {
			w.logger.Warn(
				"failed to clear an old admission record",
				slog.String("machine_id", machineID),
				slog.String("key", prefix+machineID),
				slog.String("error", err.Error()),
			)
		}
	}
}

// reject rejects the request and keeps a record of the decision.
func (w *Watcher) reject(
	ctx context.Context,
	machineID string,
	reason string,
) error {
	r, ok, err := w.read(ctx, kvPrefix+machineID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoPendingAgent, machineID)
	}
	if err := w.RejectAgent(ctx, machineID, reason); err != nil {
		return err
	}

	return w.keep(ctx, rejectedKVPrefix, Record{
		MachineID:     machineID,
		Hostname:      r.Hostname,
		Fingerprint:   r.Fingerprint,
		EncryptionKey: r.EncryptionKey,
		RequestedAt:   r.RequestedAt,
		DecidedAt:     nowFn(),
		Reason:        reason,
	})
}

// revoke removes the admitted key and keeps a record of the decision.
func (w *Watcher) revoke(
	ctx context.Context,
	machineID string,
) error {
	r, ok, err := w.read(ctx, AcceptedKVPrefix+machineID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoAcceptedAgent, machineID)
	}
	if err := w.RemoveAgentKey(ctx, machineID); err != nil {
		return err
	}

	return w.keep(ctx, revokedKVPrefix, Record{
		MachineID:     machineID,
		Hostname:      r.Hostname,
		Fingerprint:   r.Fingerprint,
		EncryptionKey: r.EncryptionKey,
		AdmittedAt:    r.AdmittedAt,
		DecidedAt:     nowFn(),
	})
}

// keep stores the record of a decision under prefix.
func (w *Watcher) keep(
	ctx context.Context,
	prefix string,
	r Record,
) error {
	data, err := marshalFn(r)
	if err != nil {
		return fmt.Errorf(
			"marshal %s record %s: %w",
			strings.TrimSuffix(prefix, "."),
			r.MachineID,
			err,
		)
	}
	if _, err := w.enrollmentKV.KVPut(
		ctx,
		w.enrollmentBucket,
		prefix+r.MachineID,
		data,
	); err != nil {
		return fmt.Errorf(
			"store %s record %s: %w",
			strings.TrimSuffix(prefix, "."),
			r.MachineID,
			err,
		)
	}

	return nil
}
