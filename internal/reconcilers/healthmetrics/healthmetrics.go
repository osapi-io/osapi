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

// Package healthmetrics is the health-metrics reconciler. It keeps the cache
// of the metrics that the health endpoint reads, so a request of the health
// never waits for NATS.
package healthmetrics

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the health-metrics reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller, because
// each one answers the health from its own cache.
var Reconciler = reconciler.Register(reconciler.Define(
	"health-metrics",
	"Refreshes the cache of the metrics that the health endpoint reads.",
	reconciler.RunStep,
	reconciler.Kind("HealthMetrics"),
	reconciler.NoAudit(
		"refreshes the metrics of the health of the controller, which only report a state",
	),
	reconciler.Every(15*time.Second),
	reconciler.Each(),
	reconciler.Deadline(time.Minute),
))
