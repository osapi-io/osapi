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
	"log/slog"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/dave/jennifer/jen"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
)

// NewRequest is a request of key for def, whose fix sends jobs with jobs
// and writes audit entries to w, for testing Fix.
func NewRequest(
	key string,
	def *Definition,
	jobs dispatch.JobClient,
	w audit.Writer,
	log *slog.Logger,
) Request {
	return Request{Key: key, def: def, env: &fixEnv{jobs: jobs, audit: w, log: log}}
}

// SetWaits shortens the waits of the lease and the runner, for testing.
func SetWaits(
	renew time.Duration,
	expire time.Duration,
	rewatch time.Duration,
	pending time.Duration,
) {
	leaseRenew, leaseExpire, rewatchDelay, pendingWait = renew, expire, rewatch, pending
}

// SetStopWait shortens the wait of Stop, for testing.
func SetStopWait(
	d time.Duration,
) {
	stopWait = d
}

// ResetStopWait puts the real wait of Stop back.
func ResetStopWait() {
	stopWait = 5 * time.Second
}

// SetBackoff shortens the backoff of a failed key, for testing.
func SetBackoff(
	first time.Duration,
	most time.Duration,
) {
	backoffFirst, backoffMost = first, most
}

// ResetWaits puts the real waits and the real backoff back.
func ResetWaits() {
	backoffFirst, backoffMost = time.Second, 5*time.Minute
	leaseRenew, leaseExpire = 5*time.Second, 15*time.Second
	rewatchDelay, pendingWait = time.Second, 10*time.Second
}

// SetTimelineKeep sets the size of the timeline that New gives a manager, for
// testing.
func SetTimelineKeep(
	n int,
) {
	timelineKeep = n
}

// ResetTimelineKeep puts the real size of the timeline back.
func ResetTimelineKeep() {
	timelineKeep = 200
}

// SetNow replaces the clock that New gives a manager, for testing.
func SetNow(
	fn func() time.Time,
) {
	nowFn = fn
}

// ResetNow puts the real clock of a manager back.
func ResetNow() {
	nowFn = time.Now
}

// SetScaffoldNow replaces the clock of the scaffold, for testing.
func SetScaffoldNow(
	fn func() time.Time,
) {
	scaffoldNow = fn
}

// ResetScaffoldNow puts the real clock of the scaffold back.
func ResetScaffoldNow() {
	scaffoldNow = time.Now
}

// SetHostFS replaces the filesystem of the scaffold, for testing.
func SetHostFS(
	fs avfs.VFS,
) {
	hostFS = fs
}

// ResetHostFS puts back the filesystem of the host.
func ResetHostFS() {
	hostFS = osfs.NewWithNoIdm()
}

// SetScaffoldFailing makes the scaffold render a file that does not
// parse, for testing.
func SetScaffoldFailing() {
	scaffoldSources = func(reconcilerScaffold) []scaffoldSource {
		f := jen.NewFile("bad")
		f.Op("func {")

		return []scaffoldSource{{rel: "bad.go", file: f}}
	}
}

// ResetScaffold puts the scaffold's real sources back.
func ResetScaffold() {
	scaffoldSources = reconcilerScaffoldGo
}

// Unregister removes name from the registry, and forgets its duplicate,
// for testing.
func Unregister(
	name string,
) {
	mu.Lock()
	defer mu.Unlock()
	delete(registry, name)
	kept := duplicates[:0]
	for _, n := range duplicates {
		if n != name {
			kept = append(kept, n)
		}
	}
	duplicates = kept
}
