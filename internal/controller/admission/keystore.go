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
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"

	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
)

// The three causes of a failed lookup stay distinct so an operator can tell
// "this agent has not re-enrolled yet" from "something is forging messages"
// from "the store could not be read". Collapsing them hides the difference
// at exactly the moment it matters.
var (
	// ErrAgentKeyNotFound means no key is stored for the machine ID. During
	// a rollout this is expected: no agent accepted before the store
	// existed has one.
	ErrAgentKeyNotFound = errors.New("no stored key for agent")

	// ErrNoPendingAgent means no enrollment request is waiting under the name
	// the caller gave. The API answers 404: there is nothing there to accept or
	// reject.
	ErrNoPendingAgent = errors.New("no pending agent")

	// ErrNoAcceptedAgent means no accepted agent has the hostname, or the
	// hostname and machine ID, the caller gave. The API answers 404.
	ErrNoAcceptedAgent = errors.New("no accepted agent")

	// ErrAgentKeyStoreUnavailable means the record could not be read or
	// decoded. It never resembles "no stored key", and is never treated as
	// verified.
	ErrAgentKeyStoreUnavailable = errors.New("agent key store unavailable")

	// ErrMachineRevoked is a rotation, a rename or a renewal of a machine that
	// has a revoked record. An admission clears that record.
	ErrMachineRevoked = errors.New("the machine is revoked")

	// errNATSUserKey is a JWT for a NATS user key that the admitted record of
	// the machine does not have. A removal revokes the user of the record only.
	errNATSUserKey = errors.New(
		"the NATS user key is not the one that the machine joined with; join again",
	)

	// ErrAgentKeySignatureMismatch means a key that is not this agent's
	// signed the message.
	ErrAgentKeySignatureMismatch = errors.New("agent signature mismatch")
)

// acceptedKey builds the KV key holding an accepted agent's record.
func acceptedKey(
	machineID string,
) string {
	return AcceptedKVPrefix + machineID
}

// recordAgentKey stores an accepted agent's public keys, keyed by machine ID,
// so it outlives the pending record deleted on acceptance. The fingerprint is
// recomputed from the key rather than copied from the request, because the
// request's fingerprint is self-reported.
//
// It clears the machine's revoked record before each write (clearRevoked), and
// admits nothing when it cannot: an admitted machine that keeps one cannot
// rotate, rename or renew.
//
// A name that a different admitted machine has is a job.HostnameHeldError,
// and nothing is stored. The machine holds its hostname and its machine ID
// (claimName), and a different hostname of its earlier record is free.
//
// Called only from the acceptance path.
func (w *Watcher) recordAgentKey(
	ctx context.Context,
	pending PendingAgent,
	joinToken string,
	replace bool,
) error {
	// A target can name the machine by its hostname and by its machine ID, so
	// neither may be a name of a different machine.
	if err := w.refuseHeldName(
		ctx, pending.MachineID, pending.Hostname, pending.MachineID,
	); err != nil {
		return err
	}

	record := AcceptedAgent{
		JoinToken:     joinToken,
		JoinLabels:    pending.JoinLabels,
		NATSUserKey:   pending.NATSUserKey,
		MachineID:     pending.MachineID,
		Hostname:      pending.Hostname,
		PublicKey:     pending.PublicKey,
		EncryptionKey: pending.EncryptionKey,
		Fingerprint:   pki.FingerprintOfKeys(pending.PublicKey, pending.EncryptionKey),
		AcceptedAt:    nowFn(),
	}

	var claimed []string
	err := w.changeAgentKey(ctx, pending.MachineID, func(
		previous *AcceptedAgent,
	) (*AcceptedAgent, error) {
		// Another controller can admit the machine after this one looked for it.
		// An operator who admits a request replaces the key; a join and
		// auto_admit never do.
		if previous != nil && !replace && previous.Fingerprint != record.Fingerprint {
			return nil, fmt.Errorf("%w: %s", ErrMachineAdmitted, pending.MachineID)
		}
		if err := w.clearRevoked(ctx, pending.MachineID, previous != nil); err != nil {
			return nil, err
		}
		// The claims come after clearRevoked, because a removal that it ends
		// frees the names of the machine.
		for _, name := range []string{pending.Hostname, pending.MachineID} {
			if err := w.claimName(ctx, pending.MachineID, name, &claimed); err != nil {
				return nil, err
			}
		}
		if previous != nil {
			if err := w.freeName(
				ctx, pending.MachineID, previous.Hostname, pending.Hostname, pending.MachineID,
			); err != nil {
				return nil, err
			}
		}
		next := record
		if previous != nil {
			next.NATSUserKey = previous.NATSUserKey
			next.ReplacedNATSUserKeys = previous.ReplacedNATSUserKeys
			next.takeNATSUser(record.NATSUserKey)
		}

		// A re-acceptance with a different key is a rotation. The outgoing key
		// stays acceptable for the configured grace period, so a message signed
		// moments before the rotation is not rejected for arriving late. The
		// expiry is stored as an instant rather than a duration: a restart
		// cannot then silently extend the window. With no grace period, the
		// replacement takes effect at once.
		if previous != nil && w.rotationGrace > 0 &&
			!bytes.Equal(previous.PublicKey, record.PublicKey) {
			next.SupersededKey = previous.PublicKey
			next.SupersededUntil = nowFn().Add(w.rotationGrace)
		}

		return &next, nil
	})
	if err != nil {
		w.releaseNames(context.WithoutCancel(ctx), pending.MachineID, claimed)
	}

	return err
}

