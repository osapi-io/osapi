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

// Package enrollmentrequests is the enrollment-requests reconciler. It keeps the subscription to
// the enrollment requests of agents. The handler answers each request at once, outside the
// queue.
package enrollmentrequests

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the enrollment-requests reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller, because
// each one has its own subscription, and a pause of it has no meaning: the
// handler continues to answer.
var Reconciler = reconciler.Register(reconciler.Define(
	"enrollment-requests",
	"Keeps the subscription to the enrollment requests that agents send.",
	reconciler.RunStep,
	reconciler.Kind("EnrollmentRequests"),
	reconciler.Audits("agent.enroll.request", "agent.admit"),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
	reconciler.NoPause(),
))
