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

package event_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoints/event"
	"github.com/osapi-io/osapi/internal/controller/endpoints/event/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// MethodsPublicTestSuite calls the handler with the mocks of the four
// reads.
type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	store *mocks.MockStore
	jobs  *mocks.MockJobs
	recs  *mocks.MockReconcilers
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.recs = mocks.NewMockReconcilers(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps() event.Deps {
	return event.Deps{Store: s.store, Jobs: s.jobs, Reconcilers: s.recs}
}

// at is the time of the tests, plus n seconds.
func at(
	n int,
) time.Time {
	return time.Date(2026, time.January, 15, 9, 0, n, 0, time.UTC)
}

// ns is t in unix nanoseconds, as the cursor has it.
func ns(
	t time.Time,
) string {
	return strconv.FormatInt(t.UnixNano(), 10)
}

// as is a ctx of a token with perms, and with the target scope scope.
func as(
	scope []string,
	perms ...types.Permission,
) context.Context {
	granted := map[types.Permission]bool{}
	for _, p := range perms {
		granted[p] = true
	}

	return authtoken.WithTargets(authtoken.WithPermissions(context.Background(), granted), scope)
}

// each is each read permission of the four records.
var each = []types.Permission{
	types.PermAgentRead, types.PermJobRead, types.PermReconcilerRead, types.PermAuditRead,
}

// timeline makes the agent read give events, newest first, from before.
func (s *MethodsPublicTestSuite) timeline(
	before int64,
	events ...job.TimelineEvent,
) {
	s.jobs.EXPECT().TimelineEvents(gomock.Any(), before, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ int64, fn func(job.TimelineEvent) bool) error {
			for _, te := range events {
				if !fn(te) {
					return nil
				}
			}

			return nil
		})
}

// failedJobs makes the job read give jobs as failed, and no partly failed
// job.
func (s *MethodsPublicTestSuite) failedJobs(
	jobs ...*job.QueuedJob,
) {
	s.jobs.EXPECT().
		ListJobs(gomock.Any(), types.JobStatusFailed, false, client.MaxPageSize, 0, gomock.Nil()).
		Return(&client.ListJobsResult{Jobs: jobs}, nil)
	s.jobs.EXPECT().
		ListJobs(gomock.Any(), types.JobStatusPartialFailure, false, client.MaxPageSize, 0, gomock.Nil()).
		Return(&client.ListJobsResult{}, nil)
}

// audit makes the audit read give entries, newest first.
func (s *MethodsPublicTestSuite) audit(
	entries ...audit.Entry,
) {
	s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint64, fn func(audit.Entry) bool) error {
			for _, e := range entries {
				if !fn(e) {
					return nil
				}
			}

			return nil
		})
}

