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

	"github.com/nats-io/nkeys"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// ErrJoinSignature is a join request whose signature is not by the key that
// it asks the controller to admit.
var ErrJoinSignature = errors.New("the join request is not signed by its key")

// ErrJoinEncryptionKey is a join request whose encryption key is not a
// public encryption key of a suite of the suite table in
// pki.EncryptionKeyEncoding, such as the P-256 key of an older agent.
var ErrJoinEncryptionKey = errors.New("the join request has no valid encryption key")

// ErrJoinNATSUserKey is a join request whose NATS user key is not a user
// public key (U...). A join over HTTPS has none.
var ErrJoinNATSUserKey = errors.New("the join request has no valid NATS user key")

// ErrNoJoinTokens is a controller with no store of join tokens.
var ErrNoJoinTokens = errors.New("this controller takes no join")

// ErrMachineAdmitted is a join or an enrollment request for a machine that
// is admitted with a different key. A request does not replace the key of
// an admitted machine: the agent changes its key with a rotate request,
// which its old key signs, or the operator deletes the machine first.
var ErrMachineAdmitted = errors.New("the machine is admitted with a different key")

// JoinTokens checks a join token, takes a use of it, and gives it back: the
// store of join tokens.
type JoinTokens interface {
	TokenChecker
	Consume(ctx context.Context, token string) (jointoken.Token, error)
	Release(ctx context.Context, id string) error
}

// SetJoinTokens gives the watcher the store of join tokens, which Join takes
// a use of. Called once at startup.
func (w *Watcher) SetJoinTokens(
	tokens JoinTokens,
) {
	w.joinTokens = tokens
}

// Join admits the machine of req at once, when req's token admits, in an
// admission.join span: the operator made the token, so the token is the
// decision that admit records. The admitted record names the token. It
// returns the controller's public key, which the agent keeps. A request that
// its key did not sign is ErrJoinSignature; one with no valid encryption
// key is ErrJoinEncryptionKey; one with a NATS user key that is not valid is
// ErrJoinNATSUserKey; a name that a different admitted machine has is a
// job.HostnameHeldError; a token that does not admit is one of jointoken's
// errors, and admits nothing.
func (w *Watcher) Join(
	ctx context.Context,
	req pki.JoinRequest,
) (pki.PublicKey, error) {
	key, _, err := w.joinLabels(ctx, req)

	return key, err
}

// joinLabels is Join, with the labels of the token that admitted the
// machine, which the agent takes.
func (w *Watcher) joinLabels(
	ctx context.Context,
	req pki.JoinRequest,
) (pki.PublicKey, map[string]string, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "admission.join",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", req.MachineID),
		),
	)
	defer span.End()
	key, labels, err := w.join(ctx, req)
	if err == nil {
		// The machine is admitted, so a revocation that fails gives back no use
		// of the token. The agent joins again with it, which takes no second one.
		err = w.revokeReplaced(ctx, req.MachineID)
	}

	return key, labels, opspan.Status(span, err)
}

