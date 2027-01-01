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

package clusterspec_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

type RolloutPublicTestSuite struct {
	suite.Suite
}

func TestRolloutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RolloutPublicTestSuite))
}

// The machine IDs of the hosts of the plan of planned.
const (
	hostA = "0cc175b9c0f1b6a831c399e269772661"
	hostB = "92eb5ffee6ae2fec3ad71c777531578f"
	hostC = "4a8a08f09d37b73795649038408b5f33"
)

// planned is valid with three hosts with only an agent in a plan: a canary
// with an approval gate, then two hosts with an approval gate, with one
// failure allowed.
func planned() clusterspec.Spec {
	sp := valid()
	agent := []clusterspec.HostRole{clusterspec.RoleAgent}
	sp.Hosts = append(sp.Hosts[:1],
		clusterspec.Host{Address: "192.0.2.21", MachineID: hostA, Roles: agent},
		clusterspec.Host{Address: "192.0.2.22", MachineID: hostB, Roles: agent},
		clusterspec.Host{Address: "192.0.2.23", MachineID: hostC, Roles: agent},
	)
	gate := []clusterspec.Gate{{Kind: clusterspec.GateApproval}}
	sp.Rollout = &clusterspec.Rollout{MaxFailures: 1, Batches: []clusterspec.Batch{
		{Gates: gate, Hosts: []string{hostA}},
		{Gates: gate, Hosts: []string{hostB, hostC}},
	}}

	return sp
}

