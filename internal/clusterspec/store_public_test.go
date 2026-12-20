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

func TestStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorePublicTestSuite))
}
