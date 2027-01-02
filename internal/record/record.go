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

package record

import (
	"encoding/binary"
	"encoding/json"
	"errors"

	"github.com/osapi-io/osapi/internal/pki"
)

// Parse is the record of data, not yet verified. A value that is not a
// record, or a record with no signature, is ErrNoSignature.
func Parse(
	data []byte,
) (*Record, error) {
	var r Record
	if json.Unmarshal(data, &r) != nil || len(r.Signature) == 0 ||
		r.Bucket == "" || r.Key == "" || r.MachineID == "" {
		return nil, ErrNoSignature
	}

	return &r, nil
}

// Open is the record of data, read at key of bucket, of machineID, not yet
// verified. A record of a different place is ErrWrongPlace.
func Open(
	data []byte,
	bucket string,
	key string,
	machineID string,
) (*Record, error) {
	r, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if r.Bucket != bucket || r.Key != key || r.MachineID != machineID {
		return nil, ErrWrongPlace
	}

	return r, nil
}

// Signed is the bytes that the signature of r covers: Domain, the bucket,
// the key, the machine ID, the sequence, the time in unix nanoseconds and the
// value. Each field of a variable size has its size before it, so two
// records with different fields never have the same bytes.
func (r *Record) Signed() []byte {
	b := make([]byte, 0, len(Domain)+len(r.Bucket)+len(r.Key)+len(r.MachineID)+len(r.Value)+56)
	for _, f := range [][]byte{
		[]byte(Domain), []byte(r.Bucket), []byte(r.Key), []byte(r.MachineID), r.Value,
	} {
		b = binary.BigEndian.AppendUint64(b, uint64(len(f)))
		b = append(b, f...)
	}
	b = binary.BigEndian.AppendUint64(b, r.Sequence)

	return binary.BigEndian.AppendUint64(b, uint64(r.Time.UnixNano()))
}

// Verify is nil when one of keys verifies the signature of r, and
// ErrBadSignature when none does.
func (r *Record) Verify(
	keys []pki.PublicKey,
) error {
	signed := r.Signed()
	for _, key := range keys {
		if pki.Verified(key, signed, r.Signature) {
			return nil
		}
	}

	return ErrBadSignature
}

// reasons are the causes that Reason names, in the order that it tests them.
var reasons = []error{
	ErrNoSignature, ErrBadSignature, ErrWrongPlace, ErrReplay, ErrTooOld,
	ErrNotAdmitted, ErrKeyStoreUnavailable,
}

// Reason is the cause of err as a person reads it, such as "bad signature",
// or "" for an error that is not a cause of this package.
func Reason(
	err error,
) string {
	for _, r := range reasons {
		if errors.Is(err, r) {
			return r.Error()
		}
	}

	return ""
}