func (s *RolloutPublicTestSuite) TestStatusOf() {
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	// progress is the record of planned at revision 7, with change made.
	progress := func(change func(p *clusterspec.Progress)) clusterspec.Progress {
		p := clusterspec.NewProgress(7, *planned().Rollout)
		p.Hosts = map[string]clusterspec.HostEnd{}
		change(&p)

		return p
	}
	canary := func(p *clusterspec.Progress) {
		p.Batches[0].Gates[0] = clusterspec.GateProgress{
			Gate: clusterspec.Gate{
				Kind: clusterspec.GateApproval,
			},
			State: clusterspec.GateApproved,
			By:    "alice",
			At:    at,
		}
		p.Batches[0].Started = at
		p.Hosts[hostA] = clusterspec.HostEnd{State: clusterspec.HostDone, At: at}
	}
	agents := map[string]clusterspec.Agent{
		hostA: {Hostname: "web-01"}, hostB: {Hostname: "web-02", RunningJobs: new(2)},
		hostC: {Hostname: "web-03", RunningJobs: new(1)},
	}
	// ms are the migrations of the build, and row a row of the ledger of one.
	ms := []*migration.Migration{
		migration.Define(1, "move-a", "v0.3.0", "Move a", nil, nil),
		migration.Define(2, "move-b", "v0.3.0", "Move b", nil, nil),
		migration.Define(3, "move-c", "v0.3.0", "Move c", nil, nil),
	}
	row := func(n int, name string, result string) migration.Row {
		return migration.Row{Name: name, Number: n, Time: at, Build: "v0.3.0", Result: result}
	}
	tests := []struct {
		name         string
		spec         clusterspec.Spec
		progress     clusterspec.Progress
		agents       map[string]clusterspec.Agent
		validateFunc func(clusterspec.Status)
	}{
		{
			name: "when the spec has no plan, the state is none, with no batch",
			spec: valid(),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(
					clusterspec.Status{
						State:   clusterspec.RolloutNone,
						Batches: []clusterspec.BatchStatus{},
					},
					st,
				)
			},
		},
		{
			name: "when the record is of another revision, the rollout did not start",
			spec: planned(),
			progress: clusterspec.Progress{
				Revision: 6,
				Hosts:    map[string]clusterspec.HostEnd{hostA: {}},
			},
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutRunning, st.State)
				s.Equal(7, st.Revision)
				s.Equal(map[clusterspec.HostState]int{clusterspec.HostWaiting: 3}, st.StateCounts)
				s.Equal(clusterspec.GateWaiting, st.Batches[0].Gates[0].State)
				s.Equal(clusterspec.BatchWaiting, st.Batches[0].State)
			},
		},
		{
			name: "when the gate of the next batch is pending, the rollout waits for it",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Batches[1].Gates[0].State = clusterspec.GatePending
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutWaiting, st.State)
				s.Equal("7-2", st.Gate)
				s.False(st.Resumable)
				s.Equal(1, st.MaxFailures)
				s.Equal(clusterspec.BatchDone, st.Batches[0].State)
				s.Equal(clusterspec.BatchPending, st.Batches[1].State)
				s.Equal(clusterspec.GateStatus{
					ID: "7-1", Kind: clusterspec.GateApproval, State: clusterspec.GateApproved,
					By: "alice", At: at,
				}, st.Batches[0].Gates[0])
				s.Equal(clusterspec.HostStatus{
					MachineID: hostA, Address: "192.0.2.21", Hostname: "web-01",
					State: clusterspec.HostDone, At: at,
				}, st.Batches[0].Hosts[0])
				s.Equal(clusterspec.HostWaiting, st.Batches[1].Hosts[0].State)
			},
		},
		{
			name: "when a batch started, its hosts with no end run",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Batches[1].Started = at
				p.Hosts[hostB] = clusterspec.HostEnd{State: clusterspec.HostFailed, Error: "boom"}
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutRunning, st.State)
				s.Equal(1, st.Failures)
				s.True(st.Resumable)
				s.Equal(clusterspec.BatchRunning, st.Batches[1].State)
				s.Equal("boom", st.Batches[1].Hosts[0].Error)
				s.Equal(clusterspec.HostRunning, st.Batches[1].Hosts[1].State)
				s.Equal(map[clusterspec.HostState]int{
					clusterspec.HostDone: 1, clusterspec.HostFailed: 1, clusterspec.HostRunning: 1,
				}, st.StateCounts)
			},
		},
		{
			name: "when each host has an end within the budget, the rollout is done",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Batches[1].Started = at
				p.Hosts[hostB] = clusterspec.HostEnd{State: clusterspec.HostFailed}
				p.Hosts[hostC] = clusterspec.HostEnd{State: clusterspec.HostHeld}
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutDone, st.State)
			},
		},
		{
			name: "when the failures pass the budget, the rollout stopped",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Batches[1].Started = at
				p.Hosts[hostB] = clusterspec.HostEnd{State: clusterspec.HostFailed}
				p.Hosts[hostC] = clusterspec.HostEnd{State: clusterspec.HostFailed}
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutStopped, st.State)
				s.Equal(2, st.Failures)
			},
		},
		{
			name: "when hosts upgrade, each has its step, its versions and its start, " +
				"and a drained one the jobs of its agent",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Hosts[hostA] = clusterspec.HostEnd{
					State: clusterspec.HostDone, At: at.Add(3 * time.Minute),
					From: "0.2.0", To: "0.3.0", Started: at.Add(time.Minute),
				}
				p.Batches[1].Started = at.Add(5 * time.Minute)
				p.Runs = map[string]clusterspec.HostRun{
					hostB: {Step: clusterspec.StepQuiet, From: "0.2.0", To: "0.3.0", Started: at},
					hostC: {Step: clusterspec.StepRestart, From: "0.2.0", To: "0.3.0", Started: at},
				}
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(at.Add(3*time.Minute), st.Batches[0].Ended)
				s.Equal("0.2.0", st.Batches[0].Hosts[0].From)
				s.Equal(at.Add(time.Minute), st.Batches[0].Hosts[0].Started)
				s.Zero(st.Batches[1].Ended)
				b, c := st.Batches[1].Hosts[0], st.Batches[1].Hosts[1]
				s.Equal(clusterspec.HostRunning, b.State)
				s.Equal(clusterspec.StepQuiet, b.Step)
				s.Equal(new(2), b.Jobs)
				s.Equal("0.3.0", b.To)
				s.Equal(clusterspec.StepRestart, c.Step)
				s.Nil(c.Jobs)
			},
		},
		{
			name: "when hosts upgrade, each has the migrations that did not run before " +
				"its upgrade, with their state in its ledger",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				canary(p)
				p.Hosts[hostA] = clusterspec.HostEnd{
					State: clusterspec.HostDone, At: at, Started: at, Ledger: 1,
				}
				p.Batches[1].Started = at
				p.Hosts[hostB] = clusterspec.HostEnd{State: clusterspec.HostFailed, At: at}
				p.Runs = map[string]clusterspec.HostRun{
					hostC: {Step: clusterspec.StepRestart, Started: at, Ledger: 5},
				}
			}),
			agents: map[string]clusterspec.Agent{
				hostA: {Migrations: []migration.Row{
					row(1, "move-a", migration.ResultOK), row(2, "move-b", migration.ResultOK),
					row(3, "move-c", "the files differ"), row(9, "acme.move", migration.ResultOK),
				}},
				hostB: {Migrations: []migration.Row{row(1, "move-a", migration.ResultOK)}},
				hostC: {Migrations: []migration.Row{row(1, "move-a", "the files differ")}},
			},
			validateFunc: func(st clusterspec.Status) {
				s.Equal([]clusterspec.HostMigration{
					{Number: 2, Name: "move-b", State: "ran", Time: at},
					{
						Number: 3, Name: "move-c", State: "failed",
						Time: at, Why: "the files differ",
					},
				}, st.Batches[0].Hosts[0].Migrations)
				s.Nil(st.Batches[1].Hosts[0].Migrations)
				s.Equal([]clusterspec.HostMigration{
					{
						Number: 1, Name: "move-a", State: "failed",
						Time: at, Why: "the files differ",
					},
					{
						Number: 2, Name: "move-b", State: "pending",
						Why: "waits for 0001 move-a, which failed",
					},
					{
						Number: 3, Name: "move-c", State: "pending",
						Why: "waits for 0001 move-a, which failed",
					},
				}, st.Batches[1].Hosts[1].Migrations)
			},
		},
		{
			name: "when the agent of a host that upgrades is not in the registry, " +
				"the host has no migrations",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				p.Batches[0].Started = at
				p.Runs = map[string]clusterspec.HostRun{
					hostA: {Step: clusterspec.StepRestart, Started: at, Ledger: 2},
				}
				p.Hosts[hostB] = clusterspec.HostEnd{State: clusterspec.HostDone, Started: at}
			}),
			agents: map[string]clusterspec.Agent{},
			validateFunc: func(st clusterspec.Status) {
				s.Nil(st.Batches[0].Hosts[0].Migrations)
				s.Nil(st.Batches[1].Hosts[0].Migrations)
			},
		},
		{
			name: "when an admin denied a gate, the rollout stopped",
			spec: planned(),
			progress: progress(func(p *clusterspec.Progress) {
				p.Batches[0].Gates[0].State = clusterspec.GateDenied
				p.Batches[0].Gates[0].Reason = "not today"
			}),
			validateFunc: func(st clusterspec.Status) {
				s.Equal(clusterspec.RolloutStopped, st.State)
				s.Equal("not today", st.Batches[0].Gates[0].Reason)
				s.Empty(st.Gate)
				s.True(st.Resumable)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.agents == nil {
				tc.agents = agents
			}
			tc.validateFunc(clusterspec.StatusOf(tc.spec, 7, tc.progress, tc.agents, ms))
		})
	}
}

