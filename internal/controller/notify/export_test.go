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

package notify

import (
	"context"
	"sort"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExportConditionState exposes the private conditionState type for testing.
type ExportConditionState = conditionState

// NewConditionState creates a conditionState for use in tests.
func NewConditionState(
	active bool,
	lastNotified time.Time,
) *conditionState {
	return &conditionState{
		active:       active,
		lastNotified: lastNotified,
	}
}

// WatcherGetPrev returns the internal prev state map for inspection in tests.
func WatcherGetPrev(
	w *Watcher,
) map[string]map[types.ConditionType]*conditionState {
	return w.prev
}

// WatcherSetPrev replaces the internal prev state map for test setup.
func WatcherSetPrev(
	w *Watcher,
	prev map[string]map[types.ConditionType]*conditionState,
) {
	w.prev = prev
	// A test that sets prev starts with no names and no expired keys too.
	w.names = make(map[string]string)
	w.unreachable = make(map[string]bool)
}

// WatcherSetPrevEntry sets a single key in the prev state map for test setup.
func WatcherSetPrevEntry(
	w *Watcher,
	key string,
	entry map[types.ConditionType]*conditionState,
) {
	w.prev[key] = entry
}

// WatcherSetRenotifyInterval sets the renotify interval on a Watcher for testing.
func WatcherSetRenotifyInterval(
	w *Watcher,
	d time.Duration,
) {
	w.renotifyInterval = d
}

// WatcherSetKV sets the KV store on a Watcher for testing.
func WatcherSetKV(
	w *Watcher,
	kv Registry,
	bucket string,
) {
	w.kv = kv
	w.bucket = bucket
}

// WatcherDetectTransitions exposes the private detectTransitions method for testing.
func WatcherDetectTransitions(
	ctx context.Context,
	w *Watcher,
	key string,
	componentType string,
	hostname string,
	conditions []job.Condition,
) {
	w.detectTransitions(ctx, key, componentType, hostname, conditions)
}

// WatcherHandleEntry exposes the private handleEntry method for testing.
func WatcherHandleEntry(
	ctx context.Context,
	w *Watcher,
	entry jetstream.KeyValueEntry,
) {
	w.handleEntry(ctx, entry)
}

// ExportResolveDisplayName exposes resolveDisplayName for testing.
func ExportResolveDisplayName(
	componentType string,
	identifier string,
	value []byte,
) string {
	return resolveDisplayName(componentType, identifier, value)
}

// SetNowFn replaces the clock of the watchers.
func SetNowFn(
	fn func() time.Time,
) {
	nowFn = fn
}

// ResetNowFn puts time.Now back as the clock of the watchers.
func ResetNowFn() {
	nowFn = time.Now
}

// WatcherTracked is the keys that w keeps a name or an unreachable mark
// for.
func WatcherTracked(
	w *Watcher,
) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	keys := make([]string, 0, len(w.seen))
	for k := range w.seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

// WatcherHandleDelete exposes the private handleDelete method for testing.
func WatcherHandleDelete(
	ctx context.Context,
	w *Watcher,
	key string,
	componentType string,
	hostname string,
) {
	w.handleDelete(ctx, key, componentType, hostname)
}

// WatcherExtractConditions exposes the private extractConditions method for testing.
func WatcherExtractConditions(
	w *Watcher,
	key string,
	componentType string,
	value []byte,
) ([]job.Condition, bool) {
	return w.extractConditions(key, componentType, value)
}

// ParseRegistryKey exposes the private parseRegistryKey function for testing.
func ParseRegistryKey(
	key string,
) (componentType string, hostname string, ok bool) {
	return parseRegistryKey(key)
}

// SetRewatchDelay sets how long w waits to watch the registry again.
func SetRewatchDelay(
	w *Watcher,
	d time.Duration,
) {
	w.rewatchDelay = d
}
