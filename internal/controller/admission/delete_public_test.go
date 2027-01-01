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

package admission_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
)

// admitted stores an admitted record of machineID, admitted at at.
func (s *StorePublicTestSuite) admitted(
	machineID string,
	at time.Time,
) {
	s.put(admission.AcceptedKVPrefix+machineID, admission.AcceptedAgent{
		MachineID: machineID, Hostname: "web-" + machineID, Fingerprint: s.fp, AcceptedAt: at,
	})
}

func (s *StorePublicTestSuite) TestDelete() {
	s.Run("when the machine has records removes its key and each record", func() {
		s.admitted("m-1", s.at)
		s.put(admission.RevokedKVPrefix()+"m-1", admission.Record{MachineID: "m-1"})
		s.put(admission.RejectedKVPrefix()+"m-1", admission.Record{MachineID: "m-1"})
		s.pending("m-1", "web-01")
		s.admitted("m-2", s.at)

		attrs := s.spanAttrs("admission.delete", func(ctx context.Context) {
			s.Require().NoError(s.watcher.Delete(ctx, "m-1"))
		})

		s.Contains(attrs, attribute.String("osapi.agent.hostname", "web-01"))

		_, err := s.watcher.Get(context.Background(), "m-1")
		s.ErrorIs(err, admission.ErrNotFound, "it leaves no record")
		_, err = s.watcher.LookupAgentKey(context.Background(), "m-1")
		s.ErrorIs(err, admission.ErrAgentKeyNotFound, "nothing it signs verifies")
		_, err = s.watcher.Get(context.Background(), "m-2")
		s.NoError(err, "another machine stays")
	})

	s.Run("when the machine renews its NATS user during it gives no JWT", func() {
		s.NoError(s.renewDuring(nil, func() error {
			return s.watcher.Delete(context.Background(), "m-1")
		}))
	})

	s.Run("when the machine has no record returns ErrNotFound", func() {
		s.ErrorIs(s.watcher.Delete(context.Background(), "m-x"), admission.ErrNotFound)
	})

	for _, prefix := range []string{admission.AcceptedKVPrefix, admission.RevokedKVPrefix()} {
		s.Run("when the "+prefix+" record cannot be deleted returns the error", func() {
			kv := &fakeKV{ctrl: s.ctrl, data: map[string][]byte{}, failDelete: prefix}
			data, err := json.Marshal(admission.AcceptedAgent{MachineID: "m-1"})
			s.Require().NoError(err)
			kv.data[admission.AcceptedKVPrefix+"m-1"] = data
			w := admission.NewWatcher(slog.Default(), s.nc, kv, "enrollment", nil, false, "osapi")

			s.ErrorContains(w.Delete(context.Background(), "m-1"), "kv: down")
		})
	}
}

