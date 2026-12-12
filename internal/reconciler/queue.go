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
	"sync"
	"time"
)

// The backoff of a key whose reconcile failed: it doubles from the first
// to the most. Tests shorten them.
var (
	backoffFirst = time.Second
	backoffMost  = 5 * time.Minute
)

// queue holds the keys of one reconciler, each key one time. A key that is
// in the queue, or that runs, does not go in again: a key that changes
// while it runs goes in when it is done. Thus a burst of events for one key
// is one reconcile, and one key never runs in two workers.
type queue struct {
	mu      sync.Mutex
	items   []string
	queued  map[string]bool
	running map[string]bool
	dirty   map[string]bool
	fails   map[string]int
	timers  map[string]*time.Timer
	signal  chan struct{}
	stopped bool
	// first and most are the backoff of the queue.
	first, most time.Duration
}

// newQueue is an empty queue with the backoff of the package.
func newQueue() *queue {
	return newQueueWith(backoffFirst, backoffMost)
}

// newQueueWith is an empty queue whose backoff doubles from first to most.
func newQueueWith(
	first time.Duration,
	most time.Duration,
) *queue {
	return &queue{
		queued:  map[string]bool{},
		running: map[string]bool{},
		dirty:   map[string]bool{},
		fails:   map[string]int{},
		timers:  map[string]*time.Timer{},
		signal:  make(chan struct{}, 1),
		first:   first,
		most:    most,
	}
}

// add puts key in the queue, unless it is there or it runs.
func (q *queue) add(
	key string,
) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.addLocked(key)
}

func (q *queue) addLocked(
	key string,
) {
	if q.stopped || q.queued[key] {
		return
	}
	if q.running[key] {
		q.dirty[key] = true

		return
	}
	q.queued[key] = true
	q.items = append(q.items, key)
	q.wake()
}

// wake tells one waiting worker that the queue has a key.
func (q *queue) wake() {
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

// addAfter puts key in the queue after d. A later addAfter of the same key
// replaces it.
func (q *queue) addAfter(
	key string,
	d time.Duration,
) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return
	}
	if t, ok := q.timers[key]; ok {
		t.Stop()
	}
	q.timers[key] = time.AfterFunc(d, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		delete(q.timers, key)
		q.addLocked(key)
	})
}

// scheduled tells whether key runs again: it is in the queue, it changed
// while it ran, or it waits for its time.
func (q *queue) scheduled(
	key string,
) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	return q.queued[key] || q.dirty[key] || q.timers[key] != nil
}

// get waits for a key, and marks it as running. It is false when ctx ends.
func (q *queue) get(
	ctx context.Context,
) (string, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			key := q.items[0]
			q.items = q.items[1:]
			delete(q.queued, key)
			q.running[key] = true
			if len(q.items) > 0 {
				q.wake()
			}
			q.mu.Unlock()

			return key, true
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", false
		case <-q.signal:
		}
	}
}

// done ends the run of key. A key that changed while it ran goes in the
// queue again.
func (q *queue) done(
	key string,
) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.running, key)
	if q.dirty[key] {
		delete(q.dirty, key)
		q.addLocked(key)
	}
}

// backoff counts a failure of key, and is the time before its next run.
func (q *queue) backoff(
	key string,
) time.Duration {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := q.fails[key]
	q.fails[key] = n + 1
	d := q.first
	for range n {
		d *= 2
		if d >= q.most {
			return q.most
		}
	}

	return d
}

// forget ends the backoff of key.
func (q *queue) forget(
	key string,
) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.fails, key)
}

// retries is the count of failures of key since its last success.
func (q *queue) retries(
	key string,
) int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return q.fails[key]
}

// length is the count of keys that wait in the queue.
func (q *queue) length() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return len(q.items)
}

// stop ends each timer, and refuses each later key.
func (q *queue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stopped = true
	for _, t := range q.timers {
		t.Stop()
	}
	q.timers = map[string]*time.Timer{}
}
