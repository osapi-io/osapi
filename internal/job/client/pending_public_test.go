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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type PendingPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	nc   *jobmocks.MockNATSClient
	jobs *client.Client
}

func (s *PendingPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	var err error
	s.jobs, err = newTrusted(
		s.nc,
		&client.Options{Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS"},
	)
	s.Require().NoError(err)
}

func (s *PendingPublicTestSuite) TearDownSubTest() {
	client.ResetConfirmFn()
	s.ctrl.Finish()
}

func (s *PendingPublicTestSuite) entry(
	key string,
	value string,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Key().Return(key).AnyTimes()
	e.EXPECT().Value().Return([]byte(value)).AnyTimes()

	return e
}

// The results of a change of job-2 on web-1, which the agent of m-web-1
// signs.
const (
	pendingValue = `{"status":"pending","hostname":"web-1"}`
	rolledBack   = `{"status":"failed","error_code":"rolled_back",` +
		`"error":"rolled back: the controller did not hear from web-1","hostname":"web-1"}`
	completed = `{"status":"completed","hostname":"web-1"}`
	// toWeb1 is the record of job-2, a job to one host.
	toWeb1 = `{"id":"job-2","subject":"jobs.modify.host.m_web_1"}`
)

// settled is what one SettlePending did.
type settled struct {
	wait      time.Duration
	err       error
	confirmed []string
	entries   []audit.Entry
	spans     []sdktrace.ReadOnlySpan
	parent    trace.SpanContext
	put       string
	deleted   bool
}

func (s *PendingPublicTestSuite) TestSettlePending() {
	const marker = "pending.job-2.web-1"
	errDown := errors.New("nats down")

	tests := []struct {
		name string
		// key is the key of the marker; empty is pending.job-2.web-1.
		key string
		// marker is the value of the marker; empty is none.
		marker    string
		markerErr error
		// results are the results of the change by key; an empty value is
		// gone. None is no key. failRead is a result whose read fails.
		results  map[string]string
		failRead string
		// record is the record of the job; empty is toWeb1, and gone none.
		record string
		gone   bool
		// later are results that the agent writes after the first settle,
		// which runs again then.
		later   map[string]string
		keysErr error
		confirm error
		// auditErr fails a write of the audit log; errNoLog is no log.
		auditErr error
		// claim is a rollback that claims its audit entry, with claimErr as
		// the answer of the create; claimBack is a claim that is given back,
		// with claimBackErr as the answer of the delete.
		claim        bool
		claimErr     error
		claimBack    bool
		claimBackErr error
		putErr       error
		deleteErr    error
		validateFunc func(r settled)
	}{
		{
			name:    "when a change is pending, its confirm is sent to the machine of its result, audited, and the change waits for its final result",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.False(r.deleted)
				s.JSONEq(`{"tried":"responses.job-2.web-1.3"}`, r.put)
				s.Require().Len(r.entries, 1)
				s.Equal(audit.ActorSystem, r.entries[0].Actor)
				s.Equal("controller", r.entries[0].User)
				s.Equal("pending.confirm", r.entries[0].Action)
				s.Equal("job-2", r.entries[0].Target)
				s.Equal(200, r.entries[0].ResponseCode)
				s.Equal("the confirm of web-1 was sent", r.entries[0].RequestSummary)
				s.Require().Len(r.spans, 1)
				s.Equal("pending.send_confirm", r.spans[0].Name())
				s.Equal(r.parent.SpanID(), r.spans[0].Parent().SpanID())
				s.Contains(r.spans[0].Attributes(), attribute.String("osapi.job.id", "job-2"))
				s.Contains(
					r.spans[0].Attributes(),
					attribute.String("osapi.agent.machine_id", "m-web-1"),
				)
			},
		},
		{
			name:    "when the confirm was sent, the final result of the agent deletes the marker",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			later:   map[string]string{"responses.job-2.web-1.4": completed},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Zero(r.wait)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.True(r.deleted)
				s.Len(r.entries, 1)
			},
		},
		{
			// The agent answers a confirm that comes after its rescue with
			// success and confirmed false, and reports the rollback up to
			// 5 s later.
			name:    "when the rescue rolled the change back before the confirm came, the rollback still gets its entry",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			later:   map[string]string{"responses.job-2.web-1.4": rolledBack},
			claim:   true,
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Zero(r.wait)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.True(r.deleted)
				s.Require().Len(r.entries, 2)
				s.Equal("pending.confirm", r.entries[0].Action)
				s.Equal(200, r.entries[0].ResponseCode)
				s.Equal("pending.rollback", r.entries[1].Action)
				s.Equal(audit.ActorAgent, r.entries[1].Actor)
			},
		},
		{
			name:   "when the marker is not JSON, it is the error",
			marker: "not json",
			validateFunc: func(r settled) {
				s.ErrorContains(r.err, "read the marker pending.job-2.web-1: invalid character")
			},
		},
		{
			name:   "when a machine that is not the target completed the change, the target still gets its confirm",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": `{"status":"completed","hostname":"web-2"}`,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.False(r.deleted)
				s.JSONEq(`{"tried":"responses.job-2.web-1.3"}`, r.put)
			},
		},
		{
			name:   "when a machine that is not the target has a pending result, the confirm is sent to the target",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": `{"status":"pending","hostname":"web-2"}`,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.JSONEq(`{"tried":"responses.job-2.web-1.3"}`, r.put)
			},
		},
		{
			name:   "when a machine that is not the target rolled back, the change waits with no rollback entry",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": `{"status":"failed","error_code":"rolled_back","hostname":"web-2"}`,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.False(r.deleted)
				s.Require().Len(r.entries, 1)
				s.Equal("pending.confirm", r.entries[0].Action)
			},
		},
		{
			name:    "when the change is of a broadcast, the machine of its result gets the confirm",
			marker:  "{}",
			record:  `{"id":"job-2","subject":"jobs.modify._all"}`,
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
			},
		},
		{
			name:    "when the record of the job is gone, no result is used",
			marker:  "{}",
			gone:    true,
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Empty(r.confirmed)
				s.False(r.deleted)
			},
		},
		{
			name:     "when the record of the job cannot be read, it is an error, and the marker stays",
			marker:   "{}",
			failRead: "jobs.job-2",
			results:  map[string]string{"responses.job-2.web-1.3": completed},
			validateFunc: func(r settled) {
				s.ErrorIs(r.err, errDown)
				s.False(r.deleted)
			},
		},
		{
			name:    "when the record of the job does not parse, it is an error, and the marker stays",
			marker:  "{}",
			record:  "not json",
			results: map[string]string{"responses.job-2.web-1.3": completed},
			validateFunc: func(r settled) {
				s.ErrorContains(r.err, "failed to parse job data")
				s.False(r.deleted)
			},
		},
		{
			name:    "when the record is of a different job, it is an error, and the marker stays",
			marker:  "{}",
			record:  `{"id":"job-1","subject":"jobs.modify.host.m_web_1"}`,
			results: map[string]string{"responses.job-2.web-1.3": completed},
			validateFunc: func(r settled) {
				s.ErrorIs(r.err, client.ErrRecordNotForJob)
				s.False(r.deleted)
			},
		},
		{
			name:    "when the pending result came after the job timeout, with no request that waits, its marker gets the confirm",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.9": pendingValue},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.JSONEq(`{"tried":"responses.job-2.web-1.9"}`, r.put)
			},
		},
		{
			name:     "when the audit log fails, the confirm is still sent",
			marker:   "{}",
			results:  map[string]string{"responses.job-2.web-1.3": pendingValue},
			auditErr: errors.New("stream down"),
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.JSONEq(`{"tried":"responses.job-2.web-1.3"}`, r.put)
			},
		},
		{
			name:     "when the controller keeps no audit log, the confirm is sent with no entry",
			marker:   "{}",
			results:  map[string]string{"responses.job-2.web-1.3": pendingValue},
			auditErr: errNoLog,
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.Empty(r.entries)
				s.False(r.deleted)
			},
		},
		{
			name:    "when the change cut its host off, the failed confirm is audited and the marker keeps the result that it tried",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			confirm: errors.New("unreachable"),
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.False(r.deleted)
				s.JSONEq(`{"tried":"responses.job-2.web-1.3"}`, r.put)
				s.Require().Len(r.entries, 1)
				s.Equal(500, r.entries[0].ResponseCode)
				s.Equal("the confirm of web-1 failed: unreachable", r.entries[0].RequestSummary)
				s.Require().Len(r.spans, 1)
				s.Equal("unreachable", r.spans[0].Status().Description)
			},
		},
		{
			name:    "when a new leader finds the marker of a confirm that failed, it waits for the final result and does not send it again",
			marker:  `{"tried":"responses.job-2.web-1.3"}`,
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Empty(r.confirmed)
				s.Empty(r.put)
				s.False(r.deleted)
			},
		},
		{
			name:   "when the agent writes its pending result again, the confirm is sent for the new result",
			marker: `{"tried":"responses.job-2.web-1.3"}`,
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": pendingValue,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
				s.JSONEq(`{"tried":"responses.job-2.web-1.4"}`, r.put)
			},
		},
		{
			name:   "when the rescue rolled the change back, the rollback is the agent's entry and the marker is deleted",
			marker: `{"tried":"responses.job-2.web-1.3"}`,
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": rolledBack,
			},
			claim: true,
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Zero(r.wait)
				s.Empty(r.confirmed)
				s.True(r.deleted)
				s.Require().Len(r.entries, 1)
				s.Equal(audit.ActorAgent, r.entries[0].Actor)
				s.Equal("m-web-1", r.entries[0].User)
				s.Equal("pending.rollback", r.entries[0].Action)
				s.Equal("job-2", r.entries[0].Target)
				s.Equal(
					"rolled back: the controller did not hear from web-1",
					r.entries[0].RequestSummary,
				)
				s.Require().Len(r.spans, 1)
				s.Equal("pending.audit_rollback", r.spans[0].Name())
				s.Equal(r.parent.SpanID(), r.spans[0].Parent().SpanID())
			},
		},
		{
			name:     "when the rollback has its entry already, none is written and the marker is deleted",
			marker:   "{}",
			results:  map[string]string{"responses.job-2.web-1.4": rolledBack},
			claim:    true,
			claimErr: jetstream.ErrKeyExists,
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Empty(r.entries)
				s.True(r.deleted)
			},
		},
		{
			// A create of a key that is there gives ErrKeyExists, also
			// with the error 10164 of a replicated bucket.
			name:    "when the rollback has its entry already on a replicated bucket, none is written",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.4": rolledBack},
			claim:   true,
			claimErr: fmt.Errorf(
				"%w: %w",
				&jetstream.APIError{
					Code:        400,
					ErrorCode:   10164,
					Description: "wrong last sequence",
				},
				jetstream.ErrKeyExists,
			),
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Empty(r.entries)
				s.True(r.deleted)
			},
		},
		{
			name:     "when the rollback cannot be claimed, no entry is written and the marker stays for the next reconcile",
			marker:   "{}",
			results:  map[string]string{"responses.job-2.web-1.4": rolledBack},
			claim:    true,
			claimErr: errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "claim the audit entry of the rollback of job-2: nats down")
				s.Empty(r.entries)
				s.False(r.deleted)
				s.Require().Len(r.spans, 1)
				s.Equal(r.err.Error(), r.spans[0].Status().Description)
			},
		},
		{
			name:      "when the entry of a rollback cannot be written, the claim is given back and the marker stays",
			marker:    "{}",
			results:   map[string]string{"responses.job-2.web-1.4": rolledBack},
			auditErr:  errors.New("stream down"),
			claim:     true,
			claimBack: true,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "audit the rollback of job-2: stream down")
				s.False(r.deleted)
			},
		},
		{
			name:         "when the claim of a rollback whose entry is not written cannot be given back, the error says that it stays",
			marker:       "{}",
			results:      map[string]string{"responses.job-2.web-1.4": rolledBack},
			auditErr:     errors.New("stream down"),
			claim:        true,
			claimBack:    true,
			claimBackErr: errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "audit the rollback of job-2: stream down\n"+
					"give back the claim audited.job-2.web-1, which stays: nats down")
				s.False(r.deleted)
			},
		},
		{
			name:     "when the controller keeps no audit log, a rollback claims nothing and the marker is deleted",
			marker:   "{}",
			results:  map[string]string{"responses.job-2.web-1.4": rolledBack},
			auditErr: errNoLog,
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Empty(r.spans)
				s.True(r.deleted)
			},
		},
		{
			name:   "when the change has its final result, the marker is deleted with no entry",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": completed,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Empty(r.confirmed)
				s.Empty(r.entries)
				s.True(r.deleted)
			},
		},
		{
			name:   "when the agent has written no result yet, the change waits",
			marker: "{}",
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal(15*time.Second, r.wait)
				s.Empty(r.confirmed)
				s.False(r.deleted)
			},
		},
		{
			name:   "when the read of the final result fails, nothing is confirmed, the marker stays, and the reconcile runs again",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.3": pendingValue,
				"responses.job-2.web-1.4": rolledBack,
			},
			failRead: "responses.job-2.web-1.4",
			validateFunc: func(r settled) {
				s.EqualError(r.err, "read result responses.job-2.web-1.4: nats down")
				s.Empty(r.confirmed)
				s.Empty(r.entries)
				s.False(r.deleted)
			},
		},
		{
			name:   "when a result is gone or does not verify, it is left out",
			marker: "{}",
			results: map[string]string{
				"responses.job-2.web-1.2": "",
				"responses.job-2.web-1.3": "not json",
				"responses.job-2.web-1.4": pendingValue,
			},
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Equal([]string{"m-web-1/job-2"}, r.confirmed)
			},
		},
		{
			name: "when the marker is gone, nothing is done",
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Zero(r.wait)
				s.Empty(r.confirmed)
			},
		},
		{
			name: "when the key is not a marker, nothing is done",
			key:  "other.job-2.web-1",
			validateFunc: func(r settled) {
				s.NoError(r.err)
				s.Zero(r.wait)
			},
		},
		{
			name:      "when the marker cannot be read, the error is returned",
			markerErr: errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "read the marker pending.job-2.web-1: nats down")
			},
		},
		{
			name:    "when the results cannot be listed, the error is returned",
			marker:  "{}",
			keysErr: errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "list the results of job-2: nats down")
				s.Empty(r.confirmed)
			},
		},
		{
			name:      "when the marker cannot be deleted, the error is returned",
			marker:    "{}",
			results:   map[string]string{"responses.job-2.web-1.4": completed},
			deleteErr: errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "delete the marker pending.job-2.web-1: nats down")
			},
		},
		{
			name:    "when the marker of a failed confirm cannot be written, the error is returned",
			marker:  "{}",
			results: map[string]string{"responses.job-2.web-1.3": pendingValue},
			confirm: errors.New("unreachable"),
			putErr:  errDown,
			validateFunc: func(r settled) {
				s.EqualError(r.err, "write the marker pending.job-2.web-1: nats down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			key := tc.key
			if key == "" {
				key = marker
			}
			var r settled
			log := auditLog(s.ctrl, &r.entries, tc.auditErr)
			if !errors.Is(tc.auditErr, errNoLog) {
				s.jobs.SetAudit(log)
			}
			client.SetConfirmFn(
				func(_ context.Context, _ *client.Client, machineID, job string) error {
					r.confirmed = append(r.confirmed, machineID+"/"+job)

					return tc.confirm
				},
			)
			// results are the results that the store has now, and value the
			// marker, which a settle writes.
			results, value := maps.Clone(tc.results), tc.marker
			s.nc.EXPECT().KVGet(gomock.Any(), "jobs", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, k string) (jetstream.KeyValueEntry, error) {
					v, ok := results[k]
					switch {
					case k == tc.failRead:
						return nil, errDown
					case k == "jobs.job-2" && !tc.gone:
						return s.entry(k, cmp.Or(tc.record, toWeb1)), nil
					case k == marker && tc.markerErr != nil:
						return nil, tc.markerErr
					case k == marker && value != "":
						return s.entry(marker, value), nil
					case !ok || v == "":
						return nil, jetstream.ErrKeyNotFound
					}

					return s.entry(k, v), nil
				}).AnyTimes()
			s.nc.EXPECT().KVKeys(gomock.Any(), "jobs", "responses.job-2.web-1.>").
				DoAndReturn(func(context.Context, string, ...string) ([]string, error) {
					if tc.keysErr != nil {
						return nil, tc.keysErr
					}
					if len(results) == 0 {
						return nil, jetstream.ErrNoKeysFound
					}

					return slices.Sorted(maps.Keys(results)), nil
				}).AnyTimes()
			s.nc.EXPECT().KVPut(gomock.Any(), "jobs", marker, gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
					r.put = string(v)
					if tc.putErr == nil {
						value = string(v)
					}

					return 1, tc.putErr
				}).AnyTimes()
			s.nc.EXPECT().KVDelete(gomock.Any(), "jobs", marker).
				DoAndReturn(func(context.Context, string, string) error {
					r.deleted = tc.deleteErr == nil
					if r.deleted {
						value = ""
					}

					return tc.deleteErr
				}).AnyTimes()
			if tc.claim {
				s.nc.EXPECT().
					KVCreate(gomock.Any(), "jobs", "audited.job-2.web-1", gomock.Any()).
					Return(uint64(1), tc.claimErr)
			}
			if tc.claimBack {
				s.nc.EXPECT().
					KVDelete(gomock.Any(), "jobs", "audited.job-2.web-1").
					Return(tc.claimBackErr)
			}
			// The manager runs the settle in the span of the reconcile.
			ctx, reconcile := otel.Tracer("test").
				Start(context.Background(), "reconciler.reconcile")
			r.parent = reconcile.SpanContext()

			r.wait, r.err = s.jobs.SettlePending(ctx, key)
			if tc.later != nil {
				// The agent writes these results after the first settle,
				// and the settle runs again at its recheck.
				maps.Copy(results, tc.later)
				r.wait, r.err = s.jobs.SettlePending(ctx, key)
			}
			reconcile.End()
			for _, sp := range recorder.Ended() {
				if sp.Name() != "reconciler.reconcile" {
					r.spans = append(r.spans, sp)
				}
			}

			tc.validateFunc(r)
		})
	}
}

