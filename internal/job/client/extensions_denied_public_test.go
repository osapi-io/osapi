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

// deniedKey is the key of the deny list in the reconcile bucket.
const deniedKey = "extensions-denied"

type ExtensionsDeniedPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	nc       *jobmocks.MockNATSClient
	recorder *tracetest.SpanRecorder
	ctx      context.Context
}

func (s *ExtensionsDeniedPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	s.recorder = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
	s.ctx, _ = otel.Tracer("test").Start(context.Background(), "request")
}

// client is a job client with the reconcile bucket bucket.
func (s *ExtensionsDeniedPublicTestSuite) client(
	bucket string,
) *client.Client {
	c, err := client.New(slog.New(slog.DiscardHandler), s.nc, &client.Options{
		Timeout: time.Second, JobsBucket: "jobs", ConfigBucket: bucket,
	})
	s.Require().NoError(err)

	return c
}

// stored is the deny list list, as the bucket holds it at revision 7.
func (s *ExtensionsDeniedPublicTestSuite) stored(
	list ...types.ExtensionDenial,
) jetstream.KeyValueEntry {
	data, err := json.Marshal(list)
	s.Require().NoError(err)
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(uint64(7)).AnyTimes()

	return e
}

// span is the one span of the name that the row ended.
func (s *ExtensionsDeniedPublicTestSuite) span(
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

// at is the time of the entries of the tests.
var at = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// backupDenied is the entry that disables acme.backup at each version.
var backupDenied = types.ExtensionDenial{
	Name: "acme.backup", Reason: "it deletes the wrong backups", By: "alice", At: at,
}

func (s *ExtensionsDeniedPublicTestSuite) TestExtensionDenials() {
	tests := []struct {
		name         string
		bucket       string
		setup        func()
		validateFunc func(list []types.ExtensionDenial, err error)
	}{
		{
			name:   "when the bucket has the list, it is each entry, in a span",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(backupDenied), nil)
			},
			validateFunc: func(list []types.ExtensionDenial, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{backupDenied}, list)
				s.Equal(codes.Unset, s.span("extension.denied.get").Status().Code)
			},
		},
		{
			name:   "when no person wrote the list, it is empty",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(list []types.ExtensionDenial, err error) {
				s.Require().NoError(err)
				s.Empty(list)
				s.NotNil(list)
			},
		},
		{
			name:   "when the bucket does not read, it is the error, and the span has it",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ []types.ExtensionDenial, err error) {
				s.EqualError(err, "read the deny list of the extensions: nats: timeout")
				s.Equal(codes.Error, s.span("extension.denied.get").Status().Code)
			},
		},
		{
			name:   "when the value is not a list, it is an error",
			bucket: "reconcile",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte("{"))
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).Return(e, nil)
			},
			validateFunc: func(_ []types.ExtensionDenial, err error) {
				s.ErrorContains(err, "the deny list of the extensions: ")
			},
		},
		{
			name:  "when the client has no reconcile bucket, it is an error",
			setup: func() {},
			validateFunc: func(_ []types.ExtensionDenial, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client(tc.bucket).ExtensionDenials(s.ctx))
		})
	}
}