func (s *MethodsPublicTestSuite) TestList() {
	errBoom := errors.New("boom")
	drain := job.TimelineEvent{
		Timestamp: at(9), Event: "drain", Hostname: "web-01", Message: "Drain initiated",
		MachineID: "m1",
	}
	started := job.TimelineEvent{
		Timestamp: at(5), Event: "started", Hostname: "db-01", Message: "Agent started",
		MachineID: "m2",
	}
	failedJob := &job.QueuedJob{
		ID: "j1", Status: types.JobStatusFailed, Target: "web-01",
		UpdatedAt: at(7).Format(time.RFC3339Nano),
		Operation: map[string]any{"type": "node.package.update"}, Error: "locked",
	}
	results := []reconciler.NamedResult{
		{Name: "hostname", KeyResult: reconciler.KeyResult{
			Key: "agents.web-01", Host: "controller-01", Outcome: reconciler.OutcomeError,
			Error: "boom", Time: at(8),
		}},
		{Name: "hostname", KeyResult: reconciler.KeyResult{
			Key: "agents.db-01", Host: "controller-01", Outcome: reconciler.OutcomeDone,
			Time: at(8),
		}},
	}
	rotated := audit.Entry{
		ID: "a1", Timestamp: at(6), User: "controller", Actor: audit.Actor("system"),
		Action: "cert.switch", Target: "tls",
	}
	request := audit.Entry{ID: "a2", Timestamp: at(10), User: "ops@example.com"}

	tests := []struct {
		name string
		ctx  context.Context
		in   event.ListInput
		// jobsOnly is a controller with no audit log and no reconcilers.
		jobsOnly     bool
		setup        func()
		wantErr      error
		validateFunc func(got event.ListResponse)
	}{
		{
			name: "when the token reads each record, the page has each kind, newest first",
			ctx:  as(nil, each...),
			setup: func() {
				s.timeline(0, drain, started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(request, rotated)
			},
			validateFunc: func(got event.ListResponse) {
				s.Equal([]event.Item{
					{
						Time: at(9), Kind: types.EventAgent, Host: "web-01", Reason: "drain",
						Message: "Drain initiated", Object: "m1",
					},
					{
						Time: at(
							8,
						),
						Kind:    types.EventReconciler,
						Host:    "controller-01",
						Reason:  "error",
						Message: "agents.web-01: boom",
						Object:  "hostname",
					},
					{
						Time: at(7), Kind: types.EventJob, Host: "web-01", Reason: "failed",
						Message: "node.package.update: locked", Object: "j1",
					},
					{
						Time: at(6), Kind: types.EventSystem, Reason: "cert.switch",
						Message: "controller tls", Object: "a1",
					},
					{
						Time: at(5), Kind: types.EventAgent, Host: "db-01", Reason: "started",
						Message: "Agent started", Object: "m2",
					},
				}, got.Items)
				s.Empty(got.Next)
			},
		},
		{
			name: "when a page is full, next is the time of its last event, and two events with the same time stay together",
			ctx:  as(nil, types.PermAgentRead),
			in:   event.ListInput{Limit: 2},
			setup: func() {
				s.timeline(0,
					job.TimelineEvent{Timestamp: at(9), Event: "a"},
					job.TimelineEvent{Timestamp: at(8), Event: "b"},
					job.TimelineEvent{Timestamp: at(8), Event: "c"},
					job.TimelineEvent{Timestamp: at(7), Event: "d"},
					job.TimelineEvent{Timestamp: at(6), Event: "e"},
				)
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 3)
				s.Equal("c", got.Items[2].Reason)
				s.Equal(ns(at(8)), got.Next)
			},
		},
		{
			name: "when the failed jobs fill a page, next is the time of its last job",
			ctx:  as(nil, types.PermJobRead),
			in:   event.ListInput{Limit: 1},
			setup: func() {
				s.failedJobs(failedJob, &job.QueuedJob{
					ID:        "j0",
					Status:    types.JobStatusFailed,
					UpdatedAt: at(4).Format(time.RFC3339Nano),
				})
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("j1", got.Items[0].Object)
				s.Equal(ns(at(7)), got.Next)
			},
		},
		{
			name: "when an agent event has an error, the message has the error",
			ctx:  as(nil, types.PermAgentRead),
			setup: func() {
				s.timeline(
					0,
					job.TimelineEvent{
						Timestamp: at(9),
						Event:     "stopped",
						Message:   "Agent stopped",
						Error:     "disk full",
					},
					job.TimelineEvent{Timestamp: at(8), Event: "failed", Error: "disk full"},
				)
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 2)
				s.Equal("Agent stopped: disk full", got.Items[0].Message)
				s.Equal("disk full", got.Items[1].Message)
			},
		},
		{
			name: "when after is set, each record gives only the older events",
			ctx:  as(nil, each...),
			in:   event.ListInput{After: ns(at(8))},
			setup: func() {
				s.timeline(at(8).UnixNano(), started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(request, rotated)
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 3)
				s.Equal("j1", got.Items[0].Object)
				s.Equal("a1", got.Items[1].Object)
				s.Equal("m2", got.Items[2].Object)
			},
		},
		{
			name: "when the kind and the host are set, only that record is read, for that host",
			ctx:  as(nil, each...),
			in:   event.ListInput{Kind: types.EventAgent, Host: "db-01"},
			setup: func() {
				s.timeline(0, drain, started)
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("db-01", got.Items[0].Host)
			},
		},
		{
			name: "when the token cannot read a record, the list leaves out its kind",
			ctx:  as(nil, types.PermAgentRead, types.PermJobRead),
			setup: func() {
				s.timeline(0, started)
				s.failedJobs()
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal(types.EventAgent, got.Items[0].Kind)
			},
		},
		{
			name:    "when the request names a kind that the token cannot read, it is ErrKindNotPermitted",
			ctx:     as(nil, types.PermAgentRead, types.PermJobRead, types.PermReconcilerRead),
			in:      event.ListInput{Kind: types.EventSystem},
			setup:   func() {},
			wantErr: event.ErrKindNotPermitted,
		},
		{
			name: "when the token has a target scope, it sees the events of its hosts and no system event",
			ctx:  as([]string{"web-01"}, each...),
			setup: func() {
				s.timeline(0, drain, started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(rotated)
			},
			validateFunc: func(got event.ListResponse) {
				s.Require().Len(got.Items, 2)
				s.Equal("m1", got.Items[0].Object)
				s.Equal("j1", got.Items[1].Object)
			},
		},
		{
			name: "when a read fails, the request fails",
			ctx:  as(nil, types.PermAgentRead, types.PermReconcilerRead),
			setup: func() {
				s.timeline(0)
				s.recs.EXPECT().Results(gomock.Any()).Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the failed jobs do not read, the request fails",
			ctx:  as(nil, types.PermJobRead),
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatusFailed, false, client.MaxPageSize, 0, gomock.Nil()).
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:     "when the controller has no audit log and no reconcilers, the list has the other kinds",
			ctx:      as(nil, each...),
			jobsOnly: true,
			setup: func() {
				s.timeline(0)
				s.failedJobs()
			},
			validateFunc: func(got event.ListResponse) {
				s.NotNil(got.Items)
				s.Empty(got.Items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			if tc.jobsOnly {
				d = event.Deps{Jobs: s.jobs}
			}

			got, err := event.List(tc.ctx, d, tc.in)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpan() {
	s.Run("when the list reads, event.list has the kind and the count", func() {
		recorder := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		previous := otel.GetTracerProvider()
		otel.SetTracerProvider(tp)
		defer otel.SetTracerProvider(previous)
		s.timeline(0, job.TimelineEvent{Timestamp: at(1), Event: "started"})
		ctx, request := tp.Tracer("test").Start(as(nil, each...), "request")

		_, err := event.List(ctx, s.deps(), event.ListInput{Kind: types.EventAgent})
		request.End()

		s.Require().NoError(err)
		attrs := map[string]string{}
		for _, sp := range recorder.Ended() {
			if sp.Name() != "event.list" {
				continue
			}
			s.Equal(request.SpanContext().SpanID(), sp.Parent().SpanID())
			for _, kv := range sp.Attributes() {
				attrs[string(kv.Key)] = kv.Value.String()
			}
		}
		s.Equal(map[string]string{"osapi.event.kind": "agent", "osapi.event.count": "1"}, attrs)
	})
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
