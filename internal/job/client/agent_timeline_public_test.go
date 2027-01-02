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
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
)

type AgentTimelinePublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	ctx            context.Context
}

func (s *AgentTimelinePublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()
}

func (s *AgentTimelinePublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *AgentTimelinePublicTestSuite) newClientWithState() *client.Client {
	opts := &client.Options{
		Timeout:     30 * time.Second,
		JobsBucket:  "jobs",
		StateBucket: "state",
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	return c
}

func (s *AgentTimelinePublicTestSuite) newClientWithoutState() *client.Client {
	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	return c
}

func (s *AgentTimelinePublicTestSuite) TestWriteAgentTimelineEvent() {
	tests := []struct {
		name       string
		hostname   string
		event      string
		message    string
		useState   bool
		marshalErr bool
		// signErr is a signer that cannot sign, as a signer process that is
		// gone.
		signErr      error
		setupMocks   func(*jobmocks.MockNATSClient)
		validateFunc func(error)
	}{
		{
			name:     "when write succeeds stores timeline event",
			hostname: "server1",
			event:    "drain",
			message:  "node marked for drain",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "state", gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context, _ string,
						key string,
						data []byte,
					) (uint64, error) {
						s.Contains(key, "timeline.machine_001.drain.")

						r, err := record.Open(data, "state", key, "machine_001")
						s.Require().NoError(err)
						s.NoError(r.Verify([]pki.PublicKey{testControllerPub}))
						var te job.TimelineEvent
						s.NoError(json.Unmarshal(r.Value, &te))
						s.Equal("drain", te.Event)
						s.Equal("server1", te.Hostname)
						s.Equal("node marked for drain", te.Message)
						s.Equal(job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}, te.Actor)
						s.NotZero(te.Timestamp)

						return 1, nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when KV put fails returns error",
			hostname: "server1",
			event:    "drain",
			message:  "drain requested",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "state", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("kv connection failed"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "write timeline event")
			},
		},
		{
			name:     "when there is no state bucket returns error",
			hostname: "server1",
			event:    "drain",
			message:  "drain requested",
			useState: false,
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "agent state bucket not configured")
			},
		},
		{
			name:     "when the signer cannot sign, no event is written",
			hostname: "server1",
			event:    "drain",
			message:  "drain requested",
			useState: true,
			signErr:  errors.New("signer gone"),
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"write timeline event: sign the record timeline.machine_001.drain.",
				)
				s.ErrorContains(err, "signer gone")
			},
		},
		{
			name:       "when json marshal fails returns error",
			hostname:   "server1",
			event:      "drain",
			message:    "drain requested",
			useState:   true,
			marshalErr: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				// No KV expectations: marshal fails before Put.
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "marshal timeline event")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var jobsClient *client.Client
			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				jobsClient = s.newClientWithState()
			} else {
				jobsClient = s.newClientWithoutState()
			}

			if tt.marshalErr {
				jobsClient.JSONMarshalFn = func(_ any) ([]byte, error) {
					return nil, errors.New("marshal failed")
				}
			}
			if tt.signErr != nil {
				signer := jobmocks.NewMockPKISigner(s.mockCtrl)
				signer.EXPECT().SignContext(gomock.Any(), gomock.Any()).Return(nil, tt.signErr)
				jobsClient.SetPKISigner(signer)
			}

			tt.validateFunc(jobsClient.WriteAgentTimelineEvent(
				s.ctx,
				"machine-001",
				tt.hostname,
				tt.event,
				tt.message,
				job.Actor{Kind: job.ActorUser, Name: "ops@example.com"},
			))
		})
	}
}

