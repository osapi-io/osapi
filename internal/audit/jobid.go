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

package audit

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// jobIDSinkKey is the context key the sink is carried under.
type jobIDSinkKey struct{}

// jobIDSink collects the jobs a single request created. The audit middleware puts
// one in the request context before the handler runs, and the job client fills it
// in as it dispatches, which is how an entry learns a job ID without thirty
// handlers each remembering to report one.
//
// The job client also gives it the steps of each host that answers the job,
// so an entry records the chain of behavior calls that the request made.
//
// It is mutable state shared between the request goroutine and whatever the
// client does, so it is guarded.
type jobIDSink struct {
	mu    sync.Mutex
	id    string
	steps map[string][]types.Step
}

// WithJobIDSink returns a context that collects the job ID a request creates.
func WithJobIDSink(
	ctx context.Context,
) context.Context {
	return context.WithValue(ctx, jobIDSinkKey{}, &jobIDSink{})
}

// RecordJobID notes the job a request created. Called by the job client for every
// dispatch. A context with no sink, such as that of a background task, an
// agent or a test, is left alone.
//
// The first job wins. A broadcast is one job across many agents, and a request
// that somehow dispatches twice is better described by the job it started with
// than by the last one it happened to make.
func RecordJobID(
	ctx context.Context,
	jobID string,
) {
	sink, ok := ctx.Value(jobIDSinkKey{}).(*jobIDSink)
	if !ok || jobID == "" {
		return
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	if sink.id == "" {
		sink.id = jobID
	}
}

// JobIDFrom returns the job a request created, or the empty string when it
// created none.
func JobIDFrom(
	ctx context.Context,
) string {
	sink, ok := ctx.Value(jobIDSinkKey{}).(*jobIDSink)
	if !ok {
		return ""
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	return sink.id
}

// RecordSteps notes the steps of one host that answered the job of a request.
// Called by the job client for each response that it collects, also when the
// job failed on the host. Only the steps of the job that RecordJobID recorded
// are kept, and a context with no sink is left alone.
func RecordSteps(
	ctx context.Context,
	jobID string,
	hostname string,
	steps []types.Step,
) {
	sink, ok := ctx.Value(jobIDSinkKey{}).(*jobIDSink)
	if !ok || len(steps) == 0 {
		return
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	if sink.id == "" || sink.id != jobID {
		return
	}

	if sink.steps == nil {
		sink.steps = make(map[string][]types.Step)
	}
	sink.steps[hostname] = steps
}

// RecordStep notes a step that a request made itself, with no job, on the
// host with hostname: the controller's write of a key that a host applies,
// such as the config of an agent, with its version as the target. A request
// that created a job keeps only the steps of the job, and a context with no
// sink is left alone.
func RecordStep(
	ctx context.Context,
	hostname string,
	step types.Step,
) {
	sink, ok := ctx.Value(jobIDSinkKey{}).(*jobIDSink)
	if !ok {
		return
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	if sink.id != "" {
		return
	}

	if sink.steps == nil {
		sink.steps = make(map[string][]types.Step)
	}
	sink.steps[hostname] = append(sink.steps[hostname], step)
}

// MaxHostSteps is the most hosts whose steps an entry keeps, the failed
// first. The entry names the job, and the job keeps the steps of each host,
// so the entry of a broadcast to many hosts stays within a NATS message.
const MaxHostSteps = 20

// The results of a host in the counts of an entry.
const (
	HostChanged   = "changed"
	HostUnchanged = "unchanged"
	HostFailed    = "failed"
)

// StepsFrom returns the steps of at most MaxHostSteps hosts that answered
// the job of a request, the failed first, then by hostname, and the count
// of each host by result. Both are nil when no host made a call.
func StepsFrom(
	ctx context.Context,
) ([]HostSteps, map[string]int) {
	sink, ok := ctx.Value(jobIDSinkKey{}).(*jobIDSink)
	if !ok {
		return nil, nil
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	if len(sink.steps) == 0 {
		return nil, nil
	}

	counts := make(map[string]int, 3)
	hosts := make([]HostSteps, 0, len(sink.steps))
	for hostname, steps := range sink.steps {
		counts[hostResult(steps)]++
		hosts = append(hosts, HostSteps{Hostname: hostname, Steps: steps})
	}
	slices.SortFunc(hosts, func(a, b HostSteps) int {
		af, bf := hostResult(a.Steps) == HostFailed, hostResult(b.Steps) == HostFailed
		if af != bf {
			if af {
				return -1
			}

			return 1
		}

		return strings.Compare(a.Hostname, b.Hostname)
	})

	return hosts[:min(len(hosts), MaxHostSteps)], counts
}

// hostResult is the result of the steps of one host: failed when a step
// failed, changed when a step changed the host, else unchanged.
func hostResult(
	steps []types.Step,
) string {
	result := HostUnchanged
	for _, st := range steps {
		if st.Error != "" {
			return HostFailed
		}
		if st.Changed != nil && *st.Changed {
			result = HostChanged
		}
	}

	return result
}