// errNoLog marks a case whose controller keeps no audit log.
var errNoLog = errors.New("no audit log")

func (s *PendingPublicTestSuite) TestDefaultConfirm() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the confirm is sent, it is a modify job of the pending category",
			validateFunc: func() {
				var stored []byte
				s.nc.EXPECT().KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).AnyTimes().
					DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
						stored = v

						return 1, nil
					})
				s.nc.EXPECT().
					KVKeys(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, nil).
					AnyTimes()
				s.nc.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("no stream"))
				err := client.ExportDefaultConfirmFn(
					context.Background(),
					s.jobs,
					"m-web-1",
					"job-2",
				)
				s.ErrorContains(err, "no stream")
				var envelope struct {
					Payload []byte `json:"payload"`
				}
				s.Require().NoError(json.Unmarshal(stored, &envelope))
				s.Contains(string(envelope.Payload), `"type":"pending.confirm"`,
					"the agent reads the category from the type")
			},
		},
		{
			name: "when the agent does not answer in time the confirm is an error",
			validateFunc: func() {
				s.nc.EXPECT().KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				s.nc.EXPECT().Publish(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", gomock.Any()).
					Return(make(chan jetstream.KeyValueEntry), nil)
				s.nc.EXPECT().KVKeys(gomock.Any(), "jobs", gomock.Any()).
					Return(nil, jetstream.ErrNoKeysFound)
				jobs, err := newTrusted(s.nc, &client.Options{
					Timeout: 50 * time.Millisecond, JobsBucket: "jobs", StreamName: "JOBS",
				})
				s.Require().NoError(err)

				err = client.ExportDefaultConfirmFn(context.Background(), jobs, "m-web-1", "job-2")
				s.ErrorIs(err, job.ErrTimeout)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestPendingPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PendingPublicTestSuite))
}
