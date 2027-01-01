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
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster/mocks"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// The machine IDs of the hosts of the plan of the tests: a canary, two hosts
// of the second batch, and a host that the plan does not have.
const (
	canaryID  = "0cc175b9c0f1b6a831c399e269772661"
	secondID  = "92eb5ffee6ae2fec3ad71c777531578f"
	thirdID   = "4a8a08f09d37b73795649038408b5f33"
	laterID   = "8277e0910d750195b448797616e091ad"
	planned   = uint64(3)
	approvalK = clusterspec.GateApproval
)

// staged is a spec with a host of the controller, the three hosts of its
// plan and a host that joined later: a canary with an approval gate, then
// two hosts with an approval gate, and no failure allowed.
func staged() clusterspec.Spec {
	agent := []clusterspec.HostRole{clusterspec.RoleAgent}
	sp := spec
	sp.Hosts = []clusterspec.Host{
		spec.Hosts[0],
		{Address: "192.0.2.21", MachineID: canaryID, Roles: agent},
		{Address: "192.0.2.22", MachineID: secondID, Roles: agent},
		{Address: "192.0.2.23", MachineID: thirdID, Roles: agent},
		{Address: "192.0.2.24", MachineID: laterID, Roles: agent},
	}
	gate := []clusterspec.Gate{{Kind: approvalK}}
	sp.Rollout = &clusterspec.Rollout{Batches: []clusterspec.Batch{
		{Gates: gate, Hosts: []string{canaryID}},
		{Gates: gate, Hosts: []string{secondID, thirdID}},
	}}

	return sp
}

// record is the record of the rollout of staged at its revision, with change
// made to it.
func record(
	change func(p *clusterspec.Progress),
) clusterspec.Progress {
	p := clusterspec.NewProgress(planned, *staged().Rollout)
	p.Hosts = map[string]clusterspec.HostEnd{}
	change(&p)

	return p
}

type RolloutPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	spec    *mocks.MockSpec
	agents  *mocks.MockAgents
	install *mocks.MockInstaller
	rollout *mocks.MockRollout
	audit   *auditmocks.MockWriter
	// stored is the record that the store keeps, and writes counts its writes.
	stored clusterspec.Progress
	writes int
	// actions are the audit entries, as their actions.
	actions []string
	clock   time.Time
	// recorder has the spans, under the span of the reconcile in ctx.
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	ctx      context.Context
	// reader has the metrics of metrics.
	reader  *sdkmetric.ManualReader
	metrics *cluster.Metrics
}

func TestRolloutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RolloutPublicTestSuite))
}

func (s *RolloutPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.spec = mocks.NewMockSpec(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.install = mocks.NewMockInstaller(s.ctrl)
	s.rollout = mocks.NewMockRollout(s.ctrl)
	s.audit = auditmocks.NewMockWriter(s.ctrl)
	s.stored, s.writes, s.actions = clusterspec.Progress{}, 0, nil
	s.clock = time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	cluster.SetNow(func() time.Time { return s.clock })
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.ctx, _ = otel.Tracer("test").Start(context.Background(), "reconcile")
	s.reader = sdkmetric.NewManualReader()
	var err error
	s.metrics, err = cluster.NewMetrics(
		sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.reader)).Meter("test"))
	s.Require().NoError(err)
	s.spec.EXPECT().Get(gomock.Any()).Return(staged(), planned, nil).AnyTimes()
	s.audit.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.actions = append(s.actions, e.Action+" "+e.Target)
			s.Equal(audit.ActorReconciler, e.Actor)
			s.Equal("reconciler:cluster", e.User)

			return nil
		}).AnyTimes()
}

func (s *RolloutPublicTestSuite) TearDownSubTest() {
	cluster.ResetNow()
	cluster.ResetGates()
	cluster.ResetRestartWait()
	otel.SetTracerProvider(s.previous)
}

// span is the span name that ended.
func (s *RolloutPublicTestSuite) span(
	name string,
) sdktrace.ReadOnlySpan {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			return sp
		}
	}
	s.FailNow("no span " + name)

	return nil
}

// keep makes the store hold p, and apply each change to it, as a read and a
// write at its revision.
func (s *RolloutPublicTestSuite) keep(
	p clusterspec.Progress,
) {
	s.stored = p
	s.rollout.EXPECT().Progress(gomock.Any()).
		DoAndReturn(func(context.Context) (clusterspec.Progress, uint64, error) {
			return s.clone(s.stored), 1, nil
		}).AnyTimes()
	s.rollout.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context,
			change func(*clusterspec.Progress) (bool, error),
		) (clusterspec.Progress, error) {
			p := s.clone(s.stored)
			changed, err := change(&p)
			if err == nil && changed {
				s.stored, s.writes = s.clone(p), s.writes+1
			}

			return p, err
		}).AnyTimes()
}

