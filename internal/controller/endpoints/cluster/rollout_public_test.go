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

package cluster_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// The machine IDs of the hosts of the plan of planned.
const (
	canaryID = "0cc175b9c0f1b6a831c399e269772661"
	restID   = "92eb5ffee6ae2fec3ad71c777531578f"
)

// planned is a spec at revision 7 with a canary and a batch after it, each
// with an approval gate.
func planned() clusterspec.Spec {
	agent := []clusterspec.HostRole{clusterspec.RoleAgent}
	gate := []clusterspec.Gate{{Kind: clusterspec.GateApproval}}

	return clusterspec.Spec{
		URL: "https://ops.example.com", Version: "v0.3.0",
		Hosts: []clusterspec.Host{
			{Address: "192.0.2.21", MachineID: canaryID, Roles: agent},
			{Address: "192.0.2.22", MachineID: restID, Roles: agent},
		},
		Rollout: &clusterspec.Rollout{Batches: []clusterspec.Batch{
			{Gates: gate, Hosts: []string{canaryID}},
			{Gates: gate, Hosts: []string{restID}},
		}},
	}
}

// pending is the record of planned whose gate of batch waits for an admin.
func pending(
	batch int,
) clusterspec.Progress {
	p := clusterspec.NewProgress(7, *planned().Rollout)
	p.Batches[batch].Gates[0].State = clusterspec.GatePending

	return p
}

type RolloutPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	store    *mocks.MockStore
	agents   *mocks.MockAgents
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	ctx      context.Context
	// stored is the record that the store keeps.
	stored clusterspec.Progress
}

func TestRolloutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RolloutPublicTestSuite))
}

func (s *RolloutPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.ctx, _ = otel.Tracer("test").Start(
		authtoken.WithSubject(context.Background(), "alice"), "request")
	cluster.SetNow(time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC))
}

func (s *RolloutPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	cluster.ResetNow()
}

// keep makes the store hold p, and apply each change to it.
func (s *RolloutPublicTestSuite) keep(
	p clusterspec.Progress,
) {
	s.stored = p
	s.store.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context,
			change func(*clusterspec.Progress) (bool, error),
		) (clusterspec.Progress, error) {
			p := s.stored
			p.Batches = append([]clusterspec.BatchProgress(nil), s.stored.Batches...)
			for i := range p.Batches {
				p.Batches[i].Gates = append([]clusterspec.GateProgress(nil), p.Batches[i].Gates...)
			}
			changed, err := change(&p)
			if err == nil && changed {
				s.stored = p
			}

			return p, err
		})
}

// span is the attributes of the span name, which is under the span of the
// request.
func (s *RolloutPublicTestSuite) span(
	name string,
) []attribute.KeyValue {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			s.Equal(trace.SpanContextFromContext(s.ctx).SpanID(), sp.Parent().SpanID())

			return sp.Attributes()
		}
	}
	s.FailNow("no span " + name)

	return nil
}

