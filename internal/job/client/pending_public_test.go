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

package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type PendingPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	nc   *jobmocks.MockNATSClient
	jobs *client.Client
}

func (s *PendingPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	var err error
	s.jobs, err = newTrusted(
		s.nc,
		&client.Options{Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS"},
	)
	s.Require().NoError(err)
}

func (s *PendingPublicTestSuite) TearDownSubTest() {
	client.ResetConfirmFn()
	s.ctrl.Finish()
}

func (s *PendingPublicTestSuite) entry(
	key string,
	value string,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Key().Return(key).AnyTimes()
	e.EXPECT().Value().Return([]byte(value)).AnyTimes()

	return e
}

const pendingValue = `{"status":"pending","hostname":"web-1"}`

func (s *PendingPublicTestSuite) TestConfirmPending() {
	tests := []struct {
		name    string
		entries func() []jetstream.KeyValueEntry
		keys    []string
		final   bool
		want    []string
	}{
		{
			name: "when a change is pending, the controller confirms it on the machine of its response",
			entries: func() []jetstream.KeyValueEntry {
				return []jetstream.KeyValueEntry{
					nil,
					s.entry("responses.job-1.web-1.1", `{"status":"completed","hostname":"web-1"}`),
					s.entry("responses.job-1.web-1.2", "not json"),
					s.entry("responses.bad", pendingValue),
					s.entry("responses.job-2.web-1.3", pendingValue),
				}
			},
			keys: []string{"responses.job-2.web-1.3"},
			want: []string{"m-web-1/job-2"},
		},
		{
			name: "when the change has its final result, it is not confirmed again",
			entries: func() []jetstream.KeyValueEntry {
				return []jetstream.KeyValueEntry{s.entry("responses.job-2.web-1.3", pendingValue)}
			},
			keys:  []string{"responses.job-2.web-1.3", "responses.job-2.web-1.4"},
			final: true,
		},
		{
			name: "when the agent wrote the pending result twice, the change is still confirmed",
			entries: func() []jetstream.KeyValueEntry {
				return []jetstream.KeyValueEntry{s.entry("responses.job-2.web-1.3", pendingValue)}
			},
			keys: []string{
				"responses.job-2.web-1.3",
				"responses.job-2.web-1.4",
				"responses.job-2.web-1.5",
			},
			want: []string{"m-web-1/job-2"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var mu sync.Mutex
			var got []string
			client.SetConfirmFn(
				func(_ context.Context, _ *client.Client, machineID, job string) error {
					mu.Lock()
					defer mu.Unlock()
					got = append(got, machineID+"/"+job)

					return errors.New("unreachable")
				},
			)
			ch := make(chan jetstream.KeyValueEntry, 10)
			for _, e := range tc.entries() {
				ch <- e
			}
			close(ch)
			s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "responses.>").Return(ch, nil)
			s.nc.EXPECT().KVKeys(gomock.Any(), "jobs", gomock.Any()).Return(tc.keys, nil).AnyTimes()
			// The last key is the final result when the case has one; one
			// key cannot be read, and the rest are pending.
			s.nc.EXPECT().KVGet(gomock.Any(), "jobs", gomock.Any()).AnyTimes().
				DoAndReturn(func(_ context.Context, _, key string) (jetstream.KeyValueEntry, error) {
					switch {
					case key == "responses.job-2.web-1.5":
						return nil, errors.New("gone")
					case tc.final && key == tc.keys[len(tc.keys)-1]:
						return s.entry(key, `{"status":"completed","hostname":"web-1"}`), nil
					}

					return s.entry(key, pendingValue), nil
				})
			s.NoError(s.jobs.ConfirmPending(context.Background()))
			mu.Lock()
			defer mu.Unlock()
			s.Equal(tc.want, got)
		})
	}

	s.Run("when the same change comes twice during its confirm, it is confirmed once", func() {
		release := make(chan struct{})
		var calls int
		var mu sync.Mutex
		client.SetConfirmFn(func(context.Context, *client.Client, string, string) error {
			mu.Lock()
			calls++
			mu.Unlock()
			<-release

			return nil
		})
		ch := make(chan jetstream.KeyValueEntry, 3)
		ch <- s.entry("responses.job-2.web-1.3", pendingValue)
		ch <- s.entry("responses.job-2.web-1.3", pendingValue)
		// The watch reads the third after it handled the second.
		seen := make(chan struct{})
		last := jobmocks.NewMockKeyValueEntry(s.ctrl)
		last.EXPECT().Value().DoAndReturn(func() []byte {
			close(seen)

			return []byte("not json")
		})
		ch <- last
		s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "responses.>").Return(ch, nil)
		s.nc.EXPECT().
			KVKeys(gomock.Any(), "jobs", gomock.Any()).
			Return(nil, errors.New("down")).
			AnyTimes()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- s.jobs.ConfirmPending(ctx) }()
		<-seen
		cancel()
		close(release)
		s.NoError(<-done)
		mu.Lock()
		defer mu.Unlock()
		s.Equal(1, calls)
	})

	// A request that gets a pending result starts the confirm itself, and
	// does not wait for the watch.
	s.Run("when a request gets a pending result, it starts the confirm at once", func() {
		got := make(chan string, 1)
		client.SetConfirmFn(func(_ context.Context, _ *client.Client, machineID, job string) error {
			got <- machineID + "/" + job

			return nil
		})
		s.nc.EXPECT().KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).Return(uint64(1), nil)
		s.nc.EXPECT().Publish(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		s.nc.EXPECT().KVKeys(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
		ch := make(chan jetstream.KeyValueEntry, 1)
		ch <- s.entry("responses.x.web-1.1", pendingValue)
		s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", gomock.Any()).Return(ch, nil)
		jobID, resp, err := s.jobs.Modify(context.Background(), "web-1", "behavior",
			"behavior.interface.create", map[string]string{})
		s.Require().NoError(err)
		s.Equal("pending", string(resp.Status))
		s.Equal("m-web-1/"+jobID, <-got)
	})
}