func (s *AgentTimelinePublicTestSuite) TestGetAgentTimeline() {
	now := time.Now()
	earlier := now.Add(-10 * time.Minute)
	later := now.Add(10 * time.Minute)

	tests := []struct {
		name          string
		hostname      string
		useState      bool
		setupMocks    func(*jobmocks.MockNATSClient)
		expectError   bool
		errorMsg      string
		expectedCount int
		validateFunc  func([]job.TimelineEvent)
	}{
		{
			name:     "when events exist returns sorted events",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return([]string{
						"timeline.machine_001.drain.1000000000",
						"timeline.machine_001.undrain.2000000000",
					}, nil)

				drainEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: later,
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				entry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry1.EXPECT().Value().Return(drainEvent)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.drain.1000000000").
					Return(entry1, nil)

				undrainEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: earlier,
					Event:     "undrain",
					Hostname:  "server1",
					Message:   "undrain requested",
				})
				s.Require().NoError(err)
				entry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry2.EXPECT().Value().Return(undrainEvent)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.undrain.2000000000").
					Return(entry2, nil)
			},
			expectedCount: 2,
			validateFunc: func(events []job.TimelineEvent) {
				// Should be sorted by timestamp (earlier first)
				s.Equal("undrain", events[0].Event)
				s.Equal("drain", events[1].Event)
			},
		},
		{
			name:     "when the bucket is empty returns an empty timeline",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return([]string{}, nil)
			},
			expectedCount: 0,
		},
		{
			name:     "when the bucket cannot be read the failure is reported",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return(nil, errors.New("nats: connection closed"))
			},
			expectError: true,
			// An agent with no history and a backend nobody can read are not the
			// same answer.
			errorMsg: "list timeline keys",
		},
		{
			name:        "when there is no state bucket returns error",
			hostname:    "server1",
			useState:    false,
			expectError: true,
			errorMsg:    "agent state bucket not configured",
		},
		{
			name:     "when Get fails for a key skips it",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return([]string{
						"timeline.machine_001.drain.1000000000",
						"timeline.machine_001.undrain.2000000000",
					}, nil)

				drainEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: now,
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				entry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry1.EXPECT().Value().Return(drainEvent)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.drain.1000000000").
					Return(entry1, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.undrain.2000000000").
					Return(nil, errors.New("key not found"))
			},
			expectedCount: 1,
			validateFunc: func(events []job.TimelineEvent) {
				s.Equal("drain", events[0].Event)
			},
		},
		{
			name:     "when unmarshal fails for a key skips it",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return([]string{
						"timeline.machine_001.drain.1000000000",
						"timeline.machine_001.undrain.2000000000",
					}, nil)

				drainEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: now,
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				entry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry1.EXPECT().Value().Return(drainEvent)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.drain.1000000000").
					Return(entry1, nil)

				entry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry2.EXPECT().Value().Return([]byte("invalid json"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.undrain.2000000000").
					Return(entry2, nil)
			},
			expectedCount: 1,
			validateFunc: func(events []job.TimelineEvent) {
				s.Equal("drain", events[0].Event)
			},
		},
		{
			name:     "when listed asks the server for this agent's timeline keys only",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.machine_001.>").
					Return([]string{
						"timeline.machine_001.drain.1000000000",
					}, nil)

				drainEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: now,
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				entry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry1.EXPECT().Value().Return(drainEvent)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.machine_001.drain.1000000000").
					Return(entry1, nil)
			},
			expectedCount: 1,
			validateFunc: func(events []job.TimelineEvent) {
				s.Equal("server1", events[0].Hostname)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var jobsClient *client.Client
			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				jobsClient = s.newClientWithState()
			} else {
				jobsClient = s.newClientWithoutState()
			}

			events, err := jobsClient.GetAgentTimeline(s.ctx, "machine-001", tt.hostname)

			if tt.expectError {
				s.Error(err)
				s.Contains(err.Error(), tt.errorMsg)
			} else {
				s.NoError(err)
				s.Len(events, tt.expectedCount)
				if tt.validateFunc != nil {
					tt.validateFunc(events)
				}
			}
		})
	}
}

func (s *AgentTimelinePublicTestSuite) TestTimelineEvents() {
	now := time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC)
	event := func(name string, at time.Time) []byte {
		data, err := json.Marshal(job.TimelineEvent{Timestamp: at, Event: name, Hostname: "web-01"})
		s.Require().NoError(err)

		return data
	}
	// read makes the value of key the event name at at.
	read := func(key, name string, at time.Time) {
		entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(event(name, at))
		s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "state", key).Return(entry, nil)
	}
	keys := []string{"timeline.m1.started.100", "timeline.m2.drain.300", "timeline.m1.stopped.200"}

	tests := []struct {
		name       string
		noState    bool
		before     int64
		take       int
		setupMocks func()
		wantErr    string
		want       []job.TimelineEvent
	}{
		{
			name: "when each agent has events, each comes newest first with its machine ID",
			take: 3,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return(keys, nil)
				read("timeline.m2.drain.300", "drain", now.Add(2*time.Minute))
				read("timeline.m1.stopped.200", "stopped", now.Add(time.Minute))
				read("timeline.m1.started.100", "started", now)
			},
			want: []job.TimelineEvent{
				{
					Timestamp: now.Add(2 * time.Minute),
					Event:     "drain",
					Hostname:  "web-01",
					MachineID: "m2",
				},
				{
					Timestamp: now.Add(time.Minute),
					Event:     "stopped",
					Hostname:  "web-01",
					MachineID: "m1",
				},
				{Timestamp: now, Event: "started", Hostname: "web-01", MachineID: "m1"},
			},
		},
		{
			name:   "when before is set, it reads only the older events, and stops when fn stops",
			before: 300,
			take:   1,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return(keys, nil)
				read("timeline.m1.stopped.200", "stopped", now.Add(time.Minute))
			},
			want: []job.TimelineEvent{
				{
					Timestamp: now.Add(time.Minute),
					Event:     "stopped",
					Hostname:  "web-01",
					MachineID: "m1",
				},
			},
		},
		{
			name: "when an event is gone since the list, it is skipped",
			take: 3,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return([]string{"timeline.m1.started.100", "timeline.m1.bad", "timeline.m2.x.y"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.m1.started.100").
					Return(nil, jetstream.ErrKeyNotFound)
			},
		},
		{
			name: "when an event is not JSON, it is skipped",
			take: 3,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return([]string{"timeline.m1.started.100"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("{"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.m1.started.100").
					Return(entry, nil)
			},
		},
		{
			name: "when an event does not read, it is the error",
			take: 3,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return([]string{"timeline.m1.started.100"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.m1.started.100").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "read the timeline event timeline.m1.started.100: nats down",
		},
		{
			name: "when the keys do not read, it is the error",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.>").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "list the timeline keys: nats down",
		},
		{
			name:    "when the client has no state bucket, it is an error",
			noState: true,
			wantErr: "agent state bucket not configured",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := s.newClientWithState()
			if tt.noState {
				c = s.newClientWithoutState()
			}
			if tt.setupMocks != nil {
				tt.setupMocks()
			}

			var got []job.TimelineEvent
			err := c.TimelineEvents(s.ctx, tt.before, func(te job.TimelineEvent) bool {
				got = append(got, te)

				return len(got) < tt.take
			})

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

func TestAgentTimelinePublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentTimelinePublicTestSuite))
}
