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

package reconciler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconciler/mocks"
)

type ControlPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	kv       *mocks.MockKV
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func (s *ControlPublicTestSuite) SetupSuite() {
	reconciler.SetWaits(
		50*time.Millisecond,
		200*time.Millisecond,
		20*time.Millisecond,
		50*time.Millisecond,
	)
}

func (s *ControlPublicTestSuite) TearDownSuite() {
	reconciler.ResetWaits()
}

func (s *ControlPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.recorder = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *ControlPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	otel.SetTracerProvider(s.previous)
}

// request is the ctx of a request that has a span, as the API gives a
// control method.
func (s *ControlPublicTestSuite) request() context.Context {
	ctx, _ := otel.Tracer("test").Start(context.Background(), "request")

	return ctx
}

// span is the ended span name of the subtest, with its attributes by key,
// or nil when the subtest ended none.
func (s *ControlPublicTestSuite) span(
	name string,
) (sdktrace.ReadOnlySpan, map[string]string) {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() != name {
			continue
		}
		attrs := map[string]string{}
		for _, a := range sp.Attributes() {
			attrs[string(a.Key)] = a.Value.String()
		}

		return sp, attrs
	}

	return nil, nil
}

// mocked is a manager of the reconciler web on the mock, in leader mode,
// or in each mode when each is true, with opts.
func (s *ControlPublicTestSuite) mocked(
	each bool,
	opts ...reconciler.Option,
) *reconciler.Manager {
	opts = append(opts, reconciler.Every(time.Hour))
	if each {
		opts = append(opts, reconciler.Each())
	}
	m, err := reconciler.New(reconciler.Config{
		KV:          s.kv,
		Bucket:      reconcileBucket,
		Definitions: []*reconciler.Definition{define(&s.Suite, "web", &calls{}, opts...)},
	})
	s.Require().NoError(err)

	return m
}

// status is the entry of the status that the controller host wrote, with
// the fields of rest, which the NATS server stored at stored.
func (s *ControlPublicTestSuite) status(
	host string,
	stored time.Time,
	rest string,
) jetstream.KeyValueEntry {
	e := mocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return([]byte(
		`{"name":"web","mode":"each","leader":"each","host":"` + host + `"` + rest + `}`,
	)).AnyTimes()
	e.EXPECT().Created().Return(stored).AnyTimes()

	return e
}

// entry is an entry with value.
func (s *ControlPublicTestSuite) entry(
	value string,
) jetstream.KeyValueEntry {
	e := mocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return([]byte(value)).AnyTimes()

	return e
}