// TestAudit is the audit entry and the span of the controller's own work: the
// confirm that it sends, and the rollback that an agent reports. No request
// made either.
func (s *PendingPublicTestSuite) TestAudit() {
	const rolledBack = `{"status":"failed","error_code":"rolled_back",` +
		`"error":"rolled back: the controller did not hear from web-1","hostname":"web-1"}`
	tests := []struct {
		name     string
		entry    func() jetstream.KeyValueEntry
		confirm  error
		auditErr error
		// claim is whether a rollback claims its audit entry, with claimErr
		// as the answer of the create; wantDelete is whether the claim is
		// given back.
		claim      bool
		claimErr   error
		wantDelete bool
		// second is whether a second controller sees the same response: its
		// create of the claim finds the key, so it writes no entry.
		second    bool
		wantEntry *audit.Entry
		wantSpan  string
		spanErr   string
	}{
		{
			name: "when the confirm is sent, it is an entry of the controller and a span",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", pendingValue)
			},
			wantEntry: &audit.Entry{
				Actor: audit.ActorSystem, User: "controller", Action: "pending.confirm",
				Target: "job-2", ResponseCode: 200,
				RequestSummary: "the confirm of web-1 was sent",
			},
			wantSpan: "pending.send_confirm",
		},
		{
			name: "when the confirm fails, the entry has the failure and the span has the error",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", pendingValue)
			},
			confirm: errors.New("unreachable"),
			wantEntry: &audit.Entry{
				Actor: audit.ActorSystem, User: "controller", Action: "pending.confirm",
				Target: "job-2", ResponseCode: 500,
				RequestSummary: "the confirm of web-1 failed: unreachable",
			},
			wantSpan: "pending.send_confirm",
		},
		{
			name: "when the audit log fails, the confirm is still sent",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", pendingValue)
			},
			auditErr: errors.New("stream down"),
			wantEntry: &audit.Entry{
				Actor: audit.ActorSystem, User: "controller", Action: "pending.confirm",
				Target: "job-2", ResponseCode: 200,
				RequestSummary: "the confirm of web-1 was sent",
			},
			wantSpan: "pending.send_confirm",
		},
		{
			name: "when an agent reports a rollback, it is an entry of the agent and a span",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			claim: true,
			wantEntry: &audit.Entry{
				Actor: audit.ActorAgent, User: "m-web-1", Action: "pending.rollback",
				Target: "job-2", ResponseCode: 200,
				RequestSummary: "rolled back: the controller did not hear from web-1",
			},
			wantSpan: "pending.audit_rollback",
		},
		{
			name: "when two controllers see one rollback, one entry is written",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			claim:  true,
			second: true,
			wantEntry: &audit.Entry{
				Actor: audit.ActorAgent, User: "m-web-1", Action: "pending.rollback",
				Target: "job-2", ResponseCode: 200,
				RequestSummary: "rolled back: the controller did not hear from web-1",
			},
			wantSpan: "pending.audit_rollback",
		},
		{
			name: "when the rollback has its entry already, a replay or a second controller writes none",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			claim:    true,
			claimErr: jetstream.ErrKeyExists,
			wantSpan: "pending.audit_rollback",
		},
		{
			name: "when the claim cannot be made, no entry is written and the next replay tries",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			claim:    true,
			claimErr: errors.New("nats down"),
			wantSpan: "pending.audit_rollback",
			spanErr:  "nats down",
		},
		{
			name: "when the entry cannot be written, the claim is given back",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			claim:      true,
			auditErr:   errors.New("stream down"),
			wantDelete: true,
			wantEntry: &audit.Entry{
				Actor: audit.ActorAgent, User: "m-web-1", Action: "pending.rollback",
				Target: "job-2", ResponseCode: 200,
				RequestSummary: "rolled back: the controller did not hear from web-1",
			},
			wantSpan: "pending.audit_rollback",
			spanErr:  "stream down",
		},
		{
			name: "when the controller keeps no audit log, a rollback claims nothing",
			entry: func() jetstream.KeyValueEntry {
				return s.entry("responses.job-2.web-1.3", rolledBack)
			},
			auditErr: errNoLog,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			var entries []audit.Entry
			log := auditLog(s.ctrl, &entries, tc.auditErr)
			if !errors.Is(tc.auditErr, errNoLog) {
				s.jobs.SetAudit(log)
			}
			if tc.claim {
				s.nc.EXPECT().
					KVCreate(gomock.Any(), "jobs", "audited.job-2.web-1", gomock.Any()).
					Return(uint64(1), tc.claimErr)
			}
			if tc.second {
				s.nc.EXPECT().
					KVCreate(gomock.Any(), "jobs", "audited.job-2.web-1", gomock.Any()).
					Return(uint64(0), jetstream.ErrKeyExists)
			}
			if tc.wantDelete {
				s.nc.EXPECT().KVDelete(gomock.Any(), "jobs", "audited.job-2.web-1").Return(nil)
			}
			client.SetConfirmFn(func(context.Context, *client.Client, string, string) error {
				return tc.confirm
			})
			ch := make(chan jetstream.KeyValueEntry, 1)
			ch <- tc.entry()
			close(ch)
			s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "responses.>").Return(ch, nil)
			s.nc.EXPECT().
				KVKeys(gomock.Any(), "jobs", gomock.Any()).
				Return(nil, errors.New("down")).
				AnyTimes()

			s.Require().NoError(s.jobs.ConfirmPending(context.Background()))
			spans := 1
			if tc.second {
				other, err := newTrusted(
					s.nc,
					&client.Options{Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS"},
				)
				s.Require().NoError(err)
				other.SetAudit(log)
				again := make(chan jetstream.KeyValueEntry, 1)
				again <- tc.entry()
				close(again)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "responses.>").Return(again, nil)
				s.Require().NoError(other.ConfirmPending(context.Background()))
				spans = 2
			}

			if tc.wantEntry == nil {
				s.Empty(entries)
				if tc.wantSpan == "" {
					s.Empty(recorder.Ended())

					return
				}
				s.Require().Len(recorder.Ended(), 1)
				s.Equal(tc.wantSpan, recorder.Ended()[0].Name())
				s.Equal(tc.spanErr, recorder.Ended()[0].Status().Description)

				return
			}
			s.Require().Len(entries, 1, "one entry for each rollback")
			got := entries[0]
			s.Equal(tc.wantEntry.Actor, got.Actor)
			s.Equal(tc.wantEntry.User, got.User)
			s.Equal(tc.wantEntry.Action, got.Action)
			s.Equal(tc.wantEntry.Target, got.Target)
			s.Equal(tc.wantEntry.ResponseCode, got.ResponseCode)
			s.Equal(tc.wantEntry.RequestSummary, got.RequestSummary)
			s.Require().Len(recorder.Ended(), spans)
			span := recorder.Ended()[0]
			s.Equal(tc.wantSpan, span.Name())
			if tc.confirm != nil {
				s.Equal("unreachable", span.Status().Description)
			}
			if tc.spanErr != "" {
				s.Equal(tc.spanErr, span.Status().Description)
			}
		})
	}
}