func (s *RolloutPublicTestSuite) TestRollout() {
	tests := []struct {
		name         string
		none         bool
		migrations   func() []*migration.Migration
		setup        func()
		validateFunc func(clusterspec.Status, error)
	}{
		{
			name: "when the spec has a plan, it is its status with the hostname of each agent",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(planned(), uint64(7), nil)
				s.store.EXPECT().Progress(gomock.Any()).Return(pending(0), uint64(2), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).
					Return([]job.AgentInfo{{MachineID: canaryID, Hostname: "web-01"}}, nil)
			},
			validateFunc: func(st clusterspec.Status, err error) {
				s.Require().NoError(err)
				s.Equal(clusterspec.RolloutWaiting, st.State)
				s.Equal("7-1", st.Gate)
				s.Equal("web-01", st.Batches[0].Hosts[0].Hostname)
				s.Empty(st.Batches[1].Hosts[0].Hostname)
			},
		},
		{
			name: "when a host waits for the jobs of its agent, it has their count from the registry",
			setup: func() {
				p := pending(0)
				p.Batches[0].Started = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
				p.Runs = map[string]clusterspec.HostRun{
					canaryID: {Step: clusterspec.StepQuiet, From: "0.2.0", To: "0.3.0"},
				}
				s.store.EXPECT().Get(gomock.Any()).Return(planned(), uint64(7), nil)
				s.store.EXPECT().Progress(gomock.Any()).Return(p, uint64(2), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{MachineID: canaryID, Hostname: "web-01", RunningJobs: new(3)},
				}, nil)
			},
			validateFunc: func(st clusterspec.Status, err error) {
				s.Require().NoError(err)
				h := st.Batches[0].Hosts[0]
				s.Equal(clusterspec.StepQuiet, h.Step)
				s.Equal(new(3), h.Jobs)
			},
		},
		{
			name: "when a host upgrades, it has the state of each migration of the build " +
				"in the ledger of its agent",
			migrations: func() []*migration.Migration {
				return []*migration.Migration{
					migration.Define(1, "move-a", "v0.3.0", "Move a", nil, nil),
				}
			},
			setup: func() {
				p := pending(0)
				p.Batches[0].Started = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
				p.Runs = map[string]clusterspec.HostRun{canaryID: {Step: clusterspec.StepSent}}
				s.store.EXPECT().Get(gomock.Any()).Return(planned(), uint64(7), nil)
				s.store.EXPECT().Progress(gomock.Any()).Return(p, uint64(2), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					MachineID: canaryID, Migrations: []migration.Row{{
						Name: "move-a", Number: 1, Result: migration.ResultOK,
					}},
				}}, nil)
			},
			validateFunc: func(st clusterspec.Status, err error) {
				s.Require().NoError(err)
				s.Equal([]clusterspec.HostMigration{{Number: 1, Name: "move-a", State: "ran"}},
					st.Batches[0].Hosts[0].Migrations)
			},
		},
		{
			name: "when the spec has no plan, the state is none, and it reads no agent",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.store.EXPECT().
					Progress(gomock.Any()).
					Return(clusterspec.Progress{}, uint64(0), nil)
			},
			validateFunc: func(st clusterspec.Status, err error) {
				s.Require().NoError(err)
				s.Equal(clusterspec.RolloutNone, st.State)
			},
		},
		{
			name: "when the spec does not read, it is the error",
			setup: func() {
				s.store.EXPECT().
					Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), errors.New("down"))
			},
			validateFunc: func(_ clusterspec.Status, err error) { s.EqualError(err, "down") },
		},
		{
			name: "when the record does not read, it is the error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(planned(), uint64(7), nil)
				s.store.EXPECT().Progress(gomock.Any()).
					Return(clusterspec.Progress{}, uint64(0), errors.New("down"))
			},
			validateFunc: func(_ clusterspec.Status, err error) { s.EqualError(err, "down") },
		},
		{
			name: "when the registry does not read, it is the error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(planned(), uint64(7), nil)
				s.store.EXPECT().Progress(gomock.Any()).Return(pending(0), uint64(2), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(_ clusterspec.Status, err error) { s.EqualError(err, "no NATS") },
		},
		{
			name: "when the controller keeps no spec, it is ErrOff",
			none: true,
			validateFunc: func(_ clusterspec.Status, err error) {
				s.ErrorIs(err, cluster.ErrOff)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := cluster.Deps{Store: s.store, Agents: s.agents, Migrations: tc.migrations}
			if tc.none {
				d = cluster.Deps{}
			} else {
				tc.setup()
			}

			tc.validateFunc(cluster.Rollout(s.ctx, d, cluster.RolloutInput{}))
		})
	}
}

func (s *RolloutPublicTestSuite) TestDecide() {
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	approve := func(id string) func(cluster.Deps) error {
		return func(d cluster.Deps) error {
			_, err := cluster.Approve(s.ctx, d, cluster.GateInput{ID: id})

			return err
		}
	}
	tests := []struct {
		name string
		none bool
		// broken is a store whose write fails.
		broken       bool
		record       clusterspec.Progress
		decide       func(cluster.Deps) error
		validateFunc func(error)
	}{
		{
			name:   "when an admin approves a pending gate, it is approved with the subject and the time",
			record: pending(1),
			decide: approve("7-2"),
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal(clusterspec.GateProgress{
					Gate:  clusterspec.Gate{Kind: clusterspec.GateApproval},
					State: clusterspec.GateApproved,
					By:    "alice",
					At:    at,
				}, s.stored.Batches[1].Gates[0])
				s.Equal([]attribute.KeyValue{
					attribute.String("osapi.cluster.gate", "7-2"),
					attribute.String("osapi.cluster.gate.state", "approved"),
				}, s.span("cluster.rollout.decide"))
			},
		},
		{
			name:   "when an admin denies a pending gate, it is denied with the reason",
			record: pending(0),
			decide: func(d cluster.Deps) error {
				_, err := cluster.Deny(s.ctx, d, cluster.DenyGateInput{
					ID: "7-1", Body: cluster.DenyGateRequest{Reason: "the canary logs errors"},
				})

				return err
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				g := s.stored.Batches[0].Gates[0]
				s.Equal(clusterspec.GateDenied, g.State)
				s.Equal("the canary logs errors", g.Reason)
				s.True(s.stored.Stopped())
			},
		},
		{
			name:   "when the gate of the ID is not pending, it is ErrNoGate",
			record: pending(0),
			decide: approve("7-2"),
			validateFunc: func(err error) {
				s.ErrorIs(err, cluster.ErrNoGate)
				s.ErrorContains(err, "7-2: osapi client cluster rollout get shows the pending gate")
			},
		},
		{
			name:         "when the ID is of another revision, it is ErrNoGate",
			record:       pending(0),
			decide:       approve("6-1"),
			validateFunc: func(err error) { s.ErrorIs(err, cluster.ErrNoGate) },
		},
		{
			name:         "when the ID names no batch, it is ErrNoGate",
			record:       pending(0),
			decide:       approve("7-9"),
			validateFunc: func(err error) { s.ErrorIs(err, cluster.ErrNoGate) },
		},
		{
			name:         "when the ID is not the ID of a gate, it is ErrNoGate",
			record:       pending(0),
			decide:       approve("soon"),
			validateFunc: func(err error) { s.ErrorIs(err, cluster.ErrNoGate) },
		},
		{
			name:         "when the controller keeps no spec, it is ErrOff",
			none:         true,
			decide:       approve("7-1"),
			validateFunc: func(err error) { s.ErrorIs(err, cluster.ErrOff) },
		},
		{
			name:         "when the record does not write, it is the error",
			broken:       true,
			decide:       approve("7-1"),
			validateFunc: func(err error) { s.EqualError(err, "full") },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := cluster.Deps{Store: s.store}
			switch {
			case tc.none:
				d = cluster.Deps{}
			case tc.broken:
				s.store.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
					Return(clusterspec.Progress{}, errors.New("full"))
			default:
				s.keep(tc.record)
			}

			tc.validateFunc(tc.decide(d))
		})
	}
}

