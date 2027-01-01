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

package reconcilers_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers/mocks"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var runAt = time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	recs *mocks.MockReconcilers
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.recs = mocks.NewMockReconcilers(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

// deps are the deps of the group, with the mock, or with none.
func (s *MethodsPublicTestSuite) deps(
	none bool,
) reconcilers.Deps {
	if none {
		return reconcilers.Deps{}
	}

	return reconcilers.Deps{
		Reconcilers: s.recs,
		Hostnames: func(context.Context) map[string]string {
			return map[string]string{"d530664edc1c431e": "web-01"}
		},
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name    string
		none    bool
		setup   func()
		want    reconcilers.ListResponse
		wantErr bool
	}{
		{
			name: "when a reconciler is of an extension, its item has its vendor and module@version",
			setup: func() {
				tick := reconciler.Define("acme.tick", "Does nothing.",
					func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					})
				reconciler.Register(tick)
				s.T().Cleanup(func() { reconciler.Unregister("acme.tick") })
				s.recs.EXPECT().List(gomock.Any()).Return([]reconciler.Status{{
					Name: "acme.tick", Process: reconciler.ProcessController,
					Mode: reconciler.ModeLeader,
				}}, nil)
			},
			want: reconcilers.ListResponse{
				TotalItems:   1,
				StatusCounts: map[types.ReconcilerState]int{types.ReconcilerHealthy: 1},
				Items: []reconcilers.Reconciler{{
					Name: "acme.tick", Process: "controller", Mode: "leader",
					Status: types.ReconcilerHealthy,
					RunsOn: "the controller that holds the lease: none",
					Source: "acme github.com/osapi-io/osapi@(devel)",
				}},
			},
		},
		{
			name: "when the manager has reconcilers, each is an item, with each for a reconciler in each",
			setup: func() {
				s.recs.EXPECT().List(gomock.Any()).Return([]reconciler.Status{
					{
						Name: "hostname", Does: "Renames a host.", Kind: "AgentHostname",
						Process: reconciler.ProcessController, Mode: reconciler.ModeLeader,
						Leader: "controller-01", Keys: 3, Ready: 2, LastRun: runAt,
					},
					{
						Name: "cache", Process: reconciler.ProcessAgent, Mode: reconciler.ModeEach,
						Paused: true, NoPause: true, LastErr: "boom",
					},
					{
						Name: "certs", Process: reconciler.ProcessNATS, Mode: reconciler.ModeEach,
						Hosts: []reconciler.Status{
							{
								Host: "nats-01",
							},
							{Host: "nats-02"},
							{Host: "nats-03"},
							{Host: "nats-04"},
						},
					},
				}, nil)
			},
			want: reconcilers.ListResponse{
				TotalItems: 3,
				StatusCounts: map[types.ReconcilerState]int{
					types.ReconcilerHealthy: 2, types.ReconcilerPaused: 1,
				},
				Items: []reconcilers.Reconciler{
					{
						Name:        "hostname",
						Description: "Renames a host.",
						Kind:        "AgentHostname",
						Process:     "controller",
						Mode:        "leader",
						Status:      types.ReconcilerHealthy,
						Leader:      "controller-01",
						RunsOn:      "the controller that holds the lease: controller-01",
						Keys:        3,
						Ready:       2,
						LastRun:     &runAt,
					},
					{
						Name: "cache", Process: "agent", Mode: "each", Leader: "each", Paused: true,
						Status:  types.ReconcilerPaused,
						NoPause: true, LastError: "boom", RunsOn: "each agent: none yet",
					},
					{
						Name: "certs", Process: "nats", Mode: "each", Leader: "each",
						Status: types.ReconcilerHealthy,
						RunsOn: "each NATS server: nats-01, nats-02, nats-03 and 1 more",
					},
				},
			},
		},
		{
			name:    "when the manager fails, it is an error",
			setup:   func() { s.recs.EXPECT().List(gomock.Any()).Return(nil, errors.New("boom")) },
			wantErr: true,
		},
		{
			name:    "when the controller has no manager, it is an error",
			none:    true,
			setup:   func() {},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := reconcilers.List(
				context.Background(),
				s.deps(tc.none),
				reconcilers.ListInput{},
			)

			if tc.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name    string
		none    bool
		setup   func()
		want    reconcilers.Detail
		wantErr error
		wantAny bool
	}{
		{
			name: "when the reconciler is of an extension, it has its vendor and module@version",
			setup: func() {
				tick := reconciler.Define("acme.tick", "Does nothing.",
					func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					})
				reconciler.Register(tick)
				s.T().Cleanup(func() { reconciler.Unregister("acme.tick") })
				s.recs.EXPECT().Get(gomock.Any(), "hostname").Return(reconciler.Details{
					Status: reconciler.Status{
						Name: "acme.tick", Process: reconciler.ProcessController,
						Mode: reconciler.ModeLeader,
					},
				}, nil)
			},
			want: reconcilers.Detail{
				Name: "acme.tick", Process: "controller", Mode: "leader",
				Status:  types.ReconcilerHealthy,
				RunsOn:  "the controller that holds the lease: none",
				Source:  "acme github.com/osapi-io/osapi@(devel)",
				Results: []reconcilers.KeyResult{},
			},
		},
		{
			name: "when a key ends in a machine ID, its name has the hostname",
			setup: func() {
				s.recs.EXPECT().Get(gomock.Any(), "hostname").Return(reconciler.Details{
					Status: reconciler.Status{
						Name: "hostname", Process: reconciler.ProcessController,
						Mode: reconciler.ModeLeader,
					},
					Results: []reconciler.KeyResult{
						{
							Key:     "agents.d530664edc1c431e",
							Outcome: reconciler.OutcomeDone,
							Time:    runAt,
						},
					},
				}, nil)
			},
			want: reconcilers.Detail{
				Name: "hostname", Process: "controller", Mode: "leader",
				Status: types.ReconcilerHealthy,
				RunsOn: "the controller that holds the lease: none",
				Results: []reconcilers.KeyResult{{
					Key: "agents.d530664edc1c431e", KeyName: "agents.web-01",
					Outcome: "done", Time: runAt,
				}},
			},
		},
		{
			name: "when the reconciler has results, they are its results",
			setup: func() {
				s.recs.EXPECT().Get(gomock.Any(), "hostname").Return(reconciler.Details{
					Status: reconciler.Status{
						Name:    "hostname",
						Does:    "Renames a host.",
						Process: reconciler.ProcessController,
						Mode:    reconciler.ModeLeader,
						Leader:  "controller-01",
					},
					Results: []reconciler.KeyResult{
						{
							Key:      "agents.web-01",
							Outcome:  reconciler.OutcomeError,
							Revision: 3,
							Error:    "boom",
							Retries:  2,
							Time:     runAt,
						},
					},
				}, nil)
			},
			want: reconcilers.Detail{
				Name:        "hostname",
				Description: "Renames a host.",
				Process:     "controller",
				Mode:        "leader",
				Status:      types.ReconcilerHealthy,
				Leader:      "controller-01",
				RunsOn:      "the controller that holds the lease: controller-01",
				Results: []reconcilers.KeyResult{
					{
						Key:      "agents.web-01",
						Outcome:  "error",
						Revision: 3,
						Error:    "boom",
						Retries:  2,
						Time:     runAt,
					},
				},
			},
		},
		{
			name: "when the mode is each, it has each host, and each result names its host",
			setup: func() {
				s.recs.EXPECT().Get(gomock.Any(), "hostname").Return(reconciler.Details{
					Status: reconciler.Status{
						Name:    "hostname",
						Process: reconciler.ProcessController,
						Mode:    reconciler.ModeEach,
						Queue:   1,
						LastErr: "controller-02: boom",
						Hosts: []reconciler.Status{
							{Host: "controller-01", Mode: reconciler.ModeEach, Keys: 2, Ready: 2},
							{
								Host: "controller-02", Mode: reconciler.ModeEach, Queue: 1,
								LastRun: runAt, LastErr: "boom",
							},
						},
					},
					Results: []reconciler.KeyResult{
						{
							Key:     "agents.web-01",
							Host:    "controller-02",
							Outcome: reconciler.OutcomeError,
						},
					},
				}, nil)
			},
			want: reconcilers.Detail{
				Name: "hostname", Process: "controller", Mode: "each", Leader: "each", Queue: 1,
				RunsOn:    "each controller: controller-01, controller-02",
				Status:    types.ReconcilerFailing,
				LastError: "controller-02: boom",
				Hosts: []reconcilers.Host{
					{Host: "controller-01", Keys: 2, Ready: 2},
					{Host: "controller-02", Queue: 1, LastRun: &runAt, LastError: "boom"},
				},
				Results: []reconcilers.KeyResult{
					{Key: "agents.web-01", Host: "controller-02", Outcome: "error"},
				},
			},
		},
		{
			name: "when no reconciler has the name, it is ErrNotFound",
			setup: func() {
				s.recs.EXPECT().
					Get(gomock.Any(), "hostname").
					Return(reconciler.Details{}, reconciler.ErrNoReconciler)
			},
			wantErr: reconcilers.ErrNotFound,
		},
		{
			name: "when the manager fails, it is an error",
			setup: func() {
				s.recs.EXPECT().
					Get(gomock.Any(), "hostname").
					Return(reconciler.Details{}, errors.New("boom"))
			},
			wantAny: true,
		},
		{
			name:    "when the controller has no manager, it is an error",
			none:    true,
			setup:   func() {},
			wantAny: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := reconcilers.Get(
				context.Background(),
				s.deps(tc.none),
				reconcilers.NameInput{Name: "hostname"},
			)

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantAny:
				s.Error(err)
			default:
				s.Require().NoError(err)
				s.Equal(tc.want, got)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestTimeline() {
	at := func(sec int) time.Time { return runAt.Add(time.Duration(sec) * time.Second) }
	timeline := []reconciler.KeyResult{
		{Key: "agents.web-01", Outcome: reconciler.OutcomeDone, Time: at(4)},
		{Key: "agents.web-02", Outcome: reconciler.OutcomeError, Error: "boom", Time: at(3)},
		{
			Key:     "agents.web-01",
			Outcome: reconciler.OutcomeError,
			Error:   "boom",
			Retries: 1,
			Time:    at(3),
		},
		{Key: "agents.web-01", Outcome: reconciler.OutcomeDone, Revision: 2, Time: at(1)},
	}
	cursor := func(sec int) string { return strconv.FormatInt(at(sec).UnixNano(), 10) }
	tests := []struct {
		name    string
		none    bool
		in      reconcilers.TimelineInput
		err     error
		want    reconcilers.TimelineResponse
		wantErr error
		wantAny bool
	}{
		{
			name: "when it has no limit, the page is each result, newest first, and no next",
			want: reconcilers.TimelineResponse{Items: []reconcilers.KeyResult{
				{Key: "agents.web-01", Outcome: "done", Time: at(4)},
				{Key: "agents.web-02", Outcome: "error", Error: "boom", Time: at(3)},
				{Key: "agents.web-01", Outcome: "error", Error: "boom", Retries: 1, Time: at(3)},
				{Key: "agents.web-01", Outcome: "done", Revision: 2, Time: at(1)},
			}},
		},
		{
			name: "when the limit ends the page between two results with one time, the page holds both",
			in:   reconcilers.TimelineInput{Limit: 2},
			want: reconcilers.TimelineResponse{Items: []reconcilers.KeyResult{
				{Key: "agents.web-01", Outcome: "done", Time: at(4)},
				{Key: "agents.web-02", Outcome: "error", Error: "boom", Time: at(3)},
				{Key: "agents.web-01", Outcome: "error", Error: "boom", Retries: 1, Time: at(3)},
			}, Next: cursor(3)},
		},
		{
			name: "when it has an after, the page is the results older than it",
			in:   reconcilers.TimelineInput{After: cursor(3)},
			want: reconcilers.TimelineResponse{Items: []reconcilers.KeyResult{
				{Key: "agents.web-01", Outcome: "done", Revision: 2, Time: at(1)},
			}},
		},
		{
			name: "when it has a key and an outcome, the page is only the results of both",
			in: reconcilers.TimelineInput{
				Key:     "agents.web-01",
				Outcome: types.ReconcilerDone,
				Limit:   1,
			},
			want: reconcilers.TimelineResponse{Items: []reconcilers.KeyResult{
				{Key: "agents.web-01", Outcome: "done", Time: at(4)},
			}, Next: cursor(4)},
		},
		{
			name: "when no result matches, the page is empty",
			in:   reconcilers.TimelineInput{Outcome: types.ReconcilerEnded},
			want: reconcilers.TimelineResponse{Items: []reconcilers.KeyResult{}},
		},
		{
			name:    "when no reconciler has the name, it is ErrNotFound",
			err:     reconciler.ErrNoReconciler,
			wantErr: reconcilers.ErrNotFound,
		},
		{name: "when the manager fails, it is an error", err: errors.New("boom"), wantAny: true},
		{name: "when the controller has no manager, it is an error", none: true, wantAny: true},
		{
			name:    "when the after is past the largest time, it is an error",
			in:      reconcilers.TimelineInput{After: "9999999999999999999"},
			wantAny: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if !tc.none {
				s.recs.EXPECT().Timeline(gomock.Any(), "hostname").Return(timeline, tc.err)
			}
			tc.in.Name = "hostname"

			got, err := reconcilers.Timeline(context.Background(), s.deps(tc.none), tc.in)

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantAny:
				s.Error(err)
			default:
				s.Require().NoError(err)
				s.Equal(tc.want, got)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestPause() {
	tests := []struct {
		name    string
		none    bool
		err     error
		wantErr bool
		// wantIs is the error of the group that the answer maps.
		wantIs error
	}{
		{name: "when the manager pauses it, it is nil"},
		{name: "when the manager fails, it is an error", err: errors.New("boom"), wantErr: true},
		{
			name: "when no reconciler has the name, it is ErrNotFound",
			err:  reconciler.ErrNoReconciler, wantErr: true, wantIs: reconcilers.ErrNotFound,
		},
		{
			name: "when an agent or NATS runs it, it is ErrNoControl",
			err:  reconciler.ErrOtherProcess, wantErr: true, wantIs: reconcilers.ErrNoControl,
		},
		{
			name: "when it does not pause, it is ErrNoControl",
			err:  reconciler.ErrNoPause, wantErr: true, wantIs: reconcilers.ErrNoControl,
		},
		{name: "when the controller has no manager, it is an error", none: true, wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if !tc.none {
				s.recs.EXPECT().Pause(gomock.Any(), "hostname", true).Return(tc.err)
			}

			_, err := reconcilers.Pause(
				context.Background(),
				s.deps(tc.none),
				reconcilers.NameInput{Name: "hostname"},
			)

			s.Equal(tc.wantErr, err != nil)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestResume() {
	tests := []struct {
		name    string
		none    bool
		err     error
		wantErr bool
		// wantIs is the error of the group that the answer maps.
		wantIs error
	}{
		{name: "when the manager resumes it, it is nil"},
		{name: "when the manager fails, it is an error", err: errors.New("boom"), wantErr: true},
		{
			name: "when no reconciler has the name, it is ErrNotFound",
			err:  reconciler.ErrNoReconciler, wantErr: true, wantIs: reconcilers.ErrNotFound,
		},
		{
			name: "when an agent or NATS runs it, it is ErrNoControl",
			err:  reconciler.ErrOtherProcess, wantErr: true, wantIs: reconcilers.ErrNoControl,
		},
		{name: "when the controller has no manager, it is an error", none: true, wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if !tc.none {
				s.recs.EXPECT().Pause(gomock.Any(), "hostname", false).Return(tc.err)
			}

			_, err := reconcilers.Resume(
				context.Background(),
				s.deps(tc.none),
				reconcilers.NameInput{Name: "hostname"},
			)

			s.Equal(tc.wantErr, err != nil)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestRun() {
	tests := []struct {
		name    string
		none    bool
		err     error
		wantErr bool
		// wantIs is the error of the group that the answer maps.
		wantIs error
	}{
		{name: "when the manager puts the key in the queue, it is nil"},
		{name: "when the manager fails, it is an error", err: errors.New("boom"), wantErr: true},
		{
			name: "when no reconciler has the name, it is ErrNotFound",
			err:  reconciler.ErrNoReconciler, wantErr: true, wantIs: reconcilers.ErrNotFound,
		},
		{
			name: "when an agent or NATS runs it, it is ErrNoControl",
			err:  reconciler.ErrOtherProcess, wantErr: true, wantIs: reconcilers.ErrNoControl,
		},
		{name: "when the controller has no manager, it is an error", none: true, wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if !tc.none {
				s.recs.EXPECT().Run(gomock.Any(), "hostname", "agents.web-01").Return(tc.err)
			}

			_, err := reconcilers.Run(context.Background(), s.deps(tc.none), reconcilers.RunInput{
				Name: "hostname", Body: reconcilers.RunRequest{Key: "agents.web-01"},
			})

			s.Equal(tc.wantErr, err != nil)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)
			}
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