// errNoLog marks a case whose controller keeps no audit log.
var errNoLog = errors.New("no audit log")

func (s *PendingPublicTestSuite) TestWatchFails() {
	s.Run("when the responses cannot be watched, it is an error", func() {
		s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "responses.>").Return(nil, errors.New("down"))
		s.ErrorContains(s.jobs.ConfirmPending(context.Background()), "watch the responses: down")
	})
}

func (s *PendingPublicTestSuite) TestDefaultConfirm() {
	s.Run("when the confirm is sent, it is a modify job of the pending category", func() {
		var stored []byte
		s.nc.EXPECT().KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).AnyTimes().
			DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
				stored = v

				return 1, nil
			})
		s.nc.EXPECT().KVKeys(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
		s.nc.EXPECT().
			Publish(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(errors.New("no stream"))
		err := client.ExportDefaultConfirmFn(context.Background(), s.jobs, "m-web-1", "job-2")
		s.ErrorContains(err, "no stream")
		var envelope struct {
			Payload []byte `json:"payload"`
		}
		s.Require().NoError(json.Unmarshal(stored, &envelope))
		s.Contains(string(envelope.Payload), `"type":"pending.confirm"`,
			"the agent reads the category from the type")
	})
}

func TestPendingPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(PendingPublicTestSuite))
}