// join checks the signature, takes a use of the token, and admits.
func (w *Watcher) join(
	ctx context.Context,
	req pki.JoinRequest,
) (pki.PublicKey, map[string]string, error) {
	if w.joinTokens == nil {
		return nil, nil, ErrNoJoinTokens
	}
	if !req.Verify() {
		return nil, nil, ErrJoinSignature
	}
	if !pki.ValidEncryptionKey(req.EncryptionKey) {
		return nil, nil, ErrJoinEncryptionKey
	}
	if req.NATSUserKey != "" && !nkeys.IsValidPublicUserKey(req.NATSUserKey) {
		return nil, nil, ErrJoinNATSUserKey
	}
	// A join that admitted the machine, whose reply did not reach the
	// agent, is answered again: the same machine, key and token take no
	// second use of the token.
	labels, joined, err := w.joinedBefore(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	if joined {
		w.indexNATSUserKey(ctx, req.NATSUserKey, req.MachineID)
		w.logger.Info(
			"answered a join again",
			slog.String("machine_id", req.MachineID),
			slog.String("hostname", req.Hostname),
		)

		return w.pkiProvider.PublicKey(), labels, nil
	}
	if err := w.refuseOtherKey(ctx, req.MachineID, req.PublicKey, req.EncryptionKey); err != nil {
		return nil, nil, err
	}
	// A held name takes no use of the token. The error names the machine that
	// holds it, so only a join with a token that admits gets it.
	if _, err := w.joinTokens.Check(ctx, req.Token); err != nil {
		return nil, nil, err
	}
	if err := w.refuseHeldName(ctx, req.MachineID, req.Hostname, req.MachineID); err != nil {
		return nil, nil, err
	}
	t, err := w.joinTokens.Consume(ctx, req.Token)
	if err != nil {
		return nil, nil, err
	}
	pending := PendingAgent{
		MachineID:     req.MachineID,
		Hostname:      req.Hostname,
		PublicKey:     req.PublicKey,
		EncryptionKey: req.EncryptionKey,
		Fingerprint:   pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey),
		RequestedAt:   nowFn(),
		JoinLabels:    t.Labels,
		NATSUserKey:   req.NATSUserKey,
	}
	if err := w.recordAgentKey(ctx, pending, t.ID, false); err != nil {
		// The machine is not admitted, so the token keeps its use, and the
		// agent can join again with it.
		if rerr := w.joinTokens.Release(ctx, t.ID); rerr != nil {
			w.logger.Warn(
				"failed to give back a use of the join token",
				slog.String("machine_id", req.MachineID),
				slog.String("join_token", t.ID),
				slog.String("error", rerr.Error()),
			)
		}

		return nil, nil, fmt.Errorf("admit %s: %w", req.MachineID, err)
	}
	w.indexNATSUserKey(ctx, req.NATSUserKey, req.MachineID)
	// A join decides as admit does: an earlier request or rejection of the
	// machine is cleared. recordAgentKey cleared a revocation.
	w.clearDecisions(ctx, req.MachineID, kvPrefix, rejectedKVPrefix)
	w.event(ctx, req.MachineID, req.Hostname, "admitted", "admitted",
		job.Actor{Kind: job.ActorJoinToken, Name: t.ID})
	w.logger.Info(
		"admitted agent by join token",
		slog.String("machine_id", req.MachineID),
		slog.String("hostname", req.Hostname),
		slog.String("fingerprint", pending.Fingerprint),
		slog.String("join_token", t.ID),
	)

	return w.pkiProvider.PublicKey(), t.Labels, nil
}

// joinedBefore reports whether the token of req already admitted its
// machine with its keys, and the labels that the token gave it. An agent makes
// a new NATS user key for each join, so the record takes the one of req. A read
// that fails is an error, not "not joined before": an outage does not take a
// second use of the token.
func (w *Watcher) joinedBefore(
	ctx context.Context,
	req pki.JoinRequest,
) (map[string]string, bool, error) {
	id, ok := jointoken.ID(req.Token)
	if !ok {
		return nil, false, nil
	}
	fingerprint := pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey)
	var labels map[string]string
	joined := false
	err := w.changeAgentKey(ctx, req.MachineID, func(
		stored *AcceptedAgent,
	) (*AcceptedAgent, error) {
		labels, joined = nil, false
		// With a revoked record, a removal of the admission runs now or failed,
		// so the old admission answers nothing: the token must admit the machine.
		err := w.refuseRevoked(ctx, req.MachineID)
		if err != nil && !errors.Is(err, ErrMachineRevoked) {
			return nil, err
		}
		if err != nil || stored == nil || stored.JoinToken != id ||
			stored.Fingerprint != fingerprint {
			return nil, nil
		}
		labels, joined = stored.JoinLabels, true
		if !stored.takeNATSUser(req.NATSUserKey) {
			return nil, nil
		}

		return stored, nil
	})

	return labels, joined, err
}

// refuseOtherKey is ErrMachineAdmitted when machineID has an accepted record
// whose keys are not publicKey and encryptionKey. A store that cannot be read
// is an error too, so that no request replaces a key that it did not check.
func (w *Watcher) refuseOtherKey(
	ctx context.Context,
	machineID string,
	publicKey []byte,
	encryptionKey string,
) error {
	record, err := w.LookupAgentKey(ctx, machineID)
	if errors.Is(err, ErrAgentKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the admitted key of %s: %w", machineID, err)
	}
	if record.Fingerprint != pki.FingerprintOfKeys(publicKey, encryptionKey) {
		return fmt.Errorf("%w: %s", ErrMachineAdmitted, machineID)
	}

	return nil
}
