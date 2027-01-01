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
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type WaitPublicTestSuite struct {
	suite.Suite

	// previous is the tracer provider before the sub-test, and recorder has
	// the spans of the sub-test.
	previous trace.TracerProvider
	recorder *tracetest.SpanRecorder
}

func TestWaitPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WaitPublicTestSuite))
}

func (s *WaitPublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *WaitPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	cluster.ResetHostsNow()
}

// span is the ended span of the sub-test with name.
func (s *WaitPublicTestSuite) span(
	name string,
) sdktrace.ReadOnlySpan {
	var found sdktrace.ReadOnlySpan
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			found = sp
		}
	}
	s.Require().NotNil(found)

	return found
}

// lateOf is the error of each host of out that has one, by its address.
func lateOf(
	out cluster.ApplyOutput,
) map[string]string {
	late := map[string]string{}
	for _, h := range out.Hosts {
		if h.Error != "" {
			late[h.Address] = h.Error
		}
	}

	return late
}

// results is an answer of GET /api/reconciler/cluster: 503 for nil.
type results map[string]client.ReconcilerKeyResult

// at is a result with outcome at revision, with the error text.
func at(
	outcome string,
	revision int,
	text string,
) client.ReconcilerKeyResult {
	return client.ReconcilerKeyResult{Outcome: outcome, Revision: revision, Error: text}
}

