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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job/mocks"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type DrainPublicTestSuite struct {
	suite.Suite

	mockCtrl      *gomock.Controller
	mockJobClient *mocks.MockJobClient
	mockKV        *agentMocks.MockNATSClient
	mockEntry     *mocks.MockKeyValueEntry
	testAgent     *agent.Agent
	// release lets the consumer that HoldConsumers gave the agent stop.
	release func()
	// cordoned closes when the cordoned timeline event is written.
	cordoned chan struct{}
}

// SetupSubTest gives each row its own mocks and agent, so that the
// expectations of one row do not answer the calls of another.
func (s *DrainPublicTestSuite) SetupSubTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)
	s.mockKV = agentMocks.NewMockNATSClient(s.mockCtrl)
	s.mockEntry = mocks.NewMockKeyValueEntry(s.mockCtrl)
	s.cordoned = make(chan struct{})

	appConfig := config.Config{
		Agent: config.AgentConfig{
			Labels: map[string]string{"group": "web"},
		},
	}

	s.testAgent = newTestAgent(newTestAgentParams{
		appConfig:       appConfig,
		jobClient:       s.mockJobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
		processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
		registryBucket:  "registry",
		natsClient:      s.mockKV,
	})
	agent.SetAgentState(s.testAgent, types.AgentReady)
	agent.SetAgentMachineID(s.testAgent, "test-machine-id")
	ctx, cancel := context.WithCancel(context.Background())
	consumerCtx, consumerCancel := context.WithCancel(ctx)
	agent.SetAgentLifecycle(ctx, consumerCtx, s.testAgent, cancel, consumerCancel)
}

func (s *DrainPublicTestSuite) TestCheckDrainFlag() {
	tests := []struct {
		name         string
		setupMock    func()
		validateFunc func(bool, error)
	}{
		{
			name: "when drain key exists returns true",
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
			},
			validateFunc: func(result bool, err error) {
				s.NoError(err)
				s.True(result)
			},
		},
		{
			name: "when drain key missing returns false",
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil)
			},
			validateFunc: func(result bool, err error) {
				s.NoError(err)
				s.False(result)
			},
		},
		{
			name: "when the drain key cannot be read returns the error",
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, errors.New("nats: timeout"))
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "nats: timeout")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			tt.validateFunc(agent.ExportCheckDrainFlag(
				context.Background(),
				s.testAgent,
				"test-machine-id",
			))
		})
	}
}

// noLifecycle gives the agent a lifecycle with no consumers, as before
// startup starts them, and a context that ends with the row.
func (s *DrainPublicTestSuite) noLifecycle() {
	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	agent.SetAgentLifecycle(ctx, nil, s.testAgent, cancel, nil)
}

// consumers expects the consumers of a set, and the timeline events of the
// agent. Each consumer adds one to started and runs consume.
func (s *DrainPublicTestSuite) consumers(
	started *atomic.Int32,
	consume func(ctx context.Context) error,
) {
	s.mockJobClient.EXPECT().
		CreateOrUpdateConsumer(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).
		AnyTimes()
	s.mockJobClient.EXPECT().
		ConsumeJobs(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _, _ string, _ any, _ any) error {
			started.Add(1)
			return consume(ctx)
		}).
		AnyTimes()
	s.mockJobClient.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).
		AnyTimes()
}

