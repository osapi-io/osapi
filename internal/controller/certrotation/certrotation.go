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
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/safefile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// newSelfSigned makes the PEMs of the next certificate. Tests swap it.
var newSelfSigned = config.NewSelfSigned

// makeCert makes the next certificate, with the key in the mode that NATS
// reads through its group. The NATS user can write the directory of the
// certificate, so it writes each file through no link. Tests swap it.
var makeCert = func(ctx context.Context, certFile string, keyFile string) error {
	cert, key, err := newSelfSigned()
	if err != nil {
		return err
	}
	dir := filepath.Dir(certFile)
	if err := safefile.WriteFile(ctx, dir, filepath.Base(keyFile), key,
		config.NATSKeyMode); err != nil {
		return err
	}

	return safefile.WriteFile(ctx, dir, filepath.Base(certFile), cert, 0o644)
}

// Rotation rotates the NATS server's certificate.
type Rotation struct {
	cfg Config
	// mu keeps one Start or switch at a time in this process.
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

// NextFiles are the files of the next certificate of src, beside its own:
// nats.next.crt and nats.next.key for nats.crt.
func NextFiles(
	src pki.CertSource,
) (string, string) {
	return strings.TrimSuffix(src.CertFile, ".crt") + ".next.crt",
		strings.TrimSuffix(src.KeyFile, ".key") + ".next.key"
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
	rec.Sign(r.cfg.Keys.PrivateKey())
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
		for _, key := range []ed25519.PublicKey{
			r.cfg.Keys.PublicKey(), r.cfg.Keys.PreviousControllerPublicKey(),
		} {
			if len(key) == ed25519.PublicKeySize && ed25519.Verify(key, data, signature) {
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

// readTLS is the content of file in the directory of the NATS certificate.
// The NATS user can write that directory, so a link in the place of a file
// must not make the controller read a file of its own: it reads only a
// regular file, through no link, of a limited size.
func readTLS(
	ctx context.Context,
	file string,
) ([]byte, error) {
	return safefile.ReadFile(ctx, filepath.Dir(file), filepath.Base(file))
}

// current is the PEM certificate that the server serves now.
func (r *Rotation) current(
	ctx context.Context,
) ([]byte, error) {
	data, err := readTLS(ctx, r.cfg.Source.CertFile)
	if err != nil {
		return nil, fmt.Errorf(
			"read %s: rotate it on the host of the NATS server: %w",
			r.cfg.Source.CertFile,
			err,
		)
	}

	return data, nil
}

// Start starts a rotation: it makes the next certificate beside the current
// one, and writes the record that gives both to the agents. A rotation in
// progress is not started again: Start shows it.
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
	if !rec.Rotating() {
		current, err := r.current(ctx)
		if err != nil {
			return Status{}, err
		}
		certFile, keyFile := NextFiles(r.cfg.Source)
		if err := makeCert(ctx, certFile, keyFile); err != nil {
			return Status{}, fmt.Errorf("make the next certificate: %w", err)
		}
		next, err := readTLS(ctx, certFile)
		if err != nil {
			return Status{}, fmt.Errorf("read the next certificate: %w", err)
		}
		rec = pki.CertRecord{
			Serial:    max(rec.Serial, last) + 1,
			Name:      r.cfg.Source.Name,
			Current:   current,
			Next:      next,
			StartedAt: r.cfg.Now().UTC().Format(time.RFC3339Nano),
		}
		if err := r.write(ctx, rec, revision); err != nil {
			return Status{}, err
		}
		r.cfg.Logger.Info("started the rotation of the NATS server's certificate",
			slog.String("next", pki.CertFingerprint(next)))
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
		current, err := r.current(ctx)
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
	s := Status{Current: pki.CertFingerprint(rec.Current)}
	if !rec.Rotating() {
		return s, nil
	}
	s.Next = pki.CertFingerprint(rec.Next)
	// The record holds a time that write formatted.
	s.StartedAt, _ = time.Parse(time.RFC3339Nano, rec.StartedAt)
	s.SwitchBy = s.StartedAt.Add(r.cfg.Grace)
	agents, err := r.waitingFor(ctx, s.Next)
	if err != nil {
		return Status{}, err
	}
	s.Agents = agents

	return s, nil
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

// Step switches to the next certificate when each agent that the switch
// waits for trusts it, or the grace period ended. It reports whether it
// switched.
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
	if err != nil {
		return false, err
	}
	if !rec.Rotating() {
		return false, nil
	}
	next := pki.CertFingerprint(rec.Next)
	start, _ := time.Parse(time.RFC3339Nano, rec.StartedAt)
	if r.cfg.Now().Before(start.Add(r.cfg.Grace)) {
		agents, err := r.waitingFor(ctx, next)
		if err != nil {
			return false, err
		}
		for _, a := range agents {
			if !a.HasNext {
				return false, nil
			}
		}
	}
	if err := r.promote(ctx, next); err != nil {
		return false, err
	}
	done := pki.CertRecord{Serial: rec.Serial + 1, Name: rec.Name, Current: rec.Next}
	if err := r.write(ctx, done, revision); err != nil {
		return false, err
	}
	r.cfg.Logger.Info("switched the NATS server to its next certificate",
		slog.String("fingerprint", next))
	r.record(ctx, "previous="+pki.CertFingerprint(rec.Current)+" current="+next)

	return true, nil
}

// record writes the audit entry of a switch, with the fingerprints of the
// certificates in summary and never a key. An entry that does not write is
// logged: the switch is done.
func (r *Rotation) record(
	ctx context.Context,
	summary string,
) {
	if r.cfg.Audit == nil {
		return
	}
	entry := audit.Change(ctx, audit.ActorSystem, "controller", "cert.rotate", "nats",
		http.StatusOK, summary)
	if err := r.cfg.Audit.Write(context.WithoutCancel(ctx), entry); err != nil {
		r.cfg.Logger.Warn("failed to write an audit entry",
			slog.String("action", "cert.rotate"), slog.String("error", err.Error()))
	}
}

// promote renames the next files into place: the key first, so that a
// handshake between the two renames finds a pair that does not load, and
// the server keeps the last one. A switch that stopped after its renames
// finds the next certificate in place, and only writes its record. A
// switch that stopped between them finds the next key in place, and
// renames only the certificate.
func (r *Rotation) promote(
	ctx context.Context,
	next string,
) error {
	certFile, keyFile := NextFiles(r.cfg.Source)
	data, err := readTLS(ctx, certFile)
	if errors.Is(err, os.ErrNotExist) {
		current, cerr := r.current(ctx)
		if cerr == nil && pki.CertFingerprint(current) == next {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("read the next certificate: %w", err)
	}
	if pki.CertFingerprint(data) != next {
		return fmt.Errorf(
			"the next certificate on the host is not the one of the record: %s, "+
				"and the record has %s", pki.CertFingerprint(data), next)
	}
	dir := filepath.Dir(r.cfg.Source.CertFile)
	if err := safefile.Rename(ctx, dir, filepath.Base(keyFile),
		filepath.Base(r.cfg.Source.KeyFile)); err != nil {
		if !errors.Is(err, os.ErrNotExist) || !pairs(ctx, data, r.cfg.Source.KeyFile) {
			return fmt.Errorf("switch to the next certificate: %w", err)
		}
	}
	if err := safefile.Rename(ctx, dir, filepath.Base(certFile),
		filepath.Base(r.cfg.Source.CertFile)); err != nil {
		return fmt.Errorf("switch to the next certificate: %w", err)
	}

	return nil
}

// pairs is whether the PEM certificate cert and the key in keyFile are a
// pair.
func pairs(
	ctx context.Context,
	cert []byte,
	keyFile string,
) bool {
	key, err := readTLS(ctx, keyFile)
	if err != nil {
		return false
	}
	_, err = tls.X509KeyPair(cert, key)

	return err == nil
}
