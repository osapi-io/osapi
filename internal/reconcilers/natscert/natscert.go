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

// Package natscert is the nats-cert reconciler. It takes the rotation of the
// NATS server's certificate one step at a time: it takes the offer of NATS,
// writes the switch when the agents are ready, and writes the record of the
// switch when NATS serves the next certificate.
package natscert

import (
	"time"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the nats-cert reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in the leader only: it
// writes only records, which each controller reads, and NATS changes its
// own files. The record and the offer are its sources, and an Every source
// of 10 seconds is the clock of the grace period, because the resync of the
// framework is one minute at the least. Each key steps the one rotation.
var Reconciler = reconciler.Register(reconciler.Define(
	"nats-cert",
	"Takes the rotation of the NATS server's certificate one step: the offer of NATS, the switch when each agent that the rotation waits for trusts the next certificate or the grace period ended, and the record of the switch when NATS serves it.",
	Reconcile,
	reconciler.Kind("NATSCert"),
	reconciler.Audits("cert.create", "cert.switch", "cert.rotate"),
	reconciler.Watch(reconciler.BucketState, pki.NATSCertStateKey),
	reconciler.Watch(reconciler.BucketState, pki.NATSCertOfferKey),
	reconciler.Every(10*time.Second),
))
