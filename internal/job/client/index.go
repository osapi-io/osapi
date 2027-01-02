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
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.

package client

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// indexIdle is how long a watch of the index waits for its first entry.
// After that time with no entry, the watch has read each key: a watch of no
// key sends nothing.
var indexIdle = time.Second

// errWatchEnded is a read of the index whose watches ended before they
// gave each key. The next read starts them again.
var errWatchEnded = errors.New("the watch of the job store ended")

// indexWatches are the patterns of the watches of the index: the records
// and the status events.
var indexWatches = []string{"jobs.>", "status.>"}

// indexed is what the index of the jobs knows of one job.
type indexed struct {
	// rev is the revision of the record, the order in which the jobs were
	// made. written is the time at which the store wrote the record.
	rev     uint64
	written time.Time
	// record tells that the store has the record of the job. ok tells that
	// the record verified, so the fields of the record are set.
	record, ok                          bool
	created, target, subject, operation string
	// expected is the count of the hosts that a broadcast expects.
	expected int
	// hosts is the status of each host of the job with the highest rank.
	hosts map[string]types.AgentJobStatus
	// updated is the time of the newest event, in unix nanoseconds.
	updated int64
	// errAt and err are the newest error of an event.
	errAt int64
	err   string
	// hostAt and hostname are the newest host that answered.
	hostAt   int64
	hostname string
}

// summary is a copy of what the index knows of one job, which a read takes
// out of the lock of the index.
type summary struct {
	id                                  string
	rev                                 uint64
	record, ok                          bool
	created, target, subject, operation string
	status                              types.JobStatus
	hostsExpected, hostsDone            int
	updated                             int64
	err, hostname                       string
}

// jobIndex is the index of the jobs of the job store, in the memory of the
// controller. Two watches of the store fill it: one of the records, jobs.>,
// and one of the status events, status.>. Each entry is read one time. Thus
// the job list, the counts, the timeline and the eviction read no list of
// the keys of the store.
type jobIndex struct {
	mu   sync.Mutex
	jobs map[string]*indexed
	// maxAge is the TTL of the store, 0 for none.
	maxAge time.Duration
	// gen counts each start of the watches, so the entries of a watch that
	// stopped do not go in the index of the next.
	gen int
	// running tells that the watches run. waiting is the count of the
	// watches that did not read each key yet, and ready closes at 0.
	running bool
	waiting int
	ready   chan struct{}
	// revs is the revision of the newest entry that each watch of
	// indexWatches applied. moved, when a read waits for revs, closes at the
	// next entry.
	revs  []uint64
	moved chan struct{}
	// stop ends the watches.
	stop context.CancelFunc
}

// follow starts the watches of the index, when they do not run, on an
// empty index. The end of ctx does not stop them: they run after the read
// that starts them.
func (c *Client) follow(
	ctx context.Context,
) error {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.running {
		return nil
	}
	info, err := c.natsClient.StreamInfo(ctx, "KV_"+c.jobsBucket)
	if err != nil {
		return fmt.Errorf("read the config of the job store: %w", err)
	}
	watchCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	var watches []<-chan jetstream.KeyValueEntry
	for _, pattern := range indexWatches {
		ch, err := c.natsClient.KVWatch(watchCtx, c.jobsBucket, pattern)
		if err != nil {
			stop()

			return fmt.Errorf("watch the job store: %w", err)
		}
		watches = append(watches, ch)
	}
	x.gen++
	x.jobs, x.maxAge = map[string]*indexed{}, info.Config.MaxAge
	x.running, x.waiting, x.ready, x.stop = true, len(watches), make(chan struct{}), stop
	x.revs = make([]uint64, len(watches))
	for i, ch := range watches {
		go c.drain(x.gen, i, ch, indexIdle)
	}

	return nil
}

