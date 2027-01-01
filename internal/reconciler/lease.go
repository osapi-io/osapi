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

package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// The lease of a reconciler in ModeLeader. The holder renews it each
// leaseRenew. Another controller takes it when its value does not change
// for leaseExpire of its own clock.
// Tests shorten them.
var (
	leaseRenew  = 5 * time.Second
	leaseExpire = 15 * time.Second
)

// nowFn is the clock of the lease. time.Now has a monotonic reading, so
// a change of the wall clock does not move a lease. Tests swap it.
var nowFn = time.Now

// leaseValue is the value of a lease key: its holder, and a count that the
// holder adds one to at each renewal.
type leaseValue struct {
	Holder string `json:"holder"`
	Host   string `json:"host"`
	Count  uint64 `json:"count"`
}

// lease is the lease of one reconciler, as one controller sees it. It is
// the method of a Kubernetes Lease: a write at the revision that it read,
// and a time from the clock of the controller that watches, not from the
// clocks of two hosts. Thus it needs no TTL on the key.
type lease struct {
	log    *slog.Logger
	kv     KV
	bucket string
	key    string
	holder string
	host   string
	// expire and now are the expiry and the clock of the manager.
	expire time.Duration
	now    func() time.Time
	// seenRev and seenAt are the revision of another holder's lease that
	// this controller saw last, and when it saw it change.
	seenRev uint64
	seenAt  time.Time
}

// step renews the lease, or takes it when its holder stopped renewing it.
// It is true while this controller holds the lease. A renewal that fails
// for any reason is false at once: the holder stops its reconciles before
// another controller can take the lease.
func (l *lease) step(
	ctx context.Context,
) bool {
	entry, err := l.kv.KVGet(ctx, l.bucket, l.key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		_, err := l.kv.KVCreate(ctx, l.bucket, l.key, l.value(1))

		return err == nil
	}
	if err != nil {
		return false
	}
	// A lease that does not decode has no holder: this controller takes it
	// when its expiry passes.
	var v leaseValue
	decode(l.log, l.key, entry.Value(), &v)
	if v.Holder == l.holder {
		_, err := l.kv.KVUpdate(ctx, l.bucket, l.key, l.value(v.Count+1), entry.Revision())

		return err == nil
	}
	now := l.now()
	if entry.Revision() != l.seenRev {
		l.seenRev, l.seenAt = entry.Revision(), now

		return false
	}
	if now.Sub(l.seenAt) < l.expire {
		return false
	}
	_, err = l.kv.KVUpdate(ctx, l.bucket, l.key, l.value(v.Count+1), entry.Revision())

	return err == nil
}

// value is the lease of this controller with count.
func (l *lease) value(
	count uint64,
) []byte {
	data, _ := json.Marshal(leaseValue{Holder: l.holder, Host: l.host, Count: count})

	return data
}

// holderOf is the host that holds the lease in entry, or "".
func holderOf(
	entry jetstream.KeyValueEntry,
) string {
	var v leaseValue
	if entry == nil || json.Unmarshal(entry.Value(), &v) != nil {
		return ""
	}

	return v.Host
}
