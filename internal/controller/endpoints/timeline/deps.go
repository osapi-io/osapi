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

package timeline

import (
	"context"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the timeline group's handlers use: the four records that a
// list reads, and the hostnames of the machine IDs.
type Deps struct {
	// Store reads the audit log. Nil when nats.audit.stream is not set: the
	// list then has no audit event.
	Store Store
	// Jobs reads the timelines of the agents and the jobs.
	Jobs Jobs
	// Reconcilers reads the results of the reconcilers. Nil on a controller
	// that runs no reconcilers: the list then has no reconciler event.
	Reconcilers Reconcilers
	// Hostnames is the hostname of each machine ID that the agents and the
	// admission records know. Nil names none.
	Hostnames func(ctx context.Context) map[string]string
}

// Store reads the entries of the audit log, newest first.
type Store interface {
	Scan(ctx context.Context, before uint64, fn func(audit.Entry) bool) error
}

// Jobs is the part of the job client that the timeline group uses.
type Jobs interface {
	TimelineEvents(ctx context.Context, before int64, fn func(job.TimelineEvent) bool) error
	ListJobs(
		ctx context.Context,
		statusFilter types.JobStatus,
		writes bool,
		limit int,
		offset int,
		keep func(target string) bool,
	) (*client.ListJobsResult, error)
	GetJobStatus(ctx context.Context, jobID string) (*job.QueuedJob, error)
}

// Reconcilers reads the last result of each key of each reconciler, and the
// timeline of one reconciler, newest first.
type Reconcilers interface {
	Results(ctx context.Context) ([]reconciler.NamedResult, error)
	Timeline(ctx context.Context, name string) ([]reconciler.KeyResult, error)
}
