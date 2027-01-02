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
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AgentPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	jobsClient     *client.Client
	ctx            context.Context
	mockNC         *jobmocks.MockNATSClient
	pub            pki.PublicKey
	priv           pki.PrivateKey
}

func (s *AgentPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()

	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
	}
	var err error
	s.jobsClient, err = newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
	s.mockNC = jobmocks.NewMockNATSClient(s.mockCtrl)
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.pub, s.priv = pub, priv
}

func (s *AgentPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *AgentPublicTestSuite) TearDownSubTest() {
	client.ResetSigningMarshalFn()
}

func (s *AgentPublicTestSuite) TestWriteStatusEvent() {
	tests := []struct {
		name     string
		jobID    string
		event    types.AgentJobStatus
		hostname string
		// machineID is the machine of the client, or empty for the default.
		machineID    string
		data         map[string]interface{}
		kvError      error
		setupMocks   func()
		validateFunc func(error)
	}{
		{
			name:     "successful status event with data",
			jobID:    "job-123",
			event:    "started",
			hostname: "agent-1",
			data:     map[string]interface{}{"key": "value", "count": 42},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "successful status event without data",
			jobID:    "job-456",
			event:    "completed",
			hostname: "agent-2",
			data:     nil,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "hostname with special characters",
			jobID:    "job-789",
			event:    "failed",
			hostname: "agent.host-name@domain.com",
			data:     map[string]interface{}{"error": "timeout"},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "KV put error",
			jobID:    "job-error",
			event:    "started",
			hostname: "agent-1",
			data:     map[string]interface{}{"key": "value"},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("kv connection failed"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to write status event")
			},
		},
		{
			name:     "empty job ID",
			jobID:    "",
			event:    "started",
			hostname: "agent-1",
			data:     map[string]interface{}{"key": "value"},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:       "unmarshalable data",
			jobID:      "job-marshal",
			event:      "started",
			hostname:   "agent-1",
			data:       map[string]interface{}{"fn": make(chan int)},
			setupMocks: func() {},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to marshal status event")
			},
		},
		{
			name:      "the key has the machine ID m1 and the event has the hostname",
			jobID:     "j1",
			event:     "started",
			hostname:  "web-01",
			machineID: "m1",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
						return strings.HasPrefix(key, "status.j1.started.m1.")
					}), gomock.Cond(func(value []byte) bool {
						var event map[string]any
						s.Require().NoError(json.Unmarshal(value, &event))

						return event["hostname"] == "web-01"
					})).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "a host with the same hostname and the machine ID m2 writes its own key",
			jobID:     "j1",
			event:     "started",
			hostname:  "web-01",
			machineID: "m2",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
						return strings.HasPrefix(key, "status.j1.started.m2.")
					}), gomock.Cond(func(value []byte) bool {
						var event map[string]any
						s.Require().NoError(json.Unmarshal(value, &event))

						return event["hostname"] == "web-01"
					})).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.machineID != "" {
				s.jobsClient.SetMachineID(tt.machineID)
			}
			tt.setupMocks()

			tt.validateFunc(
				s.jobsClient.WriteStatusEvent(s.ctx, tt.jobID, tt.event, tt.hostname, tt.data),
			)
		})
	}
}

func (s *AgentPublicTestSuite) TestWriteJobResponse() {
	tests := []struct {
		name         string
		jobID        string
		hostname     string
		responseData []byte
		status       types.AgentJobStatus
		errorMsg     string
		errorCode    job.ErrorCode
		changed      *bool
		steps        []types.Step
		truncated    bool
		kvError      error
		// wantMarker is the marker of a pending change that the agent
		// writes after the result, and markerErr the answer of its write.
		wantMarker   string
		markerErr    error
		validateFunc func(error)
	}{
		{
			name:         "when the change is pending, the agent writes its marker after the result, by its machine ID",
			jobID:        "job-pending",
			hostname:     "agent.host-name@domain.com",
			responseData: []byte(`{"changed": true}`),
			status:       "pending",
			wantMarker:   "pending.job-pending.m1",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// The reporter of the agent writes the pending result again
			// when NATS answers, which can be after the job timeout: no
			// request waits for it, and its marker is still written.
			name:         "when the reporter writes a pending result after the job timeout, it writes the marker too",
			jobID:        "job-late",
			hostname:     "agent-1",
			responseData: []byte(`{"changed": true}`),
			status:       "pending",
			errorMsg:     "pending: the rescue rolls the change back at 2026-12-11T10:01:30Z unless the controller confirms it",
			wantMarker:   "pending.job-late.m1",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "when the marker of a pending change does not write, the result fails, so the agent writes the two again",
			jobID:        "job-pending",
			hostname:     "agent-1",
			responseData: []byte(`{"changed": true}`),
			status:       "pending",
			wantMarker:   "pending.job-pending.m1",
			markerErr:    errors.New("storage failure"),
			validateFunc: func(err error) {
				s.EqualError(
					err,
					"failed to store the marker of the pending change: storage failure",
				)
			},
		},
		{
			name:         "when a pending result does not write, no marker is written",
			jobID:        "job-pending",
			hostname:     "agent-1",
			responseData: []byte(`{"changed": true}`),
			status:       "pending",
			kvError:      errors.New("storage failure"),
			validateFunc: func(err error) {
				s.ErrorContains(err, "failed to store job response")
			},
		},
		{
			name:         "successful job response completed",
			jobID:        "job-123",
			hostname:     "agent-1",
			responseData: []byte(`{"result": "success", "count": 42}`),
			status:       "completed",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "successful job response with error",
			jobID:        "job-456",
			hostname:     "agent-2",
			responseData: []byte(`{"error": "processing failed"}`),
			status:       "failed",
			errorMsg:     "job execution failed",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "when the failure has a cause, the stored response keeps its code",
			jobID:        "job-404",
			hostname:     "agent-2",
			responseData: []byte{},
			status:       "failed",
			errorMsg:     `user "nobody": not found`,
			errorCode:    job.ErrorCodeNotFound,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "when the host cut a list, the stored response says truncated",
			jobID:        "job-cut",
			hostname:     "agent-1",
			responseData: []byte(`[{"name":"nginx"}]`),
			status:       "completed",
			truncated:    true,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "the steps of the method are stored with the response",
			jobID:        "job-steps",
			hostname:     "agent-1",
			responseData: []byte(`{"changed": true}`),
			status:       "completed",
			steps: []types.Step{{
				Behavior: "netplan", Method: "update",
				Steps: []types.Step{{Behavior: "managedfile", Method: "update"}},
			}},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "empty response data",
			jobID:        "job-789",
			hostname:     "agent-3",
			responseData: []byte{},
			status:       "completed",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "hostname with special characters",
			jobID:        "job-special",
			hostname:     "agent.host-name@domain.com",
			responseData: []byte(`{"data": "test"}`),
			status:       "completed",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "KV put error",
			jobID:        "job-error",
			hostname:     "agent-1",
			responseData: []byte(`{"result": "success"}`),
			status:       "completed",
			kvError:      errors.New("storage failure"),
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to store job response")
			},
		},
		{
			name:     "large response data",
			jobID:    "job-large",
			hostname: "agent-1",
			responseData: []byte(
				`{"data": "large_data_payload_with_repeated_content_` + strings.Repeat(
					"x",
					500,
				) + `"}`,
			),
			status: "completed",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// The key has the machine ID of the agent, not its hostname.
			s.jobsClient.SetMachineID("m1")
			var stored job.Response
			result := s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
					return strings.HasPrefix(key, "responses."+tt.jobID+".m1.")
				}), gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, value []byte) (uint64, error) {
					// The agent stores its response signed.
					var envelope job.SignedEnvelope
					s.Require().NoError(json.Unmarshal(value, &envelope))
					s.Require().NoError(json.Unmarshal(envelope.Payload, &stored))
					return uint64(0), tt.kvError
				})
			if tt.wantMarker != "" {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", tt.wantMarker, []byte("{}")).
					Return(uint64(1), tt.markerErr).
					After(result)
			}

			tt.validateFunc(s.jobsClient.WriteJobResponse(
				s.ctx,
				tt.jobID,
				tt.hostname,
				tt.responseData,
				tt.status,
				tt.errorMsg,
				tt.errorCode,
				tt.changed,
				tt.steps,
				tt.truncated,
			))
			s.Equal(tt.jobID, stored.JobID)
			s.Equal(tt.truncated, stored.Truncated)
			s.Equal(tt.steps, stored.Steps, "the steps are in what the KV holds")
			s.Equal(
				tt.errorCode,
				stored.ErrorCode,
				"the controller reads the cause from the stored response",
			)
		})
	}

	signer, _ := newSigner(gomock.NewController(s.T()))

	withPKISignerTests := []struct {
		name         string
		jobID        string
		hostname     string
		responseData []byte
		status       types.AgentJobStatus
		errorMsg     string
		changed      *bool
		setup        func(*jobmocks.MockNATSClient)
		validateFunc func(error)
	}{
		{
			name:         "when PKI signer signs response before KV write",
			jobID:        "job-pki-123",
			hostname:     "agent-1",
			responseData: []byte(`{"result": "signed"}`),
			status:       "completed",
			setup: func(nats *jobmocks.MockNATSClient) {
				nats.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "when PKI signer and KV write fails",
			jobID:        "job-pki-456",
			hostname:     "agent-2",
			responseData: []byte(`{"result": "fail"}`),
			status:       "completed",
			setup: func(nats *jobmocks.MockNATSClient) {
				nats.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("storage failure"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to store job response")
			},
		},
		{
			name:         "when signing fails nothing is written",
			jobID:        "job-sign-fail",
			hostname:     "agent-1",
			responseData: []byte(`{"result": "test"}`),
			status:       "completed",
			setup: func(_ *jobmocks.MockNATSClient) {
				client.SetSigningMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal error")
				})
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to sign response")
			},
		},
	}

	for _, tt := range withPKISignerTests {
		s.Run(tt.name, func() {
			mockNATS := jobmocks.NewMockNATSClient(s.mockCtrl)

			opts := &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				PKISigner:  signer,
			}
			pkiClient, err := client.New(slog.Default(), mockNATS, opts)
			s.Require().NoError(err)

			tt.setup(mockNATS)

			tt.validateFunc(pkiClient.WriteJobResponse(
				s.ctx,
				tt.jobID,
				tt.hostname,
				tt.responseData,
				tt.status,
				tt.errorMsg,
				"",
				tt.changed,
				nil,
				false,
			))
		})
	}
}

