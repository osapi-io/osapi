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

package pki

import (
	"encoding/hex"

	"github.com/nats-io/nkeys"
)

// ControllerKeySuffix is the NATS subject suffix where a controller on a
// different host from NATS sends its key to NATS one time, with a
// credential for one use.
const ControllerKeySuffix = "controller.key"

// ControllerKeyUser is the name of the user of that credential.
const ControllerKeyUser = "controller-key"

// controllerKeyTakeDomain separates the signed bytes of a ControllerKeyRequest
// from each other message that a user nkey signs.
const controllerKeyTakeDomain = "osapi-controller-key-v1"

// ControllerKeyInbox is the start of the inbox of the reply to the user of
// the credential with public key user: the credential reads no other reply.
func ControllerKeyInbox(
	user string,
) string {
	return "_INBOX_ck_" + user
}

// ControllerKeyRequest is the key that a controller sends to NATS, with
// the user JWT of its credential, and the signature of the user nkey of
// that credential, which proves that the sender holds it.
type ControllerKeyRequest struct {
	// Key is the Ed25519 public key of the controller.
	Key []byte `json:"key"`
	// MachineID is the machine ID of the host of the controller, which the
	// audit entry names.
	MachineID string `json:"machine_id"`
	// JWT is the user JWT of the credential.
	JWT string `json:"jwt"`
	// Signature is the signature of the user nkey of the credential.
	Signature []byte `json:"signature"`
}

// ControllerKeyReply is the answer of NATS: the fingerprint of the key that
// it took, or why it refused.
type ControllerKeyReply struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	Error       string `json:"error,omitempty"`
}

// signed is the bytes that Signature signs: the key, the machine ID and
// the JWT, after a domain string.
func (r ControllerKeyRequest) signed() []byte {
	return []byte(controllerKeyTakeDomain + "\nkey=" + hex.EncodeToString(r.Key) +
		"\nmachine_id=" + r.MachineID + "\njwt=" + r.JWT)
}

// Sign signs the key, the machine ID and the JWT of the request, after the
// domain string osapi-controller-key-v1, with user, the user nkey of the
// credential, from the seed of its creds file.
func (r *ControllerKeyRequest) Sign(
	user nkeys.KeyPair,
) error {
	sig, err := user.Sign(r.signed())
	if err != nil {
		return err
	}
	r.Signature = sig

	return nil
}

// SignedBy reports whether the user nkey with public key user signed the
// request.
func (r ControllerKeyRequest) SignedBy(
	user string,
) bool {
	kp, err := nkeys.FromPublicKey(user)

	return err == nil && kp.Verify(r.signed(), r.Signature) == nil
}