func (s *RolloutPublicTestSuite) TestBuildMigrations() {
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	ms := []*migration.Migration{
		migration.Define(1, "move-a", "v0.2.0", "Move a", nil, nil),
		migration.Define(2, "move-b", "v0.3.0", "Move b", nil, nil),
		migration.Define(3, "move-c", "v0.3.0", "Move c", nil, nil),
	}
	tests := []struct {
		name         string
		rows         []migration.Row
		validateFunc func([]clusterspec.HostMigration)
	}{
		{
			name: "when the build ran a migration, it is ran, and one that did not run is pending",
			rows: []migration.Row{
				{Name: "move-a", Number: 1, Time: at, Build: "v0.2.0", Result: migration.ResultOK},
				{Name: "move-b", Number: 2, Time: at, Build: "v0.3.0", Result: migration.ResultOK},
			},
			validateFunc: func(got []clusterspec.HostMigration) {
				s.Equal([]clusterspec.HostMigration{
					{Number: 2, Name: "move-b", State: "ran", Time: at},
					{
						Number: 3,
						Name:   "move-c",
						State:  "pending",
						Why:    "the install did not run it yet",
					},
				}, got)
			},
		},
		{
			name: "when a migration failed, it is failed, with its error",
			rows: []migration.Row{
				{Name: "move-a", Number: 1, Time: at, Build: "v0.3.0", Result: "the files differ"},
			},
			validateFunc: func(got []clusterspec.HostMigration) {
				s.Len(got, 3)
				s.Equal("failed", got[0].State)
				s.Equal("the files differ", got[0].Why)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(clusterspec.BuildMigrations(ms, tc.rows, "v0.3.0"))
		})
	}
}