// clearRevoked clears the revoked record of a machine that an admission is about
// to write the record of. With admitted, the machine still has its earlier
// record, so a revoked record is of a removal that runs now or failed.
// clearRevoked ends that removal first: without the revoked record, a renewal
// could get a JWT after the revocation of its NATS user. The admission read
// the record that is now gone, so its write conflicts and its next try admits.
func (w *Watcher) clearRevoked(
	ctx context.Context,
	machineID string,
	admitted bool,
) error {
	if admitted {
		err := w.refuseRevoked(ctx, machineID)
		if errors.Is(err, ErrMachineRevoked) {
			return w.RemoveAgentKey(ctx, machineID)
		}

		return err
	}
	err := w.enrollmentKV.KVDelete(ctx, w.enrollmentBucket, revokedKVPrefix+machineID)
	if err != nil {
		return fmt.Errorf("clear the revoked record of %s: %w", machineID, err)
	}

	return nil
}

// agentKeyTries is how many times tryAgentKey reads a record that other
// writes change at the same time.
const agentKeyTries = 5

// tryAgentKey gives try a machine's stored record and its entry, which are nil
// when the machine has none. It reads the bucket, not the cache, and try writes
// or deletes at the revision of entry, so it changes only the record that it
// read. When the record changed in between, it reads it again and calls try
// again.
func (w *Watcher) tryAgentKey(
	ctx context.Context,
	machineID string,
	try func(stored *AcceptedAgent, entry jetstream.KeyValueEntry) error,
) error {
	for range agentKeyTries {
		stored, entry, err := w.readAgentKey(ctx, machineID)
		if err != nil && !errors.Is(err, ErrAgentKeyNotFound) {
			return err
		}
		if err := try(stored, entry); !kvconflict.Is(err) {
			return err
		}
	}

	return fmt.Errorf(
		"store accepted agent %s: it changed %d times during the write",
		machineID,
		agentKeyTries,
	)
}

// changeAgentKey stores the record that change makes of a machine's stored
// one, which is nil when the machine has none. It writes at the revision that
// it read (tryAgentKey), so it never puts back a record that another
// controller removed or replaced. A nil record of change is nothing to write.
func (w *Watcher) changeAgentKey(
	ctx context.Context,
	machineID string,
	change func(stored *AcceptedAgent) (*AcceptedAgent, error),
) error {
	return w.tryAgentKey(ctx, machineID, func(
		stored *AcceptedAgent,
		entry jetstream.KeyValueEntry,
	) error {
		record, err := change(stored)
		if err != nil || record == nil {
			return err
		}
		data, err := marshalFn(record)
		if err != nil {
			return fmt.Errorf("marshal accepted agent %s: %w", machineID, err)
		}
		key := acceptedKey(machineID)
		if stored == nil {
			_, err = w.enrollmentKV.KVCreate(ctx, w.enrollmentBucket, key, data)
		} else {
			_, err = w.enrollmentKV.KVUpdate(ctx, w.enrollmentBucket, key, data, entry.Revision())
		}
		if err != nil {
			return fmt.Errorf("store accepted agent %s: %w", machineID, err)
		}
		w.ForgetAgentKey(machineID)

		return nil
	})
}

