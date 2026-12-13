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

package rescue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// MinDelay and MaxDelay bound the rescue delay that a change asks for: less
// than MinDelay leaves the controller no time to confirm, and more than
// MaxDelay outlives the 15 minutes of a job.
const (
	MinDelay = 15 * time.Second
	MaxDelay = 10 * time.Minute
)

// ErrDelay is a rescue delay that is not a duration from MinDelay to
// MaxDelay.
var ErrDelay = errors.New("the rescue delay is a duration from 15s to 10m")

// Delay sets the rescue delay of the job of ctx to after, such as 2m, for a
// change that asks for its own. An empty after keeps the agent's delay. It
// checks after outside a job too, so a caller refuses a bad one before it
// changes anything.
func Delay(
	ctx context.Context,
	after string,
) error {
	if after == "" {
		return nil
	}
	if !ValidDelay(after) {
		return fmt.Errorf("rescue_after %q: %w", after, ErrDelay)
	}
	// ValidDelay parsed it.
	//nolint:errcheck // see above
	d, _ := time.ParseDuration(after)
	if j := FromContext(ctx); j != nil {
		j.mu.Lock()
		if !j.began {
			j.Delay = d
		}
		j.mu.Unlock()
	}

	return nil
}

// ValidDelay reports whether after is a rescue delay that a change can ask
// for: a duration from MinDelay to MaxDelay. The rescue_after rule of the
// network writes checks it at the API, before a job exists.
func ValidDelay(
	after string,
) bool {
	d, err := time.ParseDuration(after)

	return err == nil && d >= MinDelay && d <= MaxDelay
}

// Job is the job that a change runs in, which the agent puts in the context
// of each job. A behavior whose change can cut the host off calls Begin
// before it makes the change.
type Job struct {
	// ID is the job.
	ID string
	// Hostname is the host the job runs on.
	Hostname string
	// Delay is how long the change stays pending before the rescue.
	Delay time.Duration
	// Store keeps the snapshot.
	Store *Store
	// OnBegin is called one time, after the snapshot and the timer, before
	// the change: the agent acknowledges the job's message there, so NATS
	// does not send it again when the change cuts the agent off.
	OnBegin func()

	mu       sync.Mutex
	began    bool
	aborted  bool
	files    []File
	rescueAt time.Time
	follows  string
}

type jobKey struct{}

// WithJob is ctx with j.
func WithJob(
	ctx context.Context,
	j *Job,
) context.Context {
	return context.WithValue(ctx, jobKey{}, j)
}

// FromContext is the job of ctx, or nil outside a job that can be pending,
// such as an example of a behavior.
func FromContext(
	ctx context.Context,
) *Job {
	j, _ := ctx.Value(jobKey{}).(*Job)

	return j
}

// Begin makes the change of behavior pending: it writes the snapshot of
// files and starts the rescue unit, which keeps its own copy of the files
// before the change. A second call in the same job adds to the first change.
func (j *Job) Begin(
	ctx context.Context,
	behavior string,
	summary string,
	files []File,
) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.began {
		if err := j.Store.Extend(ctx, j.ID, files); err != nil {
			return err
		}
		j.files = append(j.files, files...)

		return nil
	}
	now := j.Store.Now().UTC()
	c := Change{
		JobID:    j.ID,
		Hostname: j.Hostname,
		Behavior: behavior,
		Summary:  summary,
		Started:  now,
		RescueAt: now.Add(j.Delay),
		Files:    files,
	}
	if err := j.Store.Begin(ctx, c); err != nil {
		return err
	}
	j.began = true
	j.files = append(j.files, files...)
	j.rescueAt = c.RescueAt
	if j.OnBegin != nil {
		j.OnBegin()
	}

	return nil
}

// PendingFor is the change of another job that holds path, or false: a change
// that is pending, or whose confirm or rescue did not finish.
// A behavior that finds one does not change path: a second change would
// take the snapshot of a file that the first one wrote, and its rescue
// would put the first change back. When the store cannot be read, the
// behavior cannot tell, and the error makes it change nothing.
func (j *Job) PendingFor(
	path string,
) (Change, bool, error) {
	changes, err := j.Store.Held()
	if err != nil {
		return Change{}, false, fmt.Errorf("read the pending changes: %w", err)
	}
	for _, c := range changes {
		if c.JobID == j.ID {
			continue
		}
		for _, f := range c.Files {
			if f.Path == path {
				return c, true, nil
			}
		}
	}

	return Change{}, false, nil
}

// Follow makes the job a follower of the pending change c, for a job that
// repeats it: the job changes nothing and waits for c, which the confirm
// completes it with and the rescue fails it with. The agent records the
// follower in the store with Store.Follow, after it writes the pending result.
func (j *Job) Follow(
	c Change,
) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.follows = c.JobID
	j.rescueAt = c.RescueAt
}

// Follows is the pending job that the job waits for, or an empty string.
func (j *Job) Follows() string {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.follows
}

// Began is whether the job made a pending change.
func (j *Job) Began() bool {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.began
}

// RescueAt is when the rescue rolls the change of the job back.
func (j *Job) RescueAt() time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.rescueAt
}

// Abort rolls the change of the job back at once, when a step of the change
// failed. The job then reports the failure, and is not pending.
func (j *Job) Abort(
	ctx context.Context,
	reason string,
) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.began {
		return nil
	}
	j.began = false
	j.aborted = true

	return j.Store.Abort(ctx, j.ID, reason)
}

// Aborted is whether the job rolled its change back at once. The agent then
// drops the pending records of Files.
func (j *Job) Aborted() bool {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.aborted
}

// Files is each file that the change of the job touches.
func (j *Job) Files() []File {
	j.mu.Lock()
	defer j.mu.Unlock()

	return append([]File(nil), j.files...)
}
