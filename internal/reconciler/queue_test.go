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
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type QueueTestSuite struct {
	suite.Suite
}

// drain is each key that the queue gives now, in order.
func (s *QueueTestSuite) drain(
	q *queue,
) []string {
	var out []string
	for q.length() > 0 {
		key, ok := q.get(context.Background())
		s.Require().True(ok)
		out = append(out, key)
	}

	return out
}

func (s *QueueTestSuite) TestAdd() {
	tests := []struct {
		name         string
		setup        func(q *queue)
		validateFunc func(q *queue)
	}{
		{
			name: "when a key goes in two times, the queue has it one time",
			setup: func(q *queue) {
				q.add("a")
				q.add("b")
				q.add("a")
			},
			validateFunc: func(q *queue) {
				s.Equal([]string{"a", "b"}, s.drain(q))
			},
		},
		{
			name: "when the key runs, it goes in after done",
			setup: func(q *queue) {
				q.add("a")
				_, _ = q.get(context.Background())
				q.add("a")
			},
			validateFunc: func(q *queue) {
				s.Equal(0, q.length())
				q.done("a")
				s.Equal([]string{"a"}, s.drain(q))
			},
		},
		{
			name: "when the queue is stopped, the key does not go in",
			setup: func(q *queue) {
				q.stop()
				q.add("a")
			},
			validateFunc: func(q *queue) {
				s.Equal(0, q.length())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			tc.setup(q)
			tc.validateFunc(q)
		})
	}
}

func (s *QueueTestSuite) TestAddAfter() {
	tests := []struct {
		name         string
		setup        func(q *queue)
		validateFunc func(q *queue)
	}{
		{
			name: "when the time passes, the key is in the queue",
			setup: func(q *queue) {
				q.addAfter("a", time.Hour)
				q.addAfter("a", time.Millisecond)
			},
			validateFunc: func(q *queue) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				key, ok := q.get(ctx)
				s.True(ok)
				s.Equal("a", key)
			},
		},
		{
			name: "when the queue is stopped, no timer starts",
			setup: func(q *queue) {
				q.stop()
				q.addAfter("a", time.Millisecond)
			},
			validateFunc: func(q *queue) {
				s.Empty(q.timers)
			},
		},
		{
			name: "when the queue stops, the timer ends",
			setup: func(q *queue) {
				q.addAfter("a", 20*time.Millisecond)
				q.stop()
			},
			validateFunc: func(q *queue) {
				time.Sleep(50 * time.Millisecond)
				s.Equal(0, q.length())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			tc.setup(q)
			tc.validateFunc(q)
		})
	}
}

func (s *QueueTestSuite) TestGet() {
	tests := []struct {
		name         string
		keys         []string
		cancel       bool
		wantKey      string
		wantOK       bool
		validateFunc func(q *queue)
	}{
		{
			name:    "when the queue has keys, it gives the first and marks it as running",
			keys:    []string{"a", "b"},
			wantKey: "a",
			wantOK:  true,
			validateFunc: func(q *queue) {
				s.True(q.running["a"])
				s.Equal(1, q.length())
			},
		},
		{
			name:   "when ctx ends with no key, it is false",
			cancel: true,
			validateFunc: func(q *queue) {
				s.Empty(q.running)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			for _, k := range tc.keys {
				q.add(k)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if tc.cancel {
				cancel()
			}
			defer cancel()

			key, ok := q.get(ctx)

			s.Equal(tc.wantKey, key)
			s.Equal(tc.wantOK, ok)
			tc.validateFunc(q)
		})
	}
}

func (s *QueueTestSuite) TestDone() {
	tests := []struct {
		name     string
		dirty    bool
		wantKeys []string
	}{
		{
			name: "when the key did not change, it leaves the queue",
		},
		{
			name:     "when the key changed while it ran, it goes in again",
			dirty:    true,
			wantKeys: []string{"a"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			q.add("a")
			_, _ = q.get(context.Background())
			if tc.dirty {
				q.add("a")
			}

			q.done("a")

			s.False(q.running["a"])
			s.Equal(tc.wantKeys, s.drain(q))
		})
	}
}

func (s *QueueTestSuite) TestBackoff() {
	tests := []struct {
		name  string
		fails int
		want  time.Duration
	}{
		{name: "when the key did not fail, it is one second", want: time.Second},
		{
			name:  "when the key failed three times, it is eight seconds",
			fails: 3,
			want:  8 * time.Second,
		},
		{
			name:  "when the key failed many times, it is five minutes",
			fails: 20,
			want:  5 * time.Minute,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			for range tc.fails {
				q.backoff("a")
			}

			s.Equal(tc.want, q.backoff("a"))
			s.Equal(tc.fails+1, q.retries("a"))
		})
	}
}

func (s *QueueTestSuite) TestForget() {
	tests := []struct {
		name  string
		fails int
	}{
		{name: "when the key failed, its count is zero after", fails: 2},
		{name: "when the key did not fail, its count stays zero"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			q := newQueue()
			for range tc.fails {
				q.backoff("a")
			}

			q.forget("a")

			s.Equal(0, q.retries("a"))
		})
	}
}

func TestQueueTestSuite(t *testing.T) {
	suite.Run(t, new(QueueTestSuite))
}