func (s *RolloutPublicTestSuite) TestCurrent() {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	gate := clusterspec.GateStatus{
		ID:    "8-2",
		State: clusterspec.GatePending,
		At:    now.Add(-time.Minute),
	}
	tests := []struct {
		name         string
		status       clusterspec.Status
		validateFunc func(batch int, waited time.Duration)
	}{
		{
			name: "when a batch runs, it is the first that is not done, and no gate waits",
			status: clusterspec.Status{Batches: []clusterspec.BatchStatus{
				{Number: 1, State: clusterspec.BatchDone},
				{Number: 2, State: clusterspec.BatchRunning},
				{Number: 3, State: clusterspec.BatchWaiting},
			}},
			validateFunc: func(batch int, waited time.Duration) {
				s.Equal(2, batch)
				s.Zero(waited)
			},
		},
		{
			name: "when a gate is pending, it is how long the gate waited",
			status: clusterspec.Status{Gate: "8-2", Batches: []clusterspec.BatchStatus{
				{Number: 1, State: clusterspec.BatchDone},
				{Number: 2, State: clusterspec.BatchPending, Gates: []clusterspec.GateStatus{gate}},
			}},
			validateFunc: func(batch int, waited time.Duration) {
				s.Equal(2, batch)
				s.Equal(time.Minute, waited)
			},
		},
		{
			name: "when each batch is done, it is the last",
			status: clusterspec.Status{Batches: []clusterspec.BatchStatus{
				{Number: 1, State: clusterspec.BatchDone},
				{Number: 2, State: clusterspec.BatchDone},
			}},
			validateFunc: func(batch int, _ time.Duration) {
				s.Equal(2, batch)
			},
		},
		{
			name: "when the rollout has no batch, it is 0",
			validateFunc: func(batch int, waited time.Duration) {
				s.Zero(batch)
				s.Zero(waited)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.status.Current(now))
		})
	}
}

func (s *RolloutPublicTestSuite) TestQueue() {
	p := clusterspec.NewProgress(7, *planned().Rollout)
	s.Equal([]string{hostA}, p.Queue())
	p.Batches[0].Started = time.Now()
	s.Equal([]string{hostA, hostB, hostC}, p.Queue())
	p.Hosts = map[string]clusterspec.HostEnd{hostA: {State: clusterspec.HostDone}}
	s.Equal([]string{hostB, hostC}, p.Queue())
	s.Equal(-1, p.BatchOf("ffffffffffffffffffffffffffffffff"))
}

func (s *RolloutPublicTestSuite) TestGateID() {
	tests := []struct {
		name     string
		id       string
		revision uint64
		batch    int
		ok       bool
	}{
		{
			name:     "when the ID has a revision and a batch, it is the two",
			id:       "7-2",
			revision: 7,
			batch:    1,
			ok:       true,
		},
		{name: "when the ID has no dash, it is not one", id: "72"},
		{name: "when the batch is 0, it is not one", id: "7-0"},
		{name: "when the revision is not a number, it is not one", id: "x-1"},
		{name: "when the batch is not a number, it is not one", id: "7-x"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			revision, batch, ok := clusterspec.ParseGateID(tc.id)
			s.Equal(tc.ok, ok)
			s.Equal(tc.revision, revision)
			s.Equal(tc.batch, batch)
			if ok {
				s.Equal(tc.id, clusterspec.GateID(revision, batch))
			}
		})
	}
}
