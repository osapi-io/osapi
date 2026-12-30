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

// Package conditions is the conditions reconciler. It sends a notification
// when a condition of a component starts or ends, and when the heartbeat
// of a component expires or comes back.
package conditions

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the conditions reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in the leader, and keeps
// what it sent in the reconcile bucket, so a new leader does not send each
// notification again. The tick of each term, and each 10 minutes after it,
// reads the registry key of each record again: a key whose TTL ended is not
// in the watch.
var Reconciler = reconciler.Register(reconciler.Define(
	"conditions",
	"Sends a notification when a condition of an agent, a controller or a NATS server starts or ends, and when its heartbeat expires.",
	Reconcile,
	reconciler.Kind("ComponentConditions"),
	reconciler.NoAudit(
		"sends a notification of a condition, and changes no state of osapi or of a host",
	),
	reconciler.Watch(reconciler.BucketRegistry, ">"),
	reconciler.Every(10*time.Minute),
))