func (s *AgentPublicTestSuite) TestConsumeJobs() {
	tests := []struct {
		name          string
		streamName    string
		consumerName  string
		handler       natsclient.JetStreamMessageHandler
		opts          *natsclient.ConsumeOptions
		consumeError  error
		invokeHandler bool
		validateFunc  func(error)
	}{
		{
			name:         "handler invoked per message",
			streamName:   "test-stream",
			consumerName: "test-consumer",
			handler: func(_ context.Context, _ jetstream.Msg) error {
				return nil
			},
			invokeHandler: true,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "successful job consumption with options",
			streamName:   "jobs-stream",
			consumerName: "agent-consumer",
			handler: func(_ context.Context, _ jetstream.Msg) error {
				return nil
			},
			opts: &natsclient.ConsumeOptions{
				MaxInFlight: 5,
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "NATS consume error",
			streamName:   "test-stream",
			consumerName: "test-consumer",
			handler: func(_ context.Context, _ jetstream.Msg) error {
				return nil
			},
			consumeError: errors.New("stream not found"),
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "stream not found")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.invokeHandler {
				s.mockNATSClient.EXPECT().
					Consume(gomock.Any(), tt.streamName, tt.consumerName, gomock.Any(), tt.opts).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						handlerFn natsclient.JetStreamMessageHandler,
						_ *natsclient.ConsumeOptions,
					) error {
						return handlerFn(context.Background(), nil)
					})
			} else {
				s.mockNATSClient.EXPECT().
					Consume(gomock.Any(), tt.streamName, tt.consumerName, gomock.Any(), tt.opts).
					Return(tt.consumeError)
			}

			tt.validateFunc(s.jobsClient.ConsumeJobs(
				s.ctx,
				tt.streamName,
				tt.consumerName,
				tt.handler,
				tt.opts,
			))
		})
	}
}

