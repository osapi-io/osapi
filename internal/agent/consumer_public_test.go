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

package agent_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentmocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job/mocks"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ConsumerPublicTestSuite struct {
	suite.Suite

	mockCtrl      *gomock.Controller
	mockJobClient *mocks.MockJobClient
	testAgent     *agent.Agent
}

func (s *ConsumerPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)
	s.testAgent = s.newAgent(s.mockCtrl, s.mockJobClient)
}

// newAgent is an agent of the suite's configuration on jobClient.
func (s *ConsumerPublicTestSuite) newAgent(
	ctrl *gomock.Controller,
	jobClient *mocks.MockJobClient,
) *agent.Agent {
	appConfig := config.Config{
		NATS: config.NATS{
			Stream: config.NATSStream{
				Name: "test-stream",
			},
		},
		Agent: config.AgentConfig{
			Hostname: "test-agent",
			MaxJobs:  5,
			Consumer: config.AgentConsumer{
				AckWait:       "30s",
				BackOff:       []string{"1s", "2s"},
				MaxDeliver:    3,
				MaxAckPending: 10,
				ReplayPolicy:  "instant",
			},
		},
	}

	return newTestAgent(newTestAgentParams{
		appConfig:       appConfig,
		jobClient:       jobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(ctrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(ctrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(ctrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(ctrl),
		processProvider: processMocks.NewDefaultMockProvider(ctrl),
	})
}

func (s *ConsumerPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *ConsumerPublicTestSuite) TestConsumerNamePrefix() {
	tests := []struct {
		name         string
		consumerName string
		validateFunc func(result string)
	}{
		{
			name:         "when consumer name is configured returns name with underscore",
			consumerName: "my-consumer",
			validateFunc: func(result string) {
				s.Equal("my-consumer_", result)
			},
		},
		{
			name:         "when consumer name is empty returns empty string",
			consumerName: "",
			validateFunc: func(result string) {
				s.Equal("", result)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := agent.GetAgentAppConfig(s.testAgent)
			cfg.Agent.Consumer.Name = tt.consumerName
			agent.SetAgentAppConfig(s.testAgent, cfg)

			result := agent.ExportConsumerNamePrefix(s.testAgent)
			tt.validateFunc(result)
		})
	}
}

func (s *ConsumerPublicTestSuite) TestConsumeJobs() {
	createFailed := errors.New("consumer creation failed")

	tests := []struct {
		name      string
		kinds     []types.JobType
		machineID string
		labels    map[string]string
		// create answers the n-th create, from 0.
		create func(n int) error
		// A row with subjects runs the consumers on a NATS server with
		// nats-client and maxJobs. It publishes three jobs to each subject,
		// and counts the jobs that run at once: each job holds its place in
		// HasJobResponse until the row releases it.
		maxJobs  int
		subjects []string
		// most is the most jobs of each kind that ran at once.
		validateFunc func(created map[string][]string, consumes int, most map[string]int)
	}{
		{
			name:      "when the kind is query it consumes the jobs of _any, _all and its machine ID",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "test-agent",
			create:    func(int) error { return nil },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				// Each agent shares the consumer of _any, so its name has no
				// machine ID. The agent's own has only the machine ID.
				s.Equal(map[string][]string{
					"query_any":        {"jobs.query._any"},
					"query_test_agent": {"jobs.query._all", "jobs.query.host.test_agent"},
				}, created)
				s.Equal(2, consumes)
			},
		},
		{
			name:      "when the kind is modify it consumes the modify jobs",
			kinds:     []types.JobType{types.JobTypeModify},
			machineID: "test-agent",
			create:    func(int) error { return nil },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Equal(map[string][]string{
					"modify_any":        {"jobs.modify._any"},
					"modify_test_agent": {"jobs.modify._all", "jobs.modify.host.test_agent"},
				}, created)
				s.Equal(2, consumes)
			},
		},
		{
			name:      "when the machine ID is empty it still consumes the jobs of _any, _all and its host",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "",
			create:    func(int) error { return nil },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Len(created, 2)
				s.Equal([]string{"jobs.query._all", "jobs.query.host."}, created["query_"])
				s.Equal(2, consumes)
			},
		},
		{
			name:      "when a label has three segments it filters on each prefix",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "test-agent",
			labels:    map[string]string{"group": "web.dev.us-east"},
			create:    func(int) error { return nil },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Len(created, 2)
				s.Equal([]string{
					"jobs.query._all",
					"jobs.query.host.test_agent",
					"jobs.query.label.group.web",
					"jobs.query.label.group.web.dev",
					"jobs.query.label.group.web.dev.us-east",
				}, created["query_test_agent"])
				s.Equal(2, consumes)
			},
		},
		{
			name:      "when two labels sanitize to the same text it filters on each, by key",
			kinds:     []types.JobType{types.JobTypeModify},
			machineID: "test-agent",
			labels:    map[string]string{"b": "web-dev", "a": "web.dev"},
			create:    func(int) error { return nil },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Equal([]string{
					"jobs.modify._all",
					"jobs.modify.host.test_agent",
					"jobs.modify.label.a.web",
					"jobs.modify.label.a.web.dev",
					"jobs.modify.label.b.web-dev",
				}, created["modify_test_agent"])
				s.Equal(2, consumes)
			},
		},
		{
			name:      "when each create fails it consumes nothing",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "test-agent",
			create:    func(int) error { return createFailed },
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Len(created, 2)
				s.Zero(consumes)
			},
		},
		{
			name:      "when one create succeeds it consumes only that consumer",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "test-agent",
			create: func(n int) error {
				if n == 0 {
					return nil
				}

				return createFailed
			},
			validateFunc: func(created map[string][]string, consumes int, _ map[string]int) {
				s.Len(created, 2)
				s.Equal(1, consumes)
			},
		},
		{
			name: "when jobs of _any and of the agent come at once, the agent runs " +
				"max_jobs of them",
			kinds:     []types.JobType{types.JobTypeQuery},
			machineID: "test-agent",
			maxJobs:   2,
			subjects:  []string{"jobs.query._any", "jobs.query.host.test_agent"},
			validateFunc: func(_ map[string][]string, _ int, most map[string]int) {
				s.Equal(map[string]int{"query": 2}, most)
			},
		},
		{
			name: "when the reads use each place, a change still runs: each kind has " +
				"its own limit",
			kinds:     []types.JobType{types.JobTypeQuery, types.JobTypeModify},
			machineID: "test-agent",
			maxJobs:   1,
			subjects: []string{
				"jobs.query._any", "jobs.query.host.test_agent",
				"jobs.modify._any", "jobs.modify.host.test_agent",
			},
			validateFunc: func(_ map[string][]string, _ int, most map[string]int) {
				s.Equal(map[string]int{"query": 1, "modify": 1}, most)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var nc *natsclient.Client
			if tt.subjects != nil {
				port := freePort(s.T())
				srv, err := server.New(context.Background(), slog.New(slog.DiscardHandler),
					config.NATS{
						Server: config.NATSServer{
							Host: "127.0.0.1", Port: port, StoreDir: s.T().TempDir(),
							Auth: config.NATSServerAuth{Type: "none"},
						},
						Stream: config.NATSStream{
							Name: "test-stream", Subjects: "jobs.>", Storage: "memory", Replicas: 1,
						},
						KV:  config.NATSKV{Bucket: "job-queue"},
						DLQ: config.NATSDLQ{Storage: "memory", Replicas: 1},
					}, nil)
				s.Require().NoError(err)
				defer srv.Stop(context.Background())
				nc, err = bus.Dial(context.Background(), slog.New(slog.DiscardHandler),
					&natsclient.Options{
						URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
						Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
					})
				s.Require().NoError(err)
				defer bus.Close(nc)
			}

			ctx, cancel := context.WithCancel(context.Background())
			// Each row has its own mocks: the AnyTimes of one row would
			// answer the next.
			ctrl := gomock.NewController(s.T())
			jobClient := mocks.NewMockJobClient(ctrl)
			a := s.newAgent(ctrl, jobClient)
			cfg := agent.GetAgentAppConfig(a)
			cfg.Agent.Labels = tt.labels
			if tt.maxJobs > 0 {
				cfg.Agent.MaxJobs = tt.maxJobs
			}
			agent.SetAgentAppConfig(a, cfg)

			var mu sync.Mutex
			created := make(map[string][]string)
			var consumes int
			running, most := map[string]int{}, map[string]int{}
			release := make(chan struct{})
			jobClient.EXPECT().
				CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
				DoAndReturn(func(ctx context.Context, stream string, c jetstream.ConsumerConfig) error {
					mu.Lock()
					n := len(created)
					created[c.Durable] = c.FilterSubjects
					mu.Unlock()
					if nc != nil {
						return nc.ConsumerCreateOrUpdate(ctx, stream, c)
					}

					return tt.create(n)
				}).
				AnyTimes()
			jobClient.EXPECT().
				ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(
					ctx context.Context,
					stream, consumer string,
					handler natsclient.JetStreamMessageHandler,
					opts *natsclient.ConsumeOptions,
				) error {
					mu.Lock()
					consumes++
					mu.Unlock()
					if nc != nil {
						return nc.Consume(ctx, stream, consumer, handler, opts)
					}
					<-ctx.Done()

					return ctx.Err()
				}).
				AnyTimes()
			jobClient.EXPECT().
				HasJobResponse(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, key string, _ string) (bool, error) {
					kind, _, _ := strings.Cut(key, "-")
					mu.Lock()
					running[kind]++
					most[kind] = max(most[kind], running[kind])
					mu.Unlock()
					<-release
					mu.Lock()
					running[kind]--
					mu.Unlock()

					// An answered job runs nothing more.
					return true, nil
				}).
				AnyTimes()

			want := 0
			for _, kind := range tt.kinds {
				agent.ExportConsumeJobs(ctx, a, tt.machineID, kind)
				want += len(agent.ExportJobConsumers(a, tt.machineID, kind))
			}
			// Each first create runs in its goroutine. A consume starts
			// after its create, and returns at the cancel.
			s.Eventually(func() bool {
				mu.Lock()
				defer mu.Unlock()

				return len(created) == want
			}, 2*time.Second, 5*time.Millisecond)
			if nc != nil {
				// A consumer takes only the jobs that come after it.
				s.Eventually(func() bool {
					info, err := nc.StreamInfo(context.Background(), "test-stream")
					return err == nil && info.State.Consumers == want
				}, 5*time.Second, 10*time.Millisecond)
				for _, subject := range tt.subjects {
					kind := strings.Split(subject, ".")[1]
					for i := range 3 {
						s.Require().NoError(nc.Publish(context.Background(), subject,
							fmt.Appendf(nil, "%s-%s-%d", kind, subject, i)))
					}
				}
				s.Eventually(func() bool {
					mu.Lock()
					defer mu.Unlock()
					for _, kind := range tt.kinds {
						if running[string(kind)] < tt.maxJobs {
							return false
						}
					}

					return true
				}, 5*time.Second, 10*time.Millisecond)
				// No job more starts while the places are in use.
				time.Sleep(300 * time.Millisecond)
			}
			mu.Lock()
			got := maps.Clone(most)
			mu.Unlock()
			close(release)
			cancel()
			agent.ExportWaitConsumers(a)

			tt.validateFunc(created, consumes, got)
		})
	}
}

