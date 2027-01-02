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

package certrotation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Rotation rotates the NATS server's certificate. The controller decides
// and signs the record that NATS and the agents read; NATS makes, offers
// and serves the next certificate, so its key never leaves the NATS
// process.
type Rotation struct {
	cfg Config
	// mu keeps one Start or step at a time in this process.
	mu sync.Mutex
}

// serialKey is the key of the highest serial of the record that a
// controller wrote, in the reconcile bucket.
const serialKey = "certserial.nats"

// New is a Rotation with cfg.
func New(
	cfg Config,
) *Rotation {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	cfg.Logger = cfg.Logger.With(slog.String("subsystem", "controller.certrotation"))

	return &Rotation{cfg: cfg}
}

// read is the record and its revision, or the zero record and 0 when there
// is none, or the zero record and its revision when it does not unmarshal.
func (r *Rotation) read(
	ctx context.Context,
) (pki.CertRecord, uint64, error) {
	entry, err := r.cfg.KV.KVGet(ctx, r.cfg.Bucket, pki.NATSCertStateKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return pki.CertRecord{}, 0, nil
	}
	if err != nil {
		return pki.CertRecord{}, 0, fmt.Errorf("read the certificate record: %w", err)
	}
	// An agent can write the state bucket, so a record that does not
	// unmarshal is not the controller's, as one that its key did not sign:
	// it is the zero record at its revision, which the next Start replaces.
	var rec pki.CertRecord
	if err := json.Unmarshal(entry.Value(), &rec); err != nil {
		r.cfg.Logger.Warn("the certificate record does not read, and the next "+
			"rotation replaces it", slog.String("error", err.Error()))

		return pki.CertRecord{}, entry.Revision(), nil
	}

	return rec, entry.Revision(), nil
}

// write signs rec with the controller's key and writes it in place of the
// record at revision, or as the first record at revision 0.
func (r *Rotation) write(
	ctx context.Context,
	rec pki.CertRecord,
	revision uint64,
) error {
	// The serial goes first. A serial that does not write leaves the record
	// as it was, so no earlier record passes trusted; a record that does
	// not write after it leaves a serial above the record, which the next
	// start writes above.
	if err := r.keepSerial(ctx, rec.Serial); err != nil {
		return err
	}
	if err := rec.SignWith(ctx, r.cfg.Keys); err != nil {
		return fmt.Errorf("sign the certificate record: %w", err)
	}
	// A record of byte slices, a number and strings always marshals.
	data, _ := json.Marshal(rec)
	var err error
	if revision == 0 {
		_, err = r.cfg.KV.KVCreate(ctx, r.cfg.Bucket, pki.NATSCertStateKey, data)
	} else {
		_, err = r.cfg.KV.KVUpdate(ctx, r.cfg.Bucket, pki.NATSCertStateKey, data, revision)
	}
	if err != nil {
		return fmt.Errorf("write the certificate record: %w", err)
	}

	return nil
}

// lastSerial is the highest serial of the record that a controller wrote,
// and the revision of its key, or 0 and 0 when none did.
func (r *Rotation) lastSerial(
	ctx context.Context,
) (uint64, uint64, error) {
	entry, err := r.cfg.KV.KVGet(ctx, r.cfg.Serials, serialKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("read the serial of the certificate record: %w", err)
	}
	// Only a controller writes the key, as a number: one that does not parse
	// takes no record, as a read that fails does.
	serial, err := strconv.ParseUint(string(entry.Value()), 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("the serial of the certificate record does not read: %w", err)
	}

	return serial, entry.Revision(), nil
}

