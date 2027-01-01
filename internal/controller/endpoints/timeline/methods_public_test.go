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

package timeline_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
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
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline/mocks"
	"github.com/osapi-io/osapi/internal/job"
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

func (s *MethodsPublicTestSuite) deps() timeline.Deps {
	return timeline.Deps{Store: s.store, Jobs: s.jobs, Reconcilers: s.recs}
}

// Actor is the actor kind and name.
func Actor(
	kind string,
	name string,
) timeline.Actor {
	return timeline.Actor{Kind: kind, Name: name}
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

// failedJobs makes the job read give jobs as the failed jobs of the index:
// each one older than before, at the time of its newest event, newest first.
func (s *MethodsPublicTestSuite) failedJobs(
	jobs ...*job.QueuedJob,
) {
	at := func(qj *job.QueuedJob) time.Time {
		t, err := time.Parse(time.RFC3339Nano, cmp.Or(qj.UpdatedAt, qj.Created))
		s.Require().NoError(err)

		return t
	}
	s.jobs.EXPECT().
		FailedJobs(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, before int64, fn func(*job.QueuedJob) bool) error {
			sorted := slices.Clone(jobs)
			slices.SortStableFunc(
				sorted,
				func(a, b *job.QueuedJob) int { return at(b).Compare(at(a)) },
			)
			for _, qj := range sorted {
				if (before == 0 || at(qj).UnixNano() < before) && !fn(qj) {
					return nil
				}
			}

			return nil
		})
}

