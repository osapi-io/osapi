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
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// SpanPublicTestSuite checks the controller half of the span tree of a
// request: under the span of the request, job.publish and job.collect, and
// the trace context that goes with the job is job.publish. The agent half,
// job.process under that context, is in internal/agent.
type SpanPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	nats     *jobmocks.MockNATSClient
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestSpanPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SpanPublicTestSuite))
}

func (s *SpanPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nats = jobmocks.NewMockNATSClient(s.ctrl)
	s.recorder = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	client.SetIndexIdle(10 * time.Millisecond)
}

func (s *SpanPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	client.ResetIndexIdle()
}

// spans are the ended spans by name.
func (s *SpanPublicTestSuite) spans() map[string]sdktrace.ReadOnlySpan {
	out := map[string]sdktrace.ReadOnlySpan{}
	for _, sp := range s.recorder.Ended() {
		out[sp.Name()] = sp
	}

	return out
}

func (s *SpanPublicTestSuite) TestQuery() {
	tests := []struct {
		name     string
		response string
		timeout  bool
		validate func(spans map[string]sdktrace.ReadOnlySpan, request trace.SpanContext, sent trace.SpanContext)
	}{
		{
			name:     "when the agent answers makes publish and collect under the request",
			response: `{"status":"completed","hostname":"server1"}`,
			validate: func(spans map[string]sdktrace.ReadOnlySpan, request trace.SpanContext, sent trace.SpanContext) {
				pub, col := spans["job.publish"], spans["job.collect"]
				s.Require().NotNil(pub)
				s.Require().NotNil(col)

				s.Equal(request.SpanID(), pub.Parent().SpanID())
				s.Equal(request.SpanID(), col.Parent().SpanID())
				s.Equal(trace.SpanKindProducer, pub.SpanKind())
				s.Equal(pub.SpanContext().SpanID(), sent.SpanID(),
					"the job carries job.publish, so job.process is its child")

				s.Contains(attrMap(pub), "osapi.target=server1",
					"the target that the caller gave, not the machine ID")
				s.Contains(attrMap(pub), "messaging.destination.name=jobs.query.host.m_server1")
				s.Contains(attrMap(col), "job.expected=1")
				s.Contains(attrMap(col), "job.answered=1")
				s.Equal(codes.Unset, col.Status().Code)
			},
		},
		{
			name:    "when the agent does not answer collect has its timeout",
			timeout: true,
			validate: func(spans map[string]sdktrace.ReadOnlySpan, _ trace.SpanContext, _ trace.SpanContext) {
				s.Require().NotNil(spans["job.collect"])
				s.Contains(attrMap(spans["job.collect"]), "job.answered=0")
				s.Contains(attrMap(spans["job.collect"]), "job.timed_out=1")
				s.Equal(codes.Unset, spans["job.collect"].Status().Code)
				s.Equal(codes.Unset, spans["job.publish"].Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			timeout := 30 * time.Second
			if tc.timeout {
				timeout = 50 * time.Millisecond
			}
			jobs, err := newTrusted(s.nats, &client.Options{
				Timeout: timeout, JobsBucket: "jobs", StreamName: "JOBS",
				// The controller resolves a hostname to the agent's machine ID.
				TargetResolver: func(context.Context, string) string { return "m-server1" },
			})
			s.Require().NoError(err)

			var sent trace.SpanContext
			s.nats.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
				Return(uint64(1), nil)
			s.nats.EXPECT().Publish(gomock.Any(), "jobs.query.host.m_server1", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _ string, _ []byte) error {
					sent = trace.SpanContextFromContext(ctx)

					return nil
				})
			ch := make(chan jetstream.KeyValueEntry, 1)
			if !tc.timeout {
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				entry.EXPECT().Value().Return([]byte(tc.response))
				ch <- entry
			} else {
				// At its timeout the client reads the store, which has no answer.
				s.nats.EXPECT().KVKeys(gomock.Any(), "jobs", gomock.Any()).
					Return(nil, jetstream.ErrNoKeysFound)
			}
			var watched trace.SpanContext
			s.nats.EXPECT().KVWatch(gomock.Any(), "jobs", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _, _ string, _ ...jetstream.WatchOpt) (<-chan jetstream.KeyValueEntry, error) {
					watched = trace.SpanContextFromContext(ctx)
					return ch, nil
				})

			ctx, request := otel.Tracer("test").
				Start(context.Background(), "GET /api/node/:hostname")
			_, _, _ = jobs.Query(ctx, "server1", "node", job.OperationType("hostname.get"), nil)
			request.End()

			spans := s.spans()
			tc.validate(spans, request.SpanContext(), sent)
			s.Equal(spans["job.collect"].SpanContext().SpanID(), watched.SpanID(),
				"the watch for the answers is part of job.collect")
		})
	}
}