// keepSerial writes serial as the highest serial of the record that a
// controller wrote, when it is higher than the one there.
func (r *Rotation) keepSerial(
	ctx context.Context,
	serial uint64,
) error {
	last, revision, err := r.lastSerial(ctx)
	if err != nil || serial <= last {
		return err
	}
	data := []byte(strconv.FormatUint(serial, 10))
	if revision == 0 {
		_, err = r.cfg.KV.KVCreate(ctx, r.cfg.Serials, serialKey, data)
	} else {
		_, err = r.cfg.KV.KVUpdate(ctx, r.cfg.Serials, serialKey, data, revision)
	}
	if err != nil {
		return fmt.Errorf("write the serial of the certificate record: %w", err)
	}

	return nil
}

// trusted is the record when the controller's key signed it, or its previous
// key, which signed the records before a rotation of the controller's key,
// and its serial is not lower than the highest one that a controller wrote,
// which trusted also returns. An agent can write the state bucket, so a
// record that neither signed is not the controller's, and a lower serial is
// an earlier record written again: it is the zero record, as if there were
// none.
func (r *Rotation) trusted(
	ctx context.Context,
	rec pki.CertRecord,
) (pki.CertRecord, uint64, error) {
	verify := func(data []byte, signature []byte) bool {
		for _, key := range []pki.PublicKey{
			r.cfg.Keys.PublicKey(), r.cfg.Keys.PreviousControllerPublicKey(),
		} {
			if pki.Verified(key, data, signature) {
				return true
			}
		}

		return false
	}
	last, _, err := r.lastSerial(ctx)
	if err != nil {
		return pki.CertRecord{}, 0, err
	}
	if !rec.SignedWith(verify) {
		return pki.CertRecord{}, last, nil
	}
	if rec.Serial < last {
		r.cfg.Logger.Warn("the certificate record is older than the last one that "+
			"a controller wrote, and the next rotation replaces it",
			slog.Uint64("serial", rec.Serial), slog.Uint64("last", last))

		return pki.CertRecord{}, last, nil
	}

	return rec, last, nil
}

// Start asks for a rotation: it reads the certificate that NATS serves with
// a handshake, and writes the record of the request, with that certificate
// as current. NATS makes the next certificate and offers it. A rotation in
// progress is not asked for again: Start shows it.
func (r *Rotation) Start(
	ctx context.Context,
) (Status, error) {
	if !r.cfg.Source.SelfSigned {
		return Status{}, ErrOperatorCert
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, revision, err := r.read(ctx)
	if err != nil {
		return Status{}, err
	}
	rec, last, err := r.trusted(ctx, rec)
	if err != nil {
		return Status{}, err
	}
	if !rec.Requested() && !rec.Rotating() {
		current, err := r.cfg.Served(ctx)
		if err != nil {
			return Status{}, err
		}
		rec = pki.CertRecord{
			Serial:      max(rec.Serial, last) + 1,
			Name:        r.cfg.Source.Name,
			Current:     current,
			RequestedAt: r.cfg.Now().UTC().Format(time.RFC3339Nano),
		}
		if err := r.write(ctx, rec, revision); err != nil {
			return Status{}, err
		}
		r.cfg.Logger.Info("asked NATS for the next certificate",
			slog.String("current", pki.CertFingerprint(current)))
	}

	return r.status(ctx, rec)
}

// Status is the rotation now.
func (r *Rotation) Status(
	ctx context.Context,
) (Status, error) {
	rec, _, err := r.read(ctx)
	if err != nil {
		return Status{}, err
	}
	rec, _, err = r.trusted(ctx, rec)
	if err != nil {
		return Status{}, err
	}
	if len(rec.Current) == 0 {
		current, err := r.cfg.Served(ctx)
		if err != nil {
			return Status{}, err
		}
		rec.Current = current
	}

	return r.status(ctx, rec)
}

// status is rec as the API shows it, with the agents that a switch waits for.
func (r *Rotation) status(
	ctx context.Context,
	rec pki.CertRecord,
) (Status, error) {
	s := Status{Current: pki.CertFingerprint(rec.Current), Refused: rec.Refused}
	var err error
	if s.RequestedAt, err = recordTime("request", rec.RequestedAt); err != nil {
		return Status{}, err
	}
	if !rec.Rotating() {
		return s, nil
	}
	s.Next = pki.CertFingerprint(rec.Next)
	if s.StartedAt, err = recordTime("start", rec.StartedAt); err != nil {
		return Status{}, err
	}
	s.SwitchBy = s.StartedAt.Add(r.cfg.Grace)
	agents, err := r.waitingFor(ctx, s.Next)
	if err != nil {
		return Status{}, err
	}
	s.Agents = agents

	return s, nil
}

// recordTime is the time of what of a record, as Start and Step format it.
// An empty time is the zero time.
func recordTime(
	what string,
	value string,
) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf(
			"the time of the %s of the certificate record: %w",
			what,
			err,
		)
	}

	return t, nil
}