func (s *StorePublicTestSuite) TestDeleteBy() {
	tests := []struct {
		name      string
		machineID string
		// failDelete is the prefix of a record that cannot be deleted.
		failDelete   string
		validateFunc func(err error, log *joinLog)
	}{
		{
			name:      "when a reconciler deletes a machine, the audit entry has its principal",
			machineID: "m-1",
			validateFunc: func(err error, log *joinLog) {
				s.Require().NoError(err)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.ErrorIs(err, admission.ErrNotFound)
				s.Require().Len(log.entries, 1)
				s.Equal(audit.ActorReconciler, log.entries[0].Actor)
				s.Equal("reconciler:cluster", log.entries[0].User)
				s.Equal("agent.delete", log.entries[0].Action)
				s.Equal("m-1", log.entries[0].Target)
				s.Equal(http.StatusOK, log.entries[0].ResponseCode)
				s.Equal("hostname=web-m-1", log.entries[0].RequestSummary)
			},
		},
		{
			name:       "when a record after the key cannot be deleted, the audit entry has the error",
			machineID:  "m-1",
			failDelete: admission.RevokedKVPrefix(),
			validateFunc: func(err error, log *joinLog) {
				s.ErrorContains(err, "kv: down")
				// The key went before the error.
				_, err = s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.ErrorIs(err, admission.ErrAgentKeyNotFound)
				s.Require().Len(log.entries, 1)
				s.Equal("reconciler:cluster", log.entries[0].User)
				s.Equal("agent.delete", log.entries[0].Action)
				s.Equal("m-1", log.entries[0].Target)
				s.Equal(http.StatusInternalServerError, log.entries[0].ResponseCode)
				s.Contains(log.entries[0].RequestSummary, "hostname=web-m-1 error=")
				s.Contains(log.entries[0].RequestSummary, "kv: down")
			},
		},
		{
			name:      "when the machine has no record, it is ErrNotFound, with no audit entry",
			machineID: "m-x",
			validateFunc: func(err error, log *joinLog) {
				s.ErrorIs(err, admission.ErrNotFound)
				s.Empty(log.entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.admitted("m-1", s.at)
			s.kv.failDelete = tc.failDelete
			log := &joinLog{}
			s.watcher.SetAudit(log.writer(s.ctrl))

			tc.validateFunc(
				s.watcher.DeleteBy(context.Background(), "reconciler:cluster", tc.machineID), log)
		})
	}
}

func (s *StorePublicTestSuite) TestDeleteStale() {
	after := time.Hour
	errDown := errors.New("kv down")

	tests := []struct {
		name string
		// setup stores the records and gives the reads of seen.
		setup        func(seen *admissionMocks.MockSeen)
		validateFunc func(wait time.Duration, err error, log *joinLog, deleted int64)
	}{
		{
			name: "when an admitted machine has not reported for after deletes it",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(s.at.Add(-2*time.Hour), nil)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Equal(int64(1), deleted)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.ErrorIs(err, admission.ErrNotFound)
				s.Require().Len(log.entries, 1)
				s.Equal(audit.ActorSystem, log.entries[0].Actor)
				s.Equal("delete_after", log.entries[0].User)
				s.Equal("agent.delete", log.entries[0].Action)
				s.Equal("m-1", log.entries[0].Target)
			},
		},
		{
			name: "when an admitted machine never reported deletes it by its admission",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(time.Time{}, nil)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Equal(int64(1), deleted)
				s.Len(log.entries, 1)
			},
		},
		{
			name: "when a machine reported recently keeps it until its deadline",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(s.at.Add(-time.Minute), nil)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Equal(59*time.Minute, wait)
				s.Zero(deleted)
				s.Empty(log.entries)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.NoError(err)
			},
		},
		{
			name: "when a machine is in the registry keeps it for after",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(true, nil)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Equal(after, wait)
				s.Zero(deleted)
				s.Empty(log.entries)
			},
		},
		{
			name: "when a machine has no time keeps it",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", time.Time{})
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(time.Time{}, nil)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(deleted)
				s.Empty(log.entries)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.NoError(err)
			},
		},
		{
			name: "when a machine is not admitted keeps it",
			setup: func(*admissionMocks.MockSeen) {
				s.pending("m-1", "web-01")
			},
			validateFunc: func(wait time.Duration, err error, _ *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(deleted)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.NoError(err)
			},
		},
		{
			name:  "when a machine has no record does nothing",
			setup: func(*admissionMocks.MockSeen) {},
			validateFunc: func(wait time.Duration, err error, _ *joinLog, deleted int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(deleted)
			},
		},
		{
			name: "when the record does not read deletes nothing",
			setup: func(*admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				s.kv.failGet = admission.AcceptedKVPrefix
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, deleted int64) {
				s.ErrorContains(err, "kv: down")
				s.Zero(deleted)
				s.Empty(log.entries)
			},
		},
		{
			name: "when the registry does not read deletes nothing",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, errDown)
			},
			validateFunc: func(_ time.Duration, err error, _ *joinLog, deleted int64) {
				s.ErrorIs(err, errDown)
				s.Zero(deleted)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.NoError(err)
			},
		},
		{
			name: "when the last report does not read deletes nothing",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(time.Time{}, errDown)
			},
			validateFunc: func(_ time.Duration, err error, _ *joinLog, deleted int64) {
				s.ErrorIs(err, errDown)
				s.Zero(deleted)
				_, err = s.watcher.Get(context.Background(), "m-1")
				s.NoError(err)
			},
		},
		{
			name: "when the delete fails returns the error, which the audit entry has",
			setup: func(seen *admissionMocks.MockSeen) {
				s.admitted("m-1", s.at.Add(-48*time.Hour))
				s.kv.failDelete = admission.AcceptedKVPrefix
				seen.EXPECT().AgentRegistered(gomock.Any(), "m-1").Return(false, nil)
				seen.EXPECT().AgentLastSeen(gomock.Any(), "m-1").Return(time.Time{}, nil)
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, deleted int64) {
				s.ErrorContains(err, "kv: down")
				s.Zero(deleted)
				s.Require().Len(log.entries, 1)
				s.Equal("delete_after", log.entries[0].User)
				s.Equal(http.StatusInternalServerError, log.entries[0].ResponseCode)
				s.Contains(log.entries[0].RequestSummary, "kv: down")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			seen := admissionMocks.NewMockSeen(s.ctrl)
			tt.setup(seen)
			log := &joinLog{}
			s.watcher.SetAudit(log.writer(s.ctrl))
			ctx, reconcile := otel.Tracer("test").
				Start(context.Background(), "reconciler.reconcile")

			wait, err := s.watcher.DeleteStale(ctx, seen, "m-1", after)
			reconcile.End()

			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "admission.stale_cleanup" {
					span = sp
				}
			}
			s.Require().NotNil(span)
			s.Equal(reconcile.SpanContext().SpanID(), span.Parent().SpanID())
			s.Contains(span.Attributes(), attribute.String("osapi.agent.machine_id", "m-1"))
			var deleted int64 = -1
			for _, a := range span.Attributes() {
				if a.Key == "osapi.admission.deleted" {
					deleted = a.Value.AsInt64()
				}
			}
			tt.validateFunc(wait, err, log, deleted)
		})
	}
}

