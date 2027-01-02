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

package reconciler

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// Mode is where a reconciler runs: in the one controller that holds its
// lease, or in each controller.
type Mode string

const (
	// ModeLeader runs the reconciler only in the controller that holds its
	// lease. It is the default.
	ModeLeader Mode = "leader"
	// ModeEach runs the reconciler in each controller, for a cache that
	// each process keeps in memory.
	ModeEach Mode = "each"
)

// Process is the process of osapi that runs a reconciler.
type Process string

const (
	// ProcessController runs the reconciler in the controller. It is the
	// default.
	ProcessController Process = "controller"
	// ProcessAgent runs the reconciler in each agent.
	ProcessAgent Process = "agent"
	// ProcessNATS runs the reconciler in the NATS server.
	ProcessNATS Process = "nats"
)

// Bucket is a KV bucket of osapi that a reconciler watches. The manager
// turns it into the name of the bucket under the namespace.
type Bucket string

const (
	// BucketRegistry is the registry, where each component registers.
	BucketRegistry Bucket = "registry"
	// BucketEnrollment is the enrollment bucket of the controller.
	BucketEnrollment Bucket = "enrollment"
	// BucketState is the state bucket of the agents.
	BucketState Bucket = "state"
	// BucketJobs is the bucket of the jobs and their answers.
	BucketJobs Bucket = "jobs"
	// BucketCluster is the bucket of the Cluster spec.
	BucketCluster Bucket = "cluster"
	// BucketReconcile is the reconcile bucket, where a process writes a
	// marker that a reconciler of the controller acts on, such as the marker
	// of a full job store.
	BucketReconcile Bucket = "reconcile"
)

// Outcome is how a reconcile of a key ended.
type Outcome string

const (
	// OutcomeDone is a key whose observed state equals its desired state.
	OutcomeDone Outcome = "done"
	// OutcomeRequeue is a key that the reconciler asked to see again after
	// a time.
	OutcomeRequeue Outcome = "requeue"
	// OutcomeError is a key whose reconcile failed. It runs again after a
	// backoff.
	OutcomeError Outcome = "error"
	// OutcomeEnded is a key whose reconcile cannot succeed until its
	// desired state changes, such as an input that the behavior refuses.
	OutcomeEnded Outcome = "ended"
)

// Result is what a reconcile asks the framework to do with its key.
type Result struct {
	// RequeueAfter puts the key in the queue again after this time. Zero
	// is done. With an error, the key runs again after the backoff, or after
	// this time when it is shorter.
	RequeueAfter time.Duration
	// Forget drops the key: the desired state no longer names it. The
	// framework forgets it and removes its result, so the resync does not
	// run it again. A source that puts it in the queue again brings it
	// back.
	Forget bool
	// Note is what the handler tells a person about the key, such as
	// "pending removal". The result of the key has it, also with an error.
	Note string
	// Revision is the revision of the desired state that the handler read, or 0
	// for a reconciler whose desired state has none. The result of the key has
	// it, also with an error, so a writer of the state can wait for the key.
	Revision uint64
}

// Request is one reconcile: the key, and the reconciler that runs it.
// reconciler.Fix reads it.
type Request struct {
	// Key is the key that the reconcile fixes, such as a key of a bucket.
	Key string
	def *Definition
	env *fixEnv
}

// Source is what puts keys in the queue of a reconciler.
type Source struct {
	// Bucket and Pattern are a watch of a bucket: each key that changes
	// goes in the queue.
	Bucket  Bucket `json:"bucket,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	// Keys maps a key of the bucket that changed, with its value, or nil
	// for a delete, to the keys that go in the queue in its place. Mapped
	// says that it has one, for dsl reconciler get.
	Keys   func(key string, value []byte) []string `json:"-"`
	Mapped bool                                    `json:"mapped,omitempty"`
	// Every puts the key Tick in the queue at this interval.
	Every time.Duration `json:"every,omitempty"`
	// Once puts the key Tick in the queue one time, at the start.
	Once bool `json:"once,omitempty"`
}

// Status is the status of a reconciler, which the manager keeps in the
// reconcile bucket.
type Status struct {
	Name string `json:"name"`
	// Does is what it does, from its definition. The bucket does not keep it.
	Does    string  `json:"-"`
	Kind    string  `json:"kind"`
	Process Process `json:"process"`
	Mode    Mode    `json:"mode"`
	Leader  string  `json:"leader"`
	Paused  bool    `json:"paused"`
	// NoPause is a reconciler that refuses a pause.
	NoPause bool `json:"no_pause,omitempty"`
	Queue   int  `json:"queue"`
	Keys    int  `json:"keys"`
	// Ready is the keys whose last outcome is done, at most Keys.
	Ready   int       `json:"ready"`
	LastRun time.Time `json:"last_run,omitzero"`
	// LastErr is the error of the first key, by name, whose last outcome is
	// error or ended.
	LastErr string    `json:"last_error,omitempty"`
	Updated time.Time `json:"updated,omitzero"`
	// Host is the host of the process whose status this is.
	Host string `json:"host,omitempty"`
	// Hosts is the status on each host that runs a reconciler in ModeEach, by
	// host: of each controller, each agent or each NATS server. The manager
	// fills it when it reads.
	Hosts []Status `json:"hosts,omitempty"`
}

// KeyResult is the result of the last reconcile of one key.
type KeyResult struct {
	Key string `json:"key"`
	// Host is the host of the process that ran the reconcile.
	Host    string  `json:"host,omitempty"`
	Outcome Outcome `json:"outcome"`
	// Note is the Note of the Result.
	Note string `json:"note,omitempty"`
	// Revision is the Revision of the Result.
	Revision uint64    `json:"revision,omitempty"`
	Error    string    `json:"error,omitempty"`
	Retries  int       `json:"retries"`
	Time     time.Time `json:"time"`
}

// KV is the access to NATS that the manager uses. A *natsclient.Client is
// one.
type KV interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVCreate(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVUpdate(
		ctx context.Context,
		bucket string,
		key string,
		value []byte,
		revision uint64,
	) (uint64, error)
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	KVWatch(
		ctx context.Context,
		bucket string,
		pattern string,
		opts ...jetstream.WatchOpt,
	) (<-chan jetstream.KeyValueEntry, error)
}
