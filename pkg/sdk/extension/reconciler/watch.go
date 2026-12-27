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
	"fmt"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Bucket is a KV bucket of osapi that a reconciler watches. The manager
// gives it the namespace of the fleet.
type Bucket string

// The buckets of osapi that a reconciler can watch.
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
)

// Tick is the key that an Every source puts in the queue.
const Tick = reconciler.Tick

// Watch puts each key of bucket that matches pattern in the queue when it
// changes, and each one at the start.
func Watch(
	bucket Bucket,
	pattern string,
) Option {
	return Option{reconciler.Watch(reconciler.Bucket(bucket), pattern)}
}

// WatchKeys is Watch, with keys, which maps each key of bucket that changes,
// with its value, to the keys that go in the queue in its place: such as
// the key of a spec to the key of each host that the spec names.
func WatchKeys(
	bucket Bucket,
	pattern string,
	keys func(key string, value []byte) []string,
) Option {
	return Option{reconciler.WatchKeys(reconciler.Bucket(bucket), pattern, keys)}
}

// Allows are the permissions of the principal of the reconciler,
// reconciler:<name>. Fix refuses a method of a behavior whose permission
// is not here.
func Allows(
	perms ...types.Permission,
) Option {
	return Option{reconciler.Allows(perms...)}
}

// ErrEnded is a reconcile that cannot succeed until its desired state
// changes. The key does not run again with a backoff.
var ErrEnded = reconciler.ErrEnded

// Ended is err as a reconcile that cannot succeed until its desired state
// changes.
func Ended(
	err error,
) error {
	return reconciler.Ended(err)
}

// Fixed is the answer of a fix: its job, and the row of each host.
type Fixed struct {
	// JobID is the ID of the job of the fix.
	JobID string `json:"job_id"`
	// Results is the row of each host that the job ran on.
	Results []map[string]any `json:"results"`
}

// Fix runs method of b on target with input, for the reconcile r, as the
// API runs it for a person. It refuses a method whose permission Allows
// does not have, validates input with the validate tags of b, and writes
// an audit entry with the principal of the reconciler. An input that b
// refuses, a thing that is not found or not managed, and a host that skips
// the method end the key (ErrEnded).
func Fix(
	ctx context.Context,
	r Request,
	b *behavior.Behavior,
	method string,
	target string,
	input any,
) (Fixed, error) {
	def := internalbehavior.Lookup(b.Name())
	if def == nil {
		return Fixed{}, Ended(fmt.Errorf("no behavior %s", b.Name()))
	}
	out, err := reconciler.Fix(ctx, r.in, def, method, target, input)

	return Fixed(out), err
}
