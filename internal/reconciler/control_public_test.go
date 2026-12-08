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
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconciler/mocks"
)

type ControlPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	kv   *mocks.MockKV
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
}

func (s *ControlPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

// mocked is a manager of the reconciler web, in leader mode, on the mock.
func (s *ControlPublicTestSuite) mocked() *reconciler.Manager {
	m, err := reconciler.New(reconciler.Config{
		KV:     s.kv,
		Bucket: reconcileBucket,
		Definitions: []*reconciler.Definition{
			define(&s.Suite, "web", &calls{}, reconciler.Every(time.Hour)),
		},
	})
	s.Require().NoError(err)

	return m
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
	tests := []struct {
		name         string
		setup        func()
		wantErr      error
		validateFunc func(got []reconciler.Status)
	}{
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
					Name: "web", Mode: reconciler.ModeLeader, Leader: "controller-01",
					Paused: true, Queue: 2, Keys: 3,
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
				s.Equal([]reconciler.Status{{Name: "web", Mode: reconciler.ModeLeader}}, got)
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

			got, err := s.mocked().List(context.Background())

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
	tests := []struct {
		name         string
		reconciler   string
		setup        func()
		wantErr      error
		validateFunc func(got reconciler.Details)
	}{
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

			got, err := s.mocked().Get(context.Background(), tc.reconciler)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(got)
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
			name: "when no reconciler has the name, it is ErrNoReconciler",
			validateFunc: func() {
				s.ErrorIs(
					s.mocked().Pause(context.Background(), "nosuch", true),
					reconciler.ErrNoReconciler,
				)
			},
		},
		{
			name: "when the pause cannot be written, it is the error",
			validateFunc: func() {
				s.kv.EXPECT().
					KVPut(gomock.Any(), reconcileBucket, "control.web.pause", gomock.Any()).
					Return(uint64(0), errBoom)

				s.ErrorIs(s.mocked().Pause(context.Background(), "web", true), errBoom)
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
			name: "when no reconciler has the name, it is ErrNoReconciler",
			validateFunc: func() {
				s.ErrorIs(
					s.mocked().Run(context.Background(), "nosuch", ""),
					reconciler.ErrNoReconciler,
				)
			},
		},
		{
			name: "when the run cannot be written, it is the error",
			validateFunc: func() {
				s.kv.EXPECT().KVPut(gomock.Any(), reconcileBucket, "control.web.run", gomock.Any()).
					Return(uint64(0), errBoom)

				s.ErrorIs(s.mocked().Run(context.Background(), "web", ""), errBoom)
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
