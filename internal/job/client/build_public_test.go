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

package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The keys of the build keys and of a signature in the reconcile bucket.
const (
	buildKeysKey = "build-keys"
	signatureKey = "build-signature.9b74c989"
)

type BuildPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	nc       *jobmocks.MockNATSClient
	recorder *tracetest.SpanRecorder
	ctx      context.Context
}

func (s *BuildPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	s.recorder = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
	s.ctx, _ = otel.Tracer("test").Start(context.Background(), "request")
}

// client is a job client with the reconcile bucket bucket.
func (s *BuildPublicTestSuite) client(
	bucket string,
) *client.Client {
	c, err := client.New(slog.New(slog.DiscardHandler), s.nc, &client.Options{
		Timeout: time.Second, JobsBucket: "jobs", ConfigBucket: bucket,
	})
	s.Require().NoError(err)

	return c
}

// entry is v, as the bucket holds it at revision 7.
func (s *BuildPublicTestSuite) entry(
	v any,
) jetstream.KeyValueEntry {
	data, err := json.Marshal(v)
	s.Require().NoError(err)
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(uint64(7)).AnyTimes()

	return e
}

// broken is an entry whose value is not JSON.
func (s *BuildPublicTestSuite) broken() jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return([]byte("{"))

	return e
}

// span is the one span of the name that the row ended.
func (s *BuildPublicTestSuite) span(
	name string,
) sdktrace.ReadOnlySpan {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			return sp
		}
	}
	s.Failf("no span", "no span %s", name)

	return nil
}

// key1 and key2 are build keys of the tests.
var (
	key1 = types.BuildKey{Number: 1, Controller: "ops-01", PublicKey: []byte{1, 2}}
	key2 = types.BuildKey{Number: 2, Controller: "ops-01", PublicKey: []byte{3, 4}}
)

// signature is a signature of the tests.
var signature = types.BuildSignature{
	Key:      2,
	SHA256:   "9b74c989",
	SignedBy: "alice",
	SignedAt: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
	Extensions: []types.BuildModule{
		{Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0"},
	},
	Signature: []byte{5, 6},
}

func (s *BuildPublicTestSuite) TestBuildKeys() {
	tests := []struct {
		name         string
		bucket       string
		setup        func()
		validateFunc func(list []types.BuildKey, err error)
	}{
		{
			name:   "when the bucket has the keys, it is each key, in a span",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(s.entry([]types.BuildKey{key1, key2}), nil)
			},
			validateFunc: func(list []types.BuildKey, err error) {
				s.Require().NoError(err)
				s.Equal([]types.BuildKey{key1, key2}, list)
				s.Equal(codes.Unset, s.span("build.key.list").Status().Code)
			},
		},
		{
			name:   "when the fleet has no key, it is empty",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(list []types.BuildKey, err error) {
				s.Require().NoError(err)
				s.Empty(list)
				s.NotNil(list)
			},
		},
		{
			name:   "when the bucket does not read, it is the error, and the span has it",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ []types.BuildKey, err error) {
				s.EqualError(err, "read the build keys: nats: timeout")
				s.Equal(codes.Error, s.span("build.key.list").Status().Code)
			},
		},
		{
			name:   "when the value is not a list, it is an error",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).Return(s.broken(), nil)
			},
			validateFunc: func(_ []types.BuildKey, err error) {
				s.ErrorContains(err, "the build keys: ")
			},
		},
		{
			name:  "when the client has no reconcile bucket, it is an error",
			setup: func() {},
			validateFunc: func(_ []types.BuildKey, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client(tc.bucket).BuildKeys(s.ctx))
		})
	}
}