func (s *RolloutPublicTestSuite) TestResume() {
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	// stopped is the record of planned whose canary failed, whose second host
	// is held and whose second gate was denied.
	stopped := func() clusterspec.Progress {
		p := pending(1)
		p.Batches[0].Started = at
		p.Batches[1].Gates[0] = clusterspec.GateProgress{
			Gate: clusterspec.Gate{
				Kind: clusterspec.GateApproval,
			},
			State:  clusterspec.GateDenied,
			By:     "bob",
			Reason: "no",
		}
		p.Hosts = map[string]clusterspec.HostEnd{
			canaryID: {State: clusterspec.HostFailed, Error: "boom"},
			restID:   {State: clusterspec.HostHeld},
		}

		return p
	}
	tests := []struct {
		name         string
		none         bool
		record       clusterspec.Progress
		revision     int
		validateFunc func(error)
	}{
		{
			name:     "when the rollout stopped, its failed and held hosts and its denied gate go back",
			record:   stopped(),
			revision: 7,
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Empty(s.stored.Hosts)
				s.Equal(clusterspec.GateProgress{
					Gate: clusterspec.Gate{
						Kind: clusterspec.GateApproval,
					},
					State: clusterspec.GatePending,
					At:    at,
				}, s.stored.Batches[1].Gates[0])
				s.Equal(at, s.stored.Batches[0].Started)
				s.False(s.stored.Stopped())
				s.Equal([]attribute.KeyValue{
					attribute.Int("osapi.cluster.revision", 7),
					attribute.Int("osapi.cluster.hosts", 2),
				}, s.span("cluster.rollout.resume"))
			},
		},
		{
			name: "when a done host is in the record, it stays done",
			record: func() clusterspec.Progress {
				p := stopped()
				p.Hosts[canaryID] = clusterspec.HostEnd{State: clusterspec.HostDone}

				return p
			}(),
			revision: 7,
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal(map[string]clusterspec.HostEnd{
					canaryID: {State: clusterspec.HostDone},
				}, s.stored.Hosts)
			},
		},
		{
			name:     "when the revision is not the one of the rollout, it is ErrStale",
			record:   stopped(),
			revision: 6,
			validateFunc: func(err error) {
				s.ErrorIs(err, cluster.ErrStale)
			},
		},
		{
			name:     "when the rollout has nothing to resume, it is ErrNothing",
			record:   pending(0),
			revision: 7,
			validateFunc: func(err error) {
				s.ErrorIs(err, cluster.ErrNothing)
			},
		},
		{
			name:         "when the controller keeps no spec, it is ErrOff",
			none:         true,
			revision:     7,
			validateFunc: func(err error) { s.ErrorIs(err, cluster.ErrOff) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := cluster.Deps{Store: s.store}
			if tc.none {
				d = cluster.Deps{}
			} else {
				s.keep(tc.record)
			}

			_, err := cluster.Resume(s.ctx, d, cluster.ResumeInput{Revision: tc.revision})
			tc.validateFunc(err)
		})
	}
}
