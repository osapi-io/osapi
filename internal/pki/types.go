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

// Package pki provides the keys of agent identity, in the suites of its
// suite table: generation, loading, saving, signing, and verification.
package pki

import (
	"context"
	"sync"
	"time"

	"github.com/avfs/avfs"
)

// Manager handles the lifecycle of the keys of a process.
type Manager struct {
	// mu guards the two keys, which Reload replaces while the agent runs.
	// It is a pointer, so a copy of a Manager shares it.
	mu *sync.RWMutex

	fs         avfs.VFS
	keyDir     string
	keyPrefix  string // "agent" or "controller"
	publicKey  PublicKey
	privateKey PrivateKey
	// controllerPubKey, previousControllerPubKey and nextControllerPubKey are
	// the keys of the controller that the manager accepts, which a rotation
	// of the controller's key changes while the process runs: mu guards them.
	controllerPubKey         PublicKey
	previousControllerPubKey PublicKey
	nextControllerPubKey     PublicKey
	// retiredControllerKeys is each key that a switch before the last one
	// replaced: it verifies only the records that the controller stored,
	// such as its jobs, never a message, and only until
	// retiredKeyLifetime after it retired.
	retiredControllerKeys []RetiredKey
	retiredKeyLifetime    time.Duration

	// withEncryption makes LoadOrGenerate also load or generate the
	// encryption key that opens values the controller seals for this agent.
	withEncryption bool
	// adminRead writes the private key with mode 0640, so the group of the
	// key directory, osapi-admin, reads it: an admin command signs with the
	// key of the controller. The agent's private key stays 0600.
	adminRead           bool
	encryptionKey       EncryptionKey
	encryptionPublicKey string
	// previousEncryptionKey is the encryption key that the last Reload
	// replaced: a value sealed to it just before a rotation still opens.
	previousEncryptionKey EncryptionKey
	// maker runs the write of a key that the manager makes, with its audit
	// entry and span (WithMaker).
	maker Maker
	// holder keeps the private keys in a different process. A Manager
	// with a holder reads and writes no key file.
	holder Holder
}

// Maker runs write, which makes the key file path, in the span name, with
// the audit entry of action on target and summary: audit.Pending.Make.
type Maker func(
	ctx context.Context,
	name string,
	path string,
	action string,
	target string,
	summary string,
	write func(ctx context.Context) error,
) error

// WithMaker makes each key that LoadOrGenerate makes through fn, so the
// process writes the audit entry key.create and the span pki.key.create.
func WithMaker(
	fn Maker,
) Option {
	return func(m *Manager) {
		m.maker = fn
	}
}

// WithAdminRead makes the manager write its private key with mode 0640, as
// its public key, so the group of its key directory reads it. The controller
// has it, because an admin command signs with its key; the agent does not.
func WithAdminRead() Option {
	return func(m *Manager) {
		m.adminRead = true
	}
}

// Option configures a Manager.
type Option func(*Manager)

// WithEncryptionKey gives the manager an encryption key next to its signing
// key, in {prefix}.kkey. The agent has one; the controller
// does not.
func WithEncryptionKey() Option {
	return func(m *Manager) {
		m.withEncryption = true
	}
}

const (
	// EnrollRequestSuffix is the NATS subject suffix for enrollment requests.
	EnrollRequestSuffix = "enroll.request"

	// EnrollResponsePrefix is the NATS subject prefix for enrollment responses.
	// Append ".<machineID>" to form the full subject.
	EnrollResponsePrefix = "enroll.response"

	// JoinRequestSuffix is the NATS subject suffix of a join over NATS: a
	// request that the controller replies to with a JoinReply.
	JoinRequestSuffix = "join.request"
)

// EnrollmentRequest is sent by the agent to the controller. It carries both
// public keys: the signing key and the encryption key, in
// EncryptionKeyEncoding.
type EnrollmentRequest struct {
	MachineID     string `json:"machine_id"`
	Hostname      string `json:"hostname"`
	PublicKey     []byte `json:"public_key"`
	EncryptionKey string `json:"encryption_key"`
	Fingerprint   string `json:"fingerprint"`
}

// EnrollmentResponse is sent by the controller to the agent.
type EnrollmentResponse struct {
	Accepted            bool   `json:"accepted"`
	ControllerPublicKey []byte `json:"controller_public_key,omitempty"`
	Reason              string `json:"reason,omitempty"`
}