func (s *DrainPublicTestSuite) TestHandleDrainDetection() {
	tests := []struct {
		name         string
		initialState types.AgentState
		setupMock    func()
		validateFunc func(types.AgentState)
	}{
		{
			name:         "when drain flag set and agent is Ready moves to Draining, then Cordoned",
			initialState: types.AgentReady,
			setupMock: func() {
				s.release = agent.HoldConsumers(s.testAgent)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"drain",
						"Drain initiated",
					).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"cordoned",
						"All jobs completed",
					).
					DoAndReturn(func(context.Context, string, string, string, string) error {
						close(s.cordoned)
						return nil
					})
			},
			validateFunc: func(got types.AgentState) {
				// The heartbeat does not wait for the consumers: one still
				// runs, and the agent is Draining until it stops.
				s.Equal(types.AgentDraining, got)
				s.release()
				select {
				case <-s.cordoned:
				case <-time.After(3 * time.Second):
					s.FailNow("the drain did not finish")
				}
				s.Equal(types.AgentCordoned, s.testAgent.State())
			},
		},
		{
			name:         "when drain flag removed and agent is still Draining waits for the drain",
			initialState: types.AgentDraining,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil)
			},
			validateFunc: func(got types.AgentState) {
				// The undrain applies once the drain has reached Cordoned.
				s.Equal(types.AgentDraining, got)
			},
		},
		{
			name:         "when drain flag removed and agent is Cordoned transitions to Ready",
			initialState: types.AgentCordoned,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"undrain",
						"Resumed accepting jobs",
					).
					Return(nil)
				// startConsumers re-creates consumers
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					AnyTimes()
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentReady, got)
			},
		},
		{
			name:         "when drain flag still set and agent is already Draining stays Draining",
			initialState: types.AgentDraining,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentDraining, got)
			},
		},
		{
			name:         "when the drain flag cannot be read a Cordoned agent stays Cordoned",
			initialState: types.AgentCordoned,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, errors.New("nats: timeout"))
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentCordoned, got)
			},
		},
		{
			name:         "when no drain flag and agent is Ready stays Ready",
			initialState: types.AgentReady,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentReady, got)
			},
		},
		{
			// The hang of #876: an agent starts with its drain flag set,
			// and the heartbeat finds it before startup starts the
			// consumers. Startup must then start none, so that the undrain
			// starts the only set and the next drain stops it. Before the
			// fix, startup started a set while cordoned, the undrain
			// started a second one over it, and the drain waited for the
			// first set forever.
			name:         "when a drain follows a drain at startup and an undrain, it stops the one set",
			initialState: types.AgentReady,
			setupMock: func() {
				s.noLifecycle()
				var started atomic.Int32
				// A consumer runs until its context is cancelled, as
				// nats-client's does.
				s.consumers(&started, func(ctx context.Context) error {
					<-ctx.Done()
					return ctx.Err()
				})
				ctx := context.Background()

				// The heartbeat finds the drain flag first.
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
				agent.ExportHandleDrainDetection(ctx, s.testAgent, "test-machine-id", "test-agent")
				s.Require().
					Eventually(func() bool { return s.testAgent.State() == types.AgentCordoned },
						time.Second, 10*time.Millisecond)

				// Startup then starts no consumers, because the agent is
				// cordoned.
				agent.ExportStartConsumers(s.testAgent)
				s.Require().Never(func() bool { return started.Load() > 0 },
					200*time.Millisecond, 20*time.Millisecond)

				// The undrain starts the one set.
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil)
				agent.ExportHandleDrainDetection(ctx, s.testAgent, "test-machine-id", "test-agent")
				s.Require().Equal(types.AgentReady, s.testAgent.State())
				// A second start while the set runs adds no second set.
				s.wholeSet(&started)
				agent.ExportStartConsumers(s.testAgent)
				s.Require().Never(func() bool { return started.Load() > consumerSet },
					200*time.Millisecond, 20*time.Millisecond)

				// The next drain is the call of the row.
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
			},
			validateFunc: func(types.AgentState) {
				s.Eventually(func() bool { return s.testAgent.State() == types.AgentCordoned },
					3*time.Second, 10*time.Millisecond)
			},
		},
		{
			// A consumer that does not stop never holds the heartbeat: the
			// drain returns at once in Draining, the agent reports
			// DrainStuck once the limit passes, and it reaches Cordoned and
			// clears the condition when the consumer stops at last.
			name:         "when a consumer does not stop, the drain returns and reports DrainStuck",
			initialState: types.AgentReady,
			setupMock: func() {
				s.T().Cleanup(agent.SetDrainStuckAfter(100 * time.Millisecond))
				s.noLifecycle()
				release := make(chan struct{})
				s.release = func() { close(release) }
				var started atomic.Int32
				// A consumer that ignores its cancel until released.
				s.consumers(&started, func(context.Context) error {
					<-release
					return nil
				})
				agent.ExportStartConsumers(s.testAgent)
				s.wholeSet(&started)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(true, nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentDraining, got)
				s.False(agent.ExportDrainCondition(s.testAgent).Status)

				s.Require().
					Eventually(func() bool { return agent.ExportDrainCondition(s.testAgent).Status },
						2*time.Second, 20*time.Millisecond)
				c := agent.ExportDrainCondition(s.testAgent)
				s.Equal(types.ConditionDrainStuck, c.Type)
				s.NotEmpty(c.Reason)
				s.Equal(types.AgentDraining, s.testAgent.State())

				s.release()
				s.Eventually(func() bool { return s.testAgent.State() == types.AgentCordoned },
					2*time.Second, 10*time.Millisecond)
				s.False(agent.ExportDrainCondition(s.testAgent).Status)
			},
		},
		{
			// The heartbeat goroutine and an enrollment acceptance write the
			// state while the drain check reads it.
			name:         "when the state changes under the drain check, it keeps the state",
			initialState: types.AgentReady,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return(false, nil).
					AnyTimes()

				const iterations = 50
				var wg sync.WaitGroup
				wg.Go(func() {
					for range iterations {
						agent.ExportHandleDrainDetection(
							context.Background(),
							s.testAgent,
							"test-machine-id",
							"test-agent",
						)
					}
				})
				wg.Go(func() {
					for range iterations {
						agent.SetAgentState(s.testAgent, types.AgentReady)
					}
				})
				wg.Go(func() {
					for range iterations {
						s.NotEmpty(agent.GetAgentState(s.testAgent))
					}
				})
				wg.Wait()
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentReady, state)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetAgentState(s.testAgent, tt.initialState)
			tt.setupMock()
			// The heartbeat calls it: a call that does not return holds
			// the heartbeat.
			done := make(chan struct{})
			go func() {
				agent.ExportHandleDrainDetection(
					context.Background(),
					s.testAgent,
					"test-machine-id",
					"test-agent",
				)
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				s.FailNow("the drain did not return")
			}
			tt.validateFunc(agent.GetAgentState(s.testAgent))
		})
	}
}

func TestDrainPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(DrainPublicTestSuite))
}

// consumerSet is the number of consumers in the set of the test agent:
// three for query jobs and three for modify jobs, and one of each for its
// label group:web.
const consumerSet = 8

// wholeSet waits until each consumer of a set started. A set starts each
// consumer on its own goroutine.
func (s *DrainPublicTestSuite) wholeSet(
	started *atomic.Int32,
) {
	s.Require().Eventually(func() bool { return started.Load() == consumerSet },
		5*time.Second, time.Millisecond)
}