// LookupAgentKey returns the stored record for a machine ID. A missing
// record and an unreadable store are different answers: the first is
// ErrAgentKeyNotFound, the second ErrAgentKeyStoreUnavailable.
func (w *Watcher) LookupAgentKey(
	ctx context.Context,
	machineID string,
) (*AcceptedAgent, error) {
	if record, ok := w.cachedAgentKey(machineID); ok {
		return record, nil
	}
	gen := w.keyCacheGeneration()

	record, _, err := w.readAgentKey(ctx, machineID)
	if err != nil {
		return nil, err
	}

	w.cacheAgentKey(machineID, record, gen)

	return record, nil
}

// readAgentKey reads the record of a machine ID from the enrollment bucket,
// with its revision. Its errors are those of LookupAgentKey.
func (w *Watcher) readAgentKey(
	ctx context.Context,
	machineID string,
) (*AcceptedAgent, jetstream.KeyValueEntry, error) {
	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, acceptedKey(machineID))
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, nil, fmt.Errorf("%w: %s", ErrAgentKeyNotFound, machineID)
		}

		return nil, nil, errors.Join(
			ErrAgentKeyStoreUnavailable,
			fmt.Errorf("get accepted agent %s: %w", machineID, err),
		)
	}

	var record AcceptedAgent
	if err := unmarshalFn(entry.Value(), &record); err != nil {
		return nil, nil, errors.Join(
			ErrAgentKeyStoreUnavailable,
			errUnreadable,
			fmt.Errorf("unmarshal accepted agent %s: %w", machineID, err),
		)
	}

	return &record, entry, nil
}

// refuseRevoked is ErrMachineRevoked when machineID has a revoked record. It
// reads the bucket, because the cache can still have the admitted record of a
// machine that another controller revoked.
func (w *Watcher) refuseRevoked(
	ctx context.Context,
	machineID string,
) error {
	_, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, revokedKVPrefix+machineID)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the revoked record of %s: %w", machineID, err)
	}

	return fmt.Errorf("%w: %s", ErrMachineRevoked, machineID)
}

// readAdmitted reads the record of an admitted machine from the enrollment
// bucket. A machine with a revoked record is ErrMachineRevoked. The revoked
// record is read first: a delete removes it after the admitted record, so one
// of the two reads refuses a machine that is removed at the same time.
func (w *Watcher) readAdmitted(
	ctx context.Context,
	machineID string,
) (*AcceptedAgent, error) {
	if err := w.refuseRevoked(ctx, machineID); err != nil {
		return nil, err
	}
	record, _, err := w.readAgentKey(ctx, machineID)

	return record, err
}

// refuseNATSUser is an error when machineID is not admitted with the NATS user
// key. A caller asks after it minted a JWT for key and before it gives it: a
// removal that comes after this read revokes that JWT too.
func (w *Watcher) refuseNATSUser(
	ctx context.Context,
	machineID string,
	key string,
) error {
	record, err := w.readAdmitted(ctx, machineID)
	if err != nil {
		return err
	}
	if record.NATSUserKey != key {
		return errNATSUserKey
	}

	return nil
}

// RenameAgentKey records hostname as the name that an accepted machine
// answers as: after a hostname update through osapi, or a signed
// registration with a new name. The machine ID and the key stay the anchor.
// A name that a different admitted machine has, online or not, is refused.
func (w *Watcher) RenameAgentKey(
	ctx context.Context,
	machineID string,
	hostname string,
) error {
	var claimed []string
	err := w.changeAgentKey(ctx, machineID, func(
		stored *AcceptedAgent,
	) (*AcceptedAgent, error) {
		if stored == nil {
			return nil, fmt.Errorf("%w: %s", ErrAgentKeyNotFound, machineID)
		}
		if err := w.refuseRevoked(ctx, machineID); err != nil {
			return nil, err
		}
		// A different admitted machine keeps its name, also when it is
		// offline. Jobs and sealed secrets go to a hostname, so an agent that
		// takes the name of a different machine takes its work.
		if err := w.refuseHeldName(ctx, machineID, hostname); err != nil {
			return nil, err
		}
		if err := w.claimName(ctx, machineID, hostname, &claimed); err != nil {
			return nil, err
		}
		if err := w.freeName(ctx, machineID, stored.Hostname, hostname, machineID); err != nil {
			return nil, err
		}
		stored.Hostname = hostname

		return stored, nil
	})
	if err != nil {
		w.releaseNames(context.WithoutCancel(ctx), machineID, claimed)
	}

	return err
}

