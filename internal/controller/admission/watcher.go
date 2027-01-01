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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// marshalFn is the JSON marshal function (injectable for testing).
var marshalFn = json.Marshal

// unmarshalFn is the JSON unmarshal function (injectable for testing).
var unmarshalFn = json.Unmarshal

// nowFn returns the current time (injectable for testing).
var nowFn = time.Now

// kvPrefix is the key prefix for pending enrollment entries.
const kvPrefix = "enrollment."

// AcceptedKVPrefix is the key prefix for accepted agents' stored keys. Both
// prefixes share the enrollment bucket, so every scan of pending entries
// must filter on kvPrefix rather than reading whatever keys it finds.
const AcceptedKVPrefix = "accepted."

// Watcher monitors NATS for agent enrollment requests and manages
// pending agents in a JetStream KV bucket.
type Watcher struct {
	logger       *slog.Logger
	nc           NATSSubscriber
	enrollmentKV KVStore
	// enrollmentBucket is the name of the enrollment KV bucket.
	enrollmentBucket string
	pkiProvider      PKIProvider
	autoAdmit        bool
	namespace        string

	// keyCache holds accepted agents' records by machine ID. Verification
	// touches it for every response and heartbeat, so the lookup does not
	// hit the KV in steady state. Each change of a record in the enrollment
	// bucket drops the record: the change of this controller at once, and
	// the change of another controller through the keycache reconciler.
	keyCacheMu sync.RWMutex
	keyCache   map[string]*AcceptedAgent
	// keyCacheGen counts each removal from keyCache. A lookup caches what
	// it read only when no removal ran since it began, so a record that a
	// revocation removed while the lookup read it is never cached again.
	keyCacheGen uint64

	// recordMu is held by each write of a name in an admitted record, from the
	// check of the name to the write. Thus two machines do not take one free
	// name at the same time. A write at the revision that it read
	// (changeAgentKey) is what keeps the change of a different one.
	recordMu sync.Mutex

	// rotationGrace is how long the key an acceptance replaces stays
	// acceptable. Zero means a replacement takes effect at once, which is
	// also the behaviour when nothing configures it.
	rotationGrace time.Duration

	// timeline is where the lifecycle events of each machine go, or nil.
	timeline Timeline
	// joinTokens is the store of join tokens, which Join takes a use of.
	joinTokens JoinTokens
	// audit is the audit log of the changes the watcher makes on its own,
	// or nil.
	audit audit.Writer
	// revoker cuts the NATS user of a machine that the watcher removes, or that
	// joins with a new one, or nil, when the NATS setup has no revocation.
	revoker Revoker
}

// SetRevoker sets what cuts the NATS user of each machine that the watcher
// removes, by a revocation, a rejection or a delete, and the user that a
// machine had before it joined again.
func (w *Watcher) SetRevoker(
	r Revoker,
) {
	w.revoker = r
}

// SetRotationGracePeriod sets how long a replaced key keeps verifying after a
// rotation. Called once at startup from the controller's PKI configuration.
//
// Without it a rotation rejects everything signed in the moments before the new
// key was accepted, which is the reason operators turn verification off.
func (w *Watcher) SetRotationGracePeriod(
	d time.Duration,
) {
	w.rotationGrace = d
}

// NewWatcher creates a new enrollment Watcher.
func NewWatcher(
	logger *slog.Logger,
	nc NATSSubscriber,
	enrollmentKV KVStore,
	enrollmentBucket string,
	pkiProvider PKIProvider,
	autoAdmit bool,
	namespace string,
) *Watcher {
	return &Watcher{
		logger:           logger.With(slog.String("subsystem", "controller.pki")),
		nc:               nc,
		enrollmentKV:     enrollmentKV,
		enrollmentBucket: enrollmentBucket,
		pkiProvider:      pkiProvider,
		autoAdmit:        autoAdmit,
		namespace:        namespace,
		keyCache:         make(map[string]*AcceptedAgent),
	}
}