func (s *WaitPublicTestSuite) TestWaitHosts() {
	done := at("done", 3, "")
	tests := []struct {
		name string
		// answers are the answers of the reconciler, whose last one repeats,
		// with the result of web-01 and web-02 by their names.
		answers []results
		paused  bool
		// down is how many reads of the spec answer 503 first.
		down int
		// stop ends the context before the first read.
		stop bool
		// wantReads is how many times the reconciler was read. The clock of the
		// test goes one minute at each look, so 5 minutes are 6 reads.
		wantReads int
		// rollouts are the answers of the rollout, whose last one repeats, 503
		// for nil: with them, the spec has a plan of web-02.
		rollouts []*client.ClusterRolloutStatus
		// wantLate is the error of each late host, by its address.
		wantLate map[string]string
		// wantErrors is the error of each host when it is not wantLate: a host
		// of a rollout that ended has its error and is not late.
		wantErrors map[string]string
		// wantRollout is the rollout of the output.
		wantRollout *cluster.RolloutResult
		wantErr     error
		// wantLines are the plain lines of the live view, when the row
		// checks them.
		wantLines string
		// built are the agents of the list of the agents, which a spec with no
		// plan reads, and agentsDown answers the list with 503.
		built      []client.AgentInfo
		agentsDown bool
	}{
		{
			name:    "when the spec has no plan, the view shows each migration of the build on each host",
			answers: []results{{"web-01": done, "web-02": done}},
			built: []client.AgentInfo{{
				MachineID: "web-01", BuildMigrations: []client.ClusterHostMigration{
					{Number: 5, Name: "move-audit-log", State: "ran"},
				},
			}},
			wantReads: 1,
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.10 migration 0005 move-audit-log ran\n" +
				"wait: 192.0.2.11 done\n",
		},
		{
			name:       "when the spec has no plan and the list of the agents does not read, it reads again",
			answers:    []results{{"web-01": done, "web-02": done}},
			agentsDown: true,
			wantReads:  5,
			wantLate: map[string]string{
				"192.0.2.10": "the controller gave no result of it: api error (status 503): NATS restarts",
				"192.0.2.11": "the controller gave no result of it: api error (status 503): NATS restarts",
			},
			wantErr: command.Fail(),
		},
		{
			name:      "when each host that stays is done at the revision or a later one, it ends",
			answers:   []results{{"web-01": done, "web-02": at("done", 4, "")}},
			wantReads: 1,
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 done\n",
		},
		{
			name: "when a host is done later, it waits for it",
			answers: []results{
				{"web-01": at("done", 2, "")},
				{"web-01": done, "web-02": at("requeue", 3, "")},
				{"web-01": done, "web-02": done},
			},
			wantReads: 3,
		},
		{
			name:      "when a read fails, it reads again",
			answers:   []results{nil, nil, {"web-01": done, "web-02": done}},
			down:      2,
			wantReads: 3,
		},
		{
			name: "when no other host gets there in 5 minutes, each late host has its reason",
			answers: []results{{
				"web-01": at("error", 3, "the fix failed on web-01"),
				"web-02": at("requeue", 3, ""),
			}},
			wantReads: 6,
			wantLate: map[string]string{
				"192.0.2.10": "the fix failed on web-01",
				"192.0.2.11": "the registry has no admitted agent for it",
			},
			wantErr: command.Fail(),
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 late: the fix failed on web-01\n" +
				"wait: 192.0.2.11 late: the registry has no admitted agent for it\n",
		},
		{
			name: "when another host gets there, the 5 minutes start again",
			answers: []results{
				{},
				{},
				{},
				{},
				{"web-01": done, "web-02": at("done", 2, "")},
			},
			wantReads: 10,
			wantLate: map[string]string{
				"192.0.2.11": "the cluster reconciler did not run it at revision 3 yet",
			},
			wantErr: command.Fail(),
		},
		{
			name:      "when each late host is ended at the revision, it ends at once",
			answers:   []results{{"web-01": done, "web-02": at("ended", 3, "no such behavior")}},
			wantReads: 1,
			wantLate:  map[string]string{"192.0.2.11": "no such behavior"},
			wantErr:   command.Fail(),
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 failed: no such behavior\n",
		},
		{
			name: "when a late host is ended at an earlier revision, it waits for it",
			answers: []results{
				{"web-01": done, "web-02": at("ended", 2, "no such behavior")},
				{"web-01": done, "web-02": done},
			},
			wantReads: 2,
		},
		{
			name: "when only one late host is ended, it waits for the other one",
			answers: []results{
				{"web-01": at("error", 3, "timeout"), "web-02": at("ended", 3, "no such behavior")},
				{"web-01": done, "web-02": at("ended", 3, "no such behavior")},
			},
			wantReads: 2,
			wantLate:  map[string]string{"192.0.2.11": "no such behavior"},
			wantErr:   command.Fail(),
		},
		{
			name:      "when the reconciler is paused, the reason has the command that resumes it",
			answers:   []results{{"web-01": done}},
			paused:    true,
			wantReads: 1,
			wantLate: map[string]string{
				"192.0.2.11": "the cluster reconciler is paused: run " +
					"osapi client reconciler resume --name cluster",
			},
			wantErr: command.Fail(),
		},
		{
			name:      "when the reconciler is paused and each host is done, it ends",
			answers:   []results{{"web-01": done, "web-02": done}},
			paused:    true,
			wantReads: 1,
		},
		{
			name:      "when the controller stops to answer, the reasons are those of the last answer",
			answers:   []results{{"web-01": done, "web-02": at("error", 3, "timeout")}, nil},
			wantReads: 6,
			wantLate:  map[string]string{"192.0.2.11": "timeout"},
			wantErr:   command.Fail(),
		},
		{
			name:      "when the controller never answers, each host that stays has the error of the read",
			answers:   []results{nil},
			wantReads: 5,
			wantLate: map[string]string{
				"192.0.2.10": "the controller gave no result of it: api error (status 503): NATS restarts",
				"192.0.2.11": "the controller gave no result of it: api error (status 503): NATS restarts",
			},
			wantErr: command.Fail(),
		},
		{
			name:    "when the rollout waits at a gate, the wait ends and names the approval",
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(client.RolloutStateWaiting, "3-2", client.HostStateWaiting, ""),
			},
			wantReads: 1,
			wantRollout: &cluster.RolloutResult{
				Revision: 3, State: "waiting", Gate: "3-2", MaxFailures: 1,
				Next: "osapi client cluster rollout approve --id 3-2",
			},
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 waiting\n" +
				"wait: rollout waiting, batch 1 of 1, gate 3-2\n",
		},
		{
			name:    "when the rollout runs, it waits for the hosts of the plan",
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(client.RolloutStateRunning, "", client.HostStateRunning, ""),
				nil,
				rolloutOf(client.RolloutStateDone, "", client.HostStateDone, ""),
			},
			wantReads:   3,
			wantRollout: &cluster.RolloutResult{Revision: 3, State: "done", MaxFailures: 1},
		},
		{
			name:    "when a host of the plan upgrades, the view shows its versions, its step and its time",
			answers: []results{{"web-01": done}},
			rollouts: func() []*client.ClusterRolloutStatus {
				// The view reads the clock: the host that runs started 90s ago.
				started := time.Now().Add(-90 * time.Second)
				quiet := rolloutOf(client.RolloutStateRunning, "", client.HostStateRunning, "")
				quiet.Batches[0].Started = started
				quiet.Batches[0].Hosts[0].Step = client.HostStepQuiet
				quiet.Batches[0].Hosts[0].Jobs = 2
				quiet.Batches[0].Hosts[0].From, quiet.Batches[0].Hosts[0].To = "0.2.0", "0.3.0"
				quiet.Batches[0].Hosts[0].Started = started
				done := rolloutOf(client.RolloutStateDone, "", client.HostStateDone, "")
				done.Batches[0].Started, done.Batches[0].Ended = started, started.Add(2*time.Minute)
				done.Batches[0].Hosts[0].From, done.Batches[0].Hosts[0].To = "0.2.0", "0.3.0"
				done.Batches[0].Hosts[0].Started = started
				done.Batches[0].Hosts[0].At = started.Add(2 * time.Minute)

				return []*client.ClusterRolloutStatus{quiet, done}
			}(),
			wantReads:   2,
			wantRollout: &cluster.RolloutResult{Revision: 3, State: "done", MaxFailures: 1},
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 running, 0.2.0 to 0.3.0, waits for 2 jobs, for 1m30s\n" +
				"wait: rollout running, batch 1 of 1, for 1m30s\n" +
				"wait: 192.0.2.11 done, 0.2.0 to 0.3.0, in 2m0s\n" +
				"wait: rollout done, batch 1 of 1, in 2m0s\n",
		},
		{
			name:    "when a host of the plan upgrades, the view shows each migration of it",
			answers: []results{{"web-01": done}},
			rollouts: func() []*client.ClusterRolloutStatus {
				sent := rolloutOf(client.RolloutStateRunning, "", client.HostStateRunning, "")
				sent.Batches[0].Hosts[0].Step = client.HostStepSent
				sent.Batches[0].Hosts[0].Migrations = []client.ClusterHostMigration{
					{Number: 5, Name: "move-audit-log", State: "pending", Why: "not yet"},
				}
				done := rolloutOf(client.RolloutStateDone, "", client.HostStateDone, "")
				done.Batches[0].Hosts[0].Migrations = []client.ClusterHostMigration{
					{Number: 5, Name: "move-audit-log", State: "ran"},
				}

				return []*client.ClusterRolloutStatus{sent, done}
			}(),
			wantReads:   2,
			wantRollout: &cluster.RolloutResult{Revision: 3, State: "done", MaxFailures: 1},
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 running, install update sent\n" +
				"wait: 192.0.2.11 migration 0005 move-audit-log pending: not yet\n" +
				"wait: rollout running, batch 1 of 1\n" +
				"wait: 192.0.2.11 done\n" +
				"wait: 192.0.2.11 migration 0005 move-audit-log ran\n" +
				"wait: rollout done, batch 1 of 1\n",
		},
		{
			name:    "when the rollout stopped, the run fails, and each failed host has its error",
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(
					client.RolloutStateStopped,
					"",
					client.HostStateFailed,
					"the job timed out",
				),
			},
			wantReads:  1,
			wantErrors: map[string]string{"192.0.2.11": "failed: the job timed out"},
			wantRollout: &cluster.RolloutResult{
				Revision: 3, State: "stopped", MaxFailures: 1,
				Next: "osapi client cluster rollout resume --revision 3",
			},
			wantErr: command.Fail(),
			wantLines: "wait: running, 2 hosts\n" +
				"wait: 192.0.2.10 done\n" +
				"wait: 192.0.2.11 failed: the job timed out\n" +
				"wait: rollout stopped, batch 1 of 1\n",
		},
		{
			name:    "when a held host ends the rollout, the run passes and names the resume",
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(
					client.RolloutStateDone,
					"",
					client.HostStateHeld,
					"its agent was offline",
				),
			},
			wantReads:  1,
			wantErrors: map[string]string{"192.0.2.11": "held: its agent was offline"},
			wantRollout: &cluster.RolloutResult{
				Revision: 3, State: "done", MaxFailures: 1,
				Next: "osapi client cluster rollout resume --revision 3",
			},
		},
		{
			name:    "when the rollout runs past 5 minutes with no end, the late hosts have the rollout",
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(client.RolloutStateRunning, "", client.HostStateWaiting, ""),
			},
			wantReads: 6,
			wantLate: map[string]string{
				"192.0.2.11": "the rollout runs, and the host is waiting",
			},
			wantRollout: &cluster.RolloutResult{Revision: 3, State: "running", MaxFailures: 1},
			wantErr:     command.Fail(),
		},
		{
			name:    "when the context ends, it is the error",
			answers: []results{nil},
			stop:    true,
			wantErr: context.Canceled,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
			cluster.SetHostsNow(func() time.Time {
				clock = clock.Add(time.Minute)

				return clock
			})
			reads, down, rolloutReads := 0, tc.down, 0
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body any
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/cluster":
						if down--; down < 0 {
							spec := client.ClusterSpec{
								Hosts: []client.ClusterHost{
									{Address: "192.0.2.10", MachineID: "web-01"},
									{Address: "192.0.2.11", MachineID: "web-02"},
									{Address: "192.0.2.12", MachineID: "web-03", Remove: true},
								},
							}
							if tc.rollouts != nil {
								spec.Rollout = client.ClusterRollout{
									MaxFailures: 1,
									Batches:     []client.ClusterBatch{{Hosts: []string{"web-02"}}},
								}
							}
							body = client.ClusterDetail{Revision: 3, Spec: spec}
						}
					case "/api/cluster/rollout":
						if answer := tc.rollouts[min(rolloutReads, len(tc.rollouts)-1)]; answer != nil {
							body = *answer
						}
						rolloutReads++
					case "/api/agent":
						if !tc.agentsDown {
							body = client.ListAgentsResponse{Items: tc.built}
						}
					default:
						s.Equal("/api/reconciler/cluster", r.URL.Path)
						answer := tc.answers[min(reads, len(tc.answers)-1)]
						reads++
						if answer != nil {
							d := client.ReconcilerDetail{Paused: tc.paused}
							for key, res := range answer {
								res.Key = key
								d.Results = append(d.Results, res)
							}
							body = d
						}
					}
					if body == nil {
						w.WriteHeader(http.StatusServiceUnavailable)
						body = map[string]string{"error": "NATS restarts"}
					}
					_ = json.NewEncoder(w).Encode(body)
				}),
			)
			defer srv.Close()
			ctx, _ := otel.Tracer("test").Start(context.Background(), "cluster.apply")
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			if tc.stop {
				cancel()
			}
			out := cluster.ApplyOutput{Revision: 3, Hosts: []cluster.HostResult{
				{Address: "192.0.2.10", State: cluster.HostInstalled},
				{Address: "192.0.2.11", State: cluster.HostUpdated},
				{Address: "192.0.2.12", State: cluster.HostLeaving},
			}}

			var lines bytes.Buffer
			live := cli.NewLive(&lines, "Cluster apply", false)
			live.Start("wait", 2)

			err := cluster.WaitHosts(
				ctx,
				client.New(srv.URL, "token"),
				&out,
				time.Microsecond,
				live,
			)

			s.ErrorIs(err, tc.wantErr)
			s.Equal(tc.wantReads, reads)
			want := tc.wantLate
			if tc.wantErrors != nil {
				want = tc.wantErrors
			}
			for _, h := range out.Hosts {
				s.Equal(want[h.Address], h.Error)
			}
			s.Equal(tc.wantRollout, out.Rollout)
			wait := s.span("cluster.wait")
			s.Contains(wait.Attributes(), attribute.Int("osapi.cluster.revision", 3))
			s.Contains(wait.Attributes(), attribute.Int("osapi.cluster.late", len(tc.wantLate)))
			if tc.wantLines != "" {
				s.Equal(tc.wantLines, lines.String())
			}
		})
	}
}

