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
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type WaitPublicTestSuite struct {
	suite.Suite
}

func TestWaitPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WaitPublicTestSuite))
}

func (s *WaitPublicTestSuite) TearDownTest() {
	cluster.ResetHostsWait()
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
		// wantLate is the error of each late host, by its address.
		wantLate map[string]string
		wantErr  error
	}{
		{
			name:      "when each host that stays is done at the revision or a later one, it ends",
			answers:   []results{{"web-01": done, "web-02": at("done", 4, "")}},
			wantReads: 1,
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
			name:    "when the context ends, it is the error",
			answers: []results{nil},
			stop:    true,
			wantErr: context.Canceled,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			previous, recorder := otel.GetTracerProvider(), tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
			cluster.SetHostsWait(time.Microsecond, func() time.Time {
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
					//nolint:errcheck // the client of the test reads what arrives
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

			err := cluster.WaitHosts(ctx, client.New(srv.URL, "token"), &out)

			s.ErrorIs(err, tc.wantErr)
			s.Equal(tc.wantReads, reads)
			for _, h := range out.Hosts {
				s.Equal(tc.wantLate[h.Address], h.Error)
			}
			var wait sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "cluster.wait" {
					wait = sp
				}
			}
			s.Require().NotNil(wait)
			s.Contains(wait.Attributes(), attribute.Int("osapi.cluster.revision", 3))
			s.Contains(wait.Attributes(), attribute.Int("osapi.cluster.late", len(tc.wantLate)))
		})
	}
}
