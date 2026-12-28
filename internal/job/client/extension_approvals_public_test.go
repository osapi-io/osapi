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

// approvalsKey is the key of the approval list in the reconcile bucket.
const approvalsKey = "extension-approvals"

type ExtensionApprovalsPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	nc       *jobmocks.MockNATSClient
	recorder *tracetest.SpanRecorder
	ctx      context.Context
	// written is the list that the row wrote.
	written []types.ExtensionApproval
}

func (s *ExtensionApprovalsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	s.recorder = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
	s.ctx, _ = otel.Tracer("test").Start(context.Background(), "request")
	s.written = nil
}

// client is a job client with the reconcile bucket bucket.
func (s *ExtensionApprovalsPublicTestSuite) client(
	bucket string,
) *client.Client {
	c, err := client.New(slog.New(slog.DiscardHandler), s.nc, &client.Options{
		Timeout: time.Second, JobsBucket: "jobs", ConfigBucket: bucket,
	})
	s.Require().NoError(err)

	return c
}

// stored is the approval list list, as the bucket holds it at revision 7.
func (s *ExtensionApprovalsPublicTestSuite) stored(
	list ...types.ExtensionApproval,
) jetstream.KeyValueEntry {
	data, err := json.Marshal(list)
	s.Require().NoError(err)
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(uint64(7)).AnyTimes()

	return e
}

// has makes the bucket give the list list, which the row then writes over
// its revision.
func (s *ExtensionApprovalsPublicTestSuite) has(
	list ...types.ExtensionApproval,
) {
	s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).Return(s.stored(list...), nil)
}

// writes keeps the list that the row writes over revision 7 in written.
func (s *ExtensionApprovalsPublicTestSuite) writes() {
	s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", approvalsKey, gomock.Any(), uint64(7)).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
			s.Require().NoError(json.Unmarshal(data, &s.written))

			return 8, nil
		})
}

// creates keeps the list that the row writes in a new key in written.
func (s *ExtensionApprovalsPublicTestSuite) creates() {
	s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
		Return(nil, jetstream.ErrKeyNotFound)
	s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", approvalsKey, gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
			s.Require().NoError(json.Unmarshal(data, &s.written))

			return 1, nil
		})
}

// span is the one span of the name that the row ended.
func (s *ExtensionApprovalsPublicTestSuite) span(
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

// The entries of the tests: the kill switch of acme.backup at each version,
// a pending module, an approved module and a denied module.
var (
	backupDenied = types.ExtensionApproval{
		ID: "752c9bf7f5fa52d3", State: types.ExtensionDenied,
		Parts:     []types.ExtensionPart{{Name: "acme.backup"}},
		DecidedBy: "alice", DecidedAt: at, Reason: "it deletes the wrong backups",
	}
	backupPending = types.ExtensionApproval{
		ID: "cb9d237c8a48b7f7", State: types.ExtensionPending,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
		Sum: "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
		Parts: []types.ExtensionPart{{
			Name: "acme.backup", Kind: types.ExtensionBehavior,
			Module: "github.com/acme/osapi-backup",
			Powers: types.ExtensionPowers{
				ReadsFiles: []string{"/etc/backup.conf"}, Runs: []string{"tar"},
			},
		}},
		RequestedBy: "alice", RequestedAt: at,
	}
	diskApproved = types.ExtensionApproval{
		ID: "ea5437ac781ab282", State: types.ExtensionApproved,
		Module: "github.com/acme/osapi-disk", ModuleVersion: "v1.0.0",
		Sum:         "h1:diskdiskdiskdiskdiskdiskdiskdiskdiskdiskdis=",
		Parts:       []types.ExtensionPart{{Name: "acme.disk", Kind: types.ExtensionBehavior}},
		RequestedBy: "alice", RequestedAt: at, DecidedBy: "bob", DecidedAt: at,
	}
	diskDenied = types.ExtensionApproval{
		ID: "ea5437ac781ab282", State: types.ExtensionDenied,
		Module: "github.com/acme/osapi-disk", ModuleVersion: "v1.0.0",
		Parts: []types.ExtensionPart{
			{Name: "acme.disk", Kind: types.ExtensionBehavior},
			{Name: "acme.raid", Kind: types.ExtensionCollector},
		},
		DecidedBy: "bob", DecidedAt: at, Reason: "it formats disks",
	}
)

func (s *ExtensionApprovalsPublicTestSuite) TestExtensionApprovals() {
	tests := []struct {
		name         string
		bucket       string
		setup        func()
		validateFunc func(list []types.ExtensionApproval, err error)
	}{
		{
			name:   "when the bucket has the list, it is each entry, in a span with the count",
			bucket: "reconcile",
			setup:  func() { s.has(backupDenied, backupPending) },
			validateFunc: func(list []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{backupDenied, backupPending}, list)
				s.Equal([]attribute.KeyValue{attribute.Int("osapi.extension.approval.count", 2)},
					s.span("extension.approval.list").Attributes())
			},
		},
		{
			name:   "when nothing wrote the list, it is empty",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(list []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Empty(list)
				s.NotNil(list)
			},
		},
		{
			name:   "when the bucket does not read, it is the error, and the span has it",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ []types.ExtensionApproval, err error) {
				s.EqualError(err, "read the approval list of the extensions: nats: timeout")
				s.Equal(codes.Error, s.span("extension.approval.list").Status().Code)
			},
		},
		{
			name:   "when the value is not a list, it is an error",
			bucket: "reconcile",
			setup: func() {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte("{"))
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).Return(e, nil)
			},
			validateFunc: func(_ []types.ExtensionApproval, err error) {
				s.ErrorContains(err, "the approval list of the extensions: ")
			},
		},
		{
			name:  "when the client has no reconcile bucket, it is an error",
			setup: func() {},
			validateFunc: func(_ []types.ExtensionApproval, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client(tc.bucket).ExtensionApprovals(s.ctx))
		})
	}
}