// rolloutOf is a rollout of revision 3 in state, with a gate, whose one host,
// web-02, is in host state with the error text.
func rolloutOf(
	state client.RolloutState,
	gate string,
	host client.HostState,
	text string,
) *client.ClusterRolloutStatus {
	return &client.ClusterRolloutStatus{
		Revision: 3, State: state, Gate: gate, MaxFailures: 1,
		Resumable: host == client.HostStateFailed || host == client.HostStateHeld,
		Batches: []client.ClusterBatchStatus{{
			Number: 1,
			Hosts:  []client.ClusterHostStatus{{MachineID: "web-02", State: host, Error: text}},
		}},
	}
}

// agents is an answer of GET /api/agent: 503 for nil, with the state of the
// agent of each machine ID.
type agents map[string]types.AgentState

func (s *WaitPublicTestSuite) TestWaitReady() {
	ready := types.AgentReady
	tests := []struct {
		name string
		// answers are the answers of the list of the agents, whose last one
		// repeats.
		answers []agents
		// down is how many reads of the spec answer 503 first.
		down int
		// stop ends the context before the first read.
		stop bool
		// validateFunc gets the output, how many times the list was read, the
		// error, and the plain lines of the live view. The clock of the test
		// goes one minute at each look, so 5 minutes are 5 reads.
		validateFunc func(out cluster.ApplyOutput, reads int, err error, lines string)
	}{
		{
			name:    "when the agent of each host that stays is Ready, it ends",
			answers: []agents{{"web-01": ready, "web-02": ready}},
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.NoError(err)
				s.Equal(1, reads)
				s.Empty(lateOf(out))
			},
		},
		{
			name: "when an agent gets Ready later, it waits for it",
			answers: []agents{
				{"web-01": ready, "web-02": types.AgentPending},
				{"web-01": ready, "web-02": ready},
			},
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, lines string) {
				s.NoError(err)
				s.Equal(2, reads)
				s.Empty(lateOf(out))
				s.Equal("ready: running, 2 hosts\n"+
					"ready: 192.0.2.10 ready\n"+
					"ready: 192.0.2.11 waiting: its agent is Pending, not Ready\n"+
					"ready: 192.0.2.11 ready\n", lines)
			},
		},
		{
			name:    "when a read of the spec fails, it reads again",
			answers: []agents{{"web-01": ready, "web-02": ready}},
			down:    1,
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.NoError(err)
				s.Equal(1, reads)
				s.Empty(lateOf(out))
			},
		},
		{
			name:    "when an agent is not Ready after the timeout, each late host has its reason",
			answers: []agents{{"web-01": types.AgentDraining}},
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.ErrorIs(err, command.Fail())
				s.Equal(5, reads)
				s.Equal(map[string]string{
					"192.0.2.10": "its agent is Draining, not Ready",
					"192.0.2.11": "the list of the agents has no agent with its machine ID",
				}, lateOf(out))
			},
		},
		{
			name:    "when the controller stops to answer, the reasons are those of the last answer",
			answers: []agents{{"web-01": ready, "web-02": types.AgentCordoned}, nil},
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.ErrorIs(err, command.Fail())
				s.Equal(5, reads)
				s.Equal(map[string]string{"192.0.2.11": "its agent is Cordoned, not Ready"},
					lateOf(out))
			},
		},
		{
			name:    "when the controller never answers, each host that stays has the error of the read",
			answers: []agents{nil},
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.ErrorIs(err, command.Fail())
				s.Equal(5, reads)
				s.Equal(map[string]string{
					"192.0.2.10": "the controller gave no list of the agents: api error (status 503): NATS restarts",
					"192.0.2.11": "the controller gave no list of the agents: api error (status 503): NATS restarts",
				}, lateOf(out))
			},
		},
		{
			name:    "when the context ends, it is the error",
			answers: []agents{nil},
			stop:    true,
			validateFunc: func(out cluster.ApplyOutput, reads int, err error, _ string) {
				s.ErrorIs(err, context.Canceled)
				s.Zero(reads)
				s.Empty(lateOf(out))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
			cluster.SetHostsNow(func() time.Time {
				clock = clock.Add(time.Minute)

				return clock
			})
			reads, down := 0, tc.down
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body any
					w.Header().Set("Content-Type", "application/json")
					if r.URL.Path == "/api/cluster" {
						if down--; down < 0 {
							body = client.ClusterDetail{Revision: 3, Spec: client.ClusterSpec{
								Hosts: []client.ClusterHost{
									{Address: "192.0.2.10", MachineID: "web-01"},
									{Address: "192.0.2.11", MachineID: "web-02"},
									{Address: "192.0.2.12", MachineID: "web-03", Remove: true},
								},
							}}
						}
					} else {
						s.Equal("/api/agent", r.URL.Path)
						answer := tc.answers[min(reads, len(tc.answers)-1)]
						reads++
						if answer != nil {
							list := client.ListAgentsResponse{Items: []client.AgentInfo{}}
							for id, state := range answer {
								list.Items = append(list.Items,
									client.AgentInfo{MachineID: id, State: state})
							}
							body = list
						}
					}
					if body == nil {
						w.WriteHeader(http.StatusServiceUnavailable)
						body = map[string]string{"error": "NATS restarts"}
					}
					_ = json.NewEncoder(w).Encode(body)
				}),
			)
			defer srv.Close()
			ctx, _ := otel.Tracer("test").Start(context.Background(), "cluster.apply")
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			if tc.stop {
				cancel()
			}
			out := cluster.ApplyOutput{Revision: 3, Hosts: []cluster.HostResult{
				{Address: "192.0.2.10", State: cluster.HostInstalled},
				{Address: "192.0.2.11", State: cluster.HostUpdated},
				{Address: "192.0.2.12", State: cluster.HostLeaving},
			}}

			var lines bytes.Buffer
			live := cli.NewLive(&lines, "Cluster apply", false)
			live.Start("ready", 2)

			err := cluster.WaitReady(
				ctx, client.New(srv.URL, "token"), &out, 5*time.Minute, time.Microsecond, live,
			)

			tc.validateFunc(out, reads, err, lines.String())
			wait := s.span("cluster.wait.ready")
			s.Contains(wait.Attributes(), attribute.String("osapi.timeout", "5m0s"))
			s.Contains(wait.Attributes(), attribute.Int("osapi.cluster.late", len(lateOf(out))))
		})
	}
}
