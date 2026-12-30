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

// Package natsfollow is the nats-follow reconciler. It follows the rotation of
// the controller's key and of the certificate of the NATS server, from their
// records in the state bucket.
package natsfollow

import (
	"time"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the nats-follow reconciler's definition. osapi dsl reconciler
// spec get lists every option. The watch takes the record of a rotation when
// it comes: the controller switches to its next key when each agent has it,
// and does not wait for NATS, so a run at each interval alone can see only the
// switch.
var Reconciler = reconciler.Register(reconciler.Define(
	"nats-follow",
	"Follows the key of the controller that NATS trusts, and the rotation of the certificate of NATS.",
	reconciler.RunStep,
	reconciler.Kind("NATSTrust"),
	reconciler.Audits(
		"controller_key.next.keep", "controller_key.next.endorse", "controller_key.next.drop",
		"controller_key.switch", "controller_key.trust",
	),
	reconciler.InNATS(),
	reconciler.WatchKeys(reconciler.BucketState, pki.ControllerKeyStateKey, changed),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
))

// changed maps a change of the record of the controller's key to the one key
// of the reconciler, so that a change and a tick are the same run.
func changed(
	string,
	[]byte,
) []string {
	return []string{reconciler.Tick}
}