// ServeEnroll stores each enrollment request of an agent until ctx ends, or
// until the subscription that it returns stops. It does not block. The
// subscription is in bus.ControllerQueue, so one controller stores, audits and
// admits each request.
func (w *Watcher) ServeEnroll(
	ctx context.Context,
) (*nats.Subscription, error) {
	subject := enrollSubject(w.namespace, pki.EnrollRequestSuffix)

	sub, err := w.nc.QueueSubscribe(
		ctx,
		subject,
		bus.ControllerQueue,
		func(ctx context.Context, msg *nats.Msg) {
			w.handleEnrollmentRequest(ctx, msg)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("subscribe to enrollment requests: %w", err)
	}

	w.logger.Info(
		"enrollment over NATS started",
		slog.String("subject", subject),
		slog.Bool("auto_admit", w.autoAdmit),
	)

	return sub, nil
}

// newRequest is true when key holds no pending request with fingerprint:
// the first request of a machine, or one with a new key.
func (w *Watcher) newRequest(
	ctx context.Context,
	key string,
	fingerprint string,
) bool {
	entry, err := w.enrollmentKV.KVGet(ctx, w.enrollmentBucket, key)
	if err != nil {
		return true
	}
	var was PendingAgent
	if unmarshalFn(entry.Value(), &was) != nil {
		return true
	}

	return was.Fingerprint != fingerprint
}

// handleEnrollmentRequest processes an incoming enrollment request from
// an agent. It stores the request in KV and optionally admits it at once.
func (w *Watcher) handleEnrollmentRequest(
	ctx context.Context,
	msg *nats.Msg,
) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "admission.enroll")
	defer span.End()
	// failed is why the request is not stored, for the span.
	var failed error
	defer func() { _ = opspan.Status(span, failed) }()
	var req pki.EnrollmentRequest
	if err := unmarshalFn(msg.Data, &req); err != nil {
		failed = err
		w.logger.Warn(
			"failed to unmarshal enrollment request",
			slog.String("error", err.Error()),
		)
		return
	}
	span.SetAttributes(attribute.String("osapi.agent.machine_id", req.MachineID))

	// The fingerprint that admits the agent covers its encryption key. An
	// agent older than the controller sends none, and there is no
	// compatibility: it is upgraded and enrolls again.
	if !pki.ValidEncryptionKey(req.EncryptionKey) {
		failed = errors.New("the enrollment request has no valid encryption key")
		w.logger.Warn(
			"enrollment request has no valid encryption key; upgrade the agent",
			slog.String("machine_id", req.MachineID),
			slog.String("hostname", req.Hostname),
		)
		return
	}

	// A request with a different key for an admitted machine is pending for
	// the operator, who compares its fingerprint with the host. It is never
	// admitted by auto_admit: a request carries no proof that it comes from
	// the machine, so auto_admit would let it replace the admitted key.
	rekey := false
	if err := w.refuseOtherKey(ctx, req.MachineID, req.PublicKey, req.EncryptionKey); err != nil {
		if !errors.Is(err, ErrMachineAdmitted) {
			failed = err
			w.logger.Warn(
				"failed to read the admitted key of an enrollment request",
				slog.String("machine_id", req.MachineID),
				slog.String("error", err.Error()),
			)

			return
		}
		rekey = true
	}

	w.logger.Info(
		"received enrollment request",
		slog.String("machine_id", req.MachineID),
		slog.String("hostname", req.Hostname),
		slog.String("fingerprint", pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey)),
	)

	pending := PendingAgent{
		MachineID:     req.MachineID,
		Hostname:      req.Hostname,
		PublicKey:     req.PublicKey,
		EncryptionKey: req.EncryptionKey,
		// The fingerprint that the operator admits is of the keys of the
		// request, not the fingerprint that the request reports.
		Fingerprint: pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey),
		RequestedAt: nowFn(),
	}

	data, err := marshalFn(pending)
	if err != nil {
		failed = err
		w.logger.Warn(
			"failed to marshal pending agent",
			slog.String("machine_id", req.MachineID),
			slog.String("error", err.Error()),
		)
		return
	}

	key := kvPrefix + req.MachineID
	// A pending agent asks again each 10 seconds. Only a new request, or
	// one with a different key, is an event and an audit entry.
	first := w.newRequest(ctx, key, pending.Fingerprint)
	if _, err := w.enrollmentKV.KVPut(ctx, w.enrollmentBucket, key, data); err != nil {
		failed = err
		w.logger.Warn(
			"failed to store pending enrollment",
			slog.String("machine_id", req.MachineID),
			slog.String("key", key),
			slog.String("error", err.Error()),
		)
		return
	}

	w.logger.Info(
		"stored pending enrollment",
		slog.String("machine_id", req.MachineID),
		slog.String("key", key),
	)

	if first {
		w.event(ctx, req.MachineID, req.Hostname, "enrollment_requested",
			"asked to be admitted, fingerprint "+pending.Fingerprint,
			job.Actor{Kind: job.ActorAgent, Name: req.MachineID})
		w.record(ctx, audit.Change(ctx, audit.ActorAgent, req.MachineID,
			"agent.enroll.request", req.MachineID, http.StatusAccepted,
			"hostname="+req.Hostname+" fingerprint="+pending.Fingerprint))
	}

	if rekey {
		w.logger.Warn(
			"enrollment request for an admitted machine with a different key; an operator must admit it",
			slog.String("machine_id", req.MachineID),
			slog.String("hostname", req.Hostname),
		)

		return
	}

	if w.autoAdmit {
		if err := w.acceptAgent(ctx, req.MachineID, pending.Fingerprint, false); err != nil {
			w.logger.Warn(
				"auto-admit failed",
				slog.String("machine_id", req.MachineID),
				slog.String("error", err.Error()),
			)

			return
		}
		w.event(ctx, req.MachineID, req.Hostname, "admitted", "admitted",
			job.Actor{Kind: job.ActorSystem, Name: "auto_admit"})
		w.record(ctx, audit.Change(
			ctx,
			audit.ActorSystem,
			"auto_admit",
			"agent.admit",
			req.MachineID,
			http.StatusOK,
			"hostname="+req.Hostname+" fingerprint="+pending.Fingerprint,
		))
	}
}

// enrollSubject builds a namespaced NATS subject. When namespace is
// empty, the suffix is returned as-is.
func enrollSubject(
	namespace string,
	suffix string,
) string {
	if namespace == "" {
		return suffix
	}

	return namespace + "." + suffix
}

// tracerName names the spans of enrollment in a trace.
const tracerName = "osapi-admission"