// drain puts each entry of updates, the watch of indexWatches[watch], in
// the index of gen, until updates closes. The watch has read each key at
// the entry with no entry after it, or after wait when no entry came.
func (c *Client) drain(
	gen int,
	watch int,
	updates <-chan jetstream.KeyValueEntry,
	wait time.Duration,
) {
	idle := time.After(wait)
	got, read := false, false
	for {
		select {
		case entry, ok := <-updates:
			if !ok {
				c.ended(gen)

				return
			}
			got = true
			if err := c.apply(gen, entry); err != nil {
				c.logger.Warn("an entry of the job store is not in the index",
					slog.String("key", entry.Key()), slog.String("error", err.Error()))
			}
			c.reached(gen, watch, entry.Revision())
			if !read && entry.Delta() == 0 {
				read = true
				c.read(gen)
			}
		case <-idle:
			if !got && !read {
				read = true
				c.read(gen)
			}
		}
	}
}

// read records that one watch of gen read each key.
func (c *Client) read(
	gen int,
) {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.gen {
		return
	}
	x.waiting--
	if x.waiting == 0 {
		close(x.ready)
	}
}

// reached records that the watch of gen at watch applied the entry at
// rev, and wakes each read that waits for the index to move.
func (c *Client) reached(
	gen int,
	watch int,
	rev uint64,
) {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.gen {
		return
	}
	x.revs[watch] = max(x.revs[watch], rev)
	x.wake()
}

// wake ends the wait of each read that waits for the index to move. The
// caller holds x.mu.
func (x *jobIndex) wake() {
	if x.moved != nil {
		close(x.moved)
		x.moved = nil
	}
}