// nameKey builds the KV key of the record of a name that a machine holds. The
// name is in base64, because a hostname can have a character that a KV key
// cannot.
func nameKey(
	name string,
) string {
	return NameKVPrefix + base64.RawURLEncoding.EncodeToString([]byte(name))
}

// nameOf is the name of the record key of a name (nameKey), or key when it is
// not the key of a name.
func nameOf(
	key string,
) string {
	name, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, NameKVPrefix))
	if err != nil {
		return key
	}

	return string(name)
}

// claimName makes machineID the holder of name. The record of the name is made
// with a create, so of two controllers that give one free name at the same
// time, one makes it and the other gets a job.HostnameHeldError. The record of
// a name that machineID holds already is written again at its revision, and an
// empty name is no name. A name that claimName makes is added to claimed, which
// a change that fails frees (releaseNames).
func (w *Watcher) claimName(
	ctx context.Context,
	machineID string,
	name string,
	claimed *[]string,
) error {
	if name == "" {
		return nil
	}
	_, err := w.enrollmentKV.KVCreate(ctx, w.enrollmentBucket, nameKey(name), []byte(machineID))
	if err == nil {
		*claimed = append(*claimed, name)

		return nil
	}
	if !kvconflict.Is(err) {
		return fmt.Errorf("claim the name %s: %w", name, err)
	}
	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, nameKey(name))
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound):
		// It was freed after the create: a conflict, so the change reads the
		// record and tries again (tryAgentKey).
		return fmt.Errorf("claim the name %s: %w", name, jetstream.ErrKeyRevisionMismatch)
	case err != nil:
		return fmt.Errorf("read the name %s: %w", name, err)
	case string(entry.Value()) != machineID:
		return &job.HostnameHeldError{Hostname: name, MachineID: string(entry.Value())}
	}
	// The write gives the record a new revision and a new age, so a free of a
	// record that no admitted machine has (FreeStaleName) does not take it
	// from this claim.
	_, err = w.enrollmentKV.KVUpdate(
		ctx, w.enrollmentBucket, nameKey(name), entry.Value(), entry.Revision(),
	)
	if err != nil {
		return fmt.Errorf("claim the name %s: %w", name, err)
	}

	return nil
}

// freeName deletes the record of name when machineID holds it, at the
// revision that it read, so it never frees a name that a different machine
// took. A name in keep stays with the machine. A record that changed after the
// read is not of this change to free.
func (w *Watcher) freeName(
	ctx context.Context,
	machineID string,
	name string,
	keep ...string,
) error {
	if name == "" || slices.Contains(keep, name) {
		return nil
	}
	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, nameKey(name))
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("read the name %s: %w", name, err)
	case string(entry.Value()) != machineID:
		return nil
	}
	err = w.enrollmentKV.KVDeleteRevision(ctx, w.enrollmentBucket, nameKey(name), entry.Revision())
	if err != nil && !kvconflict.Is(err) {
		return fmt.Errorf("free the name %s: %w", name, err)
	}

	return nil
}

