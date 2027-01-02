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

package conditions_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/notify"
	notifymocks "github.com/osapi-io/osapi/internal/controller/notify/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/conditions"
	"github.com/osapi-io/osapi/internal/reconcilers/conditions/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// now is the time of each reconcile.
var now = time.Date(2026, 11, 19, 1, 0, 0, 0, time.UTC)

// The registrations of an agent, web-01, with no condition and with one.
const (
	quiet    = `{"hostname":"web-01"}`
	pressure = `{"hostname":"web-01","conditions":[{"type":"MemoryPressure","status":true}]}`
)

// result is what one reconcile did.
type result struct {
	res     reconciler.Result
	err     error
	sent    []notify.ConditionEvent
	written string
	deleted bool
}

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) SetupSubTest() {
	conditions.SetNowFn(func() time.Time { return now })
}

func (s *ReconcilePublicTestSuite) TearDownSubTest() {
	conditions.ResetNowFn()
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	errDown := errors.New("kv down")
	sentPressure := `{"name":"web-01","sent":{"MemoryPressure":"2026-11-19T00:00:00Z"}}`

	tests := []struct {
		name string
		// off is a controller with notifications off.
		off bool
		// key is the registry key; empty is agents.m-1.
		key string
		// tick reconciles the key Tick, which reads the registry key of each
		// record, as at the start of a term.
		tick bool
		// keysErr fails the list of the records.
		keysErr error
		// record is the record of the key, as JSON; empty is none.
		record    string
		recordErr error
		// registration is the registry value of the key; empty is none.
		registration string
		// unsigned is a registration of an agent that the admitted key of
		// its machine did not sign.
		unsigned     bool
		registryErr  error
		renotify     time.Duration
		notifyErr    error
		putErr       error
		deleteErr    error
		validateFunc func(r result)
	}{
		{
			name:   "when a term starts with the record of a component that expired while no controller led, sends it",
			tick:   true,
			record: `{"name":"web-01"}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "agent", Hostname: "web-01",
					Condition: notify.ConditionComponentUnreachable, Active: true,
					Reason: "heartbeat expired", Timestamp: now,
				}}, r.sent)
				s.JSONEq(
					`{"name":"web-01","unreachable":true,"expired":"2026-11-19T01:00:00Z"}`,
					r.written,
				)
			},
		},
		{
			name:   "when a term starts with the record of a component unreachable for a day, removes it",
			tick:   true,
			record: `{"name":"web-01","unreachable":true,"expired":"2026-11-18T01:00:00Z"}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
				s.True(r.deleted)
			},
		},
		{
			name: "when a term starts with no record sends nothing",
			tick: true,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Empty(r.sent)
			},
		},
		{
			name:    "when the records cannot be listed the tick runs again after a backoff",
			tick:    true,
			keysErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "list the records: kv down")
			},
		},
		{
			name:        "when a record of the tick cannot be reconciled returns the error",
			tick:        true,
			record:      `{"name":"web-01"}`,
			registryErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "read the registration agents.m-1: kv down")
				s.Empty(r.sent)
			},
		},
		{
			name:         "when notifications are off sends nothing",
			off:          true,
			registration: pressure,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name: "when the key is not of a component sends nothing",
			key:  "other.m-1",
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
			},
		},
		{
			name:         "when a condition starts sends it with the agent's hostname and records it",
			registration: pressure,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "agent", Hostname: "web-01",
					Condition: types.ConditionMemoryPressure, Active: true, Timestamp: now,
				}}, r.sent)
				s.JSONEq(
					`{"name":"web-01","sent":{"MemoryPressure":"2026-11-19T01:00:00Z"}}`,
					r.written,
				)
			},
		},
		{
			name:         "when a sent condition is still active and not due sends nothing",
			record:       sentPressure,
			registration: pressure,
			renotify:     2 * time.Hour,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name:         "when a sent condition is still active and due sends it again",
			record:       sentPressure,
			registration: pressure,
			renotify:     time.Hour,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Require().Len(r.sent, 1)
				s.True(r.sent[0].Active)
				s.JSONEq(
					`{"name":"web-01","sent":{"MemoryPressure":"2026-11-19T01:00:00Z"}}`,
					r.written,
				)
			},
		},
		{
			name:         "when a condition ends sends that it ended and forgets it",
			record:       sentPressure,
			registration: quiet,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "agent", Hostname: "web-01",
					Condition: types.ConditionMemoryPressure, Active: false, Timestamp: now,
				}}, r.sent)
				s.JSONEq(`{"name":"web-01"}`, r.written)
			},
		},
		{
			name:         "when a NATS server reports a condition sends it with the server's name",
			key:          "nats.nats-01",
			registration: `{"hostname":"nats-01","conditions":[{"type":"ProcessHighCPU","status":true}]}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Require().Len(r.sent, 1)
				s.Equal("nats", r.sent[0].ComponentType)
				s.Equal("nats-01", r.sent[0].Hostname)
				s.Equal(types.ConditionProcessHighCPU, r.sent[0].Condition)
			},
		},
		{
			name:         "when a controller reports a condition sends it with the controller's name",
			key:          "controller.ctl-01",
			registration: `{"hostname":"ctl-01","conditions":[{"type":"ProcessHighCPU","status":true}]}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "controller", Hostname: "ctl-01",
					Condition: types.ConditionProcessHighCPU, Active: true, Timestamp: now,
				}}, r.sent)
				s.JSONEq(
					`{"name":"ctl-01","sent":{"ProcessHighCPU":"2026-11-19T01:00:00Z"}}`,
					r.written,
				)
			},
		},
		{
			name:         "when the registration of a component that is not an agent does not read the key ends",
			key:          "nats.nats-01",
			registration: `{"hostname":`,
			validateFunc: func(r result) {
				s.ErrorIs(r.err, reconciler.ErrEnded)
				s.JSONEq(`{"name":"nats-01"}`, r.written)
			},
		},
		{
			name: "when the key is of a component that the registry does not have sends nothing",
			key:  "api.api-01",
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name: "when the key has no component type sends nothing",
			key:  "m-1",
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
			},
		},
		{
			name:   "when the heartbeat of a component expires sends it one time",
			record: sentPressure,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Equal(reconciler.Result{RequeueAfter: 24 * time.Hour}, r.res)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "agent", Hostname: "web-01",
					Condition: notify.ConditionComponentUnreachable, Active: true,
					Reason: "heartbeat expired", Timestamp: now,
				}}, r.sent)
				s.JSONEq(
					`{"name":"web-01","unreachable":true,"expired":"2026-11-19T01:00:00Z"}`,
					r.written,
				)
			},
		},
		{
			name:   "when a component is still unreachable sends nothing until its record is stale",
			record: `{"name":"web-01","unreachable":true,"expired":"2026-11-19T00:00:00Z"}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Equal(reconciler.Result{RequeueAfter: 23 * time.Hour}, r.res)
				s.Empty(r.sent)
				s.Empty(r.written)
				s.False(r.deleted)
			},
		},
		{
			name:   "when a component is unreachable for a day removes its record",
			record: `{"name":"web-01","unreachable":true,"expired":"2026-11-18T01:00:00Z"}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Empty(r.sent)
				s.True(r.deleted)
			},
		},
		{
			name: "when a component that never reported has no registration sends nothing",
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Zero(r.res)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name:         "when an unreachable component reports again sends that it resumed",
			record:       `{"name":"web-01","unreachable":true,"expired":"2026-11-19T00:00:00Z"}`,
			registration: quiet,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Equal([]notify.ConditionEvent{{
					ComponentType: "agent", Hostname: "web-01",
					Condition: notify.ConditionComponentUnreachable, Active: false,
					Reason: "heartbeat resumed", Timestamp: now,
				}}, r.sent)
				s.JSONEq(`{"name":"web-01"}`, r.written)
			},
		},
		{
			name:         "when a start does not send it is not recorded, so the next reconcile sends it",
			registration: pressure,
			notifyErr:    errors.New("smtp down"),
			validateFunc: func(r result) {
				s.EqualError(r.err, "send MemoryPressure of web-01: smtp down")
				s.NotErrorIs(r.err, reconciler.ErrEnded)
				s.JSONEq(`{"name":"web-01"}`, r.written)
			},
		},
		{
			name:         "when a due start does not send it keeps the time it was last sent",
			record:       sentPressure,
			registration: pressure,
			renotify:     time.Hour,
			notifyErr:    errors.New("smtp down"),
			validateFunc: func(r result) {
				s.EqualError(r.err, "send MemoryPressure of web-01: smtp down")
				s.Empty(r.written)
			},
		},
		{
			name:         "when an end does not send it stays recorded, so the next reconcile sends it",
			record:       sentPressure,
			registration: quiet,
			notifyErr:    errors.New("smtp down"),
			validateFunc: func(r result) {
				s.EqualError(r.err, "send the end of MemoryPressure of web-01: smtp down")
				s.Empty(r.written)
			},
		},
		{
			name:      "when an expiry does not send it is not recorded",
			record:    sentPressure,
			notifyErr: errors.New("smtp down"),
			validateFunc: func(r result) {
				s.EqualError(r.err, "send that web-01 is unreachable: smtp down")
				s.Empty(r.written)
			},
		},
		{
			name:         "when a resume does not send the component stays unreachable",
			record:       `{"name":"web-01","unreachable":true,"expired":"2026-11-19T00:00:00Z"}`,
			registration: quiet,
			notifyErr:    errors.New("smtp down"),
			validateFunc: func(r result) {
				s.EqualError(r.err, "send that web-01 is reachable: smtp down")
				s.Empty(r.written)
			},
		},
		{
			name: "when a controller that never reported has no registration sends nothing",
			key:  "controller.ctl-01",
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
			},
		},
		{
			name:         "when the admitted key of the machine did not sign the registration sends nothing",
			registration: pressure,
			unsigned:     true,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name:        "when the job client ignores the registration sends nothing",
			record:      sentPressure,
			registryErr: client.ErrRecordIgnored,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Empty(r.sent)
				s.Empty(r.written)
			},
		},
		{
			name:         "when the registration of an agent has no hostname names it by its machine ID",
			registration: `{"conditions":[{"type":"MemoryPressure","status":true}]}`,
			validateFunc: func(r result) {
				s.NoError(r.err)
				s.Len(r.sent, 1)
				s.Equal("m-1", r.sent[0].Hostname)
			},
		},
		{
			name:   "when the record does not read the key ends",
			record: `{"name":`,
			validateFunc: func(r result) {
				s.ErrorIs(r.err, reconciler.ErrEnded)
				s.ErrorContains(r.err, "the record of agents.m-1: ")
			},
		},
		{
			name:      "when the record cannot be read the key runs again after a backoff",
			recordErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "read the record of agents.m-1: kv down")
				s.Empty(r.sent)
			},
		},
		{
			name:        "when the registry cannot be read the key runs again after a backoff",
			registryErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "read the registration agents.m-1: kv down")
				s.Empty(r.sent)
			},
		},
		{
			name:         "when the record cannot be written returns the error",
			registration: pressure,
			putErr:       errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "write the record of agents.m-1: kv down")
			},
		},
		{
			name:   "when an expiry cannot be recorded returns the error",
			record: sentPressure,
			putErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "write the record of agents.m-1: kv down")
			},
		},
		{
			name:      "when a stale record cannot be removed returns the error",
			record:    `{"name":"web-01","unreachable":true,"expired":"2026-11-18T01:00:00Z"}`,
			deleteErr: errDown,
			validateFunc: func(r result) {
				s.EqualError(r.err, "remove the record of agents.m-1: kv down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			key := tc.key
			if key == "" {
				key = "agents.m-1"
			}
			var r result
			store := mocks.NewMockStore(ctrl)
			store.EXPECT().KVGet(gomock.Any(), "reconcile", "conditions."+key).
				DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
					return entry(ctrl, tc.record, tc.recordErr)
				}).AnyTimes()
			store.EXPECT().KVGet(gomock.Any(), "registry", key).
				DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
					return entry(ctrl, tc.registration, tc.registryErr)
				}).AnyTimes()
			store.EXPECT().KVPut(gomock.Any(), "reconcile", "conditions."+key, gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
					r.written = string(v)

					return 1, tc.putErr
				}).AnyTimes()
			store.EXPECT().KVKeys(gomock.Any(), "reconcile", "conditions.>").
				DoAndReturn(func(context.Context, string, ...string) ([]string, error) {
					switch {
					case tc.keysErr != nil:
						return nil, tc.keysErr
					case tc.record == "":
						return nil, jetstream.ErrNoKeysFound
					}

					return []string{"conditions." + key}, nil
				}).AnyTimes()
			store.EXPECT().KVDelete(gomock.Any(), "reconcile", "conditions."+key).
				DoAndReturn(func(context.Context, string, string) error {
					r.deleted = true

					return tc.deleteErr
				}).AnyTimes()
			agents := mocks.NewMockRegistrations(ctrl)
			agents.EXPECT().AgentRegistration(gomock.Any(), key).
				DoAndReturn(func(context.Context, string) (*job.AgentRegistration, bool, error) {
					if _, err := entry(ctrl, tc.registration, tc.registryErr); err != nil {
						return nil, false, err
					}
					var reg job.AgentRegistration
					s.Require().NoError(json.Unmarshal([]byte(tc.registration), &reg))

					return &reg, !tc.unsigned, nil
				}).AnyTimes()
			deps := conditions.Deps{
				Renotify: tc.renotify, Store: store, Agents: agents,
				Registry: "registry", Records: "reconcile",
			}
			if !tc.off {
				notifier := notifymocks.NewMockNotifier(ctrl)
				notifier.EXPECT().Notify(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e notify.ConditionEvent) error {
						if tc.notifyErr == nil {
							r.sent = append(r.sent, e)
						}

						return tc.notifyErr
					}).AnyTimes()
				deps.Notifier = notifier
			}

			request := reconciler.Request{Key: key}
			if tc.tick {
				request.Key = reconciler.Tick
			}
			r.res, r.err = conditions.Reconcile(context.Background(), deps, request)

			tc.validateFunc(r)
		})
	}
}

// entry is a KV entry with value, the error err, or not found when value
// is empty.
func entry(
	ctrl *gomock.Controller,
	value string,
	err error,
) (jetstream.KeyValueEntry, error) {
	if err != nil {
		return nil, err
	}
	if value == "" {
		return nil, jetstream.ErrKeyNotFound
	}
	e := jobmocks.NewMockKeyValueEntry(ctrl)
	e.EXPECT().Value().Return([]byte(value)).AnyTimes()

	return e, nil
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
