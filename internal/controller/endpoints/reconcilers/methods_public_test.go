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
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers/mocks"
	"github.com/osapi-io/osapi/internal/reconciler"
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

	return reconcilers.Deps{Reconcilers: s.recs}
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
				}, nil)
			},
			want: reconcilers.ListResponse{TotalItems: 2, Items: []reconcilers.Reconciler{
				{
					Name:        "hostname",
					Description: "Renames a host.",
					Kind:        "AgentHostname",
					Process:     "controller",
					Mode:        "leader",
					Leader:      "controller-01",
					Keys:        3,
					Ready:       2,
					LastRun:     &runAt,
				},
				{
					Name: "cache", Process: "agent", Mode: "each", Leader: "each", Paused: true,
					NoPause: true, LastError: "boom",
				},
			}},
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
			name: "when the reconciler has results, they are its results",
			setup: func() {
				s.recs.EXPECT().Get(gomock.Any(), "hostname").Return(reconciler.Details{
					Status: reconciler.Status{
						Name:   "hostname",
						Does:   "Renames a host.",
						Mode:   reconciler.ModeLeader,
						Leader: "controller-01",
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
				Name: "hostname", Description: "Renames a host.", Mode: "leader",
				Leader: "controller-01",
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
						Name: "hostname", Mode: reconciler.ModeEach, Queue: 1,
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
				Name: "hostname", Mode: "each", Leader: "each", Queue: 1,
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