// broken makes the store give p, and refuse each write.
func (s *RolloutPublicTestSuite) broken(
	p clusterspec.Progress,
) {
	s.rollout.EXPECT().Progress(gomock.Any()).Return(p, uint64(1), nil).AnyTimes()
	s.rollout.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
		Return(clusterspec.Progress{}, errors.New("the bucket is full")).AnyTimes()
}

// clone is a copy of p that shares nothing with it.
func (s *RolloutPublicTestSuite) clone(
	p clusterspec.Progress,
) clusterspec.Progress {
	b, err := json.Marshal(p)
	s.Require().NoError(err)
	var out clusterspec.Progress
	s.Require().NoError(json.Unmarshal(b, &out))

	return out
}

// online makes the registry give the admitted agent of id, and install update
// on it answer err.
func (s *RolloutPublicTestSuite) online(
	id string,
	err error,
) {
	// The agent has the binary of the spec: the update is no upgrade.
	s.agents.EXPECT().GetAgent(gomock.Any(), id).
		Return(&job.AgentInfo{Verified: true, Architecture: "x86_64", BinarySHA256: "a1"}, nil)
	s.install.EXPECT().Update(gomock.Any(), gomock.Any(), id, gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ reconciler.Request, _ string, in install.UpdateInput,
		) (reconciler.Fixed, error) {
			s.Equal("osapi-0.3.0-linux-amd64", in.Object)

			return reconciler.Fixed{}, err
		})
}

