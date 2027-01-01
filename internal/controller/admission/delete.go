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
	"net/http"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Seen tells whether an admitted machine still reports: whether it is in
// the registry now, and its last report. A *jobclient.Client is one.
type Seen interface {
	AgentRegistered(ctx context.Context, machineID string) (bool, error)
	AgentLastSeen(ctx context.Context, machineID string) (time.Time, error)
}

// AdmittedKeys is the pattern of the record of each admitted machine in the
// enrollment bucket: accepted.<machine ID>.
const AdmittedKeys = AcceptedKVPrefix + "*"

// NameKeys is the pattern of the record of each name that an admitted machine
// holds in the enrollment bucket: name.<the name in base64>.
const NameKeys = NameKVPrefix + "*"

// Delete removes a machine from admission, in an admission.delete span: its
// key, and each record of it. Unlike revoke, it keeps no record, so a machine
// that asks again is new. It is for a machine that goes away on purpose,
// such as a VM that is rebuilt.
func (w *Watcher) Delete(
	ctx context.Context,
	machineID string,
) error {
	_, err := w.delete(ctx, machineID, job.UserActor(ctx))

	return err
}

// DeleteBy is Delete by principal, a reconciler such as reconciler:cluster,
// which makes no request of the API: it writes the audit entry itself. A
// machine with no record has no entry.
func (w *Watcher) DeleteBy(
	ctx context.Context,
	principal string,
	machineID string,
) error {
	hostname, err := w.delete(ctx, machineID, job.Actor{Kind: job.ActorReconciler, Name: principal})
	if !errors.Is(err, ErrNotFound) {
		w.recordDelete(ctx, audit.ActorReconciler, principal, machineID, "hostname="+hostname, err)
	}

	return err
}

// recordDelete writes the audit entry of a delete of machineID by the actor
// name, with err when it failed: a delete that failed can have removed some of
// the records, and a later run does not find them.
func (w *Watcher) recordDelete(
	ctx context.Context,
	actor audit.Actor,
	name string,
	machineID string,
	summary string,
	err error,
) {
	code := http.StatusOK
	if err != nil {
		code, summary = http.StatusInternalServerError, summary+" error="+err.Error()
	}
	w.record(ctx, audit.Change(ctx, actor, name, "agent.delete", machineID, code, summary))
}

// delete removes machineID, in an admission.delete span, with the event of
// the timeline that says who, and gives its hostname.
func (w *Watcher) delete(
	ctx context.Context,
	machineID string,
	actor job.Actor,
) (string, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "admission.delete",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()

	hostname := w.hostnameOf(ctx, machineID)
	if err := w.deleteMachine(ctx, machineID); err != nil {
		return hostname, opspan.Status(span, err)
	}
	w.event(ctx, machineID, hostname, "deleted", "deleted", actor)

	return hostname, nil
}

// deleteMachine removes the admitted key and each other record of
// machineID. A machine with no record is ErrNotFound.
func (w *Watcher) deleteMachine(
	ctx context.Context,
	machineID string,
) error {
	if _, err := w.get(ctx, machineID); err != nil {
		return err
	}
	if err := w.RemoveAgentKey(ctx, machineID); err != nil {
		return err
	}
	// RemoveAgentKey deleted the admitted record; these are the others. The
	// revoked record is the last, so that each renewal is refused until then.
	for _, prefix := range []string{kvPrefix, rejectedKVPrefix, revokedKVPrefix} {
		if err := w.enrollmentKV.KVDelete(ctx, w.enrollmentBucket, prefix+machineID); err != nil {
			return fmt.Errorf("delete record of %s: %w", machineID, err)
		}
	}

	return nil
}

