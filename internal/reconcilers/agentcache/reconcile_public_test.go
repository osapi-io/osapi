// Copyright (c) 2027 John Dewey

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

package agentcache_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/agentcache"
	"github.com/osapi-io/osapi/internal/reconcilers/agentcache/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// machineID is the machine of the registration that each row reads.
const machineID = "4f0a9c2e7b1d3e5f8a6c0b2d4e6f8a1c"

// registration is the key of the registration of machineID.
const registration = "agents." + machineID

// reconcileSpan is the span of the reconcile that the manager starts.
var reconcileSpan = trace.NewSpanContext(trace.SpanContextConfig{
	TraceID:    trace.TraceID{1},
	SpanID:     trace.SpanID{1},
	TraceFlags: trace.FlagsSampled,
})

// forget is a call of ForgetAgent, and what it gives.
type forget struct {
	machineID  string
	hostname   string
	registered bool
	dropped    bool
}

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name string
		key  string
		// value and readErr are the read of the registration; none with
		// neither.
		value   string
		readErr error
		// forget is the call of the cache, or nil for none.
		forget *forget
		// noAudit is a controller that keeps no audit log.
		noAudit      bool
		writeErr     error
		validateFunc func(error, []sdktrace.ReadOnlySpan, *audit.Entry)
	}{
		{
			name:   "when the list does not have the hostname of the registration, it drops the list and writes an audit entry",
			key:    registration,
			value:  `{"machine_id":"` + machineID + `","hostname":"web-02"}`,
			forget: &forget{machineID, "web-02", true, true},
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Equal("agent_cache.forget", spans[0].Name())
				s.Equal(reconcileSpan.SpanID(), spans[0].Parent().SpanID())
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.ElementsMatch([]attribute.KeyValue{
					attribute.String("osapi.agent.machine_id", machineID),
					attribute.Bool("osapi.agent_cache.dropped", true),
				}, spans[0].Attributes())
				s.Require().NotNil(e)
				s.Equal(audit.ActorReconciler, e.Actor)
				s.Equal(internalreconciler.Lookup(agentcache.Reconciler.Name()).Principal(), e.User)
				s.Equal("agent.list.forget", e.Action)
				s.Equal(machineID, e.Target)
				s.Equal(http.StatusOK, e.ResponseCode)
				s.Equal(registration+": dropped the cached list of the agents", e.RequestSummary)
				s.Equal(reconcileSpan.TraceID().String(), e.TraceID)
			},
		},
		{
			name:   "when the list has the registration, it writes no audit entry",
			key:    registration,
			value:  `{"machine_id":"` + machineID + `","hostname":"web-01"}`,
			forget: &forget{machineID, "web-01", true, false},
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Contains(
					spans[0].Attributes(),
					attribute.Bool("osapi.agent_cache.dropped", false),
				)
				s.Nil(e)
			},
		},
		{
			name:    "when the registration went, the machine of the key has none",
			key:     registration,
			readErr: jetstream.ErrKeyNotFound,
			forget:  &forget{machineID, "", false, true},
			validateFunc: func(err error, _ []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().NotNil(e)
				s.Equal(machineID, e.Target)
			},
		},
		{
			name: "when the job client ignores the registration, the machine has none, as the agent list leaves it out",
			key:  registration,
			readErr: fmt.Errorf(
				"%w: the registration %s: bad signature",
				client.ErrRecordIgnored,
				registration,
			),
			forget: &forget{machineID, "", false, false},
			validateFunc: func(err error, _ []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Nil(e)
			},
		},
		{
			name:    "when the registration cannot be read, the key runs again and the span fails",
			key:     registration,
			readErr: errors.New("nats: timeout"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.EqualError(err, "read the registration "+registration+": nats: timeout")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Nil(e)
			},
		},
		{
			name:    "when the controller keeps no audit log, it drops the list and writes nothing",
			key:     registration,
			value:   `{"machine_id":"` + machineID + `","hostname":"web-02"}`,
			forget:  &forget{machineID, "web-02", true, true},
			noAudit: true,
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Require().Len(spans, 1)
				s.Nil(e)
			},
		},
		{
			name:     "when the audit entry cannot be written, the key runs again and the span fails",
			key:      registration,
			value:    `{"machine_id":"` + machineID + `","hostname":"web-02"}`,
			forget:   &forget{machineID, "web-02", true, true},
			writeErr: errors.New("nats: no responders"),
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, _ *audit.Entry) {
				s.EqualError(err, "nats: no responders")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
			},
		},
		{
			name: "when the key is not a registration of an agent, it does nothing",
			key:  "controllers.ctl-1",
			validateFunc: func(err error, spans []sdktrace.ReadOnlySpan, e *audit.Entry) {
				s.NoError(err)
				s.Empty(spans)
				s.Nil(e)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			ctrl := gomock.NewController(s.T())
			registry := mocks.NewMockRegistrations(ctrl)
			if tc.value != "" || tc.readErr != nil {
				var reg *job.AgentRegistration
				if tc.value != "" {
					reg = &job.AgentRegistration{}
					s.Require().NoError(json.Unmarshal([]byte(tc.value), reg))
				}
				registry.EXPECT().AgentRegistration(gomock.Any(), tc.key).
					Return(reg, true, tc.readErr)
			}
			cache := mocks.NewMockForgetter(ctrl)
			if f := tc.forget; f != nil {
				cache.EXPECT().ForgetAgent(f.machineID, f.hostname, f.registered).Return(f.dropped)
			}
			deps := agentcache.Deps{Registry: registry, Cache: cache}
			var written *audit.Entry
			if !tc.noAudit {
				w := auditmocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						written = &e

						return tc.writeErr
					}).
					MaxTimes(1)
				deps.Audit = w
			}

			// The manager runs Reconcile in the span of the reconcile.
			ctx := trace.ContextWithSpanContext(context.Background(), reconcileSpan)
			res, err := agentcache.Reconcile(ctx, deps, reconciler.Request{Key: tc.key})

			s.Zero(res)
			tc.validateFunc(err, recorder.Ended(), written)
		})
	}
}