// caughtUp waits until each watch of the index applied the newest entry of
// the store that it watches, so that a read of the index has each job and
// each event that the store had when caughtUp started. A watch gives an
// entry some time after the store wrote it. Thus a job that was just
// written and finished can be in the store and not yet in the index. The
// wait ends at the timeout of the client.
func (c *Client) caughtUp(
	ctx context.Context,
) error {
	if err := c.follow(ctx); err != nil {
		return err
	}
	want := make([]uint64, len(indexWatches))
	for i, pattern := range indexWatches {
		msg, err := c.natsClient.StreamLastMsg(
			ctx, "KV_"+c.jobsBucket, "$KV."+c.jobsBucket+"."+pattern,
		)
		switch {
		case errors.Is(err, jetstream.ErrMsgNotFound):
		case err != nil:
			return fmt.Errorf("read the newest entry of the job store: %w", err)
		default:
			want[i] = msg.Sequence
		}
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	x := &c.index
	for {
		x.mu.Lock()
		if !x.running {
			x.mu.Unlock()

			return errWatchEnded
		}
		behind := false
		for i, rev := range want {
			behind = behind || x.revs[i] < rev
		}
		if !behind {
			x.mu.Unlock()

			return nil
		}
		if x.moved == nil {
			x.moved = make(chan struct{})
		}
		moved := x.moved
		x.mu.Unlock()
		select {
		case <-moved:
		case <-ctx.Done():
			return fmt.Errorf("wait for the index of the jobs: %w", ctx.Err())
		}
	}
}

// ended records that a watch of gen stopped, and stops the other. The next
// follow starts both again.
func (c *Client) ended(
	gen int,
) {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen == x.gen && x.running {
		x.stop()
		x.running = false
		c.logger.Warn("the watch of the job store ended", slog.String("bucket", c.jobsBucket))
		// A read that waits for the keys does not wait for a watch that
		// ended: it fails, and the next read starts the watches again.
		if x.waiting > 0 {
			x.waiting = 0
			close(x.ready)
		}
		x.wake()
	}
}

// apply puts entry in the index of gen: a record, or a status event,
// status.<id>.<event>.<machine ID>.<unix nanoseconds>. A record that goes takes
// its job out of the index. An event that goes changes nothing, as the
// record of its job goes with it. An event whose time or value does not
// parse is the error, and changes nothing.
func (c *Client) apply(
	gen int,
	entry jetstream.KeyValueEntry,
) error {
	key := entry.Key()
	put := entry.Operation() == jetstream.KeyValuePut
	if id, ok := strings.CutPrefix(key, "jobs."); ok {
		var data map[string]interface{}
		var err error
		if put {
			// The check of the signature is out of the lock of the index.
			data, err = c.jobRecord(id, entry.Value())
		}
		c.putRecord(gen, id, put, entry, data, err)

		return nil
	}
	parts := strings.SplitN(key, ".", 5)
	if !put || len(parts) < 5 || parts[0] != "status" {
		return nil
	}
	at, err := strconv.ParseInt(parts[4], 10, 64)
	if err != nil {
		return fmt.Errorf("the time of the event: %w", err)
	}
	event, host := types.AgentJobStatus(parts[2]), parts[3]
	var value struct {
		Hostname string `json:"hostname"`
		Data     struct {
			Error string `json:"error"`
		} `json:"data"`
	}
	switch event {
	case types.AgentJobStatusCompleted, types.AgentJobStatusFailed,
		types.AgentJobStatusNotFound, types.AgentJobStatusSkipped:
		if err := json.Unmarshal(entry.Value(), &value); err != nil {
			return fmt.Errorf("the value of the event: %w", err)
		}
	}

	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.gen {
		return nil
	}
	j := x.entry(parts[1])
	j.updated = max(j.updated, at)
	if host == apiHost {
		return nil
	}
	if cur, ok := j.hosts[host]; !ok || job.StatusPriority[event] > job.StatusPriority[cur] {
		j.hosts[host] = event
	}
	if value.Data.Error != "" && event != types.AgentJobStatusCompleted && at >= j.errAt {
		j.errAt, j.err = at, value.Data.Error
	}
	if event != types.AgentJobStatusSkipped && value.Hostname != "" && at >= j.hostAt {
		j.hostAt, j.hostname = at, value.Hostname
	}

	return nil
}

// putRecord puts the record of the job id in the index of gen, from entry
// and data, its verified fields, or takes the job out when put is false.
func (c *Client) putRecord(
	gen int,
	id string,
	put bool,
	entry jetstream.KeyValueEntry,
	data map[string]interface{},
	verifyErr error,
) {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.gen {
		return
	}
	if !put {
		delete(x.jobs, id)

		return
	}
	j := x.entry(id)
	j.record, j.rev, j.written, j.ok = true, entry.Revision(), entry.Created(), verifyErr == nil
	if verifyErr != nil {
		return
	}
	j.created = getStringField(data, keyCreated)
	j.target = getStringField(data, keyTarget)
	j.subject = getStringField(data, keySubject)
	if op, ok := data[keyOperation].(map[string]interface{}); ok {
		j.operation = getStringField(op, "type")
	}
	expected, _ := data[keyExpected].([]interface{})
	j.expected = len(expected)
}

// entry is the job of id in the index, which it makes when the index has
// none. The caller holds x.mu.
func (x *jobIndex) entry(
	id string,
) *indexed {
	j, ok := x.jobs[id]
	if !ok {
		j = &indexed{hosts: map[string]types.AgentJobStatus{}}
		x.jobs[id] = j
	}

	return j
}

// jobs is a summary of each job of the index that keep accepts, newest
// first, after the watches read each key of the store. A job whose record
// is older than the TTL of the store leaves the index: the store removed it
// with no event.
func (c *Client) jobs(
	ctx context.Context,
	keep func(summary) bool,
) ([]summary, error) {
	if err := c.follow(ctx); err != nil {
		return nil, err
	}
	x := &c.index
	x.mu.Lock()
	ready, gen := x.ready, x.gen
	x.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, fmt.Errorf("read the index of the jobs: %w", ctx.Err())
	}

	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.gen || !x.running {
		return nil, errWatchEnded
	}
	now := nowFn()
	out := make([]summary, 0, len(x.jobs))
	for id, j := range x.jobs {
		last := j.written
		if !j.record {
			last = time.Unix(0, j.updated)
		}
		if x.maxAge > 0 && now.Sub(last) > x.maxAge {
			delete(x.jobs, id)

			continue
		}
		if s := j.summary(id); keep(s) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b summary) int {
		return cmp.Or(cmp.Compare(b.rev, a.rev), strings.Compare(a.id, b.id))
	})

	return out, nil
}