func (s *ExtensionApprovalsPublicTestSuite) TestExtensionDenials() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(list []types.ExtensionDenial, err error)
	}{
		{
			name: "when the list has denied entries, it is each part of each, at the version " +
				"of its module, and no pending or approved entry, in a span",
			setup: func() { s.has(backupDenied, backupPending, diskApproved, diskDenied) },
			validateFunc: func(list []types.ExtensionDenial, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionDenial{
					{
						Name: "acme.backup", By: "alice", At: at,
						Reason: "it deletes the wrong backups",
					},
					{
						Name: "acme.disk", Version: "v1.0.0", By: "bob", At: at,
						Reason: "it formats disks",
					},
					{
						Name: "acme.raid", Version: "v1.0.0", By: "bob", At: at,
						Reason: "it formats disks",
					},
				}, list)
				s.Equal(codes.Unset, s.span("extension.denied.get").Status().Code)
			},
		},
		{
			name: "when nothing wrote the list, it is empty",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(list []types.ExtensionDenial, err error) {
				s.Require().NoError(err)
				s.Empty(list)
				s.NotNil(list)
			},
		},
		{
			name: "when the bucket does not read, it is the error, and the span has it",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(list []types.ExtensionDenial, err error) {
				s.EqualError(err, "read the approval list of the extensions: nats: timeout")
				s.Nil(list)
				s.Equal(codes.Error, s.span("extension.denied.get").Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client("reconcile").ExtensionDenials(s.ctx))
		})
	}
}

func (s *ExtensionApprovalsPublicTestSuite) TestDisableExtension() {
	v4 := types.ExtensionDenial{
		Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "bob", At: at,
	}
	v4Entry := types.ExtensionApproval{
		ID: "83272c47e503f60e", State: types.ExtensionDenied, ModuleVersion: "v0.4.0",
		Parts:     []types.ExtensionPart{{Name: "acme.backup"}},
		DecidedBy: "bob", DecidedAt: at, Reason: "a bug",
	}
	tests := []struct {
		name         string
		in           types.ExtensionDenial
		setup        func()
		validateFunc func(err error)
	}{
		{
			name: "when nothing wrote the list, it creates it with a denied entry of the " +
				"name and the version, in a span that names them",
			in:    v4,
			setup: s.creates,
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{v4Entry}, s.written)
				sp := s.span("extension.disable")
				s.Equal([]attribute.KeyValue{
					attribute.String("osapi.extension.name", "acme.backup"),
					attribute.String("osapi.extension.version", "v0.4.0"),
				}, sp.Attributes())
			},
		},
		{
			name: "when the list has the entry of the name and the version, the new one is " +
				"in its place, and a module of the extension keeps its entry",
			in: types.ExtensionDenial{Name: "acme.backup", Reason: "again", By: "bob", At: at},
			setup: func() {
				s.has(backupDenied, backupPending)
				s.writes()
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				again := backupDenied
				again.DecidedBy, again.Reason = "bob", "again"
				s.Equal([]types.ExtensionApproval{backupPending, again}, s.written)
			},
		},
		{
			name: "when another change wrote the list at the same time, it reads it again",
			in:   v4,
			setup: func() {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
						Return(s.stored(), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", approvalsKey, gomock.Any(),
						uint64(7)).Return(uint64(0), jetstream.ErrKeyExists),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
						Return(s.stored(backupDenied), nil),
				)
				s.writes()
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{backupDenied, v4Entry}, s.written)
			},
		},
		{
			name: "when the list changes at each write, it stops with an error",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(s.stored(), nil).Times(3)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", approvalsKey, gomock.Any(),
					uint64(7)).Return(uint64(0), jetstream.ErrKeyExists).Times(3)
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the approval list of the extensions: it changed 3 "+
					"times while it was written")
				s.Equal(codes.Error, s.span("extension.disable").Status().Code)
			},
		},
		{
			name: "when the write fails, it is the error",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", approvalsKey, gomock.Any()).
					Return(uint64(0), errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "write the approval list of the extensions: nats: timeout")
			},
		},
		{
			name: "when the list does not read, it writes nothing",
			in:   v4,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.EqualError(err, "read the approval list of the extensions: nats: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client("reconcile").DisableExtension(s.ctx, tc.in))
		})
	}
}

