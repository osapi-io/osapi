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
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster/mocks"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The machine IDs of the hosts of the spec of the tests.
const (
	controllerID = "eccbc87e4b5ce2fe28308fd9f2a7baf3"
	agentID      = "d530664edc1c431eb5ef1e9dfd6617a5"
	leavingID    = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46"
)

// spec has a host of the controller, a host of an agent and a host that
// leaves, with a binary of each platform.
var spec = clusterspec.Spec{
	URL:     "https://ops.example.com",
	Version: "0.3.0",
	Binaries: []clusterspec.Binary{
		{Platform: clusterspec.PlatformLinuxAMD64, Object: "osapi-0.3.0-linux-amd64", SHA256: "a1"},
		{Platform: clusterspec.PlatformLinuxARM64, Object: "osapi-0.3.0-linux-arm64", SHA256: "b2"},
	},
	Config: clusterspec.Config{
		NATS:       map[string]any{"nats.server.port": 4222},
		Controller: map[string]any{"controller.api.job_timeout": "5m"},
		Agent:      map[string]any{"agent.max_jobs": 8},
	},
	Hosts: []clusterspec.Host{
		{
			Address: "192.0.2.10", MachineID: controllerID,
			Roles: []clusterspec.HostRole{
				clusterspec.RoleAgent, clusterspec.RoleController, clusterspec.RoleNATS,
			},
		},
		{
			Address: "192.0.2.11", MachineID: agentID,
			Roles:   []clusterspec.HostRole{clusterspec.RoleAgent},
			Labels:  map[string]string{"group": "web"},
			Enabled: []string{"package", "install"},
		},
		{
			Address: "192.0.2.12", MachineID: leavingID,
			Roles:  []clusterspec.HostRole{clusterspec.RoleAgent},
			Remove: true,
		},
	},
}

// split is spec with NATS on the first host and the controller on the second.
func split() clusterspec.Spec {
	sp := spec
	sp.Hosts = []clusterspec.Host{
		{
			Address: "192.0.2.10", MachineID: controllerID,
			Roles: []clusterspec.HostRole{clusterspec.RoleNATS, clusterspec.RoleAgent},
		},
		{
			Address: "192.0.2.11", MachineID: agentID,
			Roles: []clusterspec.HostRole{clusterspec.RoleController, clusterspec.RoleAgent},
		},
	}

	return sp
}

type ReconcilePublicTestSuite struct {
	suite.Suite

	ctrl      *gomock.Controller
	spec      *mocks.MockSpec
	agents    *mocks.MockAgents
	install   *mocks.MockInstaller
	admission *mocks.MockAdmission
	cordon    *mocks.MockCordon
	audit     *auditmocks.MockWriter
	// actions are the audit entries, as their actions and targets, and
	// auditErr the answer of each write.
	actions  []string
	auditErr error
	// recorder has the spans, under the span of the reconcile in ctx.
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	ctx      context.Context
	cancel   context.CancelFunc
	// reader has the metrics of metrics.
	reader  *sdkmetric.ManualReader
	metrics *cluster.Metrics
}

// upgrades is the count of cluster_upgrades_total of reader, by its labels
// result, from, to and reason, joined with a space.
func upgrades(
	r *require.Assertions,
	reader *sdkmetric.ManualReader,
) map[string]int64 {
	var rm metricdata.ResourceMetrics
	r.NoError(reader.Collect(context.Background(), &rm))
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok || m.Name != instruments.ClusterUpgrades.Name {
				continue
			}
			for _, dp := range sum.DataPoints {
				labels := make([]string, 0, 4)
				for _, k := range []attribute.Key{"result", "from", "to", "reason"} {
					v, _ := dp.Attributes.Value(k)
					labels = append(labels, v.AsString())
				}
				out[strings.Join(labels, " ")] += dp.Value
			}
		}
	}

	return out
}

