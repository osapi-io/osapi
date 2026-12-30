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

package clusterspec_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/clusterspec/mocks"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type StorePublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	kv    *mocks.MockKV
	spans *tracetest.SpanRecorder
	ctx   context.Context
}

func (s *StorePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.spans = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
	// The store opens its spans only in a trace, as under a request.
	ctx, request := otel.Tracer("test").Start(context.Background(), "PUT /api/cluster")
	s.ctx = ctx
	s.T().Cleanup(func() { request.End() })
}

// span is the span name that the row ended, with its attributes.
func (s *StorePublicTestSuite) span(
	name string,
) []attribute.KeyValue {
	for _, sp := range s.spans.Ended() {
		if sp.Name() == name {
			return sp.Attributes()
		}
	}
	s.FailNow("no span " + name)

	return nil
}

func (s *StorePublicTestSuite) TestGet() {
	stored, err := json.Marshal(valid())
	s.Require().NoError(err)
	written := time.Date(2026, 12, 20, 12, 54, 4, 0, time.UTC)
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(clusterspec.Spec, uint64, error)
	}{
		{
			name: "when the bucket has the spec, it is the spec and its revision",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return(stored)
				e.EXPECT().Revision().Return(uint64(3))
				e.EXPECT().Created().Return(written)
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "spec").Return(e, nil)
			},
			validateFunc: func(sp clusterspec.Spec, rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(3), rev)
				s.Equal(valid().Hosts, sp.Hosts)
				s.Equal(written, sp.Written)
				s.Contains(s.span("cluster.get"), attribute.Int64("osapi.cluster.revision", 3))
			},
		},
		{
			name: "when the bucket has no spec, it is an empty spec at revision 0",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "spec").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(sp clusterspec.Spec, rev uint64, err error) {
				s.Require().NoError(err)
				s.Zero(rev)
				s.Equal(clusterspec.Spec{}, sp)
				s.Contains(s.span("cluster.get"), attribute.Int64("osapi.cluster.revision", 0))
			},
		},
		{
			name: "when the read fails, it is the error, and the span fails",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "spec").
					Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(_ clusterspec.Spec, _ uint64, err error) {
				s.ErrorContains(err, "read the Cluster spec: no NATS")
				s.span("cluster.get")
			},
		},
		{
			name: "when the spec is not JSON, it is an error",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte("{"))
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "spec").Return(e, nil)
			},
			validateFunc: func(_ clusterspec.Spec, _ uint64, err error) {
				s.ErrorContains(err, "decode the Cluster spec")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(clusterspec.New(s.kv, "cluster").Get(s.ctx))
		})
	}
}

func (s *StorePublicTestSuite) TestPut() {
	tests := []struct {
		name         string
		read         uint64
		setup        func()
		validateFunc func(uint64, error)
	}{
		{
			name: "when the bucket has no spec, the write creates it",
			setup: func() {
				s.kv.EXPECT().KVCreate(gomock.Any(), "cluster", "spec", gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, b []byte) (uint64, error) {
						var sp clusterspec.Spec
						s.Require().NoError(json.Unmarshal(b, &sp))
						s.Equal(valid().URL, sp.URL)
						return 1, nil
					})
			},
			validateFunc: func(rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(1), rev)
				attrs := s.span("cluster.update")
				s.Contains(attrs, attribute.Int("osapi.cluster.hosts", 2))
				s.Contains(attrs, attribute.Int64("osapi.cluster.revision", 1))
			},
		},
		{
			name: "when the writer read a revision, the write is on that revision",
			read: 3,
			setup: func() {
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "spec", gomock.Any(), uint64(3)).
					Return(uint64(4), nil)
			},
			validateFunc: func(rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(4), rev)
			},
		},
		{
			name: "when the spec changed after the read, it is ErrConflict",
			read: 3,
			setup: func() {
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "spec", gomock.Any(), uint64(3)).
					Return(uint64(0), jetstream.ErrKeyExists)
			},
			validateFunc: func(_ uint64, err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
		{
			name: "when the spec changed after the read on a replicated bucket, it is ErrConflict",
			read: 3,
			setup: func() {
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "spec", gomock.Any(), uint64(3)).
					Return(uint64(0), fmt.Errorf("publish: %w", jetstream.ErrKeyRevisionMismatch))
			},
			validateFunc: func(_ uint64, err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
		{
			name: "when a spec is there and the writer read none, it is ErrConflict",
			setup: func() {
				s.kv.EXPECT().KVCreate(gomock.Any(), "cluster", "spec", gomock.Any()).
					Return(uint64(0), jetstream.ErrKeyExists)
			},
			validateFunc: func(_ uint64, err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
		{
			name: "when the write fails, it is the error",
			setup: func() {
				s.kv.EXPECT().KVCreate(gomock.Any(), "cluster", "spec", gomock.Any()).
					Return(uint64(0), errors.New("no NATS"))
			},
			validateFunc: func(_ uint64, err error) {
				s.ErrorContains(err, "write the Cluster spec: no NATS")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(clusterspec.New(s.kv, "cluster").Put(s.ctx, valid(), tc.read))
		})
	}
}

func (s *StorePublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(error)
	}{
		{
			name: "when the spec is at the revision that was read, it goes",
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Contains(s.span("cluster.delete"), attribute.Int64("osapi.cluster.revision", 3))
			},
		},
		{
			name: "when the spec changed after the read, it is ErrConflict",
			err:  fmt.Errorf("delete: %w", jetstream.ErrKeyRevisionMismatch),
			validateFunc: func(err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
		{
			name: "when the delete fails, it is the error",
			err:  errors.New("no NATS"),
			validateFunc: func(err error) {
				s.ErrorContains(err, "delete the Cluster spec: no NATS")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.kv.EXPECT().
				KVDeleteRevision(gomock.Any(), "cluster", "spec", uint64(3)).
				Return(tc.err)

			tc.validateFunc(clusterspec.New(s.kv, "cluster").Delete(s.ctx, 3))
		})
	}
}

func (s *StorePublicTestSuite) TestProgress() {
	stored, err := json.Marshal(clusterspec.Progress{Revision: 7, MaxFailures: 1})
	s.Require().NoError(err)
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(clusterspec.Progress, uint64, error)
	}{
		{
			name: "when the bucket has the record, it is the record and its revision",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return(stored)
				e.EXPECT().Revision().Return(uint64(12))
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "rollout").Return(e, nil)
			},
			validateFunc: func(p clusterspec.Progress, rev uint64, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(12), rev)
				s.Equal(clusterspec.Progress{Revision: 7, MaxFailures: 1}, p)
				s.Contains(
					s.span("cluster.rollout.get"),
					attribute.Int64("osapi.cluster.revision", 7),
				)
			},
		},
		{
			name: "when the bucket has no record, it is an empty record at revision 0",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "rollout").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(p clusterspec.Progress, rev uint64, err error) {
				s.Require().NoError(err)
				s.Zero(rev)
				s.Equal(clusterspec.Progress{}, p)
			},
		},
		{
			name: "when the read fails, it is the error",
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "cluster", "rollout").
					Return(nil, errors.New("down"))
			},
			validateFunc: func(_ clusterspec.Progress, _ uint64, err error) {
				s.ErrorContains(err, "read the record of the rollout: down")
			},
		},
		{
			name: "when the record is not JSON, it is the error",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte("{"))
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "rollout").Return(e, nil)
			},
			validateFunc: func(_ clusterspec.Progress, _ uint64, err error) {
				s.ErrorContains(err, "decode the record of the rollout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(clusterspec.New(s.kv, "cluster").Progress(s.ctx))
		})
	}
}