func (s *ExtensionApprovalsPublicTestSuite) TestEnableExtension() {
	v4 := types.ExtensionApproval{
		ID: "83272c47e503f60e", State: types.ExtensionDenied, ModuleVersion: "v0.4.0",
		Parts: []types.ExtensionPart{{Name: "acme.backup"}}, DecidedAt: at,
	}
	tests := []struct {
		name         string
		ext          string
		version      string
		marshal      func(any) ([]byte, error)
		setup        func()
		validateFunc func(err error)
	}{
		{
			name: "when the list has the entry of each version, it takes only that one off, " +
				"in a span",
			ext: "acme.backup",
			setup: func() {
				s.has(backupDenied, v4)
				s.writes()
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{v4}, s.written)
				s.Equal([]attribute.KeyValue{
					attribute.String("osapi.extension.name", "acme.backup"),
					attribute.String("osapi.extension.version", ""),
				}, s.span("extension.enable").Attributes())
			},
		},
		{
			name: "when a denied module has the extension at the version, it takes the entry " +
				"of the module off, and keeps an approved one",
			ext:     "acme.raid",
			version: "v1.0.0",
			setup: func() {
				s.has(backupPending, diskDenied)
				s.writes()
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{backupPending}, s.written)
			},
		},
		{
			name:    "when the list has no denied entry of the version, it is job.ErrNotFound",
			ext:     "acme.backup",
			version: "v0.4.0",
			setup:   func() { s.has(backupDenied, backupPending) },
			validateFunc: func(err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "the deny list has no entry of acme.backup@v0.4.0")
				s.Equal(codes.Error, s.span("extension.enable").Status().Code)
			},
		},
		{
			name: "when nothing wrote the list, it is job.ErrNotFound",
			ext:  "acme.backup",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "the deny list has no entry of acme.backup")
			},
		},
		{
			name: "when the list does not marshal, it writes nothing",
			ext:  "acme.backup",
			marshal: func(any) ([]byte, error) {
				return nil, errors.New("no json")
			},
			setup: func() { s.has(backupDenied) },
			validateFunc: func(err error) {
				s.EqualError(err, "marshal the approval list of the extensions: no json")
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
			tc.validateFunc(c.EnableExtension(s.ctx, tc.ext, tc.version))
		})
	}
}

