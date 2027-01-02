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
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The machine IDs of the hosts of the fleet of the tests of the migrations.
const (
	ranID     = "0cc175b9c0f1b6a831c399e269772661"
	pendingID = "92eb5ffee6ae2fec3ad71c777531578f"
	absentID  = "4a8a08f09d37b73795649038408b5f33"
	leavingID = "8277e0910d750195b448797616e091ad"
	strayID   = "e1671797c52e15f763380b45e841ec32"
)

// moveLog is the migration of the build of the controller in the tests.
var moveLog = migration.Define(5, "move-audit-log", "v0.7.0", "Move the audit log",
	nil, nil, migration.Stops("osapi-controller"))

// fleetSpec is a spec with a host where the migration ran, one where it is
// pending, one with no agent and one that leaves.
func fleetSpec() clusterspec.Spec {
	agent := []clusterspec.HostRole{clusterspec.RoleAgent}

	return clusterspec.Spec{
		URL: "https://ops.example.com", Version: "v0.7.0",
		Hosts: []clusterspec.Host{
			{Address: "192.0.2.10", MachineID: ranID, Roles: agent},
			{Address: "192.0.2.11", MachineID: pendingID, Roles: agent},
			{Address: "192.0.2.12", MachineID: absentID, Roles: agent},
			{Address: "192.0.2.13", MachineID: leavingID, Roles: agent, Remove: true},
		},
	}
}

// ranRow is the row of the ledger of a run of moveLog that ran.
var ranRow = migration.Row{
	Name: "move-audit-log", Number: 5, Module: "github.com/osapi-io/osapi",
	Build: "v0.7.0", Result: migration.ResultOK,
}

// fleetAgents are the agents of fleetSpec: of the host where the migration
// ran, of the host where it is pending, and one that the spec does not name
// and that sends no row.
func fleetAgents() []job.AgentInfo {
	return []job.AgentInfo{
		{Hostname: "ops-01", MachineID: ranID, Migrations: []migration.Row{ranRow}},
		{Hostname: "web-01", MachineID: pendingID, Migrations: []migration.Row{{
			Name: "other", Number: 1, Module: "github.com/acme/ext", Result: migration.ResultOK,
		}}},
		{Hostname: "lab-01", MachineID: strayID},
	}
}

type MigrationPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	store    *mocks.MockStore
	agents   *mocks.MockAgents
	jobs     *jobmocks.MockJobClient
	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	ctx      context.Context
	// targets are the agents that the rule valid_target reads.
	targets []validation.AgentTarget
}

func TestMigrationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigrationPublicTestSuite))
}

func (s *MigrationPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.jobs = jobmocks.NewMockJobClient(s.ctrl)
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.ctx, _ = otel.Tracer("test").Start(authtoken.WithPermissions(context.Background(),
		map[authtoken.Permission]bool{"cluster:read": true, "agent:read": true}), "request")
	s.targets = nil
	for _, a := range fleetAgents() {
		s.targets = append(s.targets, validation.AgentTarget{
			MachineID: a.MachineID, Hostname: a.Hostname, State: types.AgentReady,
			Verified: true,
		})
	}
	validation.RegisterTargetValidator(func(context.Context) ([]validation.AgentTarget, error) {
		return s.targets, nil
	})
}

func (s *MigrationPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	cluster.ResetPlanBudget()
}

// deps are the Deps of the tests, with the migrations of build.
func (s *MigrationPublicTestSuite) deps(
	build ...*migration.Migration,
) cluster.Deps {
	return cluster.Deps{
		Store: s.store, Agents: s.agents,
		Migrations: func() []*migration.Migration { return build },
		Jobs:       dispatch.Deps{JobClient: s.jobs},
	}
}

// fleet makes the store hold fleetSpec and the registry fleetAgents.
func (s *MigrationPublicTestSuite) fleet() {
	s.store.EXPECT().Get(gomock.Any()).Return(fleetSpec(), uint64(3), nil)
	s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents(), nil)
}