// recorded is the count of the values of the histogram name of reader.
func recorded(
	r *require.Assertions,
	reader *sdkmetric.ManualReader,
	name string,
) uint64 {
	var rm metricdata.ResourceMetrics
	r.NoError(reader.Collect(context.Background(), &rm))
	n := uint64(0)
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == name {
				for _, dp := range h.DataPoints {
					n += dp.Count
				}
			}
		}
	}

	return n
}

func (s *ReconcilePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.spec = mocks.NewMockSpec(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.install = mocks.NewMockInstaller(s.ctrl)
	s.admission = mocks.NewMockAdmission(s.ctrl)
	s.cordon = mocks.NewMockCordon(s.ctrl)
	s.audit = auditmocks.NewMockWriter(s.ctrl)
	s.actions, s.auditErr = nil, nil
	s.audit.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.actions = append(s.actions, e.Action+" "+e.Target)
			s.Equal(audit.ActorReconciler, e.Actor)

			return s.auditErr
		}).AnyTimes()
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx, _ = otel.Tracer("test").Start(ctx, "reconcile")
	s.cancel = cancel
	s.reader = sdkmetric.NewManualReader()
	var err error
	s.metrics, err = cluster.NewMetrics(
		sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.reader)).Meter("test"))
	s.Require().NoError(err)
	cluster.SetRestartWait(50*time.Millisecond, time.Millisecond)
}

func (s *ReconcilePublicTestSuite) TearDownSubTest() {
	s.cancel()
	cluster.ResetRestartWait()
	otel.SetTracerProvider(s.previous)
}

// span is the attributes of the ended span name, as key=value, or nil.
func (s *ReconcilePublicTestSuite) span(
	name string,
) []string {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() != name {
			continue
		}
		out := make([]string, 0, len(sp.Attributes()))
		for _, kv := range sp.Attributes() {
			out = append(out, string(kv.Key)+"="+kv.Value.String())
		}

		return out
	}

	return nil
}

// links is the trace ID of each link of the ended span name.
func (s *ReconcilePublicTestSuite) links(
	name string,
) []string {
	var out []string
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			for _, l := range sp.Links() {
				out = append(out, l.SpanContext.TraceID().String())
			}
		}
	}

	return out
}

// registry answers each read of the agent of the host of the tests with the
// agent that at gives for the read n, from 0.
func (s *ReconcilePublicTestSuite) registry(
	at func(n int) *job.AgentInfo,
) {
	n := 0
	s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
		DoAndReturn(func(context.Context, string) (*job.AgentInfo, error) {
			a := at(n)
			n++

			return a, nil
		}).AnyTimes()
}

// leaving makes the spec name the host that leaves, and the admission give
// its record in state, or err.
func (s *ReconcilePublicTestSuite) leaving(
	state types.AdmissionState,
	err error,
) {
	s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
	s.admission.EXPECT().Get(gomock.Any(), leavingID).Return(admission.Record{State: state}, err)
}