// releaseNames frees the names that a change claimed and then did not write.
// A name that the stored record of machineID has stays, because a change of a
// different controller can have written it. A caller gives it a context that
// does not end with the change, because a change can fail at the end of its
// context. A claim that it does not free, such as of a controller that stops
// between a claim and the write, is freed by the stale-machine reconciler
// (FreeStaleName).
func (w *Watcher) releaseNames(
	ctx context.Context,
	machineID string,
	claimed []string,
) {
	if len(claimed) == 0 {
		return
	}
	stored, _, err := w.readAgentKey(ctx, machineID)
	if err != nil && !errors.Is(err, ErrAgentKeyNotFound) {
		w.logger.Warn("names left claimed after a change that failed",
			slog.String("machine_id", machineID), slog.String("error", err.Error()))

		return
	}
	var keep []string
	if stored != nil {
		keep = append(keep, stored.Hostname, machineID)
	}
	for _, name := range claimed {
		if err := w.freeName(ctx, machineID, name, keep...); err != nil {
			w.logger.Warn("name left claimed after a change that failed",
				slog.String("machine_id", machineID), slog.String("name", name),
				slog.String("error", err.Error()))
		}
	}
}

// refuseHeldName is a job.HostnameHeldError when one of names is the hostname
// or the machine ID of an admitted machine other than machineID. A store that
// cannot be read is an error, so that no machine takes a name that was not
// checked. One record that does not decode is reported and left out, because it
// would else fail each join and each rename.
//
// The record of a name (claimName) decides between changes at the same time.
// This check also finds a name of an admitted record that has no record of the
// name, such as the old hostname of a rename that failed at its write.
func (w *Watcher) refuseHeldName(
	ctx context.Context,
	machineID string,
	names ...string,
) error {
	keys, err := w.enrollmentKV.KVKeys(ctx, w.enrollmentBucket)
	if err != nil {
		return fmt.Errorf("list admitted machines: %w", err)
	}
	for _, key := range keys {
		other, ok := strings.CutPrefix(key, AcceptedKVPrefix)
		if !ok || other == machineID {
			continue
		}
		if slices.Contains(names, other) {
			return &job.HostnameHeldError{Hostname: other, MachineID: other}
		}
		r, err := w.LookupAgentKey(ctx, other)
		switch {
		case errors.Is(err, ErrAgentKeyNotFound):
			// It was removed after the list was read, so it has no name.
			continue
		case errors.Is(err, errUnreadable):
			w.logger.Warn("admitted machine left out of the check of a hostname",
				slog.String("machine_id", other), slog.String("error", err.Error()))

			continue
		case err != nil:
			return fmt.Errorf("read admitted machine %s: %w", other, err)
		}
		if slices.Contains(names, r.Hostname) {
			return &job.HostnameHeldError{Hostname: r.Hostname, MachineID: other}
		}
	}

	return nil
}

