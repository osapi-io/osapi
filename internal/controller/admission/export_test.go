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
	"time"

	"github.com/nats-io/nats.go"
)

// SetMarshalFn overrides the marshalFn variable for testing.
func SetMarshalFn(
	fn func(any) ([]byte, error),
) {
	marshalFn = fn
}

// ResetMarshalFn restores the marshalFn variable to its default.
func ResetMarshalFn() {
	marshalFn = json.Marshal
}

// ResetUnmarshalFn restores the unmarshalFn variable to its default.
func ResetUnmarshalFn() {
	unmarshalFn = json.Unmarshal
}

// SetNowFn overrides the nowFn variable for testing.
func SetNowFn(
	fn func() time.Time,
) {
	nowFn = fn
}

// ResetNowFn restores the nowFn variable to its default.
func ResetNowFn() {
	nowFn = time.Now
}

// ExportHandleEnrollmentRequest exposes handleEnrollmentRequest for testing.
func ExportHandleEnrollmentRequest(
	ctx context.Context,
	w *Watcher,
	msg *nats.Msg,
) {
	w.handleEnrollmentRequest(ctx, msg)
}

// KVPrefix returns the kvPrefix constant for testing.
func KVPrefix() string {
	return kvPrefix
}

// ExportRecordAgentKey exposes recordAgentKey for testing.
func ExportRecordAgentKey(
	ctx context.Context,
	w *Watcher,
	pending PendingAgent,
) error {
	return w.recordAgentKey(ctx, pending, "", true)
}

// EnrollSubject exposes enrollSubject for testing.
func EnrollSubject(
	namespace string,
	suffix string,
) string {
	return enrollSubject(namespace, suffix)
}

// RejectedKVPrefix is the key prefix of a rejected record.
func RejectedKVPrefix() string {
	return rejectedKVPrefix
}

// RevokedKVPrefix is the key prefix of a revoked record.
func RevokedKVPrefix() string {
	return revokedKVPrefix
}

// ResetKeyCache forgets the cached accepted record of each machine.
func ResetKeyCache(
	w *Watcher,
) {
	w.keyCacheMu.Lock()
	defer w.keyCacheMu.Unlock()
	clear(w.keyCache)
	w.keyCacheGen++
}

// NameKey exposes nameKey for testing.
func NameKey(
	name string,
) string {
	return nameKey(name)
}

// ExportClaimName exposes claimName for testing.
func ExportClaimName(
	ctx context.Context,
	w *Watcher,
	machineID string,
	name string,
) error {
	var claimed []string

	return w.claimName(ctx, machineID, name, &claimed)
}