func (s *StorePublicTestSuite) TestChangeProgress() {
	stored, err := json.Marshal(clusterspec.Progress{Revision: 7})
	s.Require().NoError(err)
	// at makes the bucket give the record at revision rev.
	at := func(rev uint64) {
		e := jobmocks.NewMockKeyValueEntry(s.ctrl)
		e.EXPECT().Value().Return(stored)
		e.EXPECT().Revision().Return(rev)
		s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "rollout").Return(e, nil)
	}
	bump := func(p *clusterspec.Progress) (bool, error) {
		p.MaxFailures++

		return true, nil
	}
	tests := []struct {
		name         string
		change       func(*clusterspec.Progress) (bool, error)
		setup        func()
		validateFunc func(clusterspec.Progress, error)
	}{
		{
			name:   "when the bucket has no record, it creates one",
			change: bump,
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), "cluster", "rollout").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().KVCreate(gomock.Any(), "cluster", "rollout", gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(p clusterspec.Progress, err error) {
				s.Require().NoError(err)
				s.Equal(1, p.MaxFailures)
				s.Contains(
					s.span("cluster.rollout.update"),
					attribute.Int64("osapi.cluster.revision", 0),
				)
			},
		},
		{
			name:   "when another writer changed it, it reads it again and writes on the new revision",
			change: bump,
			setup: func() {
				at(4)
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "rollout", gomock.Any(), uint64(4)).
					Return(uint64(0), jetstream.ErrKeyExists)
				at(5)
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "rollout", gomock.Any(), uint64(5)).
					DoAndReturn(func(_ context.Context, _, _ string, b []byte, _ uint64) (uint64, error) {
						var p clusterspec.Progress
						s.Require().NoError(json.Unmarshal(b, &p))
						s.Equal(clusterspec.Progress{Revision: 7, MaxFailures: 1}, p)

						return 6, nil
					})
			},
			validateFunc: func(p clusterspec.Progress, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(7), p.Revision)
			},
		},
		{
			name:   "when a change reports false, it writes nothing",
			change: func(*clusterspec.Progress) (bool, error) { return false, nil },
			setup:  func() { at(4) },
			validateFunc: func(p clusterspec.Progress, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(7), p.Revision)
			},
		},
		{
			name:   "when the change fails, it is the error, and it writes nothing",
			change: func(*clusterspec.Progress) (bool, error) { return false, errors.New("no") },
			setup:  func() { at(4) },
			validateFunc: func(_ clusterspec.Progress, err error) {
				s.EqualError(err, "no")
			},
		},
		{
			name:   "when the read fails, it is the error",
			change: bump,
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "cluster", "rollout").
					Return(nil, errors.New("down"))
			},
			validateFunc: func(_ clusterspec.Progress, err error) {
				s.ErrorContains(err, "down")
			},
		},
		{
			name:   "when the write fails, it is the error",
			change: bump,
			setup: func() {
				at(4)
				s.kv.EXPECT().KVUpdate(gomock.Any(), "cluster", "rollout", gomock.Any(), uint64(4)).
					Return(uint64(0), errors.New("full"))
			},
			validateFunc: func(_ clusterspec.Progress, err error) {
				s.ErrorContains(err, "write the record of the rollout: full")
			},
		},
		{
			name:   "when each write has a conflict, it is ErrConflict",
			change: bump,
			setup: func() {
				for range 10 {
					at(4)
					s.kv.EXPECT().
						KVUpdate(gomock.Any(), "cluster", "rollout", gomock.Any(), uint64(4)).
						Return(uint64(0), jetstream.ErrKeyExists)
				}
			},
			validateFunc: func(_ clusterspec.Progress, err error) {
				s.ErrorIs(err, clusterspec.ErrConflict)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(clusterspec.New(s.kv, "cluster").ChangeProgress(s.ctx, tc.change))
		})
	}
}

func TestStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorePublicTestSuite))
}
