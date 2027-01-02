// Copyright (c) 2027 John Dewey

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

// Package record is the signed envelope of each record that a machine writes
// to a KV bucket, such as its registration, and the guard of the sequence of
// each key that a machine writes again.
package record

import (
	"errors"
	"sync"
	"time"
)

// Domain is the first field of the bytes that a signature of a record covers.
// A signature of a different kind of message never verifies as a record.
const Domain = "osapi-record-v1"

// Record is a value at one key of one bucket, with the machine that it is of,
// the sequence of the write, the time of the write and the signature over all
// of them. The bucket is the name that the writer and the reader use, with
// its namespace.
type Record struct {
	// Bucket is the KV bucket of the record.
	Bucket string `json:"bucket"`
	// Key is the key of the record in Bucket.
	Key string `json:"key"`
	// MachineID is the machine that the record is of, as its key holds it.
	MachineID string `json:"machine_id"`
	// Sequence is higher at each write of the signer.
	Sequence uint64 `json:"sequence"`
	// Time is when the signer wrote the record.
	Time time.Time `json:"time"`
	// Value is what the record holds.
	Value []byte `json:"value"`
	// Signature is the signature of the signer over Signed.
	Signature []byte `json:"signature"`
}

// Guard keeps the highest sequence that a reader took at each key that a
// machine writes again, in memory. The zero Guard is ready.
type Guard struct {
	mu    sync.Mutex
	taken map[string]taken
}

// taken is the record that a Guard took at a key: its sequence and the
// SHA-256 of its bytes, so a second read of the same record is not a replay.
type taken struct {
	sequence uint64
	sum      [32]byte
}

// The causes of a record that a reader ignores. Each one is a different
// error, so an operator can tell a forged record from an old one, and both
// from a key store that cannot be read. None of them means "verified".
var (
	// ErrNoSignature is a value that is not a signed record.
	ErrNoSignature = errors.New("no signature")
	// ErrBadSignature is a record that no key of its signer verifies.
	ErrBadSignature = errors.New("bad signature")
	// ErrWrongPlace is a record of a different bucket, key or machine.
	ErrWrongPlace = errors.New("wrong place")
	// ErrReplay is a record whose sequence is not higher than the sequence
	// of the last record that the reader took at its key.
	ErrReplay = errors.New("replay")
	// ErrTooOld is a record whose time is older than its bucket keeps it.
	ErrTooOld = errors.New("too old")
	// ErrNotAdmitted is a record of a machine that has no admitted key.
	ErrNotAdmitted = errors.New("not admitted")
	// ErrKeyStoreUnavailable is a record that the reader cannot check,
	// because it cannot read the keys of its signer.
	ErrKeyStoreUnavailable = errors.New("key store unavailable")
)
