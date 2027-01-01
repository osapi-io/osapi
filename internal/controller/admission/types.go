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

// Package admission is the controller side of admission: it receives an
// agent's request over NATS, and admits, rejects or revokes its key.
package admission

import (
	"context"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/pki"
)

// PendingAgent represents an agent awaiting enrollment acceptance.
type PendingAgent struct {
	// JoinLabels are, for a join, the labels of its token. They are not
	// stored with a pending request.
	JoinLabels map[string]string `json:"-"`
	// NATSUserKey is, for a join, the agent's own NATS user key. It is not
	// stored with a pending request.
	NATSUserKey string `json:"-"`
	MachineID   string `json:"machine_id"`
	Hostname    string `json:"hostname"`
	PublicKey   []byte `json:"public_key"`
	// EncryptionKey is the agent's public encryption key, in
	// pki.EncryptionKeyEncoding.
	EncryptionKey string    `json:"encryption_key"`
	Fingerprint   string    `json:"fingerprint"`
	RequestedAt   time.Time `json:"requested_at"`
}

// AcceptedAgent is the stored record of an accepted agent's public key. It
// outlives the pending record, which is deleted on acceptance, so every
// later message from that agent can be verified against the key the agent
// enrolled with.
//
// Only enrollment acceptance creates a record. Only an acceptance, or a
// rotation that the recorded key signed (ServeRotate), replaces its keys:
// nothing else that an agent sends may introduce or change one.
type AcceptedAgent struct {
	MachineID string        `json:"machine_id"`
	Hostname  string        `json:"hostname"`
	PublicKey pki.PublicKey `json:"public_key"`
	// EncryptionKey is the agent's public encryption key, in
	// pki.EncryptionKeyEncoding. The
	// fingerprint covers it and PublicKey. A record admitted before agents
	// had one has none: that agent enrolls again.
	EncryptionKey string    `json:"encryption_key,omitempty"`
	Fingerprint   string    `json:"fingerprint"`
	AcceptedAt    time.Time `json:"accepted_at"`
	// JoinToken is the ID of the join token that admitted the agent, or
	// empty when an operator or auto_admit admitted it.
	JoinToken string `json:"join_token,omitempty"`
	// JoinLabels are the labels of that join token, which the agent took.
	JoinLabels map[string]string `json:"join_labels,omitempty"`
	// NATSUserKey is the public key (U...) of the agent's own NATS user,
	// which it sent at its join. A NATS server's auth callout admits a
	// connection with this key, and no other, as this agent.
	NATSUserKey string `json:"nats_user_key,omitempty"`
	// ReplacedNATSUserKeys are the NATS users that the agent had before it
	// joined again with NATSUserKey, until each one is revoked.
	ReplacedNATSUserKeys []string `json:"replaced_nats_user_keys,omitempty"`

	// SupersededKey is the key replaced by the most recent rotation. It is
	// absent unless a rotation is inside its grace period.
	SupersededKey pki.PublicKey `json:"superseded_key,omitempty"`

	// SupersededUntil is the instant the superseded key stops being
	// accepted. Storing the instant rather than a duration means a restart
	// cannot silently extend the window.
	SupersededUntil time.Time `json:"superseded_until,omitempty"`
}

// AgentKeyStore is the narrow lookup the verification callers depend on, so
// the job client and target resolution need not import this package
// wholesale. Satisfied by *Watcher.
type AgentKeyStore interface {
	LookupAgentKey(
		ctx context.Context,
		machineID string,
	) (*AcceptedAgent, error)
}

// NATSSubscriber is the core NATS messaging of the enrollment watcher: it
// receives the enrollment requests and publishes the answers. A
// *natsclient.Client is one.
type NATSSubscriber interface {
	QueueSubscribe(
		ctx context.Context,
		subject string,
		queue string,
		handler natsclient.MsgHandler,
	) (*nats.Subscription, error)
	PublishCore(ctx context.Context, subject string, data []byte) error
	Respond(ctx context.Context, msg *nats.Msg, data []byte) error
}

// Revoker cuts the NATS user with the public key userKey from the NATS
// server.
type Revoker interface {
	Revoke(ctx context.Context, userKey string) error
}

// PKIProvider defines the PKI operations needed by the enrollment watcher
// to provide the controller's public key in acceptance responses.
type PKIProvider interface {
	PublicKey() pki.PublicKey
}

// KVStore reads and writes the enrollment KV bucket. A *natsclient.Client is
// one.
type KVStore interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVCreate(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVUpdate(
		ctx context.Context,
		bucket string,
		key string,
		value []byte,
		revision uint64,
	) (uint64, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	KVDeleteRevision(ctx context.Context, bucket string, key string, revision uint64) error
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
}
