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

package conditions

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/controller/notify"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the conditions reconciler uses.
type Deps struct {
	// Notifier sends each notification. It is nil when
	// controller.notifications is off, and then the reconciler sends
	// nothing.
	Notifier notify.Notifier
	// Renotify sends an active condition again after this time, at a
	// report of its component. Zero sends it one time.
	Renotify time.Duration
	// Store reads the registrations of the controllers and the NATS
	// servers, and keeps what the reconciler sent: the controller's NATS
	// client.
	Store Store
	// Agents reads the registration of an agent and checks its record: the
	// controller's job client. Only a registration that the admitted key of
	// its machine signed sends a notification.
	Agents Registrations
	// Registry is the registry bucket.
	Registry string
	// Records is the bucket of what the reconciler sent: the reconcile
	// bucket, which only the controller can write.
	Records string
}

// Store reads and writes the keys of a KV bucket. A *natsclient.Client is
// one.
type Store interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
}

// Registrations read the registration of an agent, and whether the admitted
// key of its machine signed it.
type Registrations interface {
	AgentRegistration(
		ctx context.Context,
		key string,
	) (*job.AgentRegistration, bool, error)
}

// record is what the reconciler sent for one component, at the key
// conditions.<registry key> of the reconcile bucket.
type record struct {
	// Name is the name of the component in a notification: the hostname of
	// its last report.
	Name string `json:"name"`
	// Unreachable is set when the reconciler sent that the heartbeat
	// expired, at Expired.
	Unreachable bool      `json:"unreachable,omitempty"`
	Expired     time.Time `json:"expired,omitzero"`
	// Sent is when the reconciler last sent each active condition.
	Sent map[types.ConditionType]time.Time `json:"sent,omitempty"`
}

// report is the registration of a component, as the reconciler reads it:
// its name in a notification, its conditions, and the error of a value that
// does not decode.
type report struct {
	name       string
	conditions []job.Condition
	err        error
}