// DeleteStale deletes machineID, in an admission.stale_cleanup span, when
// it is admitted, it is not in the registry, and its last report, or its
// admission when it never reported, is older than after. It returns the
// time until that deadline, when the machine has one that is not past. When
// a read fails it deletes nothing: a machine that cannot be seen is not a
// machine that is gone.
func (w *Watcher) DeleteStale(
	ctx context.Context,
	seen Seen,
	machineID string,
	after time.Duration,
) (wait time.Duration, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "admission.stale_cleanup",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()
	deleted := 0
	defer func() {
		span.SetAttributes(attribute.Int("osapi.admission.deleted", deleted))
		err = opspan.Status(span, err)
	}()

	r, err := w.get(ctx, machineID)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if r.State != types.AdmissionAdmitted {
		return 0, nil
	}
	// A machine that reports now has its deadline after from now, at the
	// earliest.
	online, err := seen.AgentRegistered(ctx, machineID)
	if err != nil {
		return 0, err
	}
	if online {
		return after, nil
	}
	at, err := seen.AgentLastSeen(ctx, machineID)
	if err != nil {
		return 0, err
	}
	if at.IsZero() {
		at = r.AdmittedAt
	}
	if at.IsZero() {
		return 0, nil
	}
	if left := after - nowFn().Sub(at); left > 0 {
		return left, nil
	}
	summary := "hostname=" + r.Hostname + " last_seen=" + at.UTC().Format(time.RFC3339)
	if err := w.deleteMachine(ctx, machineID); err != nil {
		w.recordDelete(ctx, audit.ActorSystem, "delete_after", machineID, summary, err)

		return 0, err
	}
	deleted = 1
	w.logger.Info("deleted a machine that has not reported",
		slog.String("machine_id", machineID),
		slog.String("hostname", r.Hostname),
		slog.Time("last_seen", at),
		slog.Duration("delete_after", after),
	)
	w.event(ctx, machineID, r.Hostname, "deleted",
		"deleted: not seen since "+at.UTC().Format(time.RFC3339),
		job.Actor{Kind: job.ActorSystem, Name: "delete_after"})
	w.recordDelete(ctx, audit.ActorSystem, "delete_after", machineID, summary, nil)

	return 0, nil
}

// FreeStaleName frees the record of a name, key, in an admission.name_cleanup
// span, when the admitted record of its machine does not have the name, or the
// machine has no admitted record: a claim that no change wrote or freed
// (claimName). The audit entry of the free names principal, a reconciler such
// as reconciler:stale-machine. A record that is younger than grace stays,
// because a claim writes its admitted record after its create, and the wait is
// the time until it is older. The free is a delete at the revision that it
// read, so a claim that changes the record after the read keeps the name.
func (w *Watcher) FreeStaleName(
	ctx context.Context,
	principal string,
	key string,
	grace time.Duration,
) (wait time.Duration, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "admission.name_cleanup")
	defer span.End()
	freed := 0
	defer func() {
		span.SetAttributes(attribute.Int("osapi.admission.freed", freed))
		err = opspan.Status(span, err)
	}()

	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the name record %s: %w", key, err)
	}
	machineID := string(entry.Value())
	span.SetAttributes(attribute.String("osapi.agent.machine_id", machineID))
	stored, _, err := w.readAgentKey(ctx, machineID)
	if err != nil && !errors.Is(err, ErrAgentKeyNotFound) {
		return 0, err
	}
	if stored != nil && (key == nameKey(stored.Hostname) || key == nameKey(machineID)) {
		return 0, nil
	}
	if left := grace - nowFn().Sub(entry.Created()); left > 0 {
		return left, nil
	}
	// A claim that changed the record after the read keeps it. Its write puts
	// the key in the queue again.
	err = w.enrollmentKV.KVDeleteRevision(ctx, w.enrollmentBucket, key, entry.Revision())
	if kvconflict.Is(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("free the name record %s: %w", key, err)
	}
	freed = 1
	name := nameOf(key)
	w.logger.Info("freed a name that no admitted machine has",
		slog.String("machine_id", machineID),
		slog.String("name", name),
	)
	w.record(ctx, audit.Change(ctx, audit.ActorReconciler, principal,
		"agent.name.free", machineID, http.StatusOK, "name="+name))

	return 0, nil
}