func (s *ExtensionsDeniedPublicTestSuite) TestDisableExtension() {
	v4 := types.ExtensionDenial{
		Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "bob", At: at,
	}
	// written is the list that the row wrote.
	var written []types.ExtensionDenial
	capture := func(_ context.Context, _, _ string, data []byte, _ ...uint64) (uint64, error) {
		s.Require().NoError(json.Unmarshal(data, &written))

		return 8, nil
	}
	tests := []struct {
		name         string
		in           types.ExtensionDenial
		setup        func()
		validateFunc func(err error)
	}{
		{
			name: "when no person wrote the list, it creates it with the entry, in a span " +
				"that names the extension and the version",
			in: v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", deniedKey, gomock.Any()).
					DoAndReturn(func(ctx context.Context, b, k string, data []byte) (uint64, error) {
						return capture(ctx, b, k, data)
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{v4}, written)
				sp := s.span("extension.disable")
				s.Contains(sp.Attributes(), attribute.String("osapi.extension.name", "acme.backup"))
				s.Contains(sp.Attributes(), attribute.String("osapi.extension.version", "v0.4.0"))
			},
		},
		{
			name: "when the list has the entry, the new one is in its place, over the revision",
			in:   types.ExtensionDenial{Name: "acme.backup", Reason: "again", By: "bob", At: at},
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(backupDenied, v4), nil)
				s.nc.EXPECT().
					KVUpdate(gomock.Any(), "reconcile", deniedKey, gomock.Any(), uint64(7)).
					DoAndReturn(func(ctx context.Context, b, k string, data []byte, rev uint64) (uint64, error) {
						return capture(ctx, b, k, data, rev)
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{
					v4, {Name: "acme.backup", Reason: "again", By: "bob", At: at},
				}, written)
			},
		},
		{
			name: "when another change wrote the list at the same time, it reads it again",
			in:   v4,
			setup: func() {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
						Return(s.stored(), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", deniedKey, gomock.Any(),
						uint64(7)).Return(uint64(0), jetstream.ErrKeyExists),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
						Return(s.stored(backupDenied), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", deniedKey, gomock.Any(),
						uint64(7)).
						DoAndReturn(func(ctx context.Context, b, k string, data []byte, rev uint64) (uint64, error) {
							return capture(ctx, b, k, data, rev)
						}),
				)
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{backupDenied, v4}, written)
			},
		},
		{
			name: "when the list changes at each write, it stops with an error",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(), nil).Times(3)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", deniedKey, gomock.Any(),
					uint64(7)).Return(uint64(0), jetstream.ErrKeyExists).Times(3)
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the deny list of the extensions: it changed 3 times "+
					"while it was written")
				s.Equal(codes.Error, s.span("extension.disable").Status().Code)
			},
		},
		{
			name: "when the write fails, it is the error",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", deniedKey, gomock.Any()).
					Return(uint64(0), errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the deny list of the extensions: nats: timeout")
			},
		},
		{
			name: "when the list does not read, it writes nothing",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "read the deny list of the extensions: nats: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			written = nil
			tc.setup()
			tc.validateFunc(s.client("reconcile").DisableExtension(s.ctx, tc.in))
		})
	}
}

func (s *ExtensionsDeniedPublicTestSuite) TestEnableExtension() {
	v4 := types.ExtensionDenial{Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", At: at}
	var written []types.ExtensionDenial
	tests := []struct {
		name         string
		version      string
		marshal      func(any) ([]byte, error)
		setup        func()
		validateFunc func(err error)
	}{
		{
			name: "when the list has the entry of each version, it takes only that one off, " +
				"in a span",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(backupDenied, v4), nil)
				s.nc.EXPECT().
					KVUpdate(gomock.Any(), "reconcile", deniedKey, gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						s.Require().NoError(json.Unmarshal(data, &written))

						return 8, nil
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{v4}, written)
				sp := s.span("extension.enable")
				s.Contains(sp.Attributes(), attribute.String("osapi.extension.name", "acme.backup"))
			},
		},
		{
			name:    "when the list has no entry of the version, it is job.ErrNotFound",
			version: "v0.5.0",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(backupDenied, v4), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "the deny list has no entry of acme.backup@v0.5.0")
				s.Equal(codes.Error, s.span("extension.enable").Status().Code)
			},
		},
		{
			name: "when no person wrote the list, it is job.ErrNotFound",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "the deny list has no entry of acme.backup")
			},
		},
		{
			name: "when the list does not marshal, it writes nothing",
			marshal: func(any) ([]byte, error) {
				return nil, errors.New("no json")
			},
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", deniedKey).
					Return(s.stored(backupDenied), nil)
			},
			validateFunc: func(err error) {
				s.EqualError(err, "marshal the deny list of the extensions: no json")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			c := s.client("reconcile")
			if tc.marshal != nil {
				c.JSONMarshalFn = tc.marshal
			}
			tc.validateFunc(c.EnableExtension(s.ctx, "acme.backup", tc.version))
		})
	}
}

func TestExtensionsDeniedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionsDeniedPublicTestSuite))
}
