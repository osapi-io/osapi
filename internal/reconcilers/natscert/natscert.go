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

// Package natscert is the nats-cert reconciler. It switches the NATS server
// to its next certificate when a rotation is ready.
package natscert

import (
	"time"

	"github.com/osapi-io/osapi/internal/reconciler"
)

// Reconciler is the nats-cert reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller: the
// certificate of the NATS server is a file on the host of a controller.
// Its one key, tick, comes from an Every source, because the resync of the
// framework is one minute at the least.
var Reconciler = reconciler.Register(reconciler.Define(
	"nats-cert",
	"Switches the NATS server to its next certificate when each agent that the rotation waits for trusts it, or the grace period ended.",
	Reconcile,
	reconciler.Kind("NATSCert"),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
))