func (s *ControlPublicTestSuite) TestList() {
	errBoom := errors.New("boom")
	now := time.Now()
	ran := now.Add(-time.Minute).UTC().Truncate(time.Second)
	tests := []struct {
		name         string
		each         bool
		setup        func()
		wantErr      error
		validateFunc func(got []reconciler.Status)
	}{
		{
			name: "when the mode is each, the status has each controller that runs it now, and the first error with its controller",
			each: true,
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "status.web.>").
					Return([]string{
						"status.web.controller-02", "status.web.controller-01",
						"status.web.gone", "status.web.stopped", "status.web.bad",
					}, nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.controller-01").
					Return(s.status("controller-01", now, `,"queue":1,"keys":3,"ready":3,"last_run":"`+
						ran.Add(-time.Hour).Format(time.RFC3339)+`"`), nil)
				// The clock of controller-02 is an hour behind: the server
				// stored its status 100 ms before the newest, so it runs.
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.controller-02").
					Return(s.status("controller-02", now.Add(-100*time.Millisecond),
						`,"queue":2,"keys":2,"ready":1,"last_run":"`+ran.Format(time.RFC3339)+
							`","last_error":"no account","updated":"`+
							now.Add(-time.Hour).UTC().Format(time.RFC3339)+`"`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.gone").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.stopped").
					Return(s.status("controller-03", now.Add(-time.Hour),
						`,"last_error":"old"`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.bad").
					Return(s.entry("{"), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(got []reconciler.Status) {
				s.Require().Len(got, 1)
				s.Equal("each", got[0].Leader)
				s.Equal(3, got[0].Queue)
				s.Equal(3, got[0].Keys)
				s.Equal(1, got[0].Ready)
				s.Equal(ran, got[0].LastRun)
				s.Equal("controller-02: no account", got[0].LastErr)
				s.Require().Len(got[0].Hosts, 2)
				s.Equal("controller-01", got[0].Hosts[0].Host)
				s.Equal("controller-02", got[0].Hosts[1].Host)
				s.Equal("no account", got[0].Hosts[1].LastErr)
			},
		},
		{
			name: "when the mode is each and the status of each controller cannot be listed, it is the error",
			each: true,
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "status.web.>").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the mode is each and the status of a controller cannot be read, it is the error",
			each: true,
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "status.web.>").
					Return([]string{"status.web.controller-01"}, nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web.controller-01").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the bucket has the status, the pause and the lease, the status has each",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(s.entry(`{"name":"web","queue":2,"keys":3}`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(s.entry(`{"paused":true}`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "lease.web").
					Return(s.entry(`{"holder":"a","host":"controller-01"}`), nil)
			},
			validateFunc: func(got []reconciler.Status) {
				s.Equal([]reconciler.Status{{
					Name: "web", Does: "Does a thing.", Process: reconciler.ProcessController,
					Mode: reconciler.ModeLeader, Leader: "controller-01",
					Paused: true, Queue: 2, Keys: 3,
				}}, got)
			},
		},
		{
			name: "when the status and the pause do not decode, the status is its definition",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(s.entry(`{"keys":3,"queue":"two"}`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(s.entry("not json"), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "lease.web").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(got []reconciler.Status) {
				s.Equal([]reconciler.Status{{
					Name: "web", Does: "Does a thing.", Process: reconciler.ProcessController,
					Mode: reconciler.ModeLeader,
				}}, got)
			},
		},
		{
			name: "when no controller ran it yet, the status is its definition",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound).Times(3)
			},
			validateFunc: func(got []reconciler.Status) {
				s.Equal([]reconciler.Status{{
					Name: "web", Does: "Does a thing.", Process: reconciler.ProcessController,
					Mode: reconciler.ModeLeader,
				}}, got)
			},
		},
		{
			name: "when it lists, the list is a reconciler.list span in the trace of the request",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound).Times(3)
			},
			validateFunc: func([]reconciler.Status) {
				sp, attrs := s.span("reconciler.list")
				s.Require().NotNil(sp)
				s.True(sp.Parent().IsValid())
				s.Equal("1", attrs["osapi.reconciler.count"])
			},
		},
		{
			name: "when the status cannot be read, it is the error",
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the pause cannot be read, it is the error",
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the lease cannot be read, it is the error",
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "lease.web").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := s.mocked(tc.each).List(s.request())

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *ControlPublicTestSuite) TestGet() {
	errBoom := errors.New("boom")
	notFound := func() {
		s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, gomock.Any()).
			Return(nil, jetstream.ErrKeyNotFound).Times(3)
	}
	now := time.Now()
	tests := []struct {
		name         string
		reconciler   string
		each         bool
		setup        func()
		wantErr      error
		validateFunc func(got reconciler.Details)
	}{
		{
			name:       "when the mode is each, the results are of each controller that runs it now, by key and controller",
			reconciler: "web",
			each:       true,
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "status.web.>").
					Return([]string{"status.web.controller-01", "status.web.controller-02"}, nil)
				for _, host := range []string{"controller-01", "controller-02"} {
					s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "status.web."+host).
						Return(s.status(host, now, ""), nil)
				}
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "control.web.pause").
					Return(nil, jetstream.ErrKeyNotFound)
				results := map[string]string{
					"result.web.controller-02.a": `{"key":"a","host":"controller-02","outcome":"error"}`,
					"result.web.controller-01.b": `{"key":"b","host":"controller-01","outcome":"done"}`,
					"result.web.controller-01.a": `{"key":"a","host":"controller-01","outcome":"done"}`,
					"result.web.controller-03.a": `{"key":"a","host":"controller-03","outcome":"error"}`,
				}
				keys := make([]string, 0, len(results))
				for k, v := range results {
					keys = append(keys, k)
					s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, k).Return(s.entry(v), nil)
				}
				s.kv.EXPECT().
					KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return(keys, nil)
			},
			validateFunc: func(got reconciler.Details) {
				s.Len(got.Status.Hosts, 2)
				s.Equal([]reconciler.KeyResult{
					{Key: "a", Host: "controller-01", Outcome: reconciler.OutcomeDone},
					{Key: "a", Host: "controller-02", Outcome: reconciler.OutcomeError},
					{Key: "b", Host: "controller-01", Outcome: reconciler.OutcomeDone},
				}, got.Results)
			},
		},
		{
			name:       "when it has results, they are in key order, with no entry that is gone or not JSON",
			reconciler: "web",
			setup: func() {
				notFound()
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return([]string{"result.web.b", "result.web.a", "result.web.gone", "result.web.bad"}, nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "result.web.b").
					Return(s.entry(`{"key":"b","outcome":"done"}`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "result.web.a").
					Return(s.entry(`{"key":"a","outcome":"error"}`), nil)
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "result.web.gone").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "result.web.bad").
					Return(s.entry("{"), nil)
			},
			validateFunc: func(got reconciler.Details) {
				s.Equal("web", got.Status.Name)
				s.Equal([]reconciler.KeyResult{
					{Key: "a", Outcome: reconciler.OutcomeError},
					{Key: "b", Outcome: reconciler.OutcomeDone},
				}, got.Results)
			},
		},
		{
			name:       "when it has no result, the results are empty",
			reconciler: "web",
			setup: func() {
				notFound()
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func(got reconciler.Details) {
				s.Empty(got.Results)
				s.NotNil(got.Results)
			},
		},
		{
			name:       "when no reconciler has the name, it is ErrNoReconciler",
			reconciler: "nosuch",
			setup:      func() {},
			wantErr:    reconciler.ErrNoReconciler,
		},
		{
			name:       "when the status cannot be read, it is the error",
			reconciler: "web",
			setup: func() {
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "status.web").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:       "when the results cannot be listed, it is the error",
			reconciler: "web",
			setup: func() {
				notFound()
				s.kv.EXPECT().
					KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:       "when it reads, the read is a reconciler.get span that names the reconciler",
			reconciler: "web",
			setup: func() {
				notFound()
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func(reconciler.Details) {
				sp, attrs := s.span("reconciler.get")
				s.Require().NotNil(sp)
				s.True(sp.Parent().IsValid())
				s.Equal(map[string]string{"osapi.reconciler.name": "web"}, attrs)
			},
		},
		{
			name:       "when a result cannot be read, it is the error",
			reconciler: "web",
			setup: func() {
				notFound()
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return([]string{"result.web.a"}, nil)
				s.kv.EXPECT().
					KVGet(gomock.Any(), reconcileBucket, "result.web.a").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := s.mocked(tc.each).Get(s.request(), tc.reconciler)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *ControlPublicTestSuite) TestResults() {
	errBoom := errors.New("boom")
	tests := []struct {
		name         string
		setup        func()
		reporting    bool
		wantErr      error
		validateFunc func(got []reconciler.NamedResult)
	}{
		{
			name: "when the bucket has results, each is a result of its reconciler, in a span",
			setup: func() {
				results := map[string]string{
					"result.web.a": `{"key":"a","host":"controller-01","outcome":"error","error":"boom"}`,
					"result.web.b": `{"key":"b","host":"controller-01","outcome":"done"}`,
				}
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return([]string{"result.web.a", "result.web.b"}, nil)
				for k, v := range results {
					s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, k).Return(s.entry(v), nil)
				}
			},
			validateFunc: func(got []reconciler.NamedResult) {
				s.Require().Len(got, 2)
				s.Equal("web", got[0].Name)
				s.Equal("a", got[0].Key)
				s.Equal(reconciler.OutcomeError, got[0].Outcome)
				s.Equal("boom", got[0].Error)
				s.Equal("web", got[1].Name)
				s.Equal(reconciler.OutcomeDone, got[1].Outcome)
				sp, attrs := s.span("reconciler.results")
				s.Require().NotNil(sp)
				s.Equal("2", attrs["osapi.reconciler.results"])
			},
		},
		{
			name: "when the results do not list, it is the error",
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "result.web.>").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:      "when the reconcilers run in the agents and NATS, it has no results",
			setup:     func() {},
			reporting: true,
			validateFunc: func(got []reconciler.NamedResult) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			m := s.mocked(false)
			if tc.reporting {
				m = s.reporting(nil)
			}

			got, err := m.Results(s.request())

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)
				sp, _ := s.span("reconciler.results")
				s.Require().NotNil(sp)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *ControlPublicTestSuite) TestTimeline() {
	errBoom := errors.New("boom")
	ran := time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)
	stamp := func(sec int) string { return ran.Add(time.Duration(sec) * time.Second).Format(time.RFC3339) }
	tests := []struct {
		name         string
		reconciler   string
		reporting    bool
		setup        func()
		wantErr      error
		validateFunc func(got []reconciler.KeyResult)
	}{
		{
			name:       "when it has a timeline, it is each result of each controller, newest first, with no entry that is gone or not JSON",
			reconciler: "web",
			setup: func() {
				results := map[string]string{
					"timeline.web.000": `{"key":"a","outcome":"done","time":"` + stamp(
						1,
					) + `"}`,
					"timeline.web.001": `{"key":"b","outcome":"error","time":"` + stamp(
						3,
					) + `"}`,
					"timeline.web.controller-02.000": `{"key":"a","host":"controller-02","outcome":"done","time":"` + stamp(
						3,
					) + `"}`,
					"timeline.web.bad": "{",
				}
				keys := make([]string, 0, len(results)+1)
				keys = append(keys, "timeline.web.gone")
				for k, v := range results {
					keys = append(keys, k)
					s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, k).Return(s.entry(v), nil)
				}
				s.kv.EXPECT().KVGet(gomock.Any(), reconcileBucket, "timeline.web.gone").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVKeys(gomock.Any(), reconcileBucket, "timeline.web.>").
					Return(keys, nil)
			},
			validateFunc: func(got []reconciler.KeyResult) {
				s.Equal([]reconciler.KeyResult{
					{Key: "b", Outcome: reconciler.OutcomeError, Time: ran.Add(3 * time.Second)},
					{
						Key:     "a",
						Host:    "controller-02",
						Outcome: reconciler.OutcomeDone,
						Time:    ran.Add(3 * time.Second),
					},
					{Key: "a", Outcome: reconciler.OutcomeDone, Time: ran.Add(time.Second)},
				}, got)
			},
		},
		{
			name:       "when it has no timeline, it is empty",
			reconciler: "web",
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "timeline.web.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func(got []reconciler.KeyResult) {
				s.Empty(got)
				s.NotNil(got)
			},
		},
		{
			name:       "when an agent runs it, it is the last result of each host that reports it, newest first",
			reconciler: "agent-facts",
			reporting:  true,
			setup:      func() {},
			validateFunc: func(got []reconciler.KeyResult) {
				s.Equal([]reconciler.KeyResult{
					{
						Key:     reconciler.Tick,
						Host:    "web-02",
						Outcome: reconciler.OutcomeError,
						Error:   "no bucket",
						Time:    ran,
					},
					{
						Key:     reconciler.Tick,
						Host:    "web-01",
						Outcome: reconciler.OutcomeDone,
						Time:    ran.Add(-time.Minute),
					},
				}, got)
			},
		},
		{
			name:       "when it reads, the read is a reconciler.timeline span that names the reconciler",
			reconciler: "web",
			setup: func() {
				s.kv.EXPECT().KVKeys(gomock.Any(), reconcileBucket, "timeline.web.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func([]reconciler.KeyResult) {
				sp, attrs := s.span("reconciler.timeline")
				s.Require().NotNil(sp)
				s.True(sp.Parent().IsValid())
				s.Equal(map[string]string{"osapi.reconciler.name": "web"}, attrs)
			},
		},
		{
			name:       "when no reconciler has the name, it is ErrNoReconciler",
			reconciler: "nosuch",
			setup:      func() {},
			wantErr:    reconciler.ErrNoReconciler,
		},
		{
			name:       "when the timeline cannot be listed, it is the error",
			reconciler: "web",
			setup: func() {
				s.kv.EXPECT().
					KVKeys(gomock.Any(), reconcileBucket, "timeline.web.>").
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:       "when the loops of the agents do not read, it is the error",
			reconciler: "agent-facts",
			reporting:  true,
			setup:      func() {},
			wantErr:    errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			m := s.mocked(false)
			if tc.reporting {
				m = s.reporting(func(context.Context) ([]job.ProcessLoops, error) {
					if tc.wantErr != nil {
						return nil, tc.wantErr
					}

					return []job.ProcessLoops{
						{Process: "agent", Hostname: "web-01", Loops: []job.Loop{
							{Name: "agent-facts", LastRun: ran.Add(-time.Minute)},
						}},
						{Process: "agent", Hostname: "web-02", Loops: []job.Loop{
							{Name: "agent-facts", LastRun: ran, LastErr: "no bucket"},
						}},
					}, nil
				})
			}

			got, err := m.Timeline(s.request(), tc.reconciler)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

// reporting is a manager of the reconciler agent-facts, which the agents run,
// and of nats-follow, which NATS runs, whose processes report loops.
func (s *ControlPublicTestSuite) reporting(
	loops func(context.Context) ([]job.ProcessLoops, error),
) *reconciler.Manager {
	m, err := reconciler.New(reconciler.Config{
		Loops: loops,
		Definitions: []*reconciler.Definition{
			define(&s.Suite, "agent-facts", &calls{}, reconciler.Kind("Facts"),
				reconciler.InAgent(), reconciler.Each(), reconciler.Once()),
			define(&s.Suite, "nats-follow", &calls{}, reconciler.Kind("NATSTrust"),
				reconciler.InNATS(), reconciler.Each(), reconciler.Once()),
		},
	})
	s.Require().NoError(err)

	return m
}

// TestReported: the status of a loop of an agent or of NATS comes from what
// each process reports, and never from the reconcile bucket: the manager of the
// test has no KV.
func (s *ControlPublicTestSuite) TestReported() {
	ran := time.Now().UTC().Truncate(time.Second)
	loops := []job.ProcessLoops{
		{Process: "agent", Hostname: "web-02", Loops: []job.Loop{
			{Name: "agent-facts", LastRun: ran, LastErr: "no bucket", Retries: 3},
		}},
		{Process: "agent", Hostname: "web-01", Loops: []job.Loop{
			{Name: "agent-facts", LastRun: ran.Add(-time.Minute)},
			{Name: "agent-follow", LastErr: "not asked for"},
		}},
		// An agent whose loop did not run yet has no result.
		{Process: "agent", Hostname: "web-03", Loops: []job.Loop{{Name: "agent-facts"}}},
		{Process: "nats", Hostname: "hub", Loops: []job.Loop{
			{Name: "nats-follow", LastRun: ran},
			// A process reports only its own loops.
			{Name: "agent-facts", LastErr: "not of an agent"},
		}},
	}
	facts := reconciler.Status{
		Name: "agent-facts", Does: "Does a thing.", Kind: "Facts", Process: reconciler.ProcessAgent,
		Mode: reconciler.ModeEach, NoPause: true,
	}
	host := func(name string, at time.Time, lastErr string) reconciler.Status {
		st := facts
		st.Host, st.LastRun, st.LastErr = name, at, lastErr

		return st
	}
	wantFacts := facts
	wantFacts.Leader, wantFacts.LastRun, wantFacts.LastErr = "each", ran, "web-02: no bucket"
	wantFacts.Hosts = []reconciler.Status{
		host("web-01", ran.Add(-time.Minute), ""), host("web-02", ran, "no bucket"),
		host("web-03", time.Time{}, ""),
	}

	tests := []struct {
		name  string
		loops func(context.Context) ([]job.ProcessLoops, error)
		// wantErr is the error of List and of Get.
		wantErr     string
		wantFacts   reconciler.Status
		wantResults []reconciler.KeyResult
	}{
		{
			name:      "when the processes report their loops, each loop has its hosts, its last run and its first error",
			loops:     func(context.Context) ([]job.ProcessLoops, error) { return loops, nil },
			wantFacts: wantFacts,
			wantResults: []reconciler.KeyResult{
				{
					Key:     "tick",
					Host:    "web-01",
					Outcome: reconciler.OutcomeDone,
					Time:    ran.Add(-time.Minute),
				},
				{
					Key:     "tick",
					Host:    "web-02",
					Outcome: reconciler.OutcomeError,
					Error:   "no bucket",
					Retries: 3,
					Time:    ran,
				},
			},
		},
		{
			name: "when no process reports, each loop has its definition",
			wantFacts: reconciler.Status{
				Name: "agent-facts", Does: "Does a thing.", Kind: "Facts",
				Process: reconciler.ProcessAgent, Mode: reconciler.ModeEach, NoPause: true,
				Leader: "each",
				Hosts:  []reconciler.Status{},
			},
			wantResults: []reconciler.KeyResult{},
		},
		{
			name: "when the registry does not read, it is the error",
			loops: func(context.Context) ([]job.ProcessLoops, error) {
				return nil, errors.New("kv down")
			},
			wantErr: "read the loops of the agents and of NATS: kv down",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := s.reporting(tc.loops)

			list, listErr := m.List(context.Background())
			got, getErr := m.Get(context.Background(), "agent-facts")

			if tc.wantErr != "" {
				s.EqualError(listErr, tc.wantErr)
				s.EqualError(getErr, tc.wantErr)

				return
			}
			s.Require().NoError(listErr)
			s.Require().NoError(getErr)
			s.Require().Len(list, 2)
			s.Equal(tc.wantFacts, list[0])
			s.Equal("nats-follow", list[1].Name)
			s.Empty(list[1].LastErr)
			s.Equal(tc.wantFacts, got.Status)
			s.Equal(tc.wantResults, got.Results)
		})
	}
}

func (s *ControlPublicTestSuite) TestPause() {
	errBoom := errors.New("boom")
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when it is paused, it reconciles no key until it is resumed",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				m, _ := startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)
				s.Eventually(
					func() bool { return statusOf(m, "web").Leader == "controller-01" },
					wait,
					10*time.Millisecond,
				)

				s.Require().NoError(m.Pause(context.Background(), "web", true))
				s.Eventually(
					func() bool { return statusOf(m, "web").Paused },
					wait,
					10*time.Millisecond,
				)
				time.Sleep(100 * time.Millisecond)
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				s.Never(
					func() bool { return c.count("agents.web-01") > 0 },
					200*time.Millisecond,
					10*time.Millisecond,
				)

				s.Require().NoError(m.Pause(context.Background(), "web", false))

				s.Eventually(
					func() bool { return c.count("agents.web-01") == 1 },
					wait,
					10*time.Millisecond,
				)
				s.False(statusOf(m, "web").Paused)
			},
		},
		{
			name: "when the pause is deleted, the reconciler runs",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					reconcileBucket,
					"control.web.pause",
					[]byte(`{"paused":true}`),
				)
				s.Require().NoError(err)
				startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Each(), reconciler.Every(time.Hour)))
				s.Never(
					func() bool { return c.count(reconciler.Tick) > 0 },
					200*time.Millisecond,
					10*time.Millisecond,
				)

				s.Require().
					NoError(nc.KVDelete(context.Background(), reconcileBucket, "control.web.pause"))

				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)
			},
		},
		{
			name: "when the pause does not decode, the reconciler runs",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					reconcileBucket,
					"control.web.pause",
					[]byte("not json"),
				)
				s.Require().NoError(err)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Each(), reconciler.Every(time.Hour)))

				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)
				s.False(statusOf(m, "web").Paused)
			},
		},
		{
			name: "when no reconciler has the name, it is ErrNoReconciler",
			validateFunc: func() {
				s.ErrorIs(
					s.mocked(false).Pause(context.Background(), "nosuch", true),
					reconciler.ErrNoReconciler,
				)
			},
		},
		{
			name: "when the reconciler has NoPause, a pause is ErrNoPause and a resume is not",
			validateFunc: func() {
				s.kv.EXPECT().
					KVPut(gomock.Any(), reconcileBucket, "control.web.pause", gomock.Any()).
					Return(uint64(1), nil)
				m := s.mocked(false, reconciler.NoPause())

				s.ErrorIs(m.Pause(context.Background(), "web", true), reconciler.ErrNoPause)
				s.NoError(m.Pause(context.Background(), "web", false))
			},
		},
		{
			name: "when the reconciler has NoPause, a pause that the bucket has does not hold it",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					reconcileBucket,
					"control.web.pause",
					[]byte(`{"paused":true}`),
				)
				s.Require().NoError(err)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Each(), reconciler.NoPause(),
						reconciler.Every(time.Hour)))

				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)
				s.False(statusOf(m, "web").Paused)
			},
		},
		{
			name: "when an agent runs the reconciler, it is ErrOtherProcess that names the process",
			validateFunc: func() {
				err := s.mocked(true, reconciler.InAgent()).Pause(context.Background(), "web", true)

				s.ErrorIs(err, reconciler.ErrOtherProcess)
				s.ErrorContains(err, "web runs in the process agent")
			},
		},
		{
			name: "when the pause cannot be written, it is the error",
			validateFunc: func() {
				s.kv.EXPECT().
					KVPut(gomock.Any(), reconcileBucket, "control.web.pause", gomock.Any()).
					Return(uint64(0), errBoom)

				s.ErrorIs(s.mocked(false).Pause(context.Background(), "web", true), errBoom)
			},
		},
		{
			name: "when it pauses, the pause is a reconciler.pause span that names the reconciler, and a failure fails it",
			validateFunc: func() {
				s.kv.EXPECT().
					KVPut(gomock.Any(), reconcileBucket, "control.web.pause", gomock.Any()).
					Return(uint64(0), errBoom)

				s.Require().Error(s.mocked(false).Pause(s.request(), "web", true))

				sp, attrs := s.span("reconciler.pause")
				s.Require().NotNil(sp)
				s.True(sp.Parent().IsValid())
				s.Equal(codes.Error, sp.Status().Code)
				s.Equal(map[string]string{
					"osapi.reconciler.name":   "web",
					"osapi.reconciler.paused": "true",
				}, attrs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (s *ControlPublicTestSuite) TestRun() {
	errBoom := errors.New("boom")
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a key is asked for, the reconciler reconciles it now, and an old run does not",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					reconcileBucket,
					"control.web.run",
					[]byte(`{"key":"old"}`),
				)
				s.Require().NoError(err)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Every(time.Hour)))
				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)

				s.Require().NoError(m.Run(context.Background(), "web", "agents/web 01.."))

				s.Eventually(
					func() bool { return c.count("agents/web 01..") == 1 },
					wait,
					10*time.Millisecond,
				)
				s.Eventually(func() bool {
					return outcomes(m, "web")["agents/web 01.."] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				s.Zero(c.count("old"))
			},
		},
		{
			name: "when the reconciler is an extension's vendor.name, each key of the bucket has _ for its dot",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "acme.web", c, reconciler.Every(time.Hour)))
				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)

				s.Require().NoError(m.Run(context.Background(), "acme.web", "k"))

				s.Eventually(func() bool {
					return outcomes(m, "acme.web")["k"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				var missing []string
				for _, key := range []string{
					"lease.acme_web", "status.acme_web", "control.acme_web.run", "result.acme_web.k",
				} {
					if _, err := nc.KVGet(context.Background(), reconcileBucket, key); err != nil {
						missing = append(missing, key)
					}
				}
				s.Empty(missing)
			},
		},
		{
			name: "when no key is asked for, it reconciles each key that it saw",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				m, _ := startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)
				s.Eventually(
					func() bool { return c.count("agents.web-01") == 1 },
					wait,
					10*time.Millisecond,
				)

				s.Require().NoError(m.Run(context.Background(), "web", ""))

				s.Eventually(
					func() bool { return c.count("agents.web-01") == 2 },
					wait,
					10*time.Millisecond,
				)
			},
		},
		{
			name: "when the run does not decode, it reconciles each key that it saw",
			validateFunc: func() {
				nc := startNATS(s.T())
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)
				s.Eventually(
					func() bool { return c.count("agents.web-01") == 1 },
					wait,
					10*time.Millisecond,
				)

				_, err = nc.KVPut(
					context.Background(),
					reconcileBucket,
					"control.web.run",
					[]byte("not json"),
				)
				s.Require().NoError(err)

				s.Eventually(
					func() bool { return c.count("agents.web-01") == 2 },
					wait,
					10*time.Millisecond,
				)
			},
		},
		{
			name: "when the controller does not hold the lease, the run does nothing there",
			validateFunc: func() {
				nc := startNATS(s.T())
				data := `{"holder":"other","host":"controller-09","count":1}`
				_, err := nc.KVPut(context.Background(), reconcileBucket, "lease.web", []byte(data))
				s.Require().NoError(err)
				c := &calls{}
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Every(time.Hour)))
				time.Sleep(50 * time.Millisecond)

				s.Require().NoError(m.Run(context.Background(), "web", "agents.web-01"))

				s.Never(
					func() bool { return c.count("agents.web-01") > 0 },
					100*time.Millisecond,
					10*time.Millisecond,
				)
			},
		},
		{
			name: "when NATS runs the reconciler, it is ErrOtherProcess",
			validateFunc: func() {
				s.ErrorIs(
					s.mocked(true, reconciler.InNATS()).Run(context.Background(), "web", ""),
					reconciler.ErrOtherProcess,
				)
			},
		},
		{
			name: "when no reconciler has the name, it is ErrNoReconciler",
			validateFunc: func() {
				s.ErrorIs(
					s.mocked(false).Run(context.Background(), "nosuch", ""),
					reconciler.ErrNoReconciler,
				)
			},
		},
		{
			name: "when the run cannot be written, it is the error",
			validateFunc: func() {
				s.kv.EXPECT().KVPut(gomock.Any(), reconcileBucket, "control.web.run", gomock.Any()).
					Return(uint64(0), errBoom)

				s.ErrorIs(s.mocked(false).Run(context.Background(), "web", ""), errBoom)
			},
		},
		{
			name: "when it runs, the run is a reconciler.run span that names the reconciler and the key",
			validateFunc: func() {
				s.kv.EXPECT().KVPut(gomock.Any(), reconcileBucket, "control.web.run", gomock.Any()).
					Return(uint64(1), nil)

				s.Require().NoError(s.mocked(false).Run(s.request(), "web", "agents.web-01"))

				sp, attrs := s.span("reconciler.run")
				s.Require().NotNil(sp)
				s.True(sp.Parent().IsValid())
				s.Equal(codes.Unset, sp.Status().Code)
				s.Equal(map[string]string{
					"osapi.reconciler.name": "web",
					"osapi.reconciler.key":  "agents.web-01",
				}, attrs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func TestControlPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControlPublicTestSuite))
}