func (s *MigrationPublicTestSuite) TestMigrations() {
	tests := []struct {
		name         string
		setup        func()
		ctx          context.Context
		deps         func() cluster.Deps
		validateFunc func(cluster.MigrationList, error)
	}{
		{
			name: "when the fleet has the build, each host has the state of each migration, " +
				"a host with no agent has agent false, and an agent that sends no row has a note",
			setup: s.fleet,
			deps:  func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 4)
				s.Equal(4, out.TotalItems)
				ran, pending, absent, other := out.Items[0], out.Items[1], out.Items[2], out.Items[3]
				s.Equal([]string{"ops-01", "192.0.2.10", ranID},
					[]string{ran.Host, ran.Address, ran.MachineID})
				s.Empty(ran.Note)
				s.Require().Len(ran.Migrations, 1)
				s.Equal(install.Migration{
					Number: 5, Name: "move-audit-log",
					Doc: "Move the audit log", Stops: []string{"osapi-controller"}, State: "ran",
					Time: "0001-01-01T00:00:00Z", Build: "v0.7.0",
				}, ran.Migrations[0])
				s.Equal("web-01", pending.Host)
				s.Empty(pending.Note)
				s.Equal("pending", pending.Migrations[0].State)
				s.True(ran.Agent)
				s.Equal([]string{"192.0.2.12", "192.0.2.12"}, []string{absent.Host, absent.Address})
				s.False(absent.Agent)
				s.Empty(absent.Note)
				s.Empty(absent.Migrations)
				s.Equal([]string{"lab-01", "", cluster.NoteNoRows},
					[]string{other.Host, other.Address, other.Note})
				s.Equal("pending", other.Migrations[0].State)
			},
		},
		{
			name: "when the token does not have agent:read, the list has no agent that the " +
				"spec does not name",
			setup: s.fleet,
			ctx: authtoken.WithPermissions(context.Background(),
				map[authtoken.Permission]bool{"cluster:read": true}),
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 3)
				for _, h := range out.Items {
					s.NotEqual("lab-01", h.Host)
				}
			},
		},
		{
			name:  "when the token has a scope, the list has only the agents of its scope",
			setup: s.fleet,
			ctx: authtoken.WithTargets(authtoken.WithPermissions(context.Background(),
				map[authtoken.Permission]bool{"agent:read": true}), []string{"web-01"}),
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 1)
				s.Equal("web-01", out.Items[0].Host)
			},
		},
		{
			name: "when the token has a label scope and two agents claim one hostname, the " +
				"list has only the agent with the label",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", MachineID: pendingID},
					{Hostname: "web-01", MachineID: strayID},
				}, nil)
				s.targets = []validation.AgentTarget{
					{
						MachineID: pendingID, Hostname: "web-01", State: types.AgentReady,
						Verified: true, Labels: map[string]string{"group": "web"},
					},
					{
						MachineID: strayID, Hostname: "web-01", State: types.AgentReady,
						Verified: true, Labels: map[string]string{"group": "db"},
					},
				}
			},
			ctx: authtoken.WithTargets(authtoken.WithPermissions(context.Background(),
				map[authtoken.Permission]bool{"agent:read": true}), []string{"group:web"}),
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 1)
				s.Equal(pendingID, out.Items[0].MachineID)
			},
		},
		{
			name: "when the spec does not name an agent, the agents come by hostname, then " +
				"by machine ID",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-02", MachineID: ranID},
					{Hostname: "web-01", MachineID: strayID},
					{Hostname: "web-01", MachineID: pendingID},
				}, nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 3)
				s.Equal([]string{pendingID, strayID, ranID}, []string{
					out.Items[0].MachineID, out.Items[1].MachineID, out.Items[2].MachineID,
				})
			},
		},
		{
			name: "when the controller has no migration, each host has none",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[:1], nil)
			},
			deps: func() cluster.Deps {
				d := s.deps()
				d.Migrations = nil

				return d
			},
			validateFunc: func(out cluster.MigrationList, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Items, 1)
				s.Empty(out.Items[0].Migrations)
			},
		},
		{
			name: "when the config names no bucket for the spec, it is ErrOff",
			deps: func() cluster.Deps { return cluster.Deps{} },
			validateFunc: func(_ cluster.MigrationList, err error) {
				s.ErrorIs(err, cluster.ErrOff)
			},
		},
		{
			name: "when the spec does not read, it is the error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), errBoom)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(_ cluster.MigrationList, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the registry does not read, it is the error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(fleetSpec(), uint64(3), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(_ cluster.MigrationList, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			ctx := s.ctx
			if tc.ctx != nil {
				ctx = tc.ctx
			}
			out, err := cluster.Migrations(ctx, tc.deps(), cluster.MigrationsInput{})
			tc.validateFunc(out, err)
		})
	}
}

