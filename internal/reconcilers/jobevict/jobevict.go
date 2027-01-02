// Copyright (c) 2027 John Dewey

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

// Package jobevict is the job-evict reconciler. It removes the oldest finished
// jobs of a full job store, when a write of a job asked for room with a marker.
package jobevict

import (
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// name is the name of the reconciler. Its principal in the audit log is
// reconciler:<name>.
const name = "job-evict"

// Reconciler is the job-evict reconciler's definition. osapi dsl reconciler
// spec get lists every option. It runs in the leader with one worker, so one
// controller removes jobs one time for each marker, also when a write on each
// controller finds the store full.
var Reconciler = reconciler.Register(reconciler.Define(
	name,
	"Removes the oldest finished jobs, a third of the jobs of the job store, when a write of a job found the store full and made the marker job-store-full in the reconcile bucket, then deletes the marker.",
	Reconcile,
	reconciler.Kind("JobStore"),
	reconciler.Audits("job.evict"),
	reconciler.Watch(reconciler.BucketReconcile, bus.JobStoreFullKey),
	reconciler.Workers(1),
))