func (s *ConsumerPublicTestSuite) TestCreateConsumer() {
	tests := []struct {
		name           string
		streamName     string
		consumerName   string
		filterSubjects []string
		maxWaiting     int
		agentConsumer  config.AgentConsumer
		setupMocks     func()
		validateFunc   func(error)
	}{
		{
			name:           "successful consumer creation with instant replay",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer: config.AgentConsumer{
				AckWait:           "30s",
				BackOff:           []string{"1s", "2s", "5s"},
				MaxDeliver:        3,
				MaxAckPending:     10,
				ReplayPolicy:      "instant",
				InactiveThreshold: "24h",
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Do(func(_ context.Context, _ string, cfg jetstream.ConsumerConfig) {
						s.Equal(24*time.Hour, cfg.InactiveThreshold)
						s.Equal("test-consumer", cfg.Durable)
						s.Equal([]string{"jobs.query._any"}, cfg.FilterSubjects)
						s.Equal(jetstream.AckExplicitPolicy, cfg.AckPolicy)
						s.Equal(jetstream.DeliverNewPolicy, cfg.DeliverPolicy)
						s.Equal(3, cfg.MaxDeliver)
						s.Equal(30*time.Second, cfg.AckWait)
						s.Len(cfg.BackOff, 3)
						s.Equal(10, cfg.MaxAckPending)
						s.Zero(cfg.MaxWaiting)
						s.Equal(jetstream.ReplayInstantPolicy, cfg.ReplayPolicy)
					}).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:           "when the consumer is the shared one of _any it has its max waiting",
			streamName:     "test-stream",
			consumerName:   "query_any",
			filterSubjects: []string{"jobs.query._any"},
			maxWaiting:     10000,
			agentConsumer:  config.AgentConsumer{AckWait: "30s", ReplayPolicy: "instant"},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Do(func(_ context.Context, _ string, cfg jetstream.ConsumerConfig) {
						s.Equal("query_any", cfg.Durable)
						s.Equal(10000, cfg.MaxWaiting)
					}).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:           "successful consumer creation with original replay",
			streamName:     "test-stream",
			consumerName:   "test-consumer-orig",
			filterSubjects: []string{"jobs.modify._any"},
			agentConsumer: config.AgentConsumer{
				AckWait:       "60s",
				BackOff:       []string{"2s"},
				MaxDeliver:    5,
				MaxAckPending: 20,
				ReplayPolicy:  "original",
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Do(func(_ context.Context, _ string, cfg jetstream.ConsumerConfig) {
						s.Equal("test-consumer-orig", cfg.Durable)
						s.Equal([]string{"jobs.modify._any"}, cfg.FilterSubjects)
						s.Equal(60*time.Second, cfg.AckWait)
						s.Len(cfg.BackOff, 1)
						s.Equal(5, cfg.MaxDeliver)
						s.Equal(20, cfg.MaxAckPending)
						s.Equal(jetstream.ReplayOriginalPolicy, cfg.ReplayPolicy)
					}).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:           "consumer creation failure",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer: config.AgentConsumer{
				AckWait:       "30s",
				BackOff:       []string{"1s"},
				MaxDeliver:    3,
				MaxAckPending: 10,
				ReplayPolicy:  "instant",
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(errors.New("stream not found"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "stream not found")
			},
		},
		{
			name:           "when inactive_threshold is empty the consumer has no threshold",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._all"},
			agentConsumer: config.AgentConsumer{
				AckWait:      "30s",
				ReplayPolicy: "instant",
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Do(func(_ context.Context, _ string, cfg jetstream.ConsumerConfig) {
						s.Equal(time.Duration(0), cfg.InactiveThreshold)
					}).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:           "an ack wait that does not parse is the error, not 0",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer:  config.AgentConsumer{AckWait: "invalid-duration"},
			setupMocks:     func() {},
			validateFunc: func(err error) {
				s.ErrorContains(err, "agent.consumer.ack_wait: time: invalid duration")
			},
		},
		{
			name:           "a back-off that does not parse is the error, not left out",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer: config.AgentConsumer{
				AckWait: "30s",
				BackOff: []string{"invalid", "2s"},
			},
			setupMocks: func() {},
			validateFunc: func(err error) {
				s.ErrorContains(err, "agent.consumer.back_off: time: invalid duration")
			},
		},
		{
			name:           "an inactive threshold that does not parse is the error, not 0",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer:  config.AgentConsumer{AckWait: "30s", InactiveThreshold: "invalid"},
			setupMocks:     func() {},
			validateFunc: func(err error) {
				s.ErrorContains(err, "agent.consumer.inactive_threshold: time: invalid duration")
			},
		},
		{
			name:           "empty durations are 0",
			streamName:     "test-stream",
			consumerName:   "test-consumer",
			filterSubjects: []string{"jobs.query._any"},
			agentConsumer:  config.AgentConsumer{ReplayPolicy: "instant"},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Do(func(_ context.Context, _ string, cfg jetstream.ConsumerConfig) {
						s.Equal(time.Duration(0), cfg.AckWait)
						s.Equal(time.Duration(0), cfg.InactiveThreshold)
						s.Empty(cfg.BackOff)
					}).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Update agent config for this test
			cfg := agent.GetAgentAppConfig(s.testAgent)
			cfg.Agent.Consumer = tt.agentConsumer
			agent.SetAgentAppConfig(s.testAgent, cfg)

			tt.setupMocks()

			tt.validateFunc(agent.ExportCreateConsumer(
				context.Background(),
				s.testAgent,
				tt.streamName,
				tt.consumerName,
				tt.filterSubjects,
				tt.maxWaiting,
			))
		})
	}
}

func (s *ConsumerPublicTestSuite) TestHandleJobMessageJS() {
	tests := []struct {
		name       string
		msgData    []byte
		msgSubject string
		// setCancelled cancels the context of the consumer set before the
		// message comes, as a config apply or a drain does.
		setCancelled bool
		setupMocks   func()
		validateFunc func(error)
	}{
		{
			name:       "successful message handling",
			msgData:    []byte("test-job-key"),
			msgSubject: "jobs.query.host.test-agent",
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "test-job-key", gomock.Any()).
					Return(false, nil)

				// Mock successful job data retrieval and processing
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-key").
					Return(signedJob(`{
						"id": "test-job-key",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				// Mock status event writes
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-key", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-key", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-key", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)

				// Mock response write
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-key", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:       "job processing failure",
			msgData:    []byte("failed-job-key"),
			msgSubject: "jobs.query.host.test-agent",
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "failed-job-key", gomock.Any()).
					Return(false, nil)

				// Mock job data retrieval failure
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.failed-job-key").
					Return(nil, errors.New("job not found"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "job not found")
			},
		},
		{
			name:       "invalid subject",
			msgData:    []byte("test-job-key"),
			msgSubject: "invalid.subject",
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "test-job-key", gomock.Any()).
					Return(false, nil)
				// No further mocks needed: an unparsable subject is
				// terminated (msg.TermWithReason, stubbed below) rather
				// than retried.
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to parse subject")
			},
		},
		{
			// A job that started runs on a context that a cancel of its
			// consumer set does not reach: a job in flight still reads its
			// data and sends its result (osapi-io/osapi#1487).
			name:         "when the consumer set is cancelled, the job keeps its own context",
			msgData:      []byte("job-1"),
			msgSubject:   "jobs.query.host.test",
			setCancelled: true,
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "job-1", gomock.Any()).
					DoAndReturn(func(ctx context.Context, _, _ string) (bool, error) {
						s.NoError(ctx.Err())
						return false, nil
					})
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.job-1").
					DoAndReturn(func(ctx context.Context, _ string) ([]byte, error) {
						s.NoError(ctx.Err())
						return nil, errors.New("stop here")
					})
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "stop here")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			mockMsg := agentmocks.NewMockMsg(s.mockCtrl)
			mockMsg.EXPECT().Subject().Return(tt.msgSubject).AnyTimes()
			mockMsg.EXPECT().Data().Return(tt.msgData).AnyTimes()
			mockMsg.EXPECT().
				Metadata().
				Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).
				AnyTimes()
			mockMsg.EXPECT().Headers().Return(nil).AnyTimes()
			mockMsg.EXPECT().InProgress().Return(nil).AnyTimes()
			mockMsg.EXPECT().TermWithReason(gomock.Any()).Return(nil).AnyTimes()
			// A job whose data does not read comes again after a wait.
			mockMsg.EXPECT().NakWithDelay(gomock.Any()).Return(nil).AnyTimes()

			set, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.setCancelled {
				cancel()
			}

			tt.validateFunc(agent.ExportHandleJobMessageJSWith(set, s.testAgent, mockMsg))
		})
	}
}

// TestConsumersCondition checks that an agent whose job consumers cannot be
// created or bound reports the ConsumersUnavailable condition, tries again,
// and clears the condition once each consumer runs.
func (s *ConsumerPublicTestSuite) TestConsumersCondition() {
	createFailed := errors.New(
		"nats: API error: code=400 err_code=10026 description=maximum consumers limit reached",
	)
	bindFailed := errors.New("failed to get consumer: nats: consumer not found")
	// endNoError makes the mock consume return nil at once, while its
	// context still runs.
	endNoError := errors.New("end with no error")
	failed := errors.New("maximum consumers limit reached")
	older := errors.New("an old set's error")

	tests := []struct {
		name string
		// create and consume answer the n-th call, from 0, to the mocks.
		create func(n int32) error
		// consume blocks until ctx ends when it returns nil.
		consume func(n int32) error
		// steps, when set, are the failures and the recoveries of the
		// consumers of each set, from a set that stopped late and the
		// set after it, which has the same consumer names: a config
		// apply starts the new set at once. No consumer runs.
		steps        func(a *agent.Agent)
		wantHolds    bool
		wantReason   []string
		wantRecovers bool
	}{
		{
			name:    "when each consumer is created and bound the condition does not hold",
			create:  func(int32) error { return nil },
			consume: func(int32) error { return nil },
		},
		{
			name:       "when a consumer cannot be created the condition holds with the error",
			create:     func(int32) error { return createFailed },
			consume:    func(int32) error { return nil },
			wantHolds:  true,
			wantReason: []string{"2 job consumers do not run", "maximum consumers limit reached"},
		},
		{
			name:       "when a consumer cannot be bound the condition holds with the error",
			create:     func(int32) error { return nil },
			consume:    func(int32) error { return bindFailed },
			wantHolds:  true,
			wantReason: []string{"2 job consumers do not run", "consumer not found"},
		},
		{
			name:       "when a consume ends with no error while its set runs the condition holds",
			create:     func(int32) error { return nil },
			consume:    func(int32) error { return endNoError },
			wantHolds:  true,
			wantReason: []string{"2 job consumers do not run", "the consume ended"},
		},
		{
			name: "when a failed consumer is created on a retry the condition clears",
			create: func(n int32) error {
				if n < 2 {
					return createFailed
				}

				return nil
			},
			consume:      func(int32) error { return nil },
			wantRecovers: true,
		},
		{
			name: "when the old set stops after the new set failed the condition holds",
			steps: func(a *agent.Agent) {
				agent.ExportConsumerFailed(a, "query_any", 2, failed)
				agent.ExportConsumerRecovered(a, "query_any", 1)
			},
			wantHolds:  true,
			wantReason: []string{"maximum consumers limit reached"},
		},
		{
			name: "when the old set fails after the new set failed the new error stays",
			steps: func(a *agent.Agent) {
				agent.ExportConsumerFailed(a, "query_any", 2, failed)
				agent.ExportConsumerFailed(a, "query_any", 1, older)
			},
			wantHolds:  true,
			wantReason: []string{"maximum consumers limit reached"},
		},
		{
			name: "when the set that failed recovers the condition clears",
			steps: func(a *agent.Agent) {
				agent.ExportConsumerFailed(a, "query_any", 2, failed)
				agent.ExportConsumerRecovered(a, "query_any", 2)
			},
		},
		{
			name: "when a newer set recovers a name the old set failed the condition clears",
			steps: func(a *agent.Agent) {
				agent.ExportConsumerFailed(a, "query_any", 1, older)
				agent.ExportConsumerRecovered(a, "query_any", 2)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetConsumerRetryInterval(20 * time.Millisecond)
			ctx, cancel := context.WithCancel(context.Background())

			// Each case has its own mocks: the AnyTimes of one case would
			// answer the next.
			ctrl := gomock.NewController(s.T())
			jobClient := mocks.NewMockJobClient(ctrl)
			a := s.newAgent(ctrl, jobClient)
			if tt.steps != nil {
				tt.steps(a)
				c := agent.ExportConsumersCondition(a)
				s.Equal(tt.wantHolds, c.Status)
				for _, want := range tt.wantReason {
					s.Contains(c.Reason, want)
				}
				cancel()

				return
			}

			var creates, consumes, running atomic.Int32
			jobClient.EXPECT().
				CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
				DoAndReturn(func(context.Context, string, jetstream.ConsumerConfig) error {
					return tt.create(creates.Add(1) - 1)
				}).
				AnyTimes()
			jobClient.EXPECT().
				ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(
					ctx context.Context,
					_, _ string,
					_ natsclient.JetStreamMessageHandler,
					_ *natsclient.ConsumeOptions,
				) error {
					if err := tt.consume(consumes.Add(1) - 1); err != nil {
						if errors.Is(err, endNoError) {
							return nil
						}

						return err
					}
					running.Add(1)
					<-ctx.Done()

					return ctx.Err()
				}).
				AnyTimes()

			agent.ExportConsumeJobs(ctx, a, "test-agent", types.JobTypeQuery)

			switch {
			case tt.wantRecovers:
				s.Eventually(func() bool { return running.Load() == 2 },
					2*time.Second, 10*time.Millisecond, "each consumer runs after a retry")
				s.False(agent.ExportConsumersCondition(a).Status)
			case tt.wantHolds:
				// The goroutines record a failed bind one by one, so the
				// reason settles once each has.
				s.Eventually(func() bool {
					c := agent.ExportConsumersCondition(a)
					if !c.Status || c.Type != types.ConditionConsumersUnavailable {
						return false
					}
					for _, want := range tt.wantReason {
						if !strings.Contains(c.Reason, want) {
							return false
						}
					}

					return true
				}, 2*time.Second, 10*time.Millisecond, "the condition holds with the error")
				// The agent tries again.
				before := creates.Load()
				s.Eventually(func() bool { return creates.Load() > before },
					2*time.Second, 10*time.Millisecond, "the agent tries again")
			default:
				s.Eventually(func() bool { return running.Load() == 2 },
					2*time.Second, 10*time.Millisecond)
				c := agent.ExportConsumersCondition(a)
				s.False(c.Status)
				s.Empty(c.Reason)
			}

			// A cancel, such as a drain, stops the retries and clears the
			// condition: a stopped consumer is not a failed one.
			cancel()
			s.Eventually(func() bool {
				return !agent.ExportConsumersCondition(a).Status
			}, 2*time.Second, 10*time.Millisecond, "the condition clears on cancel")
			agent.ExportWaitConsumers(a)
		})
	}
}

func TestConsumerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ConsumerPublicTestSuite))
}

func (s *ConsumerPublicTestSuite) TearDownSubTest() {
	agent.ResetConsumerRetryInterval()
}