// summary is a copy of j, the entry of id, with the status of the job and
// its counts of hosts, as countHosts and jobStatusOf give them.
func (j *indexed) summary(
	id string,
) summary {
	s := summary{
		id: id, rev: j.rev, record: j.record, ok: j.ok, created: j.created,
		target: j.target, subject: j.subject, operation: j.operation,
		status: jobStatusOf(j.hosts), updated: j.updated, hostname: j.hostname,
	}
	for _, st := range j.hosts {
		if job.StatusPriority[st] >= job.StatusPriority[types.AgentJobStatusFailed] {
			s.hostsDone++
		}
	}
	switch {
	case !job.IsBroadcastTarget(j.target):
		s.hostsExpected = 1
	case j.expected > 0:
		s.hostsExpected = j.expected
	default:
		s.hostsExpected = len(j.hosts)
	}
	switch s.status {
	case types.JobStatusFailed, types.JobStatusSkipped, types.JobStatusNotFound:
		s.err = j.err
	}

	return s
}

// forget takes the jobs ids out of the index, after the store removed
// them.
func (c *Client) forget(
	ids []string,
) {
	x := &c.index
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, id := range ids {
		delete(x.jobs, id)
	}
}

// queued is the job of s with no read: the fields of the index, and the
// type of its operation.
func (s summary) queued() *job.QueuedJob {
	qj := &job.QueuedJob{
		ID: s.id, Status: s.status, Created: s.created, Subject: s.subject,
		Target: s.target, Hostname: s.hostname, Error: s.err,
		HostsExpected: s.hostsExpected, HostsDone: s.hostsDone,
	}
	if s.updated > 0 {
		qj.UpdatedAt = time.Unix(0, s.updated).UTC().Format(time.RFC3339Nano)
	}
	if s.operation != "" {
		qj.Operation = map[string]interface{}{"type": s.operation}
	}

	return qj
}

// FollowJobs starts the watches of the index of the jobs, or starts them
// again after one ended, in a job.index span with the count of the jobs
// in the index. The job-index reconciler runs it, so the index follows the
// store also when nobody reads it.
func (c *Client) FollowJobs(
	ctx context.Context,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.index")
	defer span.End()
	err := c.follow(ctx)
	x := &c.index
	x.mu.Lock()
	span.SetAttributes(attribute.Int("osapi.job.indexed", len(x.jobs)))
	x.mu.Unlock()

	return opspan.Status(span, err)
}

// FailedJobs gives fn each failed and partly failed job, at the time of
// its newest event, newest first, until fn returns false: each job older
// than before, in unix nanoseconds, or each job when before is 0. It reads
// the index, not the store. It is a job.failed span.
func (c *Client) FailedJobs(
	ctx context.Context,
	before int64,
	fn func(*job.QueuedJob) bool,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "job.failed")
	defer span.End()
	jobs, err := c.jobs(ctx, func(s summary) bool {
		return s.ok && (s.status == types.JobStatusFailed ||
			s.status == types.JobStatusPartialFailure) &&
			(before == 0 || s.updated < before)
	})
	if err != nil {
		return opspan.Status(span, err)
	}
	slices.SortStableFunc(jobs, func(a, b summary) int { return cmp.Compare(b.updated, a.updated) })
	for _, s := range jobs {
		if !fn(s.queued()) {
			break
		}
	}

	return nil
}
