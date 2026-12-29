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

// Package signer is the signer of the controller: a process of its own,
// with its own unit and user, that holds the controller key, the build key
// and the key of each vault of type nats (ADR 0044). The controller runs the
// code of each extension in its process, so it reads none of these keys. It
// asks the signer for each use of a key, on a Unix socket. The signer
// answers only the user of the controller, whose user ID the kernel gives
// for each connection.
package signer

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/pki"
)

// The operations of a request. The first nine are the methods of
// pki.Holder on the controller key and the build key; the last three use
// the key of a vault.
const (
	OpLoad           = "load"
	OpSign           = "sign"
	OpPromote        = "promote"
	OpKeepReplaced   = "keep_replaced"
	OpReplaced       = "replaced"
	OpForgetReplaced = "forget_replaced"
	OpResume         = "resume"
	OpResumeNext     = "resume_next"
	OpDrop           = "drop"
	OpVaultKey       = "vault_key"
	OpSeal           = "seal"
	OpOpen           = "open"
)

// The codes of a Response.
const (
	// CodeOK is a request that the signer did.
	CodeOK = "ok"
	// CodeRefused is a connection of a process that is not the
	// controller's: the signer reads no request of it.
	CodeRefused = "refused"
	// CodeInvalid is a request that the signer does not take: an operation
	// or a key that it does not know.
	CodeInvalid = "invalid"
	// CodeFailed is a request that the signer took and that failed.
	CodeFailed = "failed"
)

// Request is one request of the controller: one JSON object on a
// connection of its own. It holds no key.
type Request struct {
	// Op is the operation, such as sign.
	Op string `json:"op"`
	// Key is the prefix of the keys of an operation of pki.Holder, such as
	// controller or build.next, or the name of a vault.
	Key string `json:"key"`
	// From is the prefix of the keys that a promote moves in place of Key.
	From string `json:"from,omitempty"`
	// Create is a load that makes the keys when the host has none.
	Create bool `json:"create,omitempty"`
	// Want is the public key of the next keys of a resume.
	Want []byte `json:"want,omitempty"`
	// Data is what sign signs, the value that seal encrypts, or the data
	// that open decrypts.
	Data []byte `json:"data,omitempty"`
	// AAD is the additional data of a seal or an open.
	AAD []byte `json:"aad,omitempty"`
	// KeyID is the key of the vault that encrypted the data of an open.
	KeyID string `json:"key_id,omitempty"`
	// TraceID is the trace of the request of the controller, which the
	// record of the signer names.
	TraceID string `json:"trace_id,omitempty"`
}

// Response is the answer of the signer to one Request.
type Response struct {
	// Code is the kind of the result: CodeOK, CodeRefused, CodeInvalid or
	// CodeFailed.
	Code string `json:"code"`
	// Error is why a request was not done.
	Error string `json:"error,omitempty"`
	// PeerUID is the user ID of the peer, which the kernel gave.
	PeerUID uint32 `json:"peer_uid"`
	// PublicKey is the public key of a load, or of a replaced.
	PublicKey []byte `json:"public_key,omitempty"`
	// Signature is the signature of a sign.
	Signature []byte `json:"signature,omitempty"`
	// Data is the data of a seal, or the value of an open.
	Data []byte `json:"data,omitempty"`
	// KeyID is the vault key of a seal or of a vault_key.
	KeyID string `json:"key_id,omitempty"`
	// Moved is whether a resume moved a key.
	Moved bool `json:"moved,omitempty"`
	// Created is whether a load or a vault_key made the key.
	Created bool `json:"created,omitempty"`
}

// ErrRefused is an answer of the signer that is not CodeOK.
var ErrRefused = errors.New("the signer refused the request")

// Server answers the requests of the controller on its socket. Each
// connection has one request. It answers only the user ID Peer.
type Server struct {
	// FS and Dir are the key directory of the signer.
	FS  avfs.VFS
	Dir string
	// Peer is the user ID of the user of the controller.
	Peer uint32
	// PeerOf is the user ID of the process at the other end of conn, which
	// the kernel gives: PeerUID.
	PeerOf func(conn net.Conn) (uint32, error)
	// Timeout bounds the read of a request and the write of its answer.
	Timeout time.Duration
	// Logger writes the record of each request to the journal.
	Logger *slog.Logger

	// Listener is the socket of the server, which Listen makes.
	Listener net.Listener

	mu sync.Mutex
	// keys are the managers of the keys by their prefix, which the server
	// loads at their first request.
	keys map[string]*pki.Manager
	done chan struct{}
	wg   sync.WaitGroup
}