func (s *BuildPublicTestSuite) TestChangeBuildKeys() {
	// written is the list that the row wrote.
	var written []types.BuildKey
	capture := func(data []byte) (uint64, error) {
		s.Require().NoError(json.Unmarshal(data, &written))

		return 8, nil
	}
	add := func(list []types.BuildKey) ([]types.BuildKey, error) { return append(list, key2), nil }
	tests := []struct {
		name         string
		change       func([]types.BuildKey) ([]types.BuildKey, error)
		marshal      func(any) ([]byte, error)
		setup        func()
		validateFunc func(err error)
	}{
		{
			name:   "when the fleet has no key, it creates the list with the change, in a span",
			change: add,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						return capture(data)
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.BuildKey{key2}, written)
				s.Equal(codes.Unset, s.span("build.key.update").Status().Code)
				// The span has no key.
				s.Empty(s.span("build.key.update").Attributes())
			},
		},
		{
			name:   "when the fleet has keys, it writes the change over the revision that it read",
			change: add,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(s.entry([]types.BuildKey{key1}), nil)
				s.nc.EXPECT().
					KVUpdate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						return capture(data)
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.BuildKey{key1, key2}, written)
			},
		},
		{
			name:   "when another change wrote the list at the same time, it reads it again",
			change: add,
			setup: func() {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
						Return(s.entry([]types.BuildKey{}), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any(),
						uint64(7)).Return(uint64(0), jetstream.ErrKeyExists),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
						Return(s.entry([]types.BuildKey{key1}), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any(),
						uint64(7)).
						DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
							return capture(data)
						}),
				)
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.BuildKey{key1, key2}, written)
			},
		},
		{
			name:   "when the list changes at each write, it stops with an error",
			change: add,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(s.entry([]types.BuildKey{}), nil).Times(3)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any(),
					uint64(7)).Return(uint64(0), jetstream.ErrKeyExists).Times(3)
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the build keys: they changed 3 times while they "+
					"were written")
				s.Equal(codes.Error, s.span("build.key.update").Status().Code)
			},
		},
		{
			name:   "when the write fails, it is the error",
			change: add,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", buildKeysKey, gomock.Any()).
					Return(uint64(0), errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the build keys: nats: timeout")
			},
		},
		{
			name:   "when the list does not read, it writes nothing",
			change: add,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "read the build keys: nats: timeout")
			},
		},
		{
			name: "when the change fails, it writes nothing, and it is the error",
			change: func([]types.BuildKey) ([]types.BuildKey, error) {
				return nil, job.ErrNotFound
			},
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(s.entry([]types.BuildKey{key1}), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, job.ErrNotFound)
			},
		},
		{
			name:    "when the list does not marshal, it writes nothing",
			change:  add,
			marshal: func(any) ([]byte, error) { return nil, errors.New("no json") },
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", buildKeysKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.EqualError(err, "marshal the build keys: no json")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			written = nil
			tc.setup()
			c := s.client("reconcile")
			if tc.marshal != nil {
				c.JSONMarshalFn = tc.marshal
			}
			tc.validateFunc(c.ChangeBuildKeys(s.ctx, tc.change))
		})
	}
}

func (s *BuildPublicTestSuite) TestBuildSignature() {
	tests := []struct {
		name         string
		bucket       string
		setup        func()
		validateFunc func(got types.BuildSignature, err error)
	}{
		{
			name:   "when the build has a signature, it is the signature, in a span with the SHA-256",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", signatureKey).
					Return(s.entry(signature), nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.Require().NoError(err)
				s.Equal(signature, got)
				// The span has no key and no signature.
				s.Equal([]attribute.KeyValue{attribute.String("osapi.sha256", "9b74c989")},
					s.span("build.signature.get").Attributes())
			},
		},
		{
			name:   "when the build has no signature, it is job.ErrNotFound",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", signatureKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "no build with the SHA-256 9b74c989 has a signature of "+
					"this fleet")
			},
		},
		{
			name:   "when the bucket does not read, it is the error, and the span has it",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", signatureKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.EqualError(err, "read the signature of 9b74c989: nats: timeout")
				s.Equal(codes.Error, s.span("build.signature.get").Status().Code)
			},
		},
		{
			name:   "when the value is not a signature, it is an error",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", signatureKey).Return(s.broken(), nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorContains(err, "the signature of 9b74c989: ")
			},
		},
		{
			name:  "when the client has no reconcile bucket, it is an error",
			setup: func() {},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client(tc.bucket).BuildSignature(s.ctx, "9b74c989"))
		})
	}
}

func (s *BuildPublicTestSuite) TestPutBuildSignature() {
	endorsed := signature
	endorsed.PublicKey, endorsed.Endorsement = []byte{7}, []byte{8}
	tests := []struct {
		name         string
		bucket       string
		marshal      func(any) ([]byte, error)
		setup        func()
		validateFunc func(err error)
	}{
		{
			name: "when the bucket writes, it keeps the signature with no public key and no " +
				"endorsement, in a span with the SHA-256 and the key",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVPut(gomock.Any(), "reconcile", signatureKey, gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						var got types.BuildSignature
						s.Require().NoError(json.Unmarshal(data, &got))
						s.Equal(signature, got)

						return 1, nil
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				attrs := s.span("build.signature.put").Attributes()
				s.Contains(attrs, attribute.String("osapi.sha256", "9b74c989"))
				s.Contains(attrs, attribute.Int("osapi.build.key", 2))
				// The span has no key and no signature.
				s.Len(attrs, 2)
			},
		},
		{
			name:   "when the write fails, it is the error, and the span has it",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVPut(gomock.Any(), "reconcile", signatureKey, gomock.Any()).
					Return(uint64(0), errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the signature of 9b74c989: nats: timeout")
				s.Equal(codes.Error, s.span("build.signature.put").Status().Code)
			},
		},
		{
			name:    "when the signature does not marshal, it writes nothing",
			bucket:  "reconcile",
			marshal: func(any) ([]byte, error) { return nil, errors.New("no json") },
			setup:   func() {},
			validateFunc: func(err error) {
				s.EqualError(err, "marshal the signature of 9b74c989: no json")
			},
		},
		{
			name:  "when the client has no reconcile bucket, it is an error",
			setup: func() {},
			validateFunc: func(err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			c := s.client(tc.bucket)
			if tc.marshal != nil {
				c.JSONMarshalFn = tc.marshal
			}
			tc.validateFunc(c.PutBuildSignature(s.ctx, endorsed))
		})
	}
}

func TestBuildPublicTestSuite(t *testing.T) { suite.Run(t, new(BuildPublicTestSuite)) }
