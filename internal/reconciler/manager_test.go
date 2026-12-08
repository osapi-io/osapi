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
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
)

type ManagerTestSuite struct {
	suite.Suite
}

// runnerOf is a runner of a reconciler whose handler cancels ctx, on a
// manager with no KV.
func runnerOf(
	cancel context.CancelFunc,
) *runner {
	d := Define("web", "Does a thing.",
		func(context.Context, struct{}, Request) (Result, error) {
			cancel()

			return Result{}, nil
		})
	m := &Manager{cfg: Config{Log: slog.New(slog.DiscardHandler)}, now: time.Now}

	return &runner{m: m, def: d, deps: struct{}{}, gate: closed(), known: map[string]bool{}}
}

func (s *ManagerTestSuite) TestToken() {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{
			name: "when the key is a key of a bucket, it is the key",
			key:  "agents.web-01",
			want: "agents.web-01",
		},
		{name: "when the key has other characters, they are _", key: "a b*c", want: "a_b_c"},
		{name: "when the key has empty tokens, each is _", key: "a...b", want: "a._._.b"},
		{name: "when the key starts or ends with a dot, it has _", key: ".a.", want: "_.a._"},
		{name: "when the key is empty, it is _", key: "", want: "_"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, token(tc.key))
		})
	}
}

func (s *ManagerTestSuite) TestDrain() {
	tests := []struct {
		name  string
		close bool
	}{
		{name: "when the updates close, it returns", close: true},
		{name: "when ctx ends, it returns"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := runnerOf(cancel)
			updates := make(chan jetstream.KeyValueEntry)
			if tc.close {
				close(updates)
			} else {
				cancel()
			}

			r.drain(ctx, newQueue(), updates)

			s.Empty(r.known)
		})
	}
}

func (s *ManagerTestSuite) TestWork() {
	tests := []struct {
		name string
	}{
		{name: "when ctx ends while the reconciler is paused, the worker returns with its key"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			r := runnerOf(cancel)
			r.setPaused(true)
			q := newQueue()
			q.add("a")
			time.AfterFunc(20*time.Millisecond, cancel)

			r.work(ctx, q, "controller-01")

			s.True(q.running["a"])
		})
	}
}

func (s *ManagerTestSuite) TestReconcile() {
	tests := []struct {
		name string
	}{
		{name: "when ctx ends in the handler, no result is written"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			r := runnerOf(cancel)

			// The manager has no KV: a write of a result would panic.
			r.reconcile(ctx, newQueue(), "a")

			s.True(r.lastRun.IsZero())
		})
	}
}

func TestManagerTestSuite(t *testing.T) {
	suite.Run(t, new(ManagerTestSuite))
}
