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

// Package pendingconfirm is the pending-confirm reconciler. It confirms each
// change that an agent reports as pending, such as a netplan change, and
// records the rollback of a change that the rescue of its host rolled back.
package pendingconfirm

import (
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// workers is how many changes the reconciler settles at one time. A confirm
// to a host that the change cut off waits up to the job timeout, 30 s by
// default, so one such host must not hold the confirm of the other hosts
// toward their rescue, 90 s by default and 15 s at the least.
const workers = 32

// Reconciler is the pending-confirm reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in the leader, so one
// controller confirms each change, and it watches the marker of each
// pending change, not each result of each job.
var Reconciler = reconciler.Register(reconciler.Define(
	"pending-confirm",
	"Confirms each change that an agent reports as pending, and records the rollback of a change that the rescue of its host rolled back.",
	Reconcile,
	reconciler.Kind("PendingChange"),
	reconciler.Audits("pending.confirm", "pending.rollback"),
	reconciler.Watch(reconciler.BucketJobs, jobclient.PendingMarkers),
	reconciler.Workers(workers),
))