// online makes the registry give the agent of the host that leaves.
func (s *ReconcilePublicTestSuite) online() {
	s.agents.EXPECT().GetAgent(gomock.Any(), leavingID).Return(&job.AgentInfo{Verified: true}, nil)
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	written := time.Date(2026, 12, 20, 12, 54, 4, 0, time.UTC)
	// update expects install update with object and sum, from the spec that was
	// written then.
	update := func(object string, sum string) func() {
		return func() {
			sp := spec
			sp.Written = written
			s.spec.EXPECT().Get(gomock.Any()).Return(sp, uint64(3), nil)
			s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
				Return(&job.AgentInfo{Verified: true, Architecture: "x86_64"}, nil)
			s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]any{"agent.max_jobs": 8},
				Object:     object,
				SHA256:     sum,
			}).Return(reconciler.Fixed{}, nil)
		}
	}
	// alone expects install update with no binary on the host key of split, whose
	// agent has version.
	alone := func(key string, version string) func() {
		return func() {
			sp := split()
			sp.Written = written
			s.spec.EXPECT().Get(gomock.Any()).Return(sp, uint64(3), nil)
			s.agents.EXPECT().GetAgent(gomock.Any(), key).Return(&job.AgentInfo{
				Verified: true, AgentVersion: version, Architecture: "x86_64",
			}, nil)
			s.install.EXPECT().Update(gomock.Any(), gomock.Any(), key, gomock.Any()).
				DoAndReturn(func(
					_ context.Context, _ reconciler.Request, _ string, in install.UpdateInput,
				) (reconciler.Fixed, error) {
					s.Empty(in.Object)
					s.Empty(in.SHA256)

					return reconciler.Fixed{}, nil
				})
		}
	}
	// restarted is the row of an update that started the services of names again.
	restarted := func(names ...any) reconciler.Fixed {
		return reconciler.Fixed{Results: []map[string]any{
			{"hostname": "web-02", "status": "ok", "restarted": names},
		}}
	}
	// before is the agent of the host before its upgrade: it runs one job,
	// and its binary is not the one of the spec.
	before := func() *job.AgentInfo {
		return &job.AgentInfo{
			Verified: true, AgentVersion: "0.2.0", Architecture: "x86_64", BinarySHA256: "old",
			StartedAt: written, State: types.AgentReady, RunningJobs: new(1),
		}
	}
	// as is before with state, and a new start when moved.
	as := func(state types.AgentState, moved bool) *job.AgentInfo {
		a := before()
		a.State = state
		if moved {
			a.StartedAt, a.AgentVersion = written.Add(time.Minute), "0.3.0"
			a.Trace = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
		}

		return a
	}
	tests := []struct {
		name string
		key  string
		// build is the binary of the controller.
		build cluster.Build
		// quiet gives the reconcile the cordon of an upgrade, with the wait of
		// its jobs.
		quiet        bool
		setup        func()
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the update replaces the binary, it cordons the host, waits for its jobs, " +
				"sends the update and takes the cordon back at the new Ready",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				updated := false
				s.registry(func(n int) *job.AgentInfo {
					switch {
					case n == 0:
						return before()
					case n == 1:
						return as(types.AgentDraining, false)
					case !updated:
						return as(types.AgentCordoned, false)
					case n == 3:
						return as(types.AgentCordoned, false)
					case n == 4:
						return as(types.AgentCordoned, true)
					}

					return as(types.AgentReady, true)
				})
				gomock.InOrder(
					s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						DoAndReturn(func(
							_ context.Context, _ reconciler.Request, _ string, in install.UpdateInput,
						) (reconciler.Fixed, error) {
							s.Equal("a1", in.SHA256)
							updated = true

							return restarted(install.Service(install.Agent)), nil
						}),
					s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil),
				)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
				s.ElementsMatch([]string{
					"osapi.agent.machine_id=" + agentID, "osapi.cluster.cordon.own=true",
					"osapi.cluster.quiet.done=true",
				}, s.span("cluster.quiet"))
				s.ElementsMatch([]string{
					"osapi.agent.machine_id=" + agentID, "osapi.agent.version=0.3.0",
				}, s.span("cluster.restart"))
				s.Equal([]string{"0af7651916cd43dd8448eb211c80319c"}, s.links("cluster.restart"))
				s.Equal(map[string]int64{"done 0.2.0 0.3.0 ": 1}, upgrades(s.Require(), s.reader))
				s.Equal(
					uint64(1),
					recorded(s.Require(), s.reader, instruments.ClusterUpgradeHost.Name),
				)
			},
		},
		{
			name: "when the jobs do not end in controller.cluster.quiet_timeout, it sends the update, " +
				"and waits for the new process while the stop of the old one waits for them",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				// The old process runs its job for three times the restart wait
				// after the update.
				var updated time.Time
				s.registry(func(n int) *job.AgentInfo {
					switch {
					case n == 0:
						return before()
					case updated.IsZero() || time.Since(updated) < 150*time.Millisecond:
						return as(types.AgentDraining, false)
					}

					return as(types.AgentReady, true)
				})
				gomock.InOrder(
					s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						DoAndReturn(func(
							context.Context, reconciler.Request, string, install.UpdateInput,
						) (reconciler.Fixed, error) {
							updated = time.Now()

							return restarted(install.Service(install.Agent)), nil
						}),
					s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil),
				)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Contains(s.span("cluster.quiet"), "osapi.cluster.quiet.done=false")
				s.Contains(s.span("cluster.restart"), "osapi.agent.version=0.3.0")
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
				s.Equal(map[string]int64{"done 0.2.0 0.3.0 ": 1}, upgrades(s.Require(), s.reader))
			},
		},
		{
			name:  "when the old process reports no job that runs, the wait for the new one ends",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.registry(func(int) *job.AgentInfo {
					a := as(types.AgentCordoned, false)
					a.RunningJobs = new(0)

					return a
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Agent)), nil)
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the agent did not start again in 50ms")
				s.ErrorIs(err, context.DeadlineExceeded)
				s.Equal(
					map[string]int64{"failed 0.2.0 0.3.0 restart": 1},
					upgrades(s.Require(), s.reader),
				)
			},
		},
		{
			// The job client writes install.migrate from the answer of the
			// install update, so a second entry from the reconciler doubles it.
			name: "when the update of an upgrade ran migrations, it writes no entry " +
				"install.migrate",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.registry(func(n int) *job.AgentInfo {
					a := as(types.AgentReady, true)
					switch n {
					case 0:
						a = before()
					case 1:
						a = as(types.AgentCordoned, false)
					}
					a.Migrations = []migration.Row{{Name: "move-a", Number: 1, Result: "ok"}}
					if n > 1 {
						a.Migrations = append(a.Migrations,
							migration.Row{Name: "move-b", Number: 2, Result: "ok"})
					}

					return a
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Agent)), nil)
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
			},
		},
		{
			name: "when the update fails, it takes the cordon back",
			key:  agentID, quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.registry(func(n int) *job.AgentInfo {
					if n == 0 {
						return before()
					}

					return as(types.AgentCordoned, false)
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(reconciler.Fixed{}, errors.New("the fix failed on web-01"))
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "the fix failed on web-01")
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
				s.Equal(
					map[string]int64{"failed 0.2.0 0.3.0 install": 1},
					upgrades(s.Require(), s.reader),
				)
			},
		},
		{
			name:  "when a person drained the host, the update is sent, and the drain stays",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.registry(func(n int) *job.AgentInfo {
					if n == 0 {
						return before()
					}

					return as(types.AgentCordoned, n > 1)
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(false, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Agent)), nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Empty(s.actions)
				s.Contains(s.span("cluster.quiet"), "osapi.cluster.cordon.own=false")
			},
		},
		{
			name:  "when the agent does not report its jobs, it sends the update with no cordon",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				a := before()
				a.RunningJobs = nil
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(a, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(reconciler.Fixed{}, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Nil(s.span("cluster.quiet"))
			},
		},
		{
			name:  "when the agent has the binary of the spec, it sends the update with no cordon",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				a := before()
				a.BinarySHA256 = "a1"
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(a, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(reconciler.Fixed{}, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Empty(s.actions)
			},
		},
		{
			name:  "when an upgrade left its cordon on the new binary, it takes the cordon back",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				a := as(types.AgentCordoned, true)
				a.BinarySHA256 = "a1"
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(a, nil)
				gomock.InOrder(
					s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						Return(reconciler.Fixed{}, nil),
				)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Equal([]string{"cluster.uncordon " + agentID}, s.actions)
				s.Empty(upgrades(s.Require(), s.reader))
			},
		},
		{
			name:  "when a person drained a host with the binary of the spec, the drain stays",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				a := as(types.AgentDraining, true)
				a.BinarySHA256 = "a1"
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(a, nil)
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(false, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(reconciler.Fixed{}, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.NoError(err)
				s.Empty(s.actions)
			},
		},
		{
			name:  "when the cordon that an upgrade left does not go, it is the error, and no update goes out",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				a := as(types.AgentCordoned, true)
				a.BinarySHA256 = "a1"
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(a, nil)
				s.cordon.EXPECT().
					Uncordon(gomock.Any(), agentID).
					Return(false, errors.New("nats down"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "nats down")
				s.Empty(s.actions)
			},
		},
		{
			name:  "when the cordon does not write, it is the error, and no update goes out",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(before(), nil)
				s.cordon.EXPECT().
					Cordon(gomock.Any(), agentID).
					Return(false, errors.New("nats down"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "nats down")
				s.Empty(s.actions)
				s.Equal(
					map[string]int64{"failed 0.2.0 0.3.0 quiet": 1},
					upgrades(s.Require(), s.reader),
				)
			},
		},
		{
			name:  "when the entry of the cordon does not write, it is the error, and the cordon is back",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.auditErr = errors.New("stream down")
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(before(), nil)
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "stream down")
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
			},
		},
		{
			name:  "when the reconcile ends in the wait for the jobs, it is the error, and the cordon is back",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.registry(func(n int) *job.AgentInfo {
					if n == 0 {
						return before()
					}
					s.cancel()

					return as(types.AgentDraining, false)
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, context.Canceled)
			},
		},
		{
			name:  "when the cordon does not end at the new process, it is the error",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				updated := false
				s.registry(func(n int) *job.AgentInfo {
					if n == 0 {
						return before()
					}

					return as(types.AgentCordoned, updated)
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					DoAndReturn(func(
						context.Context, reconciler.Request, string, install.UpdateInput,
					) (reconciler.Fixed, error) {
						updated = true

						return restarted(install.Service(install.Agent)), nil
					})
				s.cordon.EXPECT().
					Uncordon(gomock.Any(), agentID).
					Return(false, errors.New("nats down"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "nats down")
				s.Equal([]string{"cluster.cordon " + agentID}, s.actions)
				s.Equal(
					map[string]int64{"failed 0.2.0 0.3.0 uncordon": 1},
					upgrades(s.Require(), s.reader),
				)
			},
		},
		{
			name:  "when the new agent is not Ready again, it is the error, and the cordon is back",
			key:   agentID,
			quiet: true,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				updated := false
				s.registry(func(n int) *job.AgentInfo {
					if n == 0 {
						return before()
					}

					return as(types.AgentCordoned, updated)
				})
				s.cordon.EXPECT().Cordon(gomock.Any(), agentID).Return(true, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					DoAndReturn(func(
						context.Context, reconciler.Request, string, install.UpdateInput,
					) (reconciler.Fixed, error) {
						updated = true

						return restarted(install.Service(install.Agent)), nil
					})
				s.cordon.EXPECT().Uncordon(gomock.Any(), agentID).Return(true, nil)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the agent was not Ready again in ")
				s.Equal(
					[]string{"cluster.cordon " + agentID, "cluster.uncordon " + agentID},
					s.actions,
				)
				s.Equal(
					map[string]int64{"failed 0.2.0 0.3.0 ready": 1},
					upgrades(s.Require(), s.reader),
				)
			},
		},
		{
			name: "when the controller was installed after the spec, it sends no binary of the spec",
			key:  agentID,
			build: cluster.Build{
				SHA256: "c3", Installed: written.Add(time.Minute),
			},
			setup: update("", ""),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					Note: "no upgrade: the controller is newer than the spec", Revision: 3,
				}, res)
			},
		},
		{
			name: "when the spec upgraded the controller, it sends the binary to the other hosts",
			key:  agentID,
			build: cluster.Build{
				SHA256: "b2", Installed: written.Add(time.Minute),
			},
			setup: update("osapi-0.3.0-linux-amd64", "a1"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the spec came after the controller, it sends the binary of the spec",
			key:  agentID,
			build: cluster.Build{
				SHA256: "c3", Installed: written.Add(-time.Minute),
			},
			setup: update("osapi-0.3.0-linux-amd64", "a1"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the agent of the host is admitted, it runs install update with the input of the host",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
					MachineID:    agentID,
					Verified:     true,
					AgentVersion: "0.3.0",
					Architecture: "x86_64",
				}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-amd64",
					SHA256:     "a1",
				}).Return(reconciler.Fixed{}, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name:  "when the host has only nats and the version of the spec, it is done",
			key:   controllerID,
			setup: alone(controllerID, "0.3.0"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name:  "when the host has only nats and a different version, the error names apply",
			key:   controllerID,
			setup: alone(controllerID, "0.2.9"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the host runs osapi 0.2.9, and the spec has 0.3.0: "+
					"run osapi cluster apply")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name:  "when the host has only the controller and a different version, the error names apply",
			key:   agentID,
			setup: alone(agentID, "0.2.9"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "run osapi cluster apply")
			},
		},
		{
			name:  "when apply is at work on two hosts, a different version is no error",
			key:   controllerID,
			build: cluster.Build{SHA256: "c3", Installed: written.Add(time.Minute)},
			setup: alone(controllerID, "0.4.0"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(cluster.NoteNewer, res.Note)
			},
		},
		{
			name: "when the install fails, it is the error, for a retry",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: true, AgentVersion: "0.3.0"}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(reconciler.Fixed{}, errors.New("the fix failed on web-01"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-01")
				s.Equal(uint64(3), res.Revision)
			},
		},
		{
			name: "when the update restarts the agent, it is done when the registry has the new process",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				old := &job.AgentInfo{Verified: true, AgentVersion: "0.3.0", StartedAt: written}
				gomock.InOrder(
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(old, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						Return(restarted(install.Service(install.Agent)), nil),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(old, nil),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, job.ErrNotFound),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
						Verified: true, AgentVersion: "0.3.0", StartedAt: written.Add(time.Minute),
					}, nil),
				)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the restarted agent does not start again, it is the error, for a retry",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
					Verified: true, AgentVersion: "0.3.0", StartedAt: written,
				}, nil).MinTimes(2)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Agent)), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the agent did not start again in ")
				s.ErrorIs(err, context.DeadlineExceeded)
				s.Equal(uint64(3), res.Revision)
			},
		},
		{
			name: "when the reconcile ends in the wait for the new process, it is the error",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				old := &job.AgentInfo{Verified: true, AgentVersion: "0.3.0", StartedAt: written}
				gomock.InOrder(
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(old, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						Return(restarted(install.Service(install.Agent)), nil),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
						DoAndReturn(func(context.Context, string) (*job.AgentInfo, error) {
							s.cancel()

							return old, nil
						}),
				)
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the agent did not start again in ")
				s.ErrorIs(err, context.Canceled)
			},
		},
		{
			name: "when the update restarts only the controller, it does not wait for the agent",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: true, AgentVersion: "0.3.0"}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Controller)), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the host has no agent in the registry, it runs again after a minute",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(time.Minute, res.RequeueAfter)
			},
		},
		{
			name: "when the agent of the host is not admitted, it runs again after a minute",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: false}, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(time.Minute, res.RequeueAfter)
			},
		},
		{
			name: "when the registry cannot be read, it is the error",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
			},
		},
		{
			name: "when the spec does not name the machine, the key goes, and the host keeps osapi",
			key:  "c4ca4238a0b923820dcc509a6f75849b",
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true, Revision: 3}, res)
			},
		},
		{
			name: "when the controller has no spec, the key goes",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true}, res)
			},
		},
		{
			name: "when a host leaves and its agent answers, it removes osapi, and then the record",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				gomock.InOrder(
					s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID,
						install.DeleteInput{
							Components: []install.Part{
								install.NATS, install.Controller, install.Agent,
							},
							Purge: true,
						}).Return(nil),
					s.admission.EXPECT().
						DeleteBy(gomock.Any(), internalreconciler.Lookup(cluster.Reconciler.Name()).Principal(), leavingID).
						Return(nil),
				)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name:  "when a host that leaves has no admission record, it is removed",
			key:   leavingID,
			setup: func() { s.leaving("", admission.ErrNotFound) },
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name:  "when the agent of a host that leaves is revoked, it is removed",
			key:   leavingID,
			setup: func() { s.leaving(types.AdmissionRevoked, nil) },
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name: "when a host that leaves does not answer, its removal is pending, each minute",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), leavingID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: time.Minute, Note: "pending removal", Revision: 3,
				}, res)
			},
		},
		{
			name:  "when the record of a host that leaves cannot be read, it is the error",
			key:   leavingID,
			setup: func() { s.leaving("", errors.New("no NATS")) },
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the agent of a host that leaves cannot be read, it is the error",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.agents.EXPECT().
					GetAgent(gomock.Any(), leavingID).
					Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the uninstall of a host that leaves fails, its record stays",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(errors.New("the fix failed on web-02"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-02")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the record of a host that leaves cannot be deleted, it is the error",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				s.install.EXPECT().
					Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(nil)
				s.admission.EXPECT().DeleteBy(gomock.Any(), gomock.Any(), leavingID).
					Return(errors.New("no NATS"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when an admitted host that leaves asked again, osapi is removed from it first",
			key:  leavingID,
			setup: func() {
				// What Watcher.Get gives: the merge of accepted.<id> and pending.<id>.
				r := admission.Merge([]admission.Record{
					{MachineID: leavingID, State: types.AdmissionAdmitted, Fingerprint: "SHA256:a"},
					{MachineID: leavingID, State: types.AdmissionPending, Fingerprint: "SHA256:b"},
				})
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.admission.EXPECT().Get(gomock.Any(), leavingID).Return(r, nil)
				s.online()
				s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(errors.New("the fix failed on web-02"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-02")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the spec cannot be read, it is the error",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), errors.New("no NATS"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := cluster.Deps{
				Spec: s.spec, Agents: s.agents, Install: s.install, Admission: s.admission,
				Build: tc.build,
			}
			if tc.quiet {
				d.Cordon, d.QuietTimeout, d.Audit = s.cordon, 20*time.Millisecond, s.audit
				d.Metrics = s.metrics
			}

			tc.validateFunc(cluster.Reconcile(s.ctx, d, reconciler.Request{Key: tc.key}))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestBuildOf() {
	installed := time.Date(2026, 12, 20, 12, 52, 54, 0, time.UTC)
	tests := []struct {
		name    string
		path    string
		want    cluster.Build
		wantErr string
	}{
		{
			name: "when the binary is there, it is its SHA-256 and the time of its install",
			path: install.Binary,
			want: cluster.Build{
				SHA256:    "282721ce79a6517f6c85b31c7b3bbdbaab1122e21c2fb82f562333838d6756c9",
				Installed: installed,
			},
		},
		{
			name:    "when the binary is not there, it is the error",
			path:    "/gone",
			wantErr: "read the binary of the controller",
		},
		{
			name:    "when the binary cannot be read, it is the error",
			path:    "/usr/local/bin",
			wantErr: "read the binary of the controller",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
			s.Require().NoError(fs.WriteFile(install.Binary, []byte("osapi 1.1.0"), 0o755))
			s.Require().NoError(fs.Chtimes(install.Binary, installed, installed))

			got, err := cluster.BuildOf(fs, tc.path)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Zero(got)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want.SHA256, got.SHA256)
			s.True(tc.want.Installed.Equal(got.Installed))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestInput() {
	// unsigned is the spec of a development build.
	unsigned := spec
	unsigned.AllowUnsigned = true
	tests := []struct {
		name         string
		spec         *clusterspec.Spec
		host         clusterspec.Host
		agent        job.AgentInfo
		validateFunc func(got install.UpdateInput)
	}{
		{
			// The agent reports the version of the spec, but an earlier job can
			// still put an older binary on the host.
			name:  "when the host has the controller, the input has each component, the URL and the binary",
			host:  spec.Hosts[0],
			agent: job.AgentInfo{AgentVersion: "0.3.0", Architecture: "aarch64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components:     []install.Part{install.NATS, install.Controller, install.Agent},
					Binary:         install.Binary,
					URL:            "https://ops.example.com",
					Privileged:     []string{"install"},
					Managed:        true,
					NATSKeys:       map[string]any{"nats.server.port": 4222},
					ControllerKeys: map[string]any{"controller.api.job_timeout": "5m"},
					AgentKeys:      map[string]any{"agent.max_jobs": 8},
					Object:         "osapi-0.3.0-linux-arm64",
					SHA256:         "b2",
				}, got)
			},
		},
		{
			name:  "when the agent is arm64 as uname names it, the binary is linux/arm64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "aarch64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-arm64",
					SHA256:     "b2",
				}, got)
			},
		},
		{
			name:  "when the agent is arm64 by its Go name, the binary is linux/arm64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "arm64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-arm64",
					SHA256:     "b2",
				}, got)
			},
		},
		{
			name:  "when the platform of the agent has no binary, the input has no upgrade",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "riscv64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
				}, got)
			},
		},
		{
			name:  "when the agent is amd64 by its Go name, the binary is linux/amd64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-amd64",
					SHA256:     "a1",
				}, got)
			},
		},
		{
			name: "when the host has its own config, a key of the host replaces the key of the spec",
			host: func() clusterspec.Host {
				h := spec.Hosts[1]
				h.Config = clusterspec.Config{Agent: map[string]any{
					"agent.max_jobs": 16, "agent.facts.disabled": []any{"docker"},
				}}

				return h
			}(),
			agent: job.AgentInfo{AgentVersion: "0.3.0", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(map[string]any{
					"agent.max_jobs": 16, "agent.facts.disabled": []any{"docker"},
				}, got.AgentKeys)
				s.Equal(map[string]any{"agent.max_jobs": 8}, spec.Config.Agent)
			},
		},
		{
			name:  "when the spec allows a development build, the binary has allow_unsigned",
			spec:  &unsigned,
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal("osapi-0.3.0-linux-amd64", got.Object)
				s.True(got.AllowUnsigned)
			},
		},
		{
			name: "when the spec allows a development build and the platform has no binary, " +
				"the input has no upgrade",
			spec:  &unsigned,
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "riscv64"},
			validateFunc: func(got install.UpdateInput) {
				s.Empty(got.Object)
				s.False(got.AllowUnsigned)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sp := spec
			if tc.spec != nil {
				sp = *tc.spec
			}

			tc.validateFunc(cluster.Input(sp, tc.host, tc.agent))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestSources() {
	data, err := json.Marshal(spec)
	s.Require().NoError(err)
	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "when the spec changes, it maps to each machine ID that it names",
			got:  cluster.Hosts("spec", data),
			want: []string{controllerID, agentID, leavingID},
		},
		{
			name: "when the spec is deleted, it maps to none",
			got:  cluster.Hosts("spec", nil),
		},
		{
			name: "when an agent is admitted, it maps to its machine ID",
			got:  cluster.Accepted("accepted."+agentID, nil),
			want: []string{agentID},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.got)
		})
	}
}

func (s *ReconcilePublicTestSuite) TestInstall() {
	ctx, r := context.Background(), reconciler.Request{Key: agentID}
	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "when the request of an update has no reconciler, the fix refuses it, and sends no job",
			run: func() error {
				_, err := cluster.Install{}.Update(ctx, r, agentID, install.UpdateInput{})

				return err
			},
		},
		{
			name: "when the request of a delete has no reconciler, the fix refuses it, and sends no job",
			run: func() error {
				return cluster.Install{}.Delete(ctx, r, agentID, install.DeleteInput{})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.ErrorIs(tc.run(), internalreconciler.ErrDeps)
		})
	}
}

func (s *ReconcilePublicTestSuite) TestReconciler() {
	tests := []struct {
		name string
	}{
		{name: "when it is read, it is a leader of 4 workers that may run install"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := internalreconciler.Lookup(cluster.Reconciler.Name())
			s.Equal("Cluster", d.Kind)
			s.Equal(4, d.Workers)
			s.Equal(time.Hour, d.Resync)
			s.Contains(
				d.Allows,
				behavior.Lookup(install.Behavior.Name()).Permission("write"),
			)
			s.Empty(internalreconciler.Validate(d))
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
