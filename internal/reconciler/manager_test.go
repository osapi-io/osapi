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
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler/mocks"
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
	m := &Manager{
		cfg:  Config{Process: ProcessController, Log: slog.New(slog.DiscardHandler)},
		now:  time.Now,
		keep: timelineKeep,
	}

	return &runner{
		m: m, def: d, deps: struct{}{}, gate: closed(),
		known: map[string]bool{}, fresh: map[string]bool{}, failed: map[string]KeyResult{},
		done: map[string]bool{},
	}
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

			r.drain(ctx, newQueue(), updates, nil)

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
	const key = "agents.web-01"
	errDown := errors.New("kv down")

	tests := []struct {
		name string
		// key is the key that runs, or agents.web-01.
		key string
		// err is the error of the handler.
		err error
		// cancel is a handler that cancels ctx.
		cancel bool
		// fresh is a key that a watch put since its last reconcile.
		fresh bool
		// unknown is a key that the reconciler does not know, as after a
		// delete marker, and mapped is one that only a map gave.
		unknown bool
		mapped  bool
		// requeue is a handler that puts the key in the queue again.
		requeue bool
		// noTimeline is a reconcile that writes no result in the timeline.
		noTimeline   bool
		setup        func(kv *mocks.MockKV)
		validateFunc func(r *runner)
	}{
		{
			name:       "when ctx ends in the handler, no result is written",
			cancel:     true,
			noTimeline: true,
			validateFunc: func(r *runner) {
				s.True(r.lastRun.IsZero())
			},
		},
		{
			name: "when a key that a watch put is gone from its bucket, it is forgotten and its result removed",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().
					KVGet(gomock.Any(), "registry", key).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web."+key).Return(nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
				s.False(r.lastRun.IsZero())
			},
		},
		{
			name: "when the result of a key that is gone does not remove, the key is still forgotten",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().
					KVGet(gomock.Any(), "registry", key).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web."+key).Return(errDown)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
			},
		},
		{
			name: "when the key is in its bucket, its result is written and it stays",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), "registry", key).
					Return(mocks.NewMockKeyValueEntry(gomock.NewController(s.T())), nil)
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.True(r.known[key])
			},
		},
		{
			name: "when the read of the key fails, it is not gone",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), "registry", key).Return(nil, errDown)
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.True(r.known[key])
			},
		},
		{
			name:    "when the handler puts a gone key in the queue again, its result is removed",
			requeue: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().
					KVGet(gomock.Any(), "registry", key).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web."+key).Return(nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
			},
		},
		{
			name:    "when a key with a delete marker is gone, its result is removed",
			unknown: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().
					KVGet(gomock.Any(), "registry", key).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web."+key).Return(nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
			},
		},
		{
			name:    "when a key that a person ran is one that no bucket can hold, its result is removed",
			key:     "a b",
			unknown: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().
					KVGet(gomock.Any(), "registry", "a b").
					Return(nil, jetstream.ErrInvalidKey)
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web.a_b").Return(nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
			},
		},
		{
			name:       "when the handler fails on a key that no bucket can hold, its result is removed and it does not run again",
			key:        "a b",
			err:        fmt.Errorf("read the registration a b: %w", jetstream.ErrInvalidKey),
			unknown:    true,
			noTimeline: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVDelete(gomock.Any(), "reconcile", "result.web.a_b").Return(nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.q.timers)
				s.False(r.lastRun.IsZero())
			},
		},
		{
			name: "when the handler of a key that a watch put reads a key that no bucket can hold, its result is written",
			err:  jetstream.ErrInvalidKey,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.True(r.known[key])
			},
		},
		{
			name:    "when a key that is not known is in its bucket, its result is written",
			unknown: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), "registry", key).
					Return(mocks.NewMockKeyValueEntry(gomock.NewController(s.T())), nil)
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.Empty(r.known)
			},
		},
		{
			name:    "when the reconcile fails, the key is not read and its result is written",
			err:     errDown,
			unknown: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.False(r.lastRun.IsZero())
			},
		},
		{
			name:    "when the key is a tick, it is not read and its result is written",
			key:     Tick,
			unknown: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+Tick, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.False(r.lastRun.IsZero())
			},
		},
		{
			name:   "when only a map gave the key, it is not read and its result is written",
			mapped: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.Contains(r.known, key)
			},
		},
		{
			name:  "when a watch put the key since its last reconcile, it is not read",
			fresh: true,
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "result.web."+key, gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(r *runner) {
				s.True(r.known[key])
				s.Empty(r.fresh)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			kv := mocks.NewMockKV(gomock.NewController(s.T()))
			if tc.setup != nil {
				tc.setup(kv)
			}
			if !tc.noTimeline {
				kv.EXPECT().KVPut(gomock.Any(), "reconcile", "timeline.web.000", gomock.Any()).
					Return(uint64(1), nil)
			}
			q := newQueue()
			defer q.stop()
			d := Define("web", "Does a thing.",
				func(context.Context, struct{}, Request) (Result, error) {
					if tc.cancel {
						cancel()
					}
					if tc.requeue {
						return Result{RequeueAfter: time.Hour}, nil
					}

					return Result{}, tc.err
				},
				Watch(BucketRegistry, "agents.>"),
				Every(time.Hour),
			)
			m := &Manager{cfg: Config{
				Process: ProcessController,
				KV:      kv,
				Bucket:  "reconcile",
				Buckets: map[Bucket]string{BucketRegistry: "registry"},
				Log:     slog.New(slog.DiscardHandler),
			}, now: time.Now, keep: timelineKeep}
			r := &runner{
				m: m, def: d, deps: struct{}{}, gate: closed(),
				known: map[string]bool{}, fresh: map[string]bool{key: tc.fresh},
				failed: map[string]KeyResult{}, done: map[string]bool{},
			}
			if !tc.unknown {
				r.known[key] = !tc.mapped
			}

			r.q = q
			r.reconcile(ctx, q, cmp.Or(tc.key, key))

			tc.validateFunc(r)
		})
	}
}

func TestManagerTestSuite(t *testing.T) {
	suite.Run(t, new(ManagerTestSuite))
}