// plan is the answer of install get on hostname, whose plan has ms.
func plan(
	hostname string,
	ms ...install.Migration,
) *job.Response {
	data, _ := json.Marshal(install.Result{Steps: []install.Step{}, Migrations: ms})

	return &job.Response{
		Hostname: hostname, Status: types.AgentJobStatusCompleted, Data: data,
	}
}

// movePlan is the plan of moveLog on a host where it is pending.
var movePlan = install.Migration{
	Number: 5, Name: "move-audit-log", Module: "github.com/osapi-io/osapi", State: "pending",
	Changes: []string{"/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"},
}

func (s *MigrationPublicTestSuite) TestMigration() {
	get := install.GetInput{Components: []install.Part{install.Agent}}
	tests := []struct {
		name         string
		in           cluster.MigrationInput
		ctx          context.Context
		budget       time.Duration
		setup        func()
		deps         func() cluster.Deps
		validateFunc func(cluster.MigrationPlan, error)
	}{
		{
			name: "when the migration is pending on a host, the plan of its agent has what it " +
				"changes, and the hosts where it ran are not in it",
			in: cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.fleet()
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-1", plan("web-01",
						install.Migration{Number: 1, Name: "other", State: "ran"}, movePlan), nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), strayID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-2", plan("lab-01"), nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Equal("move-audit-log", out.Name)
				s.Require().Len(out.Hosts, 3)
				s.Equal("web-01", out.Hosts[0].Host)
				s.Empty(out.Hosts[0].Note)
				s.Equal([]install.Migration{movePlan}, out.Hosts[0].Migrations)
				s.Equal("192.0.2.12", out.Hosts[1].Host)
				s.False(out.Hosts[1].Agent)
				s.Empty(out.Hosts[1].Note)
				s.Equal([]string{"lab-01", cluster.NoteNotInBuild},
					[]string{out.Hosts[2].Host, out.Hosts[2].Note})
				s.Empty(out.Hosts[2].Migrations)
				var spans int
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.migration.plan" {
						spans++
						s.Contains(sp.Attributes(),
							attribute.String("osapi.install.migration", "move-audit-log"))
					}
				}
				s.Equal(2, spans)
			},
		},
		{
			name: "when the agent ran the migration after its last registration, the host has " +
				"no migration and no note",
			in: cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
				ran := movePlan
				ran.State = "ran"
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-1", plan("web-01", ran), nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Empty(out.Hosts[0].Note)
				s.Empty(out.Hosts[0].Migrations)
			},
		},
		{
			name: "when the agent refuses the read, the host has the error as its note",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-1", nil, &job.ResponseError{
						Hostname: "web-01", Message: "install is not in the enabled list",
					})
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Equal("install is not in the enabled list", out.Hosts[0].Note)
				s.Empty(out.Hosts[0].Migrations)
			},
		},
		{
			name: "when the job cannot be sent, the host has the error as its note",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("", nil, errBoom)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Equal("the job could not be sent", out.Hosts[0].Note)
				var causes []string
				for _, sp := range s.recorder.Ended() {
					for _, e := range sp.Events() {
						for _, a := range e.Attributes {
							if a.Key == "exception.message" {
								causes = append(causes, a.Value.AsString())
							}
						}
					}
				}
				s.Contains(causes, "boom")
			},
		},
		{
			name: "when two agents claim one hostname, each gets its own read, by its machine ID",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				twin := fleetAgents()[1]
				twin.MachineID = strayID
				s.agents.EXPECT().ListAgents(gomock.Any()).
					Return([]job.AgentInfo{fleetAgents()[1], twin}, nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-1", plan("web-01", movePlan), nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), strayID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-2", plan("web-01"), nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 2)
				s.Equal([]install.Migration{movePlan}, out.Hosts[0].Migrations)
				s.Equal(cluster.NoteNotInBuild, out.Hosts[1].Note)
			},
		},
		{
			name: "when the token has a scope, the plan reads only the agents of its scope",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			ctx: authtoken.WithTargets(authtoken.WithPermissions(context.Background(),
				map[authtoken.Permission]bool{"cluster:read": true, "agent:read": true}),
				[]string{"web-01"}),
			setup: func() {
				s.fleet()
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					Return("job-1", plan("web-01", movePlan), nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Equal([]install.Migration{movePlan}, out.Hosts[0].Migrations)
			},
		},
		{
			name: "when an agent is pending, it gets no job, and its note says why",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
				s.targets[1].State = types.AgentPending
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Contains(out.Hosts[0].Note, "pending")
				s.Empty(out.Hosts[0].Migrations)
			},
		},
		{
			name: "when the request reaches its limit before a read, the host gets no job " +
				"and has NoteNotRead",
			in:     cluster.MigrationInput{Name: "move-audit-log"},
			budget: time.Nanosecond,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Equal(cluster.NoteNotRead, out.Hosts[0].Note)
			},
		},
		{
			name:   "when the request reaches its limit during a read, the host has NoteNotRead",
			in:     cluster.MigrationInput{Name: "move-audit-log"},
			budget: 50 * time.Millisecond,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(fleetAgents()[1:2], nil)
				s.jobs.EXPECT().
					Query(gomock.Any(), pendingID, job.CategoryBehavior, gomock.Any(), get).
					DoAndReturn(func(
						ctx context.Context, _, _ string, _ job.OperationType, _ any,
					) (string, *job.Response, error) {
						<-ctx.Done()

						return "", nil, ctx.Err()
					})
			},
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(out cluster.MigrationPlan, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 1)
				s.Equal(cluster.NoteNotRead, out.Hosts[0].Note)
			},
		},
		{
			name: "when the token does not have cluster:read, it is ErrNotPermitted",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			ctx:  context.Background(),
			deps: func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(_ cluster.MigrationPlan, err error) {
				s.ErrorIs(err, cluster.ErrNotPermitted)
			},
		},
		{
			name:  "when no migration of the build has the name, it is ErrNoMigration",
			in:    cluster.MigrationInput{Name: "no-such"},
			setup: s.fleet,
			deps:  func() cluster.Deps { return s.deps(moveLog) },
			validateFunc: func(_ cluster.MigrationPlan, err error) {
				s.ErrorIs(err, cluster.ErrNoMigration)
			},
		},
		{
			name: "when the config names no bucket for the spec, it is ErrOff",
			in:   cluster.MigrationInput{Name: "move-audit-log"},
			deps: func() cluster.Deps {
				d := s.deps(moveLog)
				d.Store = nil

				return d
			},
			validateFunc: func(_ cluster.MigrationPlan, err error) {
				s.ErrorIs(err, cluster.ErrOff)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			ctx := s.ctx
			if tc.ctx != nil {
				ctx = tc.ctx
			}
			if tc.budget != 0 {
				cluster.SetPlanBudget(tc.budget)
			}
			out, err := cluster.Migration(ctx, tc.deps(), tc.in)
			tc.validateFunc(out, err)
		})
	}
}

// errBoom is the error of a store or a registry that fails.
var errBoom = errors.New("boom")