func (s *ExtensionApprovalsPublicTestSuite) TestRequestExtensionApprovals() {
	// request is the request of the pending module, as the sign route gives
	// it: no ID and no state.
	request := backupPending
	request.ID, request.State = "", ""
	disk := diskApproved
	disk.ID, disk.State, disk.DecidedBy, disk.DecidedAt = "", "", "", time.Time{}
	tests := []struct {
		name         string
		requests     []types.ExtensionApproval
		setup        func()
		validateFunc func(got []types.ExtensionApproval, err error)
	}{
		{
			name: "when the list has no entry of the module at its version with its hash, it " +
				"puts a pending one, with the ID of the three, in a span with each module",
			requests: []types.ExtensionApproval{request},
			setup:    s.creates,
			validateFunc: func(got []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{backupPending}, got)
				s.Equal([]types.ExtensionApproval{backupPending}, s.written)
				s.Equal([]attribute.KeyValue{attribute.StringSlice("osapi.extension.module",
					[]string{"github.com/acme/osapi-backup@v0.4.0"})},
					s.span("extension.approval.request").Attributes())
			},
		},
		{
			name: "when the list has the entry of a module, it keeps it and gives it, and " +
				"adds the others",
			requests: []types.ExtensionApproval{disk, request},
			setup: func() {
				s.has(backupDenied, diskApproved)
				s.writes()
			},
			validateFunc: func(got []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{diskApproved, backupPending}, got)
				s.Equal([]types.ExtensionApproval{backupDenied, diskApproved, backupPending},
					s.written)
			},
		},
		{
			name: "when the hash of the module is a different one, it is a new entry",
			requests: []types.ExtensionApproval{func() types.ExtensionApproval {
				r := disk
				r.Sum = "h1:other"

				return r
			}()},
			setup: func() {
				s.has(diskApproved)
				s.writes()
			},
			validateFunc: func(got []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Len(s.written, 2)
				s.Equal(types.ExtensionPending, got[0].State)
				s.NotEqual(diskApproved.ID, got[0].ID)
			},
		},
		{
			name: "when another change wrote the list at the same time, it gives the entries " +
				"of the list that it wrote",
			requests: []types.ExtensionApproval{request},
			setup: func() {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
						Return(s.stored(), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", approvalsKey, gomock.Any(),
						uint64(7)).Return(uint64(0), jetstream.ErrKeyExists),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
						Return(s.stored(backupPending), nil),
				)
				s.writes()
			},
			validateFunc: func(got []types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal([]types.ExtensionApproval{backupPending}, got)
				s.Equal([]types.ExtensionApproval{backupPending}, s.written)
			},
		},
		{
			name:     "when the list does not read, it is the error, and the span has it",
			requests: []types.ExtensionApproval{request},
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", approvalsKey).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ []types.ExtensionApproval, err error) {
				s.EqualError(err, "read the approval list of the extensions: nats: timeout")
				s.Equal(codes.Error, s.span("extension.approval.request").Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client("reconcile").RequestExtensionApprovals(s.ctx, tc.requests))
		})
	}
}

func (s *ExtensionApprovalsPublicTestSuite) TestDecideExtensionApproval() {
	later := at.Add(time.Hour)
	tests := []struct {
		name         string
		in           types.ExtensionApproval
		setup        func()
		validateFunc func(got types.ExtensionApproval, err error)
	}{
		{
			name: "when the entry is pending, it gets the state, who decided, when and why, " +
				"in a span with the ID and the state",
			in: types.ExtensionApproval{
				ID: backupPending.ID, State: types.ExtensionDenied, DecidedBy: "bob",
				DecidedAt: later, Reason: "it reads the keys",
			},
			setup: func() {
				s.has(backupDenied, backupPending)
				s.writes()
			},
			validateFunc: func(got types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				want := backupPending
				want.State, want.DecidedBy, want.DecidedAt = types.ExtensionDenied, "bob", later
				want.Reason = "it reads the keys"
				s.Equal(want, got)
				s.Equal([]types.ExtensionApproval{backupDenied, want}, s.written)
				s.Equal([]attribute.KeyValue{
					attribute.String("osapi.extension.approval.id", backupPending.ID),
					attribute.String("osapi.extension.approval.state", "denied"),
				}, s.span("extension.approval.decide").Attributes())
			},
		},
		{
			name: "when the entry of the ID is decided, it is job.ErrNotFound, and writes " +
				"nothing",
			in: types.ExtensionApproval{
				ID: diskApproved.ID, State: types.ExtensionDenied, DecidedBy: "bob",
			},
			setup: func() { s.has(diskApproved) },
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, job.ErrNotFound)
				s.ErrorContains(err, "the approval list has no pending entry ea5437ac781ab282")
				s.Equal(codes.Error, s.span("extension.approval.decide").Status().Code)
			},
		},
		{
			name:  "when the list has no entry of the ID, it is job.ErrNotFound",
			in:    types.ExtensionApproval{ID: "0000000000000000", State: types.ExtensionApproved},
			setup: func() { s.has(backupPending) },
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, job.ErrNotFound)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(s.client("reconcile").DecideExtensionApproval(s.ctx, tc.in))
		})
	}
}

func TestExtensionApprovalsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionApprovalsPublicTestSuite))
}
