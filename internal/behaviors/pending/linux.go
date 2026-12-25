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

package pending

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/rescue"
)

// linux reads the snapshots in rescue.Dir. The examples in behavior.go run it
// on a fake host.
type linux struct {
	store *rescue.Store
	now   func() time.Time
}

// newLinux is the provider on Linux, where the rescue is a systemd timer.
func newLinux(
	h host.Host,
) (Provider, error) {
	now := h.Now
	if now == nil {
		now = time.Now
	}

	return &linux{
		store: rescue.NewAt(h.FS, nil, rescue.Dir, now).OnPlatform(string(h.Platform)),
		now:   now,
	}, nil
}

// List is each pending change, the first rescue first.
func (l *linux) List(
	_ context.Context,
) ([]rescue.Change, error) {
	return l.store.List()
}

// Get is the pending change of job. A job with no pending change on the host
// is behavior.ErrNotFound too: the read answers that the host has none.
func (l *linux) Get(
	_ context.Context,
	job string,
) (rescue.Change, error) {
	c, err := l.store.Get(job)
	if errors.Is(err, rescue.ErrNotPending) {
		return c, fmt.Errorf("%w: %w", err, behavior.ErrNotFound)
	}

	return c, err
}

// Reapply is the command that the rescue of a change of behavior runs on
// this host, with the tried config in stateDir.
func (l *linux) Reapply(
	behavior string,
	stateDir string,
) []string {
	return l.store.Reapply(behavior, stateDir)
}

// SetBack is the command that the rescue of a change of behavior runs on
// this host to set the key of the file path back to value.
func (l *linux) SetBack(
	behavior string,
	path string,
	value string,
) []string {
	return l.store.SetBack(behavior, path, value)
}

// Now is the time of the host.
func (l *linux) Now() time.Time {
	return l.now()
}
