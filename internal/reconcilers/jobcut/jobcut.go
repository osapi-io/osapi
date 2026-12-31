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

// Package jobcut is the job-cut reconciler. It writes the audit entry of each
// job that an agent cut at its stop, from the marker that the agent wrote.
package jobcut

import (
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the job-cut reconciler's definition. osapi dsl reconciler
// spec get lists every option. It runs in the leader, so one controller
// writes each entry. An agent host keeps no audit log, so the controller
// writes the entry of the agent.
var Reconciler = reconciler.Register(reconciler.Define(
	"job-cut",
	"Writes the audit entry job.cut of each job that an agent cut at its stop, and counts it in jobs_cut_total.",
	Reconcile,
	reconciler.Kind("CutJob"),
	reconciler.Audits("job.cut"),
	reconciler.Watch(reconciler.BucketJobs, jobclient.CutMarkers),
))
