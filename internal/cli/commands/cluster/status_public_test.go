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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type StatusPublicTestSuite struct {
	suite.Suite

	// previous is the tracer provider before the sub-test, and recorder has
	// the spans of the sub-test.
	previous trace.TracerProvider
	recorder *tracetest.SpanRecorder
	// stop ends the context of the command of the sub-test, and took is how
	// long the command ran.
	stop context.CancelFunc
	took time.Duration
}

func TestStatusPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StatusPublicTestSuite))
}

func (s *StatusPublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *StatusPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// span is the ended span of the sub-test with name.
func (s *StatusPublicTestSuite) span(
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

func (s *StatusPublicTestSuite) TestStatus() {
	done := at("done", 3, "")
	web := func(state cluster.HostState, text string) cluster.HostResult {
		return cluster.HostResult{
			Address: "192.0.2.11",
			Roles:   []cluster.Role{cluster.RoleAgent},
			State:   state,
			Error:   text,
		}
	}
	tests := []struct {
		name  string
		watch bool
		// answers are the answers of the reconciler, and rollouts those of
		// the rollout, whose last one repeats, 503 for nil. With rollouts, the
		// spec has a plan of web-02.
		answers  []results
		rollouts []*client.ClusterRolloutStatus
		paused   bool
		// down is how many reads of the spec answer 503 first.
		down int
		// stopAt is the read of the reconciler that ends the context of the
		// command, as an interrupt does, or 0.
		stopAt int
		// interval is the --interval of the command, 1us when it is empty.
		interval string
		edit     func(d *cluster.Deps)
		// validateFunc gets the output, the error, and the plain lines of the
		// live view.
		validateFunc func(out cluster.StatusOutput, err error, lines string)
	}{
		{
			name:    "with no --watch, it reads the state of each host once, and names the late one",
			answers: []results{{"web-01": done, "web-02": at("requeue", 3, "")}, {}},
			validateFunc: func(out cluster.StatusOutput, err error, lines string) {
				s.Require().NoError(err)
				s.Equal(3, out.Revision)
				s.Equal(
					map[cluster.HostState]int{cluster.HostDone: 1, cluster.HostLate: 1},
					out.StateCounts,
				)
				late := web(cluster.HostLate, "the registry has no admitted agent for it")
				s.Equal([]cluster.HostResult{late}, out.Attention)
				s.Len(out.Hosts, 2)
				s.Nil(out.Rollout)
				s.Empty(lines)
			},
		},
		{
			name:  "with --watch, it ends when each host is done",
			watch: true,
			answers: []results{
				{"web-01": done, "web-02": at("done", 2, "")},
				{"web-01": done, "web-02": done},
			},
			validateFunc: func(out cluster.StatusOutput, err error, lines string) {
				s.Require().NoError(err)
				s.Equal(map[cluster.HostState]int{cluster.HostDone: 2}, out.StateCounts)
				s.Equal("wait: running, 2 hosts\n"+
					"wait: 192.0.2.10 done\n"+
					"wait: 192.0.2.11 waiting\n"+
					"wait: 192.0.2.11 done\n"+
					"wait: done\n", lines)
				root := s.span("cluster.status")
				s.False(root.Parent().IsValid())
				s.Equal(codes.Unset, root.Status().Code)
			},
		},
		{
			name:     "when the interval is not a duration, it is the error",
			interval: "often",
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.ErrorContains(err, "parse the interval")
			},
		},
		{
			name:     "with --watch, the reads are --interval apart",
			watch:    true,
			interval: "50ms",
			answers: []results{
				{"web-01": done, "web-02": at("done", 2, "")},
				{"web-01": done, "web-02": at("done", 2, "")},
				{"web-01": done, "web-02": done},
			},
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.Require().NoError(err)
				s.GreaterOrEqual(s.took, 50*time.Millisecond)
			},
		},
		{
			name:    "with --watch, a gate that waits for an admin does not end it",
			watch:   true,
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(client.RolloutStateWaiting, "3-2", client.HostStateWaiting, ""),
				rolloutOf(client.RolloutStateWaiting, "3-2", client.HostStateWaiting, ""),
				rolloutOf(client.RolloutStateRunning, "", client.HostStateRunning, ""),
				rolloutOf(client.RolloutStateDone, "", client.HostStateDone, ""),
			},
			validateFunc: func(out cluster.StatusOutput, err error, lines string) {
				s.Require().NoError(err)
				s.Equal(
					&cluster.RolloutResult{Revision: 3, State: "done", MaxFailures: 1},
					out.Rollout,
				)
				s.Equal("wait: running, 2 hosts\n"+
					"wait: 192.0.2.10 done\n"+
					"wait: 192.0.2.11 waiting\n"+
					"wait: rollout waiting, batch 1 of 1, gate 3-2\n"+
					"wait: 192.0.2.11 running\n"+
					"wait: rollout running, batch 1 of 1\n"+
					"wait: 192.0.2.11 done\n"+
					"wait: rollout done, batch 1 of 1\n"+
					"wait: done\n", lines)
			},
		},
		{
			name:    "with --watch, a rollout that stopped exits 1, and the failed host needs attention",
			watch:   true,
			answers: []results{{"web-01": done}},
			rollouts: []*client.ClusterRolloutStatus{
				rolloutOf(
					client.RolloutStateStopped,
					"",
					client.HostStateFailed,
					"the job timed out",
				),
			},
			validateFunc: func(out cluster.StatusOutput, err error, lines string) {
				s.ErrorIs(err, command.Fail())
				s.Equal(
					[]cluster.HostResult{web(cluster.HostFailed, "the job timed out")},
					out.Attention,
				)
				s.Equal("osapi client cluster rollout resume --revision 3", out.Rollout.Next)
				s.Contains(lines, "wait: 192.0.2.11 failed: the job timed out\n")
				s.Contains(lines, "wait: failed\n")
			},
		},
		{
			name:    "with --watch, a paused reconciler exits 1, with the command that resumes it",
			watch:   true,
			paused:  true,
			answers: []results{{"web-01": done}},
			validateFunc: func(out cluster.StatusOutput, err error, _ string) {
				s.ErrorIs(err, command.Fail())
				s.Equal(
					[]cluster.HostResult{
						web(cluster.HostLate, "the cluster reconciler is paused: run "+
							"osapi client reconciler resume --name cluster"),
					},
					out.Attention,
				)
			},
		},
		{
			name:    "with --watch, a read that fails after the first one does not end it",
			watch:   true,
			answers: []results{{"web-01": done}, nil, {"web-01": done, "web-02": done}},
			validateFunc: func(out cluster.StatusOutput, err error, _ string) {
				s.Require().NoError(err)
				s.Equal(map[cluster.HostState]int{cluster.HostDone: 2}, out.StateCounts)
			},
		},
		{
			name:    "with --watch, an ended context is the error",
			watch:   true,
			answers: []results{{"web-01": done}},
			stopAt:  2,
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.ErrorIs(err, context.Canceled)
			},
		},
		{
			name:    "a first read that fails is the error",
			down:    1,
			answers: []results{{}},
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.ErrorContains(err, "503")
				root := s.span("cluster.status")
				s.Equal(codes.Error, root.Status().Code)
				s.Contains(root.Status().Description, "503")
			},
		},
		{
			name: "a config of the CLI that gives no client is the error",
			edit: func(d *cluster.Deps) {
				d.Controller = func(context.Context) (*client.Client, error) {
					return nil, errors.New("failed to resolve the bearer token")
				}
			},
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.ErrorContains(err, "failed to resolve the bearer token")
			},
		},
		{
			name: "a tracer that does not start is the error",
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errors.New("no exporter")
				}
			},
			validateFunc: func(_ cluster.StatusOutput, err error, _ string) {
				s.ErrorContains(err, "no exporter")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reads, down, rolloutReads := 0, tc.down, 0
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body any
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/cluster":
						if down--; down < 0 {
							spec := client.ClusterSpec{Hosts: []client.ClusterHost{
								{
									Address: "192.0.2.10", MachineID: "web-01",
									Roles: []client.HostRole{"nats", "controller", "agent"},
								},
								{
									Address:   "192.0.2.11",
									MachineID: "web-02",
									Roles:     []client.HostRole{"agent"},
								},
								{Address: "192.0.2.12", MachineID: "web-03", Remove: true},
							}}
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
						// Only the live view of --watch shows the migrations of the
						// agents: status without it needs no agent:read.
						s.True(tc.watch, "status without --watch reads the list of the agents")
						body = client.ListAgentsResponse{Items: []client.AgentInfo{}}
					default:
						answer := tc.answers[min(reads, len(tc.answers)-1)]
						if reads++; reads == tc.stopAt {
							s.stop()
						}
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
			var lines bytes.Buffer
			d := cluster.Deps{
				Controller: func(context.Context) (*client.Client, error) {
					return client.New(srv.URL, "token"), nil
				},
				Live: func(title string) *cli.Live {
					s.Equal("Cluster status", title)

					return cli.NewLive(&lines, title, false)
				},
				Tracer: func(context.Context, string) (func(context.Context) error, error) {
					return func(context.Context) error { return nil }, nil
				},
			}
			if tc.edit != nil {
				tc.edit(&d)
			}
			var ctx context.Context
			ctx, s.stop = context.WithCancel(context.Background())
			defer s.stop()

			start := time.Now()
			out, err := cluster.Status(
				ctx,
				d,
				cluster.StatusInput{Watch: tc.watch, Interval: cmp.Or(tc.interval, "1us")},
			)
			s.took = time.Since(start)

			tc.validateFunc(out, err, lines.String())
		})
	}
}