// TestReads checks that each job client call on the job bucket has its own
// span under the request, that its NATS calls are its children, and that a
// failed call marks its span as an error.
func (s *SpanPublicTestSuite) TestReads() {
	errKV := errors.New("kv down")

	tests := []struct {
		name    string
		span    string
		keysErr error
		// keys are the keys of the store, and value is the value of each
		// one: with none, each read fails.
		keys     []string
		value    []byte
		call     func(c *client.Client, ctx context.Context) error
		validate func(span sdktrace.ReadOnlySpan)
	}{
		{
			name: "when the list reads its page records how many jobs it has",
			span: "job.list",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListJobs(ctx, "failed", false, 10, 0, nil)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "job.count=0")
				s.Contains(attrMap(span), "job.status_filter=failed")
				s.Contains(attrMap(span), "job.writes=false")
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:    "when the list fails marks job.list as an error",
			span:    "job.list",
			keysErr: errKV,
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListJobs(ctx, "", false, 10, 0, nil)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when an agent's config is read names the agent by machine ID and hostname",
			span: "agent.config.get",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.GetAgentConfig(ctx, "m-1", "web-01")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.agent.machine_id=m-1")
				s.Contains(attrMap(span), "osapi.agent.hostname=web-01")
			},
		},
		{
			name: "when a job is not found marks job.get as an error",
			span: "job.get",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.GetJobStatus(ctx, "j1")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "job.id=j1")
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when the agents are listed records how many there are",
			span: "agent.list",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListAgents(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.agent.count=0")
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:  "when a registration does not decode names its machine ID in an event",
			span:  "agent.list",
			keys:  []string{"agents.m-1"},
			value: []byte("{"),
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListAgents(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.agent.count=0")
				s.Equal(codes.Unset, span.Status().Code)
				s.Require().Len(span.Events(), 1)
				s.Equal("agent.registration_invalid", span.Events()[0].Name)
				s.Equal(
					[]attribute.KeyValue{attribute.String("osapi.agent.machine_id", "m-1")},
					span.Events()[0].Attributes,
				)
			},
		},
		{
			name: "when the components are listed records how many there are",
			span: "component.list",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListComponents(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.component.count=0")
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name: "when the loops are listed records how many there are",
			span: "loop.list",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListLoops(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.loop.count=0")
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:    "when the components cannot be listed marks component.list as an error",
			span:    "component.list",
			keysErr: errKV,
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ListComponents(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when the timeline of the components is read records its filter",
			span: "component.timeline",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ComponentTimeline(ctx, "nats", "web-01")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.component.type=nats")
				s.Contains(attrMap(span), "osapi.component.hostname=web-01")
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:    "when the timeline of the components cannot be read marks component.timeline as an error",
			span:    "component.timeline",
			keysErr: errKV,
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.ComponentTimeline(ctx, "", "")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when an agent is not found marks agent.get as an error",
			span: "agent.get",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.GetAgent(ctx, "web-01")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.target=web-01")
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when the failed jobs are read opens job.failed",
			span: "job.failed",
			call: func(c *client.Client, ctx context.Context) error {
				return c.FailedJobs(ctx, 0, func(*job.QueuedJob) bool { return true })
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name:    "when the index of the jobs does not start marks job.index as an error",
			span:    "job.index",
			keysErr: errKV,
			call: func(c *client.Client, ctx context.Context) error {
				return c.FollowJobs(ctx)
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "osapi.job.indexed=0")
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when the queue is counted opens job.summary",
			span: "job.summary",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.GetQueueSummary(ctx)
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
		{
			name: "when a retry finds no job marks job.retry as an error",
			span: "job.retry",
			call: func(c *client.Client, ctx context.Context) error {
				_, err := c.RetryJob(ctx, "j1", "")
				return err
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "job.id=j1")
				s.Equal(codes.Error, span.Status().Code)
			},
		},
		{
			name: "when a delete finds no job marks job.delete as an error",
			span: "job.delete",
			call: func(c *client.Client, ctx context.Context) error {
				return c.DeleteJob(ctx, "j1")
			},
			validate: func(span sdktrace.ReadOnlySpan) {
				s.Contains(attrMap(span), "job.id=j1")
				s.Equal(codes.Error, span.Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			jobs, err := newTrusted(s.nats, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS",
				// One bucket for the jobs, the registry, the agent configs and the
				// state, so one mock serves each.
				RegistryBucket: "jobs", ConfigBucket: "jobs", StateBucket: "jobs",
			})
			s.Require().NoError(err)

			var calls []trace.SpanContext
			s.nats.EXPECT().KVKeys(gomock.Any(), "jobs", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _ string, _ ...string) ([]string, error) {
					calls = append(calls, trace.SpanContextFromContext(ctx))
					return tc.keys, tc.keysErr
				}).AnyTimes()
			s.nats.EXPECT().KVGet(gomock.Any(), "jobs", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _, _ string) (jetstream.KeyValueEntry, error) {
					calls = append(calls, trace.SpanContextFromContext(ctx))
					if tc.value != nil {
						e := jobmocks.NewMockKeyValueEntry(s.ctrl)
						e.EXPECT().Value().Return(tc.value).AnyTimes()

						return e, nil
					}

					return nil, errKV
				}).
				AnyTimes()

			// The index of the jobs reads the config of the store, then
			// watches a store with no job.
			s.nats.EXPECT().StreamInfo(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, name string) (*jetstream.StreamInfo, error) {
					calls = append(calls, trace.SpanContextFromContext(ctx))
					if name == "KV_jobs" && tc.keysErr == nil {
						return &jetstream.StreamInfo{}, nil
					}

					return nil, errKV
				}).AnyTimes()
			s.nats.EXPECT().KVWatch(gomock.Any(), "jobs", gomock.Any()).
				DoAndReturn(func(context.Context, string, string, ...jetstream.WatchOpt) (<-chan jetstream.KeyValueEntry, error) {
					return make(chan jetstream.KeyValueEntry), nil
				}).
				AnyTimes()

			ctx, request := otel.Tracer("test").Start(context.Background(), "GET /api/job")
			_ = tc.call(jobs, ctx)
			request.End()

			span := s.spans()[tc.span]
			s.Require().NotNil(span, tc.span)
			s.Equal(request.SpanContext().SpanID(), span.Parent().SpanID())
			s.Require().NotEmpty(calls)
			for _, c := range calls {
				s.True(s.under(c.SpanID(), span.SpanContext().SpanID()),
					"the NATS calls run inside the read's span")
			}
			tc.validate(span)
		})
	}
}