// audit makes the audit read below the sequence from give entries, newest
// first.
func (s *MethodsPublicTestSuite) audit(
	from uint64,
	entries ...audit.Entry,
) {
	s.store.EXPECT().Scan(gomock.Any(), from, gomock.Any()).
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
		MachineID: "m1", Actor: job.Actor{Kind: job.ActorUser, Name: "ops@example.com"},
	}
	started := job.TimelineEvent{
		Timestamp: at(5), Event: "started", Hostname: "db-01", Message: "Agent started",
		MachineID: "m2",
	}
	failedJob := &job.QueuedJob{
		ID: "j1", Status: types.JobStatusFailed, Target: "web-01", Hostname: "web-01",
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
	// write is a request of ops@example.com at n seconds.
	write := func(id string, n int, method string, path string, code int) audit.Entry {
		return audit.Entry{
			ID: id, Timestamp: at(n), User: "ops@example.com", Method: method, Path: path,
			ResponseCode: code,
		}
	}
	ops := Actor("user", "ops@example.com")
	queued := &job.QueuedJob{
		ID: "j1", Target: "web-01", Timeline: []job.TimelineEvent{
			{
				Timestamp: at(1),
				Event:     "submitted",
				Hostname:  "_api",
				Message:   "Job submitted to queue",
			},
			{
				Timestamp: at(3),
				Event:     "failed",
				Hostname:  "web-01",
				Message:   "Job failed on web-01",
				Error:     "locked",
			},
		},
	}

	tests := []struct {
		name string
		ctx  context.Context
		in   timeline.ListInput
		// jobsOnly is a controller with no audit log and no reconcilers.
		jobsOnly bool
		// names is the hostname of each machine ID that the controller knows.
		names   map[string]string
		setup   func()
		wantErr error
		// wantMsg is a part of the text of the error, for an error with no
		// sentinel.
		wantMsg      string
		validateFunc func(got timeline.ListResponse)
	}{
		{
			name: "when the token reads each record, the page has each kind, newest first",
			ctx:  as(nil, each...),
			setup: func() {
				s.timeline(0, drain, started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(0, request, rotated)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time: at(9), Kind: types.EventAgent, Host: "web-01", Reason: "drain",
						Message: "Drain initiated", Object: "m1", Actor: ops,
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
						Actor:   Actor("reconciler", "reconciler:hostname"),
					},
					{
						Time: at(7), Kind: types.EventJob, Host: "web-01", Reason: "failed",
						Message: "node.package.update: locked", Object: "j1",
						Actor: Actor("agent", "web-01"),
					},
					{
						Time: at(6), Kind: types.EventAudit, Reason: "cert.switch",
						Message: "Switched a certificate tls", Object: "a1",
						Actor: Actor("system", "controller"),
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
			name: "when an agent is named, it is the events of the agent and the writes on it, each with its result",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Agent: "web-01"},
			setup: func() {
				s.timeline(0, drain, started)
				s.audit(
					0,
					write("a5", 12, "PUT", "/api/agent/config/web-01", 400),
					write("a4", 11, "GET", "/api/agent/web-01", 200),
					write("a3", 10, "POST", "/api/agent/web-01/drain", 202),
					write("a6", 4, "POST", "/api/agent/db-01/drain", 202),
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time: at(12), Kind: types.EventAudit, Reason: "rejected",
						Message: "Updated", Object: "a5", Actor: ops,
					},
					{
						Time: at(10), Kind: types.EventAudit, Reason: "ok",
						Message: "Drained agent web-01", Object: "a3", Actor: ops,
					},
					{
						Time: at(9), Kind: types.EventAgent, Host: "web-01", Reason: "drain",
						Message: "Drain initiated", Object: "m1", Actor: ops,
					},
				}, got.Items)
			},
		},
		{
			name: "when a machine is named, it is the events of its agent and its admission",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Machine: "m2"},
			setup: func() {
				s.timeline(0, drain, started)
				s.audit(
					0,
					audit.Entry{
						ID: "a7", Timestamp: at(8), User: "jt-1", Actor: audit.ActorJoinToken,
						Action: "agent.admit", Target: "m2",
					},
					write("a8", 7, "POST", "/api/admission/m2/revoke", 500),
					write("a9", 6, "POST", "/api/admission/m3/revoke", 204),
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time:    at(8),
						Kind:    types.EventAudit,
						Reason:  "agent.admit",
						Message: "Admitted agent m2",
						Object:  "a7",
						Actor:   Actor("join-token", "jt-1"),
					},
					{
						Time: at(7), Kind: types.EventAudit, Reason: "failed",
						Message: "Revoked machine m2", Object: "a8", Actor: ops,
					},
					{
						Time: at(5), Kind: types.EventAgent, Host: "db-01", Reason: "started",
						Message: "Agent started", Object: "m2",
					},
				}, got.Items)
			},
		},
		{
			name: "when a job is named, it is its status events and the requests of it",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Job: "j1"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "j1").Return(queued, nil)
				s.audit(
					0,
					write("b2", 5, "DELETE", "/api/job/j1", 403),
					write("b1", 2, "POST", "/api/job/j2/retry", 201),
					audit.Entry{
						ID:           "b0",
						Timestamp:    at(0),
						User:         "ops@example.com",
						Method:       "POST",
						Path:         "/api/node/web-01/package",
						OperationID:  "PostNodePackage",
						JobID:        "j1",
						ResponseCode: 202,
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time: at(5), Kind: types.EventAudit, Reason: "refused",
						Message: "Deleted job j1", Object: "b2", Actor: ops,
					},
					{
						Time: at(3), Kind: types.EventJob, Host: "web-01", Reason: "failed",
						Message: "Job failed on web-01: locked", Object: "j1",
						Actor: Actor("agent", "web-01"),
					},
					{
						Time: at(1), Kind: types.EventJob, Host: "web-01", Reason: "submitted",
						Message: "Job submitted to queue", Object: "j1",
						Actor: Actor("system", "controller"),
					},
					{
						Time: at(0), Kind: types.EventAudit, Reason: "ok",
						Message: "Post node package", Object: "b0", Actor: ops,
					},
				}, got.Items)
			},
		},
		{
			name: "when a job has more events than the page, the page ends at the limit",
			ctx:  as(nil, types.PermJobRead),
			in:   timeline.ListInput{Kind: types.EventJob, Job: "j1", Limit: 1},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "j1").Return(queued, nil)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("failed", got.Items[0].Reason)
				s.Equal(strconv.FormatInt(at(3).UnixNano(), 10), got.Next)
			},
		},
		{
			name: "when the token does not see the target of the job, it has no status event",
			ctx:  as([]string{"db-01"}, types.PermJobRead),
			in:   timeline.ListInput{Job: "j1"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "j1").Return(queued, nil)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Empty(got.Items)
			},
		},
		{
			name: "when the job is gone from the store after its TTL, it has no status event",
			ctx:  as(nil, types.PermJobRead),
			in:   timeline.ListInput{Job: "j1"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "j1").
					Return(nil, fmt.Errorf("job j1: %w", job.ErrNotFound))
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Empty(got.Items)
			},
		},
		{
			name: "when the job does not read, the request fails",
			ctx:  as(nil, types.PermJobRead),
			in:   timeline.ListInput{Job: "j1"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "j1").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when a reconciler is named, it is each of its results and the changes of it and by it",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Reconciler: "cluster"},
			setup: func() {
				s.recs.EXPECT().Timeline(gomock.Any(), "cluster").Return([]reconciler.KeyResult{
					{
						Key:     "cluster",
						Host:    "controller-01",
						Outcome: reconciler.OutcomeDone,
						Time:    at(4),
					},
				}, nil)
				s.audit(
					0,
					write("c3", 7, "POST", "/api/reconciler/clusters/pause", 204),
					write("c2", 6, "POST", "/api/reconciler/cluster/pause", 204),
					audit.Entry{
						ID: "c1", Timestamp: at(5), User: "reconciler:cluster",
						Actor: audit.ActorReconciler, Action: "cluster.apply", Target: "web-01",
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time: at(6), Kind: types.EventAudit, Reason: "ok",
						Message: "Paused reconciler cluster", Object: "c2", Actor: ops,
					},
					{
						Time: at(5), Kind: types.EventAudit, Reason: "cluster.apply",
						Message: "Applied cluster web-01", Object: "c1",
						Actor: Actor("reconciler", "reconciler:cluster"),
					},
					{
						Time: at(4), Kind: types.EventReconciler, Host: "controller-01",
						Reason: "done", Message: "cluster", Object: "cluster",
						Actor: Actor("reconciler", "reconciler:cluster"),
					},
				}, got.Items)
			},
		},
		{
			name: "when the reconciler is not one of the controller, it has no result",
			ctx:  as(nil, types.PermReconcilerRead),
			in:   timeline.ListInput{Reconciler: "gone"},
			setup: func() {
				s.recs.EXPECT().Timeline(gomock.Any(), "gone").
					Return(nil, fmt.Errorf("%w: gone", reconciler.ErrNoReconciler))
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Empty(got.Items)
			},
		},
		{
			name: "when the timeline of the reconciler does not read, the request fails",
			ctx:  as(nil, types.PermReconcilerRead),
			in:   timeline.ListInput{Reconciler: "cluster"},
			setup: func() {
				s.recs.EXPECT().Timeline(gomock.Any(), "cluster").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when a certificate is named, it is the changes of it",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Certificate: "nats"},
			setup: func() {
				s.audit(
					0,
					write("d3", 7, "POST", "/api/pki/nats", 202),
					rotated,
					audit.Entry{
						ID: "d1", Timestamp: at(5), User: "nats", Actor: audit.ActorSystem,
						Action: "cert.create", Target: "nats",
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Equal([]timeline.Item{
					{
						Time:    at(7),
						Kind:    types.EventAudit,
						Reason:  "ok",
						Message: "Started the rotation of the certificate",
						Object:  "d3",
						Actor:   ops,
					},
					{
						Time:    at(5),
						Kind:    types.EventAudit,
						Reason:  "cert.create",
						Message: "Made a certificate nats",
						Object:  "d1",
						Actor:   Actor("system", "nats"),
					},
				}, got.Items)
			},
		},
		{
			name: "when a process is named, it is the changes of its keys and its certificates",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Component: types.ComponentController},
			setup: func() {
				system := func(id string, n int, action string, target string) audit.Entry {
					return audit.Entry{
						ID: id, Timestamp: at(n), User: "controller", Actor: audit.ActorSystem,
						Action: action, Target: target,
					}
				}
				s.audit(
					0,
					write("k6", 9, "POST", "/api/pki/key", 202),
					system("k5", 8, "cert.create", "controller-metrics"),
					system("k4", 7, "cert.create", "nats"),
					system("k3", 6, "nats.connect", "controller"),
					system("k2", 5, "key.rotate", "controller"),
					system("k1", 4, "cert.create", "api"),
					write("k0", 3, "POST", "/api/pki/nats", 202),
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				ids := make([]string, 0, len(got.Items))
				for _, it := range got.Items {
					ids = append(ids, it.Object)
				}
				s.Equal([]string{"k6", "k5", "k2", "k1"}, ids)
			},
		},
		{
			name: "when NATS is named, it is the changes of its certificate and of the JetStream key",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Component: types.ComponentNATS},
			setup: func() {
				key := func(id string, n int, action string, target string) audit.Entry {
					return audit.Entry{
						ID: id, Timestamp: at(n), User: "nats", Actor: audit.ActorLocal,
						Action: action, Target: target,
					}
				}
				s.audit(
					0,
					write("n5", 9, "POST", "/api/pki/key", 202),
					key("n4", 8, "key.rotate", "jetstream"),
					key("n3", 7, "key.rotate", "controller"),
					key("n2", 6, "key.create", "jetstream"),
					key("n1", 5, "cert.create", "nats"),
					write("n0", 4, "POST", "/api/pki/nats", 202),
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				ids := make([]string, 0, len(got.Items))
				for _, it := range got.Items {
					ids = append(ids, it.Object)
				}
				s.Equal([]string{"n4", "n2", "n1", "n0"}, ids)
			},
		},
		{
			name: "when a process has no rotation, it is only the changes of its certificates",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Component: types.ComponentAgent},
			setup: func() {
				s.audit(
					0,
					write("g1", 2, "POST", "/api/agent/web-01/drain", 202),
					audit.Entry{
						ID: "g0", Timestamp: at(1), User: "agent", Actor: audit.ActorLocal,
						Action: "cert.create", Target: "agent-metrics",
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("g0", got.Items[0].Object)
			},
		},
		{
			name: "when a secret is named, it is the changes of it and the request that made it",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Secret: "default/registry-token"},
			setup: func() {
				create := func(id string, n int, summary string) audit.Entry {
					e := write(id, n, "POST", "/api/secret/default", 201)
					e.RequestSummary = summary

					return e
				}
				s.audit(
					0,
					write("s5", 9, "PUT", "/api/secret/default/registry-token", 200),
					write("s4", 8, "GET", "/api/secret/default/registry-token", 200),
					write("s3", 7, "DELETE", "/api/secret/default/registry-token-2", 204),
					create("s2", 6, `{"key":"registry-token","value":"[REDACTED]"}`),
					create("s1", 5, `{"key":"other","value":"[REDACTED]"}`),
					create("s0", 4, "[body over 4096 bytes, not recorded]"),
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				ids := make([]string, 0, len(got.Items))
				for _, it := range got.Items {
					ids = append(ids, it.Object)
				}
				s.Equal([]string{"s5", "s2"}, ids)
			},
		},
		{
			name: "when two things are named, only the audit entries of both are read",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Agent: "web-01", Job: "j1"},
			setup: func() {
				s.audit(
					0,
					write("e2", 2, "POST", "/api/agent/web-01/drain", 202),
					audit.Entry{
						ID: "e1", Timestamp: at(1), Method: "POST", Path: "/api/agent/web-01/drain",
						JobID: "j1", ResponseCode: 202,
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("e1", got.Items[0].Object)
			},
		},
		{
			name: "when a page is full, next is the time of its last event, and two events with the same time stay together",
			ctx:  as(nil, types.PermAgentRead),
			in:   timeline.ListInput{Limit: 2},
			setup: func() {
				s.timeline(0,
					job.TimelineEvent{Timestamp: at(9), Event: "a"},
					job.TimelineEvent{Timestamp: at(8), Event: "b"},
					job.TimelineEvent{Timestamp: at(8), Event: "c"},
					job.TimelineEvent{Timestamp: at(7), Event: "d"},
					job.TimelineEvent{Timestamp: at(6), Event: "e"},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 3)
				s.Equal("c", got.Items[2].Reason)
				s.Equal(ns(at(8)), got.Next)
			},
		},
		{
			name: "when the failed jobs fill a page, next is the time of its last job",
			ctx:  as(nil, types.PermJobRead),
			in:   timeline.ListInput{Limit: 1},
			setup: func() {
				s.failedJobs(failedJob, &job.QueuedJob{
					ID:        "j0",
					Status:    types.JobStatusFailed,
					UpdatedAt: at(4).Format(time.RFC3339Nano),
				})
			},
			validateFunc: func(got timeline.ListResponse) {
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
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 2)
				s.Equal("Agent stopped: disk full", got.Items[0].Message)
				s.Equal("disk full", got.Items[1].Message)
			},
		},
		{
			name: "when after is set, each record gives only the older events",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{After: ns(at(8))},
			setup: func() {
				s.timeline(at(8).UnixNano(), started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(0, request, rotated)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 3)
				s.Equal("j1", got.Items[0].Object)
				s.Equal("a1", got.Items[1].Object)
				s.Equal("m2", got.Items[2].Object)
			},
		},
		{
			name: "when after has a sequence, the audit read starts below it",
			ctx:  as(nil, types.PermAuditRead),
			in:   timeline.ListInput{After: ns(at(8)) + ".42"},
			setup: func() {
				s.audit(42, rotated)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("a1", got.Items[0].Object)
				s.Empty(got.Next)
			},
		},
		{
			name: "when a page leaves out audit entries, next has the sequence above the newest of them",
			ctx:  as(nil, types.PermAuditRead),
			in:   timeline.ListInput{Limit: 1},
			setup: func() {
				s.audit(0,
					audit.Entry{ID: "a9", Seq: 50, Timestamp: at(9), Actor: audit.Actor("system")},
					audit.Entry{ID: "a8", Seq: 49, Timestamp: at(8), Actor: audit.Actor("system")},
					audit.Entry{ID: "a7", Seq: 48, Timestamp: at(7), Actor: audit.Actor("system")},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("a9", got.Items[0].Object)
				s.Equal(ns(at(9))+".50", got.Next)
			},
		},
		{
			name: "when a page has each audit entry that it read, next has the oldest sequence of the read",
			ctx:  as(nil, types.PermAgentRead, types.PermAuditRead),
			in:   timeline.ListInput{Limit: 2},
			setup: func() {
				s.timeline(0,
					job.TimelineEvent{Timestamp: at(8), Event: "b"},
					job.TimelineEvent{Timestamp: at(7), Event: "c"},
				)
				s.audit(0,
					audit.Entry{ID: "a9", Seq: 50, Timestamp: at(9), Actor: audit.Actor("system")},
					audit.Entry{ID: "a2", Seq: 49, Timestamp: at(9)},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 2)
				s.Equal(ns(at(8))+".49", got.Next)
			},
		},
		{
			name: "when the audit read gets no entry, next keeps the sequence of after",
			ctx:  as(nil, types.PermAgentRead, types.PermAuditRead),
			in:   timeline.ListInput{Limit: 1, After: ns(at(9)) + ".1"},
			setup: func() {
				s.timeline(at(9).UnixNano(),
					job.TimelineEvent{Timestamp: at(8), Event: "b"},
					job.TimelineEvent{Timestamp: at(7), Event: "c"},
				)
				s.audit(1)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal(ns(at(8))+".1", got.Next)
			},
		},
		{
			name: "when the kind and the host are set, only that record is read, for that host",
			ctx:  as(nil, each...),
			in:   timeline.ListInput{Kind: types.EventAgent, Host: "db-01"},
			setup: func() {
				s.timeline(0, drain, started)
			},
			validateFunc: func(got timeline.ListResponse) {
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
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal(types.EventAgent, got.Items[0].Kind)
			},
		},
		{
			name:    "when the request names a kind that the token cannot read, it is ErrKindNotPermitted",
			ctx:     as(nil, types.PermAgentRead, types.PermJobRead, types.PermReconcilerRead),
			in:      timeline.ListInput{Kind: types.EventAudit},
			setup:   func() {},
			wantErr: timeline.ErrKindNotPermitted,
		},
		{
			name: "when the token has a target scope, it sees the events of its hosts and no audit event",
			ctx:  as([]string{"web-01"}, each...),
			setup: func() {
				s.timeline(0, drain, started)
				s.failedJobs(failedJob)
				s.recs.EXPECT().Results(gomock.Any()).Return(results, nil)
				s.audit(0, rotated)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 2)
				s.Equal("m1", got.Items[0].Object)
				s.Equal("j1", got.Items[1].Object)
				s.Equal(Actor("agent", "web-01"), got.Items[1].Actor)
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
			name:    "when the time of after is past the largest time, the request fails",
			ctx:     as(nil, types.PermAuditRead),
			in:      timeline.ListInput{After: "9999999999999999999"},
			setup:   func() {},
			wantErr: strconv.ErrRange,
		},
		{
			name:    "when the sequence of after is past the largest sequence, the request fails",
			ctx:     as(nil, types.PermAuditRead),
			in:      timeline.ListInput{After: "1.99999999999999999999"},
			setup:   func() {},
			wantErr: strconv.ErrRange,
		},
		{
			name: "when the time of a failed job does not parse, the request fails",
			ctx:  as(nil, types.PermJobRead),
			setup: func() {
				s.jobs.EXPECT().
					FailedJobs(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _ int64, fn func(*job.QueuedJob) bool) error {
						s.False(fn(&job.QueuedJob{ID: "j1", Created: "yesterday"}))

						return nil
					})
			},
			wantMsg: `the time of the job j1: parsing time "yesterday"`,
		},
		{
			name: "when the failed jobs do not read, the request fails",
			ctx:  as(nil, types.PermJobRead),
			setup: func() {
				s.jobs.EXPECT().
					FailedJobs(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:  "when a record names a machine ID that osapi knows, the event has its hostname",
			ctx:   as(nil, types.PermJobRead, types.PermReconcilerRead),
			names: map[string]string{"4c1f9e2a7b3d": "web-01"},
			setup: func() {
				s.failedJobs(&job.QueuedJob{
					ID: "j2", Status: types.JobStatusFailed, Target: "4c1f9e2a7b3d",
					UpdatedAt: at(7).Format(time.RFC3339Nano), Error: "locked",
				})
				s.recs.EXPECT().Results(gomock.Any()).Return([]reconciler.NamedResult{
					{Name: "hostname", KeyResult: reconciler.KeyResult{
						Key: "agents.4c1f9e2a7b3d", Host: "controller-01",
						Outcome: reconciler.OutcomeError, Error: "boom", Time: at(8),
					}},
					{Name: "hostname", KeyResult: reconciler.KeyResult{
						Key: "agents.0d9e8f7a6b5c", Host: "controller-01",
						Outcome: reconciler.OutcomeEnded, Time: at(6),
					}},
				}, nil)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 3)
				s.Equal("agents.web-01: boom", got.Items[0].Message)
				s.Equal("web-01", got.Items[0].Agent)
				s.Equal("web-01", got.Items[1].Host)
				s.Equal("agents.0d9e8f7a6b5c", got.Items[2].Message)
				s.Empty(got.Items[2].Agent)
			},
		},
		{
			name:  "when the host is the hostname of a machine ID, it keeps the events of the machine ID",
			ctx:   as(nil, each...),
			in:    timeline.ListInput{Kind: types.EventJob, Host: "web-01"},
			names: map[string]string{"4c1f9e2a7b3d": "web-01"},
			setup: func() {
				s.failedJobs(
					&job.QueuedJob{
						ID: "j2", Status: types.JobStatusFailed, Target: "4c1f9e2a7b3d",
						Created: at(2).Format(time.RFC3339Nano),
					},
					&job.QueuedJob{
						ID: "j3", Status: types.JobStatusFailed, Target: "db-01",
						Created: at(1).Format(time.RFC3339Nano),
					},
				)
			},
			validateFunc: func(got timeline.ListResponse) {
				s.Require().Len(got.Items, 1)
				s.Equal("j2", got.Items[0].Object)
				s.Equal("web-01", got.Items[0].Host)
			},
		},
		{
			name:     "when the controller has no audit log and no reconcilers, the list has the other kinds",
			ctx:      as(nil, each...),
			jobsOnly: true,
			setup: func() {
				s.timeline(0)
				s.failedJobs()
			},
			validateFunc: func(got timeline.ListResponse) {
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
				d = timeline.Deps{Jobs: s.jobs}
			}
			if tc.names != nil {
				d.Hostnames = func(context.Context) map[string]string { return tc.names }
			}

			// The input as the route decodes it, with the default of each field.
			_, ok := server.Defaults(&tc.in)
			s.Require().True(ok)
			got, err := timeline.List(tc.ctx, d, tc.in)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			if tc.wantMsg != "" {
				s.ErrorContains(errors.Unwrap(err), tc.wantMsg)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpan() {
	s.Run("when the list reads, timeline.list has the kind and the count", func() {
		recorder := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		previous := otel.GetTracerProvider()
		otel.SetTracerProvider(tp)
		defer otel.SetTracerProvider(previous)
		s.timeline(0, job.TimelineEvent{Timestamp: at(1), Event: "started"})
		ctx, request := tp.Tracer("test").Start(as(nil, each...), "request")

		in := timeline.ListInput{Kind: types.EventAgent}
		_, ok := server.Defaults(&in)
		s.Require().True(ok)
		_, err := timeline.List(ctx, s.deps(), in)
		request.End()

		s.Require().NoError(err)
		attrs := map[string]string{}
		for _, sp := range recorder.Ended() {
			if sp.Name() != "timeline.list" {
				continue
			}
			s.Equal(request.SpanContext().SpanID(), sp.Parent().SpanID())
			for _, kv := range sp.Attributes() {
				attrs[string(kv.Key)] = kv.Value.String()
			}
		}
		s.Equal(
			map[string]string{"osapi.timeline.kind": "agent", "osapi.timeline.count": "1"},
			attrs,
		)
	})
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