// waitingFor are the admitted agents that reported within the grace
// period, and whether each trusts next. An admitted machine that has not
// reported for longer does not hold the switch.
func (r *Rotation) waitingFor(
	ctx context.Context,
	next string,
) ([]Agent, error) {
	if r.cfg.Admitted == nil || r.cfg.Seen == nil {
		return nil, nil
	}
	records, err := r.cfg.Admitted.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the admitted agents: %w", err)
	}
	infos, err := r.cfg.Seen.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the agents: %w", err)
	}
	last, err := r.cfg.Seen.AgentsLastSeen(ctx)
	if err != nil {
		return nil, fmt.Errorf("read when the agents last reported: %w", err)
	}
	has := make(map[string]bool, len(infos))
	online := make(map[string]bool, len(infos))
	for _, a := range infos {
		online[a.MachineID] = true
		has[a.MachineID] = a.NATSCertNext == next
	}
	now := r.cfg.Now()
	agents := []Agent{}
	for _, rec := range records {
		if rec.State != types.AdmissionAdmitted {
			continue
		}
		seen := last[rec.MachineID]
		if !online[rec.MachineID] && (seen.IsZero() || now.Sub(seen) > r.cfg.Grace) {
			continue
		}
		agents = append(agents, Agent{
			MachineID: rec.MachineID, Hostname: rec.Hostname, HasNext: has[rec.MachineID],
		})
	}

	return agents, nil
}

// Step takes the rotation one step, and reports whether NATS switched:
//
//   - a request: it takes the offer of NATS, and writes the next
//     certificate, or the reason that NATS refused;
//   - a rotation in progress: it writes the switch when each agent that
//     the switch waits for trusts the next certificate, or the grace period
//     ended;
//   - a switch: it writes the record of the switch when NATS serves the
//     next certificate.
//
// Each step finds its work done when it runs two times.
func (r *Rotation) Step(
	ctx context.Context,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, revision, err := r.read(ctx)
	if err != nil {
		return false, err
	}
	rec, _, err = r.trusted(ctx, rec)
	switch {
	case err != nil:
		return false, err
	case rec.Requested():
		return false, r.accept(ctx, rec, revision)
	case rec.Switch != "":
		return r.done(ctx, rec, revision)
	case rec.Rotating():
		return false, r.decide(ctx, rec, revision)
	}

	return false, nil
}