func (s *RolloutPublicTestSuite) TestReconcile() {
	started := func(p *clusterspec.Progress, batch int, at time.Time) {
		p.Batches[batch].Started = at
		for j := range p.Batches[batch].Gates {
			p.Batches[batch].Gates[j].State = clusterspec.GateApproved
		}
	}
	ended := func(p *clusterspec.Progress, id string, state clusterspec.HostState) {
		p.Hosts[id] = clusterspec.HostEnd{State: state, Error: "boom"}
	}
	hour := time.Hour
	tests := []struct {
		name  string
		key   string
		setup func()
		// audit is the writer of the entries, the recorder of the suite when nil.
		audit func() audit.Writer
		// noMetrics is a controller with no metrics.
		noMetrics    bool
		validateFunc func(reconciler.Result, error)
	}{
		{
			name:  "when the controller keeps no audit log, the rollout writes no entry",
			key:   canaryID,
			setup: func() { s.keep(record(func(*clusterspec.Progress) {})) },
			audit: func() audit.Writer { return nil },
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal("waits for the approval of gate 3-1", res.Note)
				s.Empty(s.actions)
			},
		},
		{
			name:  "when the entry of a pending gate does not write, it is the error",
			key:   canaryID,
			setup: func() { s.keep(record(func(*clusterspec.Progress) {})) },
			audit: func() audit.Writer {
				w := auditmocks.NewMockWriter(s.ctrl)
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(errors.New("no stream"))

				return w
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no stream")
			},
		},
		{
			name: "when the record is of an earlier revision, it writes a new one, and the canary " +
				"waits for the approval of the gate of the plan",
			key: canaryID,
			setup: func() {
				s.keep(clusterspec.Progress{Revision: 2})
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: hour,
					Note:         "waits for the approval of gate 3-1",
					Revision:     planned,
				}, res)
				s.Equal(planned, s.stored.Revision)
				s.Equal(clusterspec.GatePending, s.stored.Batches[0].Gates[0].State)
				s.Equal(s.clock, s.stored.Batches[0].Gates[0].At)
				s.True(s.stored.Batches[0].Started.IsZero())
				s.Equal([]string{"cluster.rollout.start 3", "cluster.rollout.gate 3-1"}, s.actions)
				s.Equal([]attribute.KeyValue{
					attribute.Int("osapi.cluster.revision", 3),
					attribute.String("osapi.agent.machine_id", canaryID),
					attribute.Int("osapi.cluster.batch", 1),
					attribute.String("osapi.cluster.rollout.state", "waiting"),
				}, s.span("cluster.rollout.step").Attributes())
				s.Equal([]attribute.KeyValue{
					attribute.Int("osapi.cluster.batch", 1),
					attribute.Bool("osapi.cluster.started", false),
					attribute.Int("osapi.cluster.hosts", 1),
				}, s.span("cluster.rollout.batch").Attributes())
				s.Equal([]attribute.KeyValue{
					attribute.String("osapi.cluster.gate", "3-1"),
					attribute.String("osapi.cluster.gate.kind", "approval"),
					attribute.String("osapi.cluster.gate.state", "pending"),
				}, s.span("cluster.rollout.gate").Attributes())
			},
		},
		{
			name: "when the gate of its batch is approved, the batch starts and the host is done",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					p.Batches[0].Gates[0].State = clusterspec.GateApproved
				}))
				s.online(canaryID, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: planned}, res)
				s.Equal(s.clock, s.stored.Batches[0].Started)
				s.Equal(clusterspec.HostDone, s.stored.Hosts[canaryID].State)
				s.Equal([]string{"cluster.rollout.batch 3-1"}, s.actions)
				s.Equal(
					attribute.String("osapi.cluster.rollout.state", "done"),
					s.span("cluster.rollout.step").Attributes()[3],
				)
				s.Equal(
					attribute.Bool("osapi.cluster.started", true),
					s.span("cluster.rollout.batch").Attributes()[1],
				)
				s.Equal(
					attribute.String("osapi.cluster.gate.state", "approved"),
					s.span("cluster.rollout.gate").Attributes()[2],
				)
			},
		},
		{
			name: "when the batch before it has a host with no end, the host waits for that batch",
			key:  secondID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) { started(p, 0, s.clock) }))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: hour, Note: "waits for batch 1", Revision: planned,
				}, res)
				s.Zero(s.writes)
				s.Empty(s.actions)
			},
		},
		{
			name: "when the update fails, the host is failed, the key ends, and the rollout stops " +
				"past its budget",
			key: canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) { started(p, 0, s.clock) }))
				s.online(canaryID, errors.New("the job timed out"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorContains(err, "the job timed out")
				end := s.stored.Hosts[canaryID]
				s.Equal(clusterspec.HostFailed, end.State)
				s.Equal("the job timed out", end.Error)
				s.True(s.stored.Stopped())
				s.Equal([]string{"cluster.rollout.stop 3"}, s.actions)
				step := s.span("cluster.rollout.step")
				s.Equal(
					attribute.String("osapi.cluster.rollout.state", "failed"),
					step.Attributes()[3],
				)
				s.Equal(codes.Error, step.Status().Code)
			},
		},
		{
			name: "when a failed host runs again, it ends with its error and runs no job",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostFailed)
				}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorContains(err, "boom")
				s.Equal("failed", res.Note)
				s.Zero(s.writes)
			},
		},
		{
			name: "when the rollout stopped, a host of the next batch waits and starts nothing",
			key:  secondID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostFailed)
				}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(cluster.NoteStopped, res.Note)
				s.Equal(
					clusterspec.GateProgress{Gate: clusterspec.Gate{Kind: approvalK}},
					s.stored.Batches[1].Gates[0],
				)
			},
		},
		{
			name: "when the rollout stopped after the read, a host of the next batch waits for " +
				"nothing",
			key: secondID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).Return(
					record(
						func(p *clusterspec.Progress) { started(p, 0, s.clock) },
					), uint64(1), nil)
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostFailed)
				}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(cluster.NoteStopped, res.Note)
				s.Zero(s.writes)
				s.Empty(s.actions)
			},
		},
		{
			name: "when an admin denied the gate of the plan, the rollout stopped",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					p.Batches[0].Gates[0].State = clusterspec.GateDenied
				}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(cluster.NoteStopped, res.Note)
				s.Zero(s.writes)
			},
		},
		{
			name: "when a failure is within the budget, the next batch waits for its gate",
			key:  secondID,
			setup: func() {
				p := record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostFailed)
				})
				p.MaxFailures = 1
				s.keep(p)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal("waits for the approval of gate 3-2", res.Note)
				s.Equal(clusterspec.GatePending, s.stored.Batches[1].Gates[0].State)
				s.Equal([]string{"cluster.rollout.gate 3-2"}, s.actions)
			},
		},
		{
			name: "when its agent is not in the registry in the minute after the start, it waits for it",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock.Add(-10*time.Second))
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: 50 * time.Second, Note: cluster.NoteAgent, Revision: planned,
				}, res)
				s.Zero(s.writes)
			},
		},
		{
			name:      "when the controller records no metrics, a held host still ends its batch",
			key:       canaryID,
			noMetrics: true,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock.Add(-2*time.Minute))
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).
					Return(&job.AgentInfo{Verified: false}, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.True(s.stored.Ended(0))
				s.Empty(upgrades(s.Require(), s.reader))
			},
		},
		{
			name: "when its agent is still offline a minute after the start, the host is held, " +
				"not failed",
			key: canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock.Add(-2*time.Minute))
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).
					Return(&job.AgentInfo{Verified: false}, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorContains(err, "osapi client cluster rollout resume")
				s.Equal("held", res.Note)
				s.Equal(clusterspec.HostHeld, s.stored.Hosts[canaryID].State)
				s.Zero(s.stored.Failures())
				s.False(s.stored.Stopped())
				s.Equal([]string{"cluster.rollout.hold " + canaryID}, s.actions)
				s.Equal(
					map[string]int64{"held unknown 0.3.0 agent": 1},
					upgrades(s.Require(), s.reader),
				)
				s.Contains(s.span("cluster.rollout.step").Attributes(),
					attribute.String("osapi.cluster.reason", "agent"))
			},
		},
		{
			name: "when the registry does not read, the host has the error and no end",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) { started(p, 0, s.clock) }))
				s.agents.EXPECT().
					GetAgent(gomock.Any(), canaryID).
					Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.NotErrorIs(err, reconciler.ErrEnded)
				s.Empty(s.stored.Hosts)
			},
		},
		{
			name: "when a host of the plan upgrades, the record has its step and the rows " +
				"of its ledger, and its end has its versions, its start and the rows",
			key: canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
				}))
				old := &job.AgentInfo{
					Verified:     true,
					Architecture: "x86_64",
					AgentVersion: "0.2.0",
					StartedAt: s.clock.Add(
						-time.Hour,
					),
					Migrations: []migration.Row{{Name: "move-a"}},
				}
				reads := 0
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).
					DoAndReturn(func(context.Context, string) (*job.AgentInfo, error) {
						reads++
						if reads == 1 {
							return old, nil
						}

						return &job.AgentInfo{
							Verified:     true,
							AgentVersion: "0.3.0",
							StartedAt:    s.clock,
						}, nil
					}).AnyTimes()
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), canaryID, gomock.Any()).
					DoAndReturn(func(
						context.Context, reconciler.Request, string, install.UpdateInput,
					) (reconciler.Fixed, error) {
						s.Equal(clusterspec.HostRun{
							Step:    clusterspec.StepSent,
							From:    "0.2.0",
							To:      "0.3.0",
							Started: s.clock,
							Ledger:  1,
						}, s.stored.Runs[canaryID])

						return reconciler.Fixed{Results: []map[string]any{
							{
								"hostname":  "web-01",
								"status":    "ok",
								"restarted": []any{"osapi-agent"},
							},
						}}, nil
					})
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Empty(s.stored.Runs)
				end := s.stored.Hosts[canaryID]
				s.Equal(clusterspec.HostDone, end.State)
				s.Equal("0.2.0", end.From)
				s.Equal("0.3.0", end.To)
				s.Equal(s.clock, end.Started)
				s.Equal(1, end.Ledger)
				s.Equal(map[string]int64{"done 0.2.0 0.3.0 ": 1}, upgrades(s.Require(), s.reader))
			},
		},
		{
			name: "when another holder ended the host in its upgrade, the next step writes no run",
			key:  canaryID,
			setup: func() {
				cluster.SetRestartWait(20*time.Millisecond, time.Millisecond)
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).Return(&job.AgentInfo{
					Verified: true, Architecture: "x86_64", AgentVersion: "0.2.0",
				}, nil).AnyTimes()
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), canaryID, gomock.Any()).
					DoAndReturn(func(
						context.Context, reconciler.Request, string, install.UpdateInput,
					) (reconciler.Fixed, error) {
						s.stored.Hosts = map[string]clusterspec.HostEnd{
							canaryID: {State: clusterspec.HostFailed, Error: "boom"},
						}

						return reconciler.Fixed{Results: []map[string]any{
							{
								"hostname":  "web-01",
								"status":    "ok",
								"restarted": []any{"osapi-agent"},
							},
						}}, nil
					})
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the agent did not start again")
				s.Equal(clusterspec.StepSent, s.stored.Runs[canaryID].Step)
			},
		},
		{
			name: "when the last host ends, the rollout is done, with its entry",
			key:  thirdID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					started(p, 1, s.clock)
					ended(p, canaryID, clusterspec.HostDone)
					ended(p, secondID, clusterspec.HostHeld)
				}))
				s.online(thirdID, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.True(s.stored.Done())
				s.Equal([]string{"cluster.rollout.done 3"}, s.actions)
				s.Equal(
					uint64(1),
					recorded(s.Require(), s.reader, instruments.ClusterRolloutBatchTime.Name),
				)
			},
		},
		{
			name: "when a done host runs at the resync, it runs install update and changes no record",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostDone)
				}))
				s.online(canaryID, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: planned}, res)
				s.Zero(s.writes)
			},
		},
		{
			name: "when a done host has no agent at the resync, it waits for it",
			key:  canaryID,
			setup: func() {
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostDone)
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(time.Minute, res.RequeueAfter)
			},
		},
		{
			name: "when the plan does not have the host, it waits for the next apply",
			key:  laterID,
			setup: func() {
				s.keep(record(func(*clusterspec.Progress) {}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: hour, Note: cluster.NoteNotPlanned, Revision: planned,
				}, res)
			},
		},
		{
			name: "when the record is of a later revision, it is an error",
			key:  canaryID,
			setup: func() {
				s.keep(clusterspec.Progress{Revision: 5})
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the record of the rollout is of revision 5, after the spec 3")
				s.Empty(s.actions)
			},
		},
		{
			name: "when another worker wrote the record of the revision first, it writes no start",
			key:  canaryID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).
					Return(clusterspec.Progress{Revision: 2}, uint64(1), nil)
				s.keep(record(func(*clusterspec.Progress) {}))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal("waits for the approval of gate 3-1", res.Note)
				s.Equal([]string{"cluster.rollout.gate 3-1"}, s.actions)
			},
		},
		{
			name: "when a later revision with fewer batches wrote the record before the start, " +
				"it is an error and starts nothing",
			key: thirdID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).
					Return(record(func(*clusterspec.Progress) {}), uint64(1), nil)
				s.keep(clusterspec.NewProgress(planned+1, clusterspec.Rollout{
					Batches: []clusterspec.Batch{{Hosts: []string{canaryID}}},
				}))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the record of the rollout is of revision 4, after the spec 3")
				s.Zero(s.writes)
				s.Empty(s.actions)
			},
		},
		{
			name: "when another holder ended the host first, its end writes nothing",
			key:  canaryID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).Return(
					record(
						func(p *clusterspec.Progress) { started(p, 0, s.clock) },
					), uint64(1), nil)
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock)
					ended(p, canaryID, clusterspec.HostDone)
				}))
				s.online(canaryID, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(s.writes)
				s.Empty(s.actions)
			},
		},
		{
			name: "when another holder held the host first, its hold writes no entry again",
			key:  canaryID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).Return(
					record(func(p *clusterspec.Progress) {
						started(p, 0, s.clock.Add(-2*time.Minute))
					}), uint64(1), nil)
				s.keep(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock.Add(-2*time.Minute))
					ended(p, canaryID, clusterspec.HostHeld)
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.Zero(s.writes)
				s.Empty(s.actions)
			},
		},
		{
			name: "when the end runs again after another holder ended the host, it writes no " +
				"entry of the run that lost",
			key: canaryID,
			setup: func() {
				open := record(func(p *clusterspec.Progress) { started(p, 0, s.clock) })
				s.rollout.EXPECT().Progress(gomock.Any()).Return(open, uint64(1), nil)
				s.rollout.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						change func(*clusterspec.Progress) (bool, error),
					) (clusterspec.Progress, error) {
						lost := s.clone(open)
						_, _ = change(&lost)
						won := record(func(p *clusterspec.Progress) {
							started(p, 0, s.clock)
							ended(p, canaryID, clusterspec.HostFailed)
						})
						_, err := change(&won)

						return won, err
					})
				s.online(canaryID, errors.New("the job timed out"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.Empty(s.actions)
			},
		},
		{
			name: "when the new record does not write, it is the error",
			key:  canaryID,
			setup: func() {
				s.broken(clusterspec.Progress{Revision: 2})
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the bucket is full")
				s.Empty(s.actions)
			},
		},
		{
			name: "when the start of the batch does not write, it is the error",
			key:  canaryID,
			setup: func() {
				s.broken(record(func(*clusterspec.Progress) {}))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the bucket is full")
			},
		},
		{
			name: "when the end of a done host does not write, it is the error",
			key:  canaryID,
			setup: func() {
				s.broken(record(func(p *clusterspec.Progress) { started(p, 0, s.clock) }))
				s.online(canaryID, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the bucket is full")
			},
		},
		{
			name: "when the end of a failed host does not write, it is each error, and the key " +
				"runs again",
			key: canaryID,
			setup: func() {
				s.broken(record(func(p *clusterspec.Progress) { started(p, 0, s.clock) }))
				s.online(canaryID, errors.New("the job timed out"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the job timed out")
				s.ErrorContains(err, "the bucket is full")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name: "when the end of a held host does not write, it is the error",
			key:  canaryID,
			setup: func() {
				s.broken(record(func(p *clusterspec.Progress) {
					started(p, 0, s.clock.Add(-2*time.Minute))
				}))
				s.agents.EXPECT().GetAgent(gomock.Any(), canaryID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the bucket is full")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name: "when the record does not read, it is the error",
			key:  canaryID,
			setup: func() {
				s.rollout.EXPECT().Progress(gomock.Any()).
					Return(clusterspec.Progress{}, uint64(0), errors.New("no bucket"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no bucket")
			},
		},
		{
			name: "when a gate is of a new kind, its check gets the gate of the plan, the record, " +
				"the batch and the registry, and opens the batch",
			key: canaryID,
			setup: func() {
				s.keep(
					record(func(p *clusterspec.Progress) { p.Batches[0].Gates[0].Kind = "steady" }),
				)
				gate := mocks.NewMockGate(s.ctrl)
				gate.EXPECT().Open(gomock.Any(), gomock.Any(), gomock.Any(), 0, gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						d cluster.Deps,
						p clusterspec.Progress,
						_ int,
						g *clusterspec.GateProgress,
					) (bool, error) {
						s.Same(s.agents, d.Agents)
						s.Equal([]string{canaryID}, p.Batches[0].Hosts)
						s.Equal(clusterspec.Gate{Kind: "steady"}, g.Gate)

						return true, nil
					})
				cluster.SetGate("steady", gate)
				s.online(canaryID, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(s.clock, s.stored.Batches[0].Started)
				s.Equal([]string{"cluster.rollout.batch 3-1"}, s.actions)
			},
		},
		{
			name: "when a gate has a kind that this build does not have, it is an error",
			key:  canaryID,
			setup: func() {
				s.keep(
					record(
						func(p *clusterspec.Progress) { p.Batches[0].Gates[0].Kind = "healthy" },
					),
				)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(
					err,
					"the gate 3-1 has the kind healthy, which this build does not have",
				)
				gate := s.span("cluster.rollout.gate")
				s.Equal(
					attribute.String("osapi.cluster.gate.kind", "healthy"),
					gate.Attributes()[1],
				)
				s.Equal(codes.Error, gate.Status().Code)
				s.Equal(codes.Error, s.span("cluster.rollout.batch").Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			var w audit.Writer = s.audit
			if tc.audit != nil {
				w = tc.audit()
			}
			d := cluster.Deps{
				Spec:    s.spec,
				Agents:  s.agents,
				Install: s.install,
				Rollout: s.rollout,
				Audit:   w,
				Metrics: s.metrics,
			}
			if tc.noMetrics {
				d.Metrics = nil
			}

			tc.validateFunc(
				cluster.Reconcile(s.ctx, d, reconciler.Request{Key: tc.key}),
			)
		})
	}
}

func (s *RolloutPublicTestSuite) TestQueue() {
	tests := []struct {
		name  string
		value []byte
		want  []string
	}{
		{
			name: "when no batch started, it is the hosts of the first batch",
			value: func() []byte {
				b, _ := json.Marshal(record(func(*clusterspec.Progress) {}))
				return b
			}(),
			want: []string{canaryID},
		},
		{
			name: "when the first batch ended, it is the hosts of the next batch",
			value: func() []byte {
				b, _ := json.Marshal(record(func(p *clusterspec.Progress) {
					p.Batches[0].Started = time.Now()
					p.Hosts[canaryID] = clusterspec.HostEnd{State: clusterspec.HostDone}
				}))
				return b
			}(),
			want: []string{secondID, thirdID},
		},
		{name: "when the value is not a record, it is none", value: []byte("{"), want: nil},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, cluster.Queue("rollout", tc.value))
		})
	}
}