func (s *StorePublicTestSuite) TestFreeStaleName() {
	ctx := context.Background()
	grace := 5 * time.Minute
	// holder is the machine that the record of name gives, or "" with none.
	holder := func(name string) string {
		return string(s.kv.data[admission.NameKey(name)])
	}

	tests := []struct {
		name string
		// key is the record that the reconciler frees: the record of web-09
		// when it is empty.
		key string
		// machineID is the machine that the span names, when it is not empty.
		machineID string
		// setup stores the records.
		setup        func()
		validateFunc func(wait time.Duration, err error, log *joinLog, freed int64)
	}{
		{
			name:      "when the admitted record of its machine does not have the name, it is freed, with an audit entry",
			machineID: "m-1",
			setup: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-09")] = []byte("m-1")
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Equal(int64(1), freed)
				s.Empty(holder("web-09"))
				s.Require().Len(log.entries, 1)
				s.Equal(audit.ActorReconciler, log.entries[0].Actor)
				s.Equal("reconciler:stale-machine", log.entries[0].User)
				s.Equal("agent.name.free", log.entries[0].Action)
				s.Equal("m-1", log.entries[0].Target)
				s.Equal(http.StatusOK, log.entries[0].ResponseCode)
				s.Equal("name=web-09", log.entries[0].RequestSummary)
			},
		},
		{
			name: "when its machine has no admitted record, the name is freed",
			setup: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-9")
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Equal(int64(1), freed)
				s.Empty(holder("web-09"))
				s.Len(log.entries, 1)
			},
		},
		{
			name: "when the admitted record has the name as its hostname, it stays",
			key:  admission.NameKey("web-m-1"),
			setup: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-m-1")] = []byte("m-1")
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(freed)
				s.Equal("m-1", holder("web-m-1"))
				s.Empty(log.entries)
			},
		},
		{
			name: "when the admitted record has the name as its machine ID, it stays",
			key:  admission.NameKey("m-1"),
			setup: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("m-1")] = []byte("m-1")
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(freed)
				s.Equal("m-1", holder("m-1"))
				s.Empty(log.entries)
			},
		},
		{
			name: "when the record is younger than the grace period, it stays until it is older",
			setup: func() {
				s.kv.now = func() time.Time { return s.at.Add(-time.Minute) }
				_, err := s.kv.KVCreate(
					ctx,
					"enrollment",
					admission.NameKey("web-09"),
					[]byte("m-9"),
				)
				s.Require().NoError(err)
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Equal(4*time.Minute, wait)
				s.Zero(freed)
				s.Equal("m-9", holder("web-09"))
				s.Empty(log.entries)
			},
		},
		{
			name: "when a different machine claims the name after the read, it keeps the name",
			setup: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-9")
				s.kv.beforeDelete = func() {
					s.kv.data[admission.NameKey("web-09")] = []byte("m-2")
				}
			},
			validateFunc: func(wait time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(freed)
				s.Equal("m-2", holder("web-09"))
				s.Empty(log.entries)
			},
		},
		{
			name: "when its machine claims the name again after the read, it keeps the name",
			setup: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-09")] = []byte("m-1")
				s.kv.beforeDelete = func() {
					s.kv.beforeDelete = nil
					s.Require().NoError(s.other().RenameAgentKey(ctx, "m-1", "web-09"))
				}
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(freed)
				s.Equal("m-1", holder("web-09"))
				s.Empty(log.entries)
				record, err := s.watcher.LookupAgentKey(ctx, "m-1")
				s.Require().NoError(err)
				s.Equal("web-09", record.Hostname)
			},
		},
		{
			name: "when the key is not the key of a name, it is freed, and the audit entry has the key",
			key:  admission.NameKVPrefix + "!!",
			setup: func() {
				s.kv.data[admission.NameKVPrefix+"!!"] = []byte("m-9")
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Equal(int64(1), freed)
				s.Require().Len(log.entries, 1)
				s.Equal("name=name.!!", log.entries[0].RequestSummary)
			},
		},
		{
			name:  "when the record is gone, nothing is freed",
			setup: func() {},
			validateFunc: func(wait time.Duration, err error, log *joinLog, freed int64) {
				s.Require().NoError(err)
				s.Zero(wait)
				s.Zero(freed)
				s.Empty(log.entries)
			},
		},
		{
			name: "when the record does not read, it returns the error",
			setup: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-9")
				s.kv.failGet = admission.NameKVPrefix
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.ErrorContains(
					err,
					"read the name record "+admission.NameKey("web-09")+": kv: down",
				)
				s.Zero(freed)
				s.Empty(log.entries)
			},
		},
		{
			name: "when the admitted record does not read, nothing is freed",
			setup: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-09")] = []byte("m-1")
				s.kv.failGet = admission.AcceptedKVPrefix
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.ErrorContains(err, "kv: down")
				s.Zero(freed)
				s.Equal("m-1", holder("web-09"))
				s.Empty(log.entries)
			},
		},
		{
			name: "when the delete fails, it returns the error, with no audit entry",
			setup: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-9")
				s.kv.failDelete = admission.NameKVPrefix
			},
			validateFunc: func(_ time.Duration, err error, log *joinLog, freed int64) {
				s.ErrorContains(
					err,
					"free the name record "+admission.NameKey("web-09")+": kv: down",
				)
				s.Zero(freed)
				s.Equal("m-9", holder("web-09"))
				s.Empty(log.entries)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			tt.setup()
			log := &joinLog{}
			s.watcher.SetAudit(log.writer(s.ctrl))
			key := tt.key
			if key == "" {
				key = admission.NameKey("web-09")
			}
			reconcileCtx, reconcile := otel.Tracer("test").Start(ctx, "reconciler.reconcile")

			wait, err := s.watcher.FreeStaleName(
				reconcileCtx,
				"reconciler:stale-machine",
				key,
				grace,
			)
			reconcile.End()

			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "admission.name_cleanup" {
					span = sp
				}
			}
			s.Require().NotNil(span)
			s.Equal(reconcile.SpanContext().SpanID(), span.Parent().SpanID())
			if tt.machineID != "" {
				s.Contains(
					span.Attributes(),
					attribute.String("osapi.agent.machine_id", tt.machineID),
				)
			}
			var freed int64 = -1
			for _, a := range span.Attributes() {
				if a.Key == "osapi.admission.freed" {
					freed = a.Value.AsInt64()
				}
			}
			tt.validateFunc(wait, err, log, freed)
		})
	}
}