// accept takes the offer of NATS for the request rec, only when the key of
// current signed it, NATS serves current, and its serial is the serial of
// the request. Only the NATS process has the key of current: an offer that
// it did not sign would make the controller sign a certificate of someone
// else, which each agent would trust.
func (r *Rotation) accept(
	ctx context.Context,
	rec pki.CertRecord,
	revision uint64,
) error {
	entry, err := r.cfg.KV.KVGet(ctx, r.cfg.Bucket, pki.NATSCertOfferKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the offer: %w", err)
	}
	var o pki.CertOffer
	if json.Unmarshal(entry.Value(), &o) != nil || o.Serial != rec.Serial {
		return nil
	}
	if !o.SignedBy(rec.Current) {
		r.cfg.Logger.Warn("the offer of the next certificate is not signed by the key of "+
			"the certificate that NATS serves: the controller does not take it",
			slog.Uint64("serial", o.Serial))

		return nil
	}
	served, err := r.cfg.Served(ctx)
	if err != nil {
		return err
	}
	if pki.CertFingerprint(served) != pki.CertFingerprint(rec.Current) {
		r.cfg.Logger.Warn("NATS does not serve the certificate of the request: the "+
			"controller does not take the offer",
			slog.String("served", pki.CertFingerprint(served)))

		return nil
	}
	next := pki.CertRecord{Serial: rec.Serial + 1, Name: rec.Name, Current: rec.Current}
	phase := "start"
	if o.Refused != "" {
		next.Refused, phase = o.Refused, "refused"
		r.cfg.Logger.Warn("NATS refused the rotation", slog.String("reason", o.Refused))
	} else {
		next.Next = o.Next
		next.StartedAt = r.cfg.Now().UTC().Format(time.RFC3339Nano)
	}
	if err := r.write(ctx, next, revision); err != nil {
		return err
	}
	r.record(ctx, phase, next)

	return nil
}

// decide writes the switch of the rotation rec when each agent that the
// switch waits for trusts the next certificate, or the grace period ended.
func (r *Rotation) decide(
	ctx context.Context,
	rec pki.CertRecord,
	revision uint64,
) error {
	reason := pki.SwitchGrace
	start, err := recordTime("start", rec.StartedAt)
	if err != nil {
		return err
	}
	if r.cfg.Now().Before(start.Add(r.cfg.Grace)) {
		agents, err := r.waitingFor(ctx, pki.CertFingerprint(rec.Next))
		if err != nil {
			return err
		}
		for _, a := range agents {
			if !a.HasNext {
				return nil
			}
		}
		reason = pki.SwitchTrusted
	}
	rec.Serial++
	rec.Switch = reason
	if err := r.write(ctx, rec, revision); err != nil {
		return err
	}
	r.record(ctx, "switch", rec)

	return nil
}

// done writes the record of the switch rec when NATS serves the next
// certificate: the next certificate alone.
func (r *Rotation) done(
	ctx context.Context,
	rec pki.CertRecord,
	revision uint64,
) (bool, error) {
	served, err := r.cfg.Served(ctx)
	if err != nil {
		return false, err
	}
	next := pki.CertFingerprint(rec.Next)
	if pki.CertFingerprint(served) != next {
		return false, nil
	}
	done := pki.CertRecord{Serial: rec.Serial + 1, Name: rec.Name, Current: rec.Next}
	if err := r.write(ctx, done, revision); err != nil {
		return false, err
	}
	r.cfg.Logger.Info("NATS serves its next certificate", slog.String("fingerprint", next))
	r.record(ctx, "done", done)

	return true, nil
}

// record writes the audit entry cert.rotate of the record rec that a step
// wrote in phase, with its serial and the fingerprints of its certificates,
// never a certificate. An entry that does not write is logged: the step is
// done.
func (r *Rotation) record(
	ctx context.Context,
	phase string,
	rec pki.CertRecord,
) {
	if r.cfg.Audit == nil {
		return
	}
	summary := "phase=" + phase + " serial=" + strconv.FormatUint(rec.Serial, 10) +
		" current=" + pki.CertFingerprint(rec.Current)
	if len(rec.Next) > 0 {
		summary += " next=" + pki.CertFingerprint(rec.Next)
	}
	if rec.Switch != "" {
		summary += " switch=" + rec.Switch
	}
	if rec.Refused != "" {
		summary += " refused=" + rec.Refused
	}
	entry := audit.Change(ctx, audit.ActorSystem, "controller", "cert.rotate", rec.Name,
		http.StatusOK, summary)
	if err := r.cfg.Audit.Write(context.WithoutCancel(ctx), entry); err != nil {
		r.cfg.Logger.Warn("failed to write an audit entry",
			slog.String("action", "cert.rotate"), slog.String("error", err.Error()))
	}
}