func (s *SpanPublicTestSuite) TestRecordCollect() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when an agent times out counts it and names it in an event",
			validateFunc: func() {
				_, span := otel.Tracer("test").Start(context.Background(), "job.collect")

				client.ExportRecordCollect(span, 2, map[string]*job.Response{
					"web-01": {Status: types.AgentJobStatusCompleted},
					"web-02": {Status: types.AgentJobStatusTimeout},
				})
				span.End()

				got := s.spans()["job.collect"]
				s.Require().NotNil(got)
				s.Contains(attrMap(got), "job.expected=2")
				s.Contains(attrMap(got), "job.answered=1")
				s.Contains(attrMap(got), "job.timed_out=1")
				s.Equal(
					codes.Unset,
					got.Status().Code,
					"a timed-out agent is not an error of the request",
				)
				s.Require().Len(got.Events(), 1)
				s.Equal("job.timeout", got.Events()[0].Name)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SpanPublicTestSuite) TestTimelineEvents() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the timelines of each agent are read, agent.timeline has no machine ID",
			validateFunc: func() {
				jobs, err := newTrusted(s.nats, &client.Options{
					Timeout:     time.Second,
					JobsBucket:  "jobs",
					StreamName:  "JOBS",
					StateBucket: "state",
				})
				s.Require().NoError(err)
				s.nats.EXPECT().KVKeys(gomock.Any(), "state", "timeline.>").Return(nil, nil)

				ctx, request := otel.Tracer("test").Start(context.Background(), "request")

				s.Require().NoError(jobs.TimelineEvents(ctx, 0,
					func(job.TimelineEvent) bool { return true }))
				request.End()

				span := s.spans()["agent.timeline"]
				s.Require().NotNil(span)
				s.Empty(attrMap(span))
				s.Equal(codes.Unset, span.Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// under reports whether the span id is top or under it, such as a call
// inside agent.list inside agent.get, from the parents of the ended spans.
func (s *SpanPublicTestSuite) under(
	id trace.SpanID,
	top trace.SpanID,
) bool {
	parent := map[trace.SpanID]trace.SpanID{}
	for _, sp := range s.recorder.Ended() {
		parent[sp.SpanContext().SpanID()] = sp.Parent().SpanID()
	}
	for ; id.IsValid(); id = parent[id] {
		if id == top {
			return true
		}
	}

	return false
}

// attrMap is the attributes of span as key=value strings.
func attrMap(
	span sdktrace.ReadOnlySpan,
) []string {
	out := make([]string, 0, len(span.Attributes()))
	for _, kv := range span.Attributes() {
		out = append(out, string(kv.Key)+"="+kv.Value.String())
	}

	return out
}