// RemoveAgentKey deletes an agent's stored record. After it returns, nothing
// signed by the removed key verifies. It writes the machine's revoked record
// first, so a renewal during the removal is refused, and no new JWT is later
// than the revocation of the NATS user. With a revoker, that user is cut from
// the NATS server next: a revocation that is not recorded leaves both records,
// so the machine stays refused and the removal can run again. A join that
// changes the record during the removal starts it again, so the user of that
// join is revoked too. A machine that is not admitted has nothing to remove.
func (w *Watcher) RemoveAgentKey(
	ctx context.Context,
	machineID string,
) error {
	err := w.tryAgentKey(ctx, machineID, func(
		stored *AcceptedAgent,
		entry jetstream.KeyValueEntry,
	) error {
		if stored == nil {
			return nil
		}
		if err := w.keep(ctx, revokedKVPrefix, Record{
			MachineID:     machineID,
			Hostname:      stored.Hostname,
			Fingerprint:   stored.Fingerprint,
			EncryptionKey: stored.EncryptionKey,
			AdmittedAt:    stored.AcceptedAt,
			DecidedAt:     nowFn(),
		}); err != nil {
			return err
		}
		if err := w.revokeNATSUsers(ctx, stored,
			append(stored.ReplacedNATSUserKeys, stored.NATSUserKey)...); err != nil {
			return err
		}
		// The names are free before the record goes, so a removal that fails
		// after this keeps the record, and runs again. Until the delete, the
		// check of each name (refuseHeldName) still finds the record.
		for _, name := range []string{stored.Hostname, machineID} {
			if err := w.freeName(ctx, machineID, name); err != nil {
				return err
			}
		}
		if err := w.enrollmentKV.KVDeleteRevision(
			ctx,
			w.enrollmentBucket,
			acceptedKey(machineID),
			entry.Revision(),
		); err != nil {
			return fmt.Errorf("remove accepted agent %s: %w", machineID, err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	w.ForgetAgentKey(machineID)

	return nil
}

// takeNATSUser makes key the NATS user of a, and reports whether that is a
// change. The user that key replaces stays in the record until it is revoked
// (revokeReplaced). A request with no key, such as an enrollment request, keeps
// the user.
func (a *AcceptedAgent) takeNATSUser(
	key string,
) bool {
	if key == "" || key == a.NATSUserKey {
		return false
	}
	if a.NATSUserKey != "" {
		a.ReplacedNATSUserKeys = append(a.ReplacedNATSUserKeys, a.NATSUserKey)
	}
	a.NATSUserKey = key

	return true
}

// revokeReplaced revokes the NATS users that a machine had before it joined
// again, and takes them out of its record. A join calls it after the record has
// the new user: from then on no renewal gives a JWT for a replaced one, so none
// is later than the revocation. A revocation that fails leaves them in the
// record, for the next join or the removal of the machine.
func (w *Watcher) revokeReplaced(
	ctx context.Context,
	machineID string,
) error {
	return w.changeAgentKey(ctx, machineID, func(
		stored *AcceptedAgent,
	) (*AcceptedAgent, error) {
		if stored == nil || len(stored.ReplacedNATSUserKeys) == 0 {
			return nil, nil
		}
		replaced := stored.ReplacedNATSUserKeys
		stored.ReplacedNATSUserKeys = nil

		return stored, w.revokeNATSUsers(ctx, stored, replaced...)
	})
}

// revokeNATSUsers revokes the NATS users keys of the machine of record, when
// the watcher has a revoker. A machine that joined with no user of its own has
// an empty key. No JWT can be for a key that is not a user public key, so there
// is nothing to revoke, and it does not stop the removal of the machine.
func (w *Watcher) revokeNATSUsers(
	ctx context.Context,
	record *AcceptedAgent,
	keys ...string,
) error {
	if w.revoker == nil {
		return nil
	}
	for _, key := range keys {
		if !nkeys.IsValidPublicUserKey(key) {
			continue
		}
		if err := w.revoker.Revoke(ctx, key); err != nil {
			return fmt.Errorf("revoke the NATS user of %s: %w", record.MachineID, err)
		}
		w.logger.Info("revoked the NATS user of a machine",
			slog.String("machine_id", record.MachineID),
			slog.String("hostname", record.Hostname),
		)
	}

	return nil
}

// cachedAgentKey returns a copy of the cached record for a machine ID, so a
// caller cannot mutate what the next lookup returns.
func (w *Watcher) cachedAgentKey(
	machineID string,
) (*AcceptedAgent, bool) {
	w.keyCacheMu.RLock()
	defer w.keyCacheMu.RUnlock()

	record, ok := w.keyCache[machineID]
	if !ok {
		return nil, false
	}

	cached := *record

	return &cached, true
}

// cacheAgentKey stores a copy of a record for later lookups. A change of the
// record in the enrollment bucket drops it, from any controller, never
// elapsed time: a time-based entry would leave a removed agent verifying
// until it expired.
func (w *Watcher) cacheAgentKey(
	machineID string,
	record *AcceptedAgent,
	gen uint64,
) {
	w.keyCacheMu.Lock()
	defer w.keyCacheMu.Unlock()

	// A removal ran after this record was read: the record may be the one
	// that it removed.
	if w.keyCacheGen != gen {
		return
	}
	cached := *record
	w.keyCache[machineID] = &cached
}

// keyCacheGeneration is the count of removals from the cache so far.
func (w *Watcher) keyCacheGeneration() uint64 {
	w.keyCacheMu.RLock()
	defer w.keyCacheMu.RUnlock()

	return w.keyCacheGen
}

// ForgetAgentKey drops a machine ID's cached record, and reports whether the
// cache had one. The next lookup reads the record from the enrollment
// bucket. The keycache reconciler calls it for each change of a record in
// the bucket, so a change that another controller makes reaches this one.
func (w *Watcher) ForgetAgentKey(
	machineID string,
) bool {
	w.keyCacheMu.Lock()
	defer w.keyCacheMu.Unlock()

	_, cached := w.keyCache[machineID]
	delete(w.keyCache, machineID)
	w.keyCacheGen++

	return cached
}