func (s *AgentPublicTestSuite) TestGetJobData() {
	tests := []struct {
		name         string
		jobKey       string
		setupMocks   func()
		validateFunc func([]byte, error)
	}{
		{
			name:   "successful get job data",
			jobKey: "jobs.job-123",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`{"test": "data"}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(mockEntry, nil)
			},
			validateFunc: func(data []byte, err error) {
				s.NoError(err)
				// The job as the controller wrote it: the agent verifies it.
				s.Equal(controllerSigned([]byte(`{"test": "data"}`)), data)
			},
		},
		{
			name:   "job not found error",
			jobKey: "jobs.nonexistent",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.nonexistent").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ []byte, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to get job data for key jobs.nonexistent")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			tt.validateFunc(s.jobsClient.GetJobData(s.ctx, tt.jobKey))
		})
	}
}

func (s *AgentPublicTestSuite) TestHasJobResponse() {
	tests := []struct {
		name         string
		jobID        string
		machineID    string
		setupMocks   func()
		validateFunc func(bool, error)
	}{
		{
			name:      "when a response exists for the machine of this agent",
			jobID:     "job-1",
			machineID: "m1",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.m1.>").
					Return([]string{
						"responses.job-1.m1.1700000000000000000",
					}, nil)
			},
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.True(got)
			},
		},
		{
			name:      "when no response exists for this agent",
			jobID:     "job-2",
			machineID: "m1",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-2.m1.>").
					Return([]string{}, nil)
			},
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.False(got)
			},
		},
		{
			name:      "when the machine ID needs sanitizing for the key filter",
			jobID:     "job-3",
			machineID: "m.one",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-3.m_one.>").
					Return([]string{}, nil)
			},
			validateFunc: func(got bool, err error) {
				s.NoError(err)
				s.False(got)
			},
		},
		{
			name:      "when the KV listing fails",
			jobID:     "job-4",
			machineID: "m1",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-4.m1.>").
					Return(nil, errors.New("kv unavailable"))
			},
			validateFunc: func(got bool, err error) {
				s.Error(err)
				s.False(got)
				s.Contains(err.Error(), "failed to check for existing job response")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			s.jobsClient.SetMachineID(tt.machineID)
			got, err := s.jobsClient.HasJobResponse(s.ctx, tt.jobID)
			tt.validateFunc(got, err)
		})
	}
}

func (s *AgentPublicTestSuite) TestCreateOrUpdateConsumer() {
	refused := errors.New("deliver policy can not be updated")
	cfg := jetstream.ConsumerConfig{
		Durable:       "test-consumer",
		DeliverPolicy: jetstream.DeliverNewPolicy,
	}
	existing := func(policy jetstream.DeliverPolicy) *jetstream.ConsumerInfo {
		return &jetstream.ConsumerInfo{Config: jetstream.ConsumerConfig{
			DeliverPolicy: policy, MaxWaiting: 512,
		}}
	}
	// shared is the consumer of _any, which sets its max waiting.
	shared := cfg
	shared.MaxWaiting = 10000
	// lower is the config of an agent with a lower max waiting than the
	// consumer has, and kept is that config with the value of the consumer.
	lower := cfg
	lower.MaxWaiting = 100
	kept := cfg
	kept.MaxWaiting = 512

	tests := []struct {
		name         string
		withStore    bool
		config       *jetstream.ConsumerConfig
		setupMocks   func(store *jobmocks.MockConsumerStore)
		validateFunc func(error)
	}{
		{
			name: "successful consumer creation",
			setupMocks: func(_ *jobmocks.MockConsumerStore) {
				s.mockNATSClient.EXPECT().
					ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "consumer creation error without a consumer store",
			setupMocks: func(_ *jobmocks.MockConsumerStore) {
				s.mockNATSClient.EXPECT().
					ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
					Return(errors.New("consumer creation failed"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "consumer creation failed")
			},
		},
		{
			name:      "when the deliver policy changed the consumer is made again",
			withStore: true,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
						Return(refused),
					store.EXPECT().
						ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
						Return(existing(jetstream.DeliverAllPolicy), nil),
					store.EXPECT().
						ConsumerDelete(gomock.Any(), "test-stream", "test-consumer").
						Return(nil),
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
						Return(nil),
				)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the max waiting is higher the consumer is made again",
			withStore: true,
			config:    &shared,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", shared).
						Return(errors.New("max waiting can not be updated")),
					store.EXPECT().
						ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
						Return(existing(jetstream.DeliverNewPolicy), nil),
					store.EXPECT().
						ConsumerDelete(gomock.Any(), "test-stream", "test-consumer").
						Return(nil),
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", shared).
						Return(nil),
				)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the max waiting of the consumer is higher the consumer keeps it",
			withStore: true,
			config:    &lower,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", lower).
						Return(errors.New("max waiting can not be updated")),
					store.EXPECT().
						ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
						Return(existing(jetstream.DeliverNewPolicy), nil),
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", kept).
						Return(nil),
				)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the deliver policy changed the new consumer keeps the higher max waiting",
			withStore: true,
			config:    &lower,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", lower).
						Return(refused),
					store.EXPECT().
						ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
						Return(existing(jetstream.DeliverAllPolicy), nil),
					store.EXPECT().
						ConsumerDelete(gomock.Any(), "test-stream", "test-consumer").
						Return(nil),
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", kept).
						Return(nil),
				)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the consumer is made again and the create fails",
			withStore: true,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
						Return(refused),
					store.EXPECT().
						ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
						Return(existing(jetstream.DeliverAllPolicy), nil),
					store.EXPECT().
						ConsumerDelete(gomock.Any(), "test-stream", "test-consumer").
						Return(nil),
					s.mockNATSClient.EXPECT().
						ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
						Return(errors.New("create failed")),
				)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "create failed")
			},
		},
		{
			name:      "when the delete of the old consumer fails",
			withStore: true,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				s.mockNATSClient.EXPECT().
					ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
					Return(refused)
				store.EXPECT().
					ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
					Return(existing(jetstream.DeliverAllPolicy), nil)
				store.EXPECT().
					ConsumerDelete(gomock.Any(), "test-stream", "test-consumer").
					Return(errors.New("delete failed"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"delete consumer test-consumer to change its deliver policy or max waiting",
				)
				s.ErrorContains(err, "delete failed")
			},
		},
		{
			name:      "when the deliver policy is the same the error is returned",
			withStore: true,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				s.mockNATSClient.EXPECT().
					ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
					Return(errors.New("max consumers"))
				store.EXPECT().
					ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
					Return(existing(jetstream.DeliverNewPolicy), nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "max consumers")
			},
		},
		{
			name:      "when the consumer lookup fails the error is returned",
			withStore: true,
			setupMocks: func(store *jobmocks.MockConsumerStore) {
				s.mockNATSClient.EXPECT().
					ConsumerCreateOrUpdate(gomock.Any(), "test-stream", cfg).
					Return(errors.New("max consumers"))
				store.EXPECT().
					ConsumerInfo(gomock.Any(), "test-stream", "test-consumer").
					Return(nil, jetstream.ErrConsumerNotFound)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "max consumers")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockConsumerStore(s.mockCtrl)
			jobsClient := s.jobsClient
			if tt.withStore {
				var err error
				jobsClient, err = newTrusted(s.mockNATSClient, &client.Options{
					JobsBucket: "jobs",
					Consumers:  store,
				})
				s.Require().NoError(err)
			}
			tt.setupMocks(store)

			config := cfg
			if tt.config != nil {
				config = *tt.config
			}
			tt.validateFunc(jobsClient.CreateOrUpdateConsumer(s.ctx, "test-stream", config))
		})
	}
}

func (s *AgentPublicTestSuite) TestSanitizeKeyForNATS() {
	tests := []struct {
		name         string
		input        string
		validateFunc func(string)
	}{
		{
			name:  "valid characters only",
			input: "validKey123",
			validateFunc: func(got string) {
				s.Equal("validKey123", got)
			},
		},
		{
			name:  "alphanumeric with underscores and hyphens",
			input: "valid_key-123",
			validateFunc: func(got string) {
				s.Equal("valid_key-123", got)
			},
		},
		{
			name:  "hostname with dots",
			input: "server.example.com",
			validateFunc: func(got string) {
				s.Equal("server_example_com", got)
			},
		},
		{
			name:  "hostname with special characters",
			input: "agent.host-name@domain.com",
			validateFunc: func(got string) {
				s.Equal("agent_host-name_domain_com", got)
			},
		},
		{
			name:  "email-like string",
			input: "user@domain.com",
			validateFunc: func(got string) {
				s.Equal("user_domain_com", got)
			},
		},
		{
			name:  "string with spaces",
			input: "agent node 1",
			validateFunc: func(got string) {
				s.Equal("agent_node_1", got)
			},
		},
		{
			name:  "string with mixed special characters",
			input: "agent#1!@#$%^&*()",
			validateFunc: func(got string) {
				s.Equal("agent_1__________", got)
			},
		},
		{
			name:  "empty string",
			input: "",
			validateFunc: func(got string) {
				s.Equal("", got)
			},
		},
		{
			name:  "only special characters",
			input: "!@#$%^&*()",
			validateFunc: func(got string) {
				s.Equal("__________", got)
			},
		},
		{
			name:  "path-like string",
			input: "/path/to/resource",
			validateFunc: func(got string) {
				s.Equal("_path_to_resource", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := client.ExportSanitizeKeyForNATS(tt.input)
			tt.validateFunc(got)
		})
	}
}

// newClientWithAllKVs creates a client with the registry, facts, and state
// buckets that it names. An empty name is a bucket that is not configured.
func (s *AgentPublicTestSuite) newClientWithAllKVs(
	registryBucket string,
	factsBucket string,
	stateBucket string,
) *client.Client {
	opts := &client.Options{
		Timeout:        30 * time.Second,
		JobsBucket:     "jobs",
		RegistryBucket: registryBucket,
		FactsBucket:    factsBucket,
		StateBucket:    stateBucket,
	}
	if stateBucket != "" {
		// The drain flags are in the reconcile bucket, beside the state.
		opts.ConfigBucket = "reconcile"
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
	return c
}

// agentRegistrationJSON returns valid agent registration JSON for the given hostname.
func agentRegistrationJSON(
	hostname string,
) []byte {
	return agentRegistrationJSONWithMachineID(hostname, "abc123")
}

// agentRegistrationJSONWithMachineID returns valid agent registration JSON
// with a specific machine ID.
func agentRegistrationJSONWithMachineID(
	hostname, machineID string,
) []byte {
	return []byte(fmt.Sprintf(
		`{"machine_id":%q,"hostname":%q,"registered_at":"2026-01-01T00:00:00Z"}`,
		machineID, hostname,
	))
}

// factsRegistrationJSON returns valid facts registration JSON with sample data.
func factsRegistrationJSON() []byte {
	facts := types.Facts{
		Architecture:     "x86_64",
		KernelVersion:    "5.15.0",
		CPUCount:         4,
		FQDN:             "server1.example.com",
		ServiceMgr:       "systemd",
		PackageMgr:       "apt",
		PrimaryInterface: "eth0",
		Facts:            map[string]any{"os_family": "debian"},
	}
	data, _ := json.Marshal(facts)
	return data
}

func (s *AgentPublicTestSuite) TestListAgents() {
	tests := []struct {
		name         string
		setupClient  func() *client.Client
		expectedErr  string
		validateFunc func([]job.AgentInfo)
	}{
		{
			name: "when there is no registry bucket returns error",
			setupClient: func() *client.Client {
				// s.jobsClient has no registryKV configured
				return s.jobsClient
			},
			expectedErr: "agent registry not configured",
		},
		{
			name: "when Keys returns non-empty error returns error",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return(nil, errors.New("connection refused"))
				return s.newClientWithAllKVs("registry", "", "")
			},
			expectedErr: "failed to list registry keys",
		},
		{
			name: "when the registry is empty returns empty slice",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{}, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Empty(agents)
			},
		},
		{
			name: "when key does not start with agents. prefix skips it",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"controllers.api", "agents.server1"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(entry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal("server1", agents[0].Hostname)
			},
		},
		{
			name: "when the agent reports the SHA-256 of its binary, the info has it",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.server1"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte(`{"machine_id":"abc123",` +
					`"hostname":"server1","binary_sha256":"9b74"}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(entry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Require().Len(agents, 1)
				s.Equal("9b74", agents[0].BinarySHA256)
			},
		},
		{
			name: "when the agent reports its extensions and gohai, the info has them",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.server1"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte(`{"machine_id":"abc123",` +
					`"hostname":"server1","gohai_version":"v1.33.0","extensions":[{` +
					`"name":"acme.backup","kind":"behavior","module":"github.com/acme/osapi-backup",` +
					`"module_version":"v0.4.0","sum":"h1:a="}]}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(entry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Require().Len(agents, 1)
				s.Equal("v1.33.0", agents[0].GohaiVersion)
				s.Equal([]types.Extension{{
					Name: "acme.backup", Kind: types.ExtensionBehavior,
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:a=",
				}}, agents[0].Extensions)
			},
		},
		{
			name: "when Get fails for a key continues to next",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.server1", "agents.server2"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, jetstream.ErrKeyNotFound)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server2"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server2").
					Return(entry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal("server2", agents[0].Hostname)
			},
		},
		{
			name: "when Get fails with an error other than not found returns error",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.server1", "agents.server2"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, errors.New("nats: timeout"))
				return s.newClientWithAllKVs("registry", "", "")
			},
			expectedErr: "read agent registration agents.server1: nats: timeout",
		},
		{
			name: "when unmarshal fails for a key continues to next",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.server1", "agents.server2"}, nil)
				badEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				badEntry.EXPECT().Value().Return([]byte("not-valid-json"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(badEntry, nil)
				goodEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				goodEntry.EXPECT().Value().Return(agentRegistrationJSON("server2"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server2").
					Return(goodEntry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal("server2", agents[0].Hostname)
			},
		},
		{
			name: "when drain flag set and not applied overlays state to Draining",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(drainEntry(s.mockCtrl), nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal(types.AgentDraining, agents[0].State)
			},
		},
		{
			name: "when the drain flag cannot be read keeps the reported state",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, errors.New("nats: timeout"))

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal(types.AgentReady, agents[0].State)
			},
		},
		{
			name: "when facts available merges into agent info",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				regEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				regEntry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(regEntry, nil)

				factsEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				factsEntry.EXPECT().Value().Return(factsRegistrationJSON())
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "facts", "facts.abc123").
					Return(factsEntry, nil)

				return s.newClientWithAllKVs("registry", "facts", "")
			},
			validateFunc: func(agents []job.AgentInfo) {
				s.Len(agents, 1)
				s.Equal("x86_64", agents[0].Architecture)
				s.Equal("5.15.0", agents[0].KernelVersion)
				s.Equal(4, agents[0].CPUCount)
				s.Equal("server1.example.com", agents[0].FQDN)
				s.Equal("systemd", agents[0].ServiceMgr)
				s.Equal("apt", agents[0].PackageMgr)
				s.Equal("eth0", agents[0].PrimaryInterface)
				s.NotNil(agents[0].Facts)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := tt.setupClient()

			agents, err := c.ListAgents(s.ctx)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				s.Nil(agents)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(agents)
				}
			}
		})
	}

	labeled := func(labels map[string]string) job.AgentRegistration {
		reg := s.base()
		reg.Labels = labels

		return reg
	}
	joined := func(labels map[string]string) func(*jobmocks.MockAgentKeyStore) {
		return func(st *jobmocks.MockAgentKeyStore) {
			st.EXPECT().
				LookupAgentKey(gomock.Any(), "machine-001").
				Return(&client.AgentKey{
					MachineID:  "machine-001",
					Hostname:   "web-01",
					PublicKey:  s.pub,
					JoinLabels: labels,
				}, nil)
		}
	}
	web := map[string]string{"group": "web"}
	db := map[string]string{"group": "db"}
	trustTests := []struct {
		name         string
		reg          func() job.AgentRegistration
		setupStore   func(*jobmocks.MockAgentKeyStore)
		noStore      bool
		config       []byte
		validateFunc func(job.AgentInfo)
	}{
		{
			name: "the labels of the join count, and a label that only the agent reports selects nothing",
			reg: func() job.AgentRegistration {
				return s.signed(labeled(map[string]string{"group": "db", "env": "prod"}))
			},
			setupStore: joined(web),
			validateFunc: func(a job.AgentInfo) {
				s.Equal(web, a.Labels)
				s.Equal(map[string]string{"group": "db", "env": "prod"}, a.ReportedLabels)
			},
		},
		{
			name:       "a label of the controller's config wins over the label of the join",
			reg:        func() job.AgentRegistration { return s.signed(labeled(db)) },
			setupStore: joined(web),
			config: signedConfig(
				"machine-001", job.AgentConfig{Version: 1, Labels: db}, testControllerPriv,
			),
			validateFunc: func(a job.AgentInfo) {
				s.Equal(db, a.Labels)
				s.Nil(a.ReportedLabels)
			},
		},
		{
			name: "a key of the join that the controller's config removes does not count",
			reg: func() job.AgentRegistration {
				return s.signed(labeled(map[string]string{"group": "web", "track": "t26"}))
			},
			setupStore: joined(web),
			config: signedConfig("machine-001", job.AgentConfig{
				Version: 2, Labels: map[string]string{"track": "t26"},
				RemovedLabels: []string{"group"},
			}, testControllerPriv),
			validateFunc: func(a job.AgentInfo) {
				s.Equal(map[string]string{"track": "t26"}, a.Labels)
				s.Equal(web, a.ReportedLabels)
			},
		},
		{
			name:       "when the controller's config does not read, no label counts",
			reg:        func() job.AgentRegistration { return s.signed(labeled(web)) },
			setupStore: joined(web),
			config:     []byte("{"),
			validateFunc: func(a job.AgentInfo) {
				s.Nil(a.Labels)
				s.Equal(web, a.ReportedLabels)
			},
		},
		{
			name:       "a registration that the admitted key did not sign has no label that counts",
			reg:        func() job.AgentRegistration { return labeled(web) },
			setupStore: joined(web),
			validateFunc: func(a job.AgentInfo) {
				s.Nil(a.Labels)
				s.Equal(web, a.ReportedLabels)
			},
		},
		{
			name: "a registration signed by the stored key is authoritative",
			reg:  func() job.AgentRegistration { return s.signed(s.base()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: s.pub,
					}, nil)
			},
			validateFunc: func(a job.AgentInfo) {
				s.True(a.Verified)
				s.True(a.KeyStored)
			},
		},
		{
			name: "an unsigned registration is not authoritative",
			reg:  func() job.AgentRegistration { return s.base() },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: s.pub,
					}, nil)
			},
			validateFunc: func(a job.AgentInfo) {
				s.False(a.Verified)
				s.False(a.Signed)
				s.True(a.KeyStored, "the key is stored; the registration just is not signed")
			},
		},
		{
			name: "a registration signed by another key is not authoritative",
			reg:  func() job.AgentRegistration { return s.signed(s.base()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				other, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: other,
					}, nil)
			},
			validateFunc: func(a job.AgentInfo) {
				s.False(a.Verified)
			},
		},
		{
			name: "an agent with no stored key is visible but not authoritative",
			reg:  func() job.AgentRegistration { return s.signed(s.base()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseKeyUnknown)
			},
			validateFunc: func(a job.AgentInfo) {
				s.False(a.Verified)
				s.False(a.KeyStored)
				s.Equal("web-01", a.Hostname, "still listed, so a rollout can be staged")
			},
		},
		{
			name: "an unreadable store never yields an authoritative registration",
			reg:  func() job.AgentRegistration { return s.signed(s.base()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseStoreUnavailable)
			},
			validateFunc: func(a job.AgentInfo) {
				s.False(a.Verified)
			},
		},
		{
			name: "a signed registration with a new hostname is not authoritative, and a read renames nothing",
			reg: func() job.AgentRegistration {
				reg := s.base()
				reg.Hostname = "web-02"

				return s.signed(reg)
			},
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: s.pub,
					}, nil)
				st.EXPECT().RenameAgentKey(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
				st.EXPECT().RefuseHeldHostname(gomock.Any(), "machine-001", "web-02").Return(nil)
			},
			validateFunc: func(a job.AgentInfo) {
				s.True(a.Signed)
				s.Empty(a.HostnameHeldBy)
				s.False(a.Verified)
				s.True(a.KeyStored)
			},
		},
		{
			name: "a signed registration with the hostname of a different machine names that machine",
			reg: func() job.AgentRegistration {
				reg := s.base()
				reg.Hostname = "web-02"

				return s.signed(reg)
			},
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: s.pub,
					}, nil)
				st.EXPECT().RefuseHeldHostname(gomock.Any(), "machine-001", "web-02").
					Return(&job.HostnameHeldError{Hostname: "web-02", MachineID: "machine-002"})
			},
			validateFunc: func(a job.AgentInfo) {
				s.True(a.Signed)
				s.False(a.Verified)
				s.Equal("machine-002", a.HostnameHeldBy)
			},
		},
		{
			name:    "with no store wired no registration is trusted",
			reg:     func() job.AgentRegistration { return s.base() },
			noStore: true,
			validateFunc: func(a job.AgentInfo) {
				s.False(a.Verified)
				s.False(a.KeyStored)
			},
		},
	}

	for _, tt := range trustTests {
		s.Run(tt.name, func() {
			s.mockNC = jobmocks.NewMockNATSClient(s.mockCtrl)
			reg := tt.reg()
			s.registry(reg)

			c, err := client.New(slog.Default(), s.mockNC, &client.Options{
				Timeout:        30 * time.Second,
				JobsBucket:     "jobs",
				RegistryBucket: "registry",
				ConfigBucket:   "config",
				StreamName:     "JOBS",
			})
			s.Require().NoError(err)
			c.SetPKISigner(testSigner{})
			var config jetstream.KeyValueEntry
			configErr := jetstream.ErrKeyNotFound
			if tt.config != nil {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(tt.config)
				config, configErr = entry, nil
			}
			s.mockNC.EXPECT().
				KVGet(gomock.Any(), "config", "agent-config.machine-001").
				Return(config, configErr).
				AnyTimes()
			// The drain flag is in the same bucket.
			s.mockNC.EXPECT().
				KVGet(gomock.Any(), "config", "drain.machine-001").
				Return(nil, jetstream.ErrKeyNotFound).
				AnyTimes()

			if !tt.noStore {
				store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
				tt.setupStore(store)
				c.SetAgentKeyStore(store)
			}

			agents, err := c.ListAgents(s.ctx)
			s.Require().NoError(err)
			s.Require().Len(agents, 1)

			tt.validateFunc(agents[0])
		})
	}
}

func (s *AgentPublicTestSuite) TestGetAgent() {
	tests := []struct {
		name         string
		target       string
		setupClient  func() *client.Client
		expectedErr  string
		validateFunc func(*job.AgentInfo)
	}{
		{
			name:   "when there is no registry bucket returns error",
			target: "server1",
			setupClient: func() *client.Client {
				return s.jobsClient
			},
			expectedErr: "agent registry not configured",
		},
		{
			name:   "when direct machine ID lookup succeeds",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal("server1", info.Hostname)
				s.Equal("abc123", info.MachineID)
			},
		},
		{
			name:   "when the registration has pending changes the info has their count",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte(
					`{"machine_id":"abc123","hostname":"server1","pending_changes":2}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Require().NotNil(info)
				s.Equal(new(2), info.PendingChanges)
			},
		},
		{
			name:   "when the registration has the ledger of the migrations the info has its rows",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte(
					`{"machine_id":"abc123","hostname":"server1","migrations":[{"name":"move-key",` +
						`"number":1,"module":"github.com/osapi-io/osapi",` +
						`"time":"2026-12-30T10:00:00Z","build":"v0.4.0","result":"ok"}]}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Require().NotNil(info)
				s.Require().Len(info.Migrations, 1)
				s.Equal("move-key", info.Migrations[0].Name)
				s.Equal("ok", info.Migrations[0].Result)
			},
		},
		{
			name:   "when unmarshal fails on direct lookup returns error",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("not-valid-json"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)
				return s.newClientWithAllKVs("registry", "", "")
			},
			expectedErr: "failed to unmarshal agent registration",
		},
		{
			name:   "when hostname fallback finds agent",
			target: "server1",
			setupClient: func() *client.Client {
				// Direct lookup fails (server1 is not a machine ID key).
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, jetstream.ErrKeyNotFound)
				// Fallback: ListAgents scans all keys.
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				// overlayDrainState in ListAgents
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				// GetAgentTimeline for hostname fallback
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal("server1", info.Hostname)
				s.Equal("abc123", info.MachineID)
			},
		},
		{
			name:   "when hostname fallback finds no match returns error",
			target: "nonexistent",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.nonexistent").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			expectedErr: "agent nonexistent: not found",
		},
		{
			name:   "when hostname fallback ListAgents fails returns error",
			target: "server1",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return(nil, errors.New("connection refused"))
				return s.newClientWithAllKVs("registry", "", "")
			},
			expectedErr: "connection refused",
		},
		{
			name:   "when the registry read fails returns the error, not a missing agent",
			target: "server1",
			setupClient: func() *client.Client {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, errors.New("nats: timeout"))
				return s.newClientWithAllKVs("registry", "", "")
			},
			expectedErr: "read agent server1: nats: timeout",
		},
		{
			name:   "when timeline available sets timeline on direct lookup",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				timelineEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: time.Now(),
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				timelineEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				timelineEntry.EXPECT().Value().Return(timelineEvent)

				// overlayDrainState: no drain flag
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				// GetAgentTimeline: returns one key
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{"timeline.abc123.drain.1000000000"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.abc123.drain.1000000000").
					Return(timelineEntry, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal("server1", info.Hostname)
				s.Len(info.Timeline, 1)
				s.Equal("drain", info.Timeline[0].Event)
			},
		},
		{
			name:   "when the timeline does not read returns the error",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return(nil, errors.New("nats down"))

				return s.newClientWithAllKVs("registry", "", "state")
			},
			expectedErr: `agent abc123: list timeline keys for "server1": nats down`,
		},
		{
			name:   "when drain flag set and not applied state is Draining",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(drainEntry(s.mockCtrl), nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal(types.AgentDraining, info.State)
			},
		},
		{
			name:   "when facts available merges into agent info",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				factsEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				factsEntry.EXPECT().Value().Return(factsRegistrationJSON())
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "facts", "facts.abc123").
					Return(factsEntry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "facts", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal("x86_64", info.Architecture)
				s.Equal("5.15.0", info.KernelVersion)
				s.Equal(4, info.CPUCount)
				s.Equal("server1.example.com", info.FQDN)
			},
		},
		{
			name:   "when timeline available on hostname fallback sets timeline",
			target: "server1",
			setupClient: func() *client.Client {
				// Direct lookup fails (server1 is not a machine ID).
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.server1").
					Return(nil, jetstream.ErrKeyNotFound)
				// ListAgents scan.
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents.abc123"}, nil)
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				timelineEvent, err := json.Marshal(job.TimelineEvent{
					Timestamp: time.Now(),
					Event:     "drain",
					Hostname:  "server1",
					Message:   "drain requested",
				})
				s.Require().NoError(err)
				timelineEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				timelineEntry.EXPECT().Value().Return(timelineEvent)

				// overlayDrainState in ListAgents.
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				// GetAgentTimeline for hostname fallback.
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{"timeline.abc123.drain.1000000000"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "state", "timeline.abc123.drain.1000000000").
					Return(timelineEntry, nil)

				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Equal("server1", info.Hostname)
				s.Len(info.Timeline, 1)
				s.Equal("drain", info.Timeline[0].Event)
			},
		},
		{
			name:   "when two machines report the name, it is the machine that holds it",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-001": "web-02", "machine-002": "web-01"}, nil,
					s.machine("machine-001", "web-01"), s.machine("machine-002", "web-01"),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-002", info.MachineID)
			},
		},
		{
			name:   "when the machine that holds the name is offline, a renamed host is not its agent",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-001": "web-02", "machine-002": "web-01"}, nil,
					s.machine("machine-001", "web-01"),
				)
			},
			expectedErr: "agent web-01: not found: machine machine-002 holds the name and has no " +
				"registration with it, and machine machine-001 reports it too; use the machine ID",
		},
		{
			name:   "when the machine that holds the name is offline, a pending machine is not its agent",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-002": "web-01"}, nil,
					unsigned(s.machine("machine-001", "web-01"), types.AgentPending),
				)
			},
			expectedErr: "agent web-01: not found: machine machine-002 holds the name",
		},
		{
			name:   "when a host has a held name, its machine ID names it",
			target: "machine-001",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-001": "web-02", "machine-002": "web-01"}, nil,
					s.machine("machine-001", "web-01"),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-001", info.MachineID)
			},
		},
		{
			name:   "when a signed machine ID is also the hostname of a different machine, it is its own",
			target: "machine-001",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-001": "web-02", "machine-002": "machine-001"}, nil,
					s.machine("machine-001", "web-01"), s.machine("machine-002", "machine-001"),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-001", info.MachineID)
			},
		},
		{
			name:   "when a pending machine has the hostname as its machine ID, it is the admitted machine",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-002": "web-01"}, nil,
					unsigned(s.machine("web-01", "web-03"), types.AgentPending),
					s.machine("machine-002", "web-01"),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-002", info.MachineID)
			},
		},
		{
			name:   "when the machine that holds the name is not verified, it is still its agent",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					map[string]string{"machine-001": "web-02", "machine-002": "web-01"}, nil,
					s.machine("machine-001", "web-01"),
					unsigned(s.machine("machine-002", "web-01"), types.AgentReady),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-002", info.MachineID)
			},
		},
		{
			name:   "when no machine holds the name, it is the lowest machine ID that is not pending",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					nil, nil,
					unsigned(s.machine("machine-001", "web-01"), types.AgentPending),
					unsigned(s.machine("machine-003", "web-01"), types.AgentReady),
					unsigned(s.machine("machine-002", "web-01"), types.AgentReady),
				)
			},
			validateFunc: func(info *job.AgentInfo) {
				s.Equal("machine-002", info.MachineID)
			},
		},
		{
			name:   "when the admitted machines cannot be read returns the error",
			target: "web-01",
			setupClient: func() *client.Client {
				return s.newClientWithMachines(
					nil, errors.New("nats: timeout"),
					unsigned(s.machine("machine-001", "web-01"), types.AgentReady),
				)
			},
			expectedErr: "nats: timeout",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := tt.setupClient()

			info, err := c.GetAgent(s.ctx, tt.target)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				s.Nil(info)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(info)
				}
			}
		})
	}
}

func (s *AgentPublicTestSuite) TestMergeFacts() {
	tests := []struct {
		name         string
		setupClient  func() *client.Client
		target       string
		expectedErr  string
		validateFunc func(*job.AgentInfo)
	}{
		{
			name:   "when there is no facts bucket does nothing",
			target: "abc123",
			setupClient: func() *client.Client {
				// No factsKV: mergeFacts is a no-op.
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)
				return s.newClientWithAllKVs("registry", "", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Empty(info.Architecture)
				s.Empty(info.KernelVersion)
			},
		},
		{
			name:   "when factsKV Get fails does nothing",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "facts", "facts.abc123").
					Return(nil, jetstream.ErrKeyNotFound)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "facts", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Empty(info.Architecture)
			},
		},
		{
			name:   "when factsKV returns invalid JSON does nothing",
			target: "abc123",
			setupClient: func() *client.Client {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "registry", "agents.abc123").
					Return(entry, nil)

				factsEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				factsEntry.EXPECT().Value().Return([]byte("not-valid-json"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "facts", "facts.abc123").
					Return(factsEntry, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)

				return s.newClientWithAllKVs("registry", "facts", "state")
			},
			validateFunc: func(info *job.AgentInfo) {
				s.NotNil(info)
				s.Empty(info.Architecture)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := tt.setupClient()

			info, err := c.GetAgent(s.ctx, tt.target)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(info)
				}
			}
		})
	}
}

func TestAgentPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentPublicTestSuite))
}

// The keys of the tests: the controller's, which signs each job record,
// and the agents', which signs each response.
var (
	testControllerPub, testControllerPriv, _ = pki.GenerateKey()
	testAgentPub, testAgentPriv, _           = pki.GenerateKey()
)

// testSigner signs with the controller's key, and verifies a record with
// it, as the controller's job client does.
type testSigner struct{}

func (testSigner) SignContext(
	_ context.Context,
	data []byte,
) ([]byte, error) {
	return pki.Sign(testControllerPriv, data), nil
}

func (testSigner) Fingerprint() string { return "SHA256:test-controller" }

func (testSigner) ControllerPublicKey() pki.PublicKey { return testControllerPub }

func (testSigner) StoredRecordKeys() []pki.PublicKey {
	return []pki.PublicKey{testControllerPub}
}

// testAgentKeys is the admission store of the tests: each machine ID
// m-<hostname> is an agent admitted as <hostname>, with testAgentPub.
type testAgentKeys struct{}

func (testAgentKeys) RenameAgentKey(
	context.Context,
	string,
	string,
) error {
	return nil
}

func (testAgentKeys) RefuseHeldHostname(
	context.Context,
	string,
	string,
) error {
	return nil
}

func (testAgentKeys) LookupAgentKey(
	_ context.Context,
	machineID string,
) (*client.AgentKey, error) {
	return &client.AgentKey{
		MachineID: machineID,
		Hostname:  strings.TrimPrefix(machineID, "m-"),
		PublicKey: testAgentPub,
	}, nil
}

// trust gives c the keys of the controller, as the controller sets them at
// startup: the admission store, and a signer when opts names none.
func trust(
	c *client.Client,
	opts *client.Options,
) {
	if opts == nil || opts.PKISigner == nil {
		c.SetPKISigner(testSigner{})
	}
	c.SetAgentKeyStore(testAgentKeys{})
}

// envelope is payload signed with priv, from machineID.
func envelope(
	priv pki.PrivateKey,
	machineID string,
	payload []byte,
) []byte {
	data, _ := json.Marshal(job.SignedEnvelope{
		Payload:     payload,
		Signature:   pki.Sign(priv, payload),
		Fingerprint: "SHA256:test",
		MachineID:   machineID,
	})

	return data
}

// agentSigned is the response resp, as the agent writes it at key,
// responses.<job>.<host>.<time>: signed, from m-<hostname>, or from the
// machine_id that resp names. The job and the hostname are the ones of the
// key, unless resp names its own. A watch has
// no host in its pattern, responses.<job>.>, so there a response with no
// hostname is from the machine m-.
func agentSigned(
	key string,
	resp []byte,
) []byte {
	parts := strings.Split(key, ".")
	hostname := strings.TrimSuffix(parts[2], ">")
	var r map[string]any
	if json.Unmarshal(resp, &r) != nil {
		return envelope(testAgentPriv, "m-"+hostname, resp)
	}
	if _, ok := r["job_id"]; !ok {
		r["job_id"] = parts[1]
		resp, _ = json.Marshal(r)
	}
	if name, ok := r["hostname"].(string); ok {
		hostname = name
	}
	machineID := "m-" + hostname
	if id, ok := r["machine_id"].(string); ok {
		machineID = id
	}

	return envelope(testAgentPriv, machineID, resp)
}

// controllerSigned is the job record as the controller writes it.
func controllerSigned(
	record []byte,
) []byte {
	return envelope(testControllerPriv, "", record)
}

// signingNATS is the NATS of the tests, with each value signed as the
// controller and the agents write it: a job record (jobs.<id>) by the
// controller, a response (responses.*) by its agent. The tests give the
// mock plain JSON. It is the second exception of CONTRIBUTING's Test
// doubles: it wraps the generated mock with a real implementation of the
// behavior under test, signatures from the key pairs that the test makes.
type signingNATS struct {
	*jobmocks.MockNATSClient
}

// signed is the entry of key with its value signed as its writer signs it.
type signedEntry struct {
	jetstream.KeyValueEntry
	sign func([]byte) []byte
}

// Value is the value of the entry, signed. A value that a test gives as a
// signed envelope already is the value as the test wrote it.
func (e signedEntry) Value() []byte {
	value := e.KeyValueEntry.Value()
	var env job.SignedEnvelope
	if json.Unmarshal(value, &env) == nil && len(env.Signature) > 0 {
		return value
	}

	return e.sign(value)
}

func signerOf(
	key string,
) func([]byte) []byte {
	switch {
	case strings.HasPrefix(key, "jobs."):
		return controllerSigned
	case strings.HasPrefix(key, "responses."):
		return func(resp []byte) []byte { return agentSigned(key, resp) }
	default:
		return nil
	}
}

func (n signingNATS) KVGet(
	ctx context.Context,
	bucket string,
	key string,
) (jetstream.KeyValueEntry, error) {
	entry, err := n.MockNATSClient.KVGet(ctx, bucket, key)
	if sign := signerOf(key); entry != nil && sign != nil {
		return signedEntry{KeyValueEntry: entry, sign: sign}, err
	}

	return entry, err
}

func (n signingNATS) KVWatch(
	ctx context.Context,
	bucket string,
	pattern string,
	opts ...jetstream.WatchOpt,
) (<-chan jetstream.KeyValueEntry, error) {
	in, err := n.MockNATSClient.KVWatch(ctx, bucket, pattern, opts...)
	sign := signerOf(pattern)
	if in == nil || sign == nil {
		return in, err
	}
	out := make(chan jetstream.KeyValueEntry, cap(in))
	go func() {
		defer close(out)
		for e := range in {
			if e == nil {
				out <- nil

				continue
			}
			out <- signedEntry{KeyValueEntry: e, sign: sign}
		}
	}()

	return out, err
}

// newTrusted is a job client of the controller on nc: it signs, verifies,
// and reads the values of nc as its writers signed them.
func newTrusted(
	nc *jobmocks.MockNATSClient,
	opts *client.Options,
) (*client.Client, error) {
	c, err := client.New(slog.Default(), signingNATS{nc}, opts)
	if err == nil {
		trust(c, opts)
	}

	return c, err
}

// registry makes the registry bucket hold exactly this registration.
func (s *AgentPublicTestSuite) registry(
	reg job.AgentRegistration,
) {
	s.T().Helper()

	data, err := json.Marshal(reg)
	s.Require().NoError(err)

	s.mockNC.EXPECT().
		KVKeys(gomock.Any(), "registry").
		Return([]string{"agents." + reg.MachineID}, nil)

	entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
	entry.EXPECT().Value().Return(data)
	s.mockNC.EXPECT().
		KVGet(gomock.Any(), "registry", "agents."+reg.MachineID).
		Return(entry, nil)
}

func (s *AgentPublicTestSuite) signed(
	reg job.AgentRegistration,
) job.AgentRegistration {
	s.T().Helper()

	reg.Signature = pki.Sign(s.priv, job.RegistrationSigningBytes(&reg))

	return reg
}

func (s *AgentPublicTestSuite) base() job.AgentRegistration {
	return job.AgentRegistration{
		MachineID:    "machine-001",
		Hostname:     "web-01",
		State:        "Ready",
		RegisteredAt: time.Now(),
	}
}

// machine is a registration of the machine id with hostname, that the admitted
// key signed.
func (s *AgentPublicTestSuite) machine(
	id string,
	hostname string,
) job.AgentRegistration {
	reg := s.base()
	reg.MachineID, reg.Hostname = id, hostname

	return s.signed(reg)
}

// unsigned is reg with no signature, in state.
func unsigned(
	reg job.AgentRegistration,
	state types.AgentState,
) job.AgentRegistration {
	reg.Signature, reg.State = nil, state

	return reg
}

// newClientWithMachines is a client whose registry has regs, in their order,
// and whose store has the hostname of each admitted machine by its ID. The
// store answers storeErr for a name that no machine holds.
func (s *AgentPublicTestSuite) newClientWithMachines(
	admitted map[string]string,
	storeErr error,
	regs ...job.AgentRegistration,
) *client.Client {
	s.T().Helper()

	nc := jobmocks.NewMockNATSClient(s.mockCtrl)
	entries := map[string]jetstream.KeyValueEntry{}
	keys := make([]string, 0, len(regs))
	for _, r := range regs {
		data, err := json.Marshal(r)
		s.Require().NoError(err)
		entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(data).AnyTimes()
		keys = append(keys, "agents."+r.MachineID)
		entries["agents."+r.MachineID] = entry
	}
	nc.EXPECT().KVKeys(gomock.Any(), "registry").Return(keys, nil).AnyTimes()
	nc.EXPECT().KVGet(gomock.Any(), "registry", gomock.Any()).
		DoAndReturn(func(_ context.Context, _, key string) (jetstream.KeyValueEntry, error) {
			if e, ok := entries[key]; ok {
				return e, nil
			}

			return nil, jetstream.ErrKeyNotFound
		}).AnyTimes()

	store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
	store.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id string) (*client.AgentKey, error) {
			hostname, ok := admitted[id]
			if !ok {
				return nil, client.ErrResponseKeyUnknown
			}

			return &client.AgentKey{MachineID: id, Hostname: hostname, PublicKey: s.pub}, nil
		}).AnyTimes()
	store.EXPECT().RefuseHeldHostname(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id, name string) error {
			for holder, hostname := range admitted {
				if holder != id && (holder == name || hostname == name) {
					return &job.HostnameHeldError{Hostname: name, MachineID: holder}
				}
			}

			return storeErr
		}).AnyTimes()

	c, err := client.New(slog.Default(), nc, &client.Options{
		Timeout:        30 * time.Second,
		JobsBucket:     "jobs",
		RegistryBucket: "registry",
		StreamName:     "JOBS",
	})
	s.Require().NoError(err)
	c.SetAgentKeyStore(store)

	return c
}

// auditLog is an audit writer that keeps each entry that the client writes
// in entries, and answers err.
func auditLog(
	ctrl *gomock.Controller,
	entries *[]audit.Entry,
	err error,
) *auditmocks.MockWriter {
	w := auditmocks.NewMockWriter(ctrl)
	w.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			*entries = append(*entries, e)

			return err
		}).
		AnyTimes()

	return w
}

// TestFollowHostname is a host whose hostname changed: its record follows a
// registration that its key signed, unless another admitted machine holds
// the name, online or offline (GHSA-j73r). A rename that an agent reported, with
// no request, is an audit entry as the machine (osapi-io/osapi#1453).
func (s *AgentPublicTestSuite) TestFollowHostname() {
	renamed := func() job.AgentRegistration {
		reg := s.base()
		reg.Hostname = "web-02"

		return s.signed(reg)
	}
	record := func(machineID, hostname string) *client.AgentKey {
		return &client.AgentKey{MachineID: machineID, Hostname: hostname, PublicKey: s.pub}
	}
	encode := func(reg job.AgentRegistration) []byte {
		data, err := json.Marshal(reg)
		s.Require().NoError(err)

		return data
	}
	tests := []struct {
		name string
		// value is the value of the key in the registry.
		value        func() []byte
		getErr       error
		setupStore   func(*jobmocks.MockAgentKeyStore)
		noStore      bool
		noRegistry   bool
		auditErr     error
		wantErr      error
		wantErrText  string
		validateFunc func([]audit.Entry)
	}{
		{
			name:  "when no other machine holds the new name, the record follows it, audited",
			value: func() []byte { return encode(renamed()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil).AnyTimes()
				st.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "web-02").Return(nil)
			},
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 1)
				s.Equal(audit.ActorAgent, entries[0].Actor)
				s.Equal("machine-001", entries[0].User)
				s.Equal("agent.rename", entries[0].Action)
				s.Equal("hostname changed from web-01 to web-02", entries[0].RequestSummary)
			},
		},
		{
			name:     "when the audit log fails, the rename stands",
			value:    func() []byte { return encode(renamed()) },
			auditErr: errors.New("stream down"),
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil).AnyTimes()
				st.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "web-02").Return(nil)
			},
			validateFunc: func(entries []audit.Entry) { s.Len(entries, 1) },
		},
		{
			// The holder is offline: it has no entry in the registry, which
			// holds only the machines that are online. The store reads the
			// admitted records, so the registry is not read.
			name:  "when another admitted machine holds the name, also offline, the claim is refused",
			value: func() []byte { return encode(renamed()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil).AnyTimes()
				st.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "web-02").
					Return(fmt.Errorf("%w: web-02 is the hostname of machine-002",
						job.ErrHostnameHeld))
			},
			wantErr:      job.ErrHostnameHeld,
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:  "when the record cannot be renamed, it is the error",
			value: func() []byte { return encode(renamed()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil).AnyTimes()
				st.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "web-02").
					Return(errors.New("kv: down"))
			},
			wantErrText:  "record the new hostname of machine-001: kv: down",
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name: "when a registration is not signed by the machine's key, nothing follows",
			value: func() []byte {
				reg := s.base()
				reg.Hostname = "web-02"

				return encode(reg)
			},
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil)
			},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:  "when the hostname did not change, nothing follows",
			value: func() []byte { return encode(s.signed(s.base())) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(record("machine-001", "web-01"), nil)
			},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:  "when the machine has no record, nothing follows",
			value: func() []byte { return encode(renamed()) },
			setupStore: func(st *jobmocks.MockAgentKeyStore) {
				st.EXPECT().LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseKeyUnknown)
			},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:         "when the key does not decode, nothing follows",
			value:        func() []byte { return []byte("not json") },
			setupStore:   func(*jobmocks.MockAgentKeyStore) {},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:         "when the key is gone, nothing follows",
			getErr:       jetstream.ErrKeyNotFound,
			setupStore:   func(*jobmocks.MockAgentKeyStore) {},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:         "when the registry cannot be read, it is the error",
			getErr:       errors.New("nats: down"),
			setupStore:   func(*jobmocks.MockAgentKeyStore) {},
			wantErrText:  "read the registration agents.web-01: nats: down",
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:         "when the client has no store, it follows nothing",
			noStore:      true,
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
		{
			name:         "when the client has no registry, it follows nothing",
			noRegistry:   true,
			setupStore:   func(*jobmocks.MockAgentKeyStore) {},
			validateFunc: func(entries []audit.Entry) { s.Empty(entries) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mockCtrl = gomock.NewController(s.T())
			s.mockNC = jobmocks.NewMockNATSClient(s.mockCtrl)
			opts := &client.Options{
				Timeout:        30 * time.Second,
				JobsBucket:     "jobs",
				RegistryBucket: "registry",
				StreamName:     "JOBS",
			}
			if tc.noRegistry {
				opts.RegistryBucket = ""
			}
			c, err := client.New(slog.Default(), s.mockNC, opts)
			s.Require().NoError(err)
			if !tc.noStore {
				store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
				tc.setupStore(store)
				c.SetAgentKeyStore(store)
			}
			var entries []audit.Entry
			c.SetAudit(auditLog(s.mockCtrl, &entries, tc.auditErr))
			if tc.value != nil || tc.getErr != nil {
				var entry jetstream.KeyValueEntry
				if tc.value != nil {
					e := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
					e.EXPECT().Value().Return(tc.value()).AnyTimes()
					entry = e
				}
				s.mockNC.EXPECT().KVGet(gomock.Any(), "registry", "agents.web-01").
					Return(entry, tc.getErr)
			}

			err = c.FollowHostname(s.ctx, "agents.web-01")

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.wantErrText != "":
				s.EqualError(err, tc.wantErrText)
			default:
				s.NoError(err)
			}
			tc.validateFunc(entries)
		})
	}
}

// drainEntry is the entry of the drain flag of a person.
func drainEntry(
	ctrl *gomock.Controller,
) *jobmocks.MockKeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(ctrl)
	e.EXPECT().Value().Return([]byte("1")).AnyTimes()

	return e
}
