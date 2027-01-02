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
	"github.com/osapi-io/osapi/internal/job"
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
		WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).
		AnyTimes()
}

func (s *DrainPublicTestSuite) TestHandleDrainDetection() {
	tests := []struct {
		name         string
		initialState types.AgentState
		setupMock    func()
		validateFunc func(types.AgentState)
		// wantErr is the error of the run, which the status of agent-config
		// has.
		wantErr string
	}{
		{
			name:         "when drain flag set and agent is Ready moves to Draining, then Cordoned",
			initialState: types.AgentReady,
			setupMock: func() {
				s.release = agent.HoldConsumers(s.testAgent)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"drain",
						"Drain initiated",
						gomock.Any(),
					).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"cordoned",
						"All jobs completed",
						gomock.Any(),
					).
					DoAndReturn(func(context.Context, string, string, string, string, job.Actor) error {
						close(s.cordoned)
						return nil
					})
			},
			validateFunc: func(got types.AgentState) {
				// The run does not wait for the consumers: one still runs,
				// and the agent is Draining until it stops.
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
					Return("", nil)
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
					Return("", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(
						gomock.Any(),
						gomock.Any(),
						"test-agent",
						"undrain",
						"Resumed accepting jobs",
						gomock.Any(),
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
					Return("1", nil)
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
					Return("", errors.New("nats: timeout"))
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentCordoned, got)
			},
			wantErr: "read the drain flag, the state stays: nats: timeout",
		},
		{
			name:         "when no drain flag and agent is Ready stays Ready",
			initialState: types.AgentReady,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("", nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentReady, got)
			},
		},
		{
			// The hang of #876: an agent starts with its drain flag set,
			// and agent-config finds it before startup starts the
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

				// agent-config finds the drain flag first.
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
				s.Require().NoError(agent.ExportHandleDrainDetection(
					ctx, s.testAgent, "test-machine-id", "test-agent"))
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
					Return("", nil)
				s.Require().NoError(agent.ExportHandleDrainDetection(
					ctx, s.testAgent, "test-machine-id", "test-agent"))
				s.Require().Equal(types.AgentReady, s.testAgent.State())
				// A second start while the set runs adds no second set.
				s.wholeSet(&started)
				agent.ExportStartConsumers(s.testAgent)
				s.Require().Never(func() bool { return started.Load() > consumerSet },
					200*time.Millisecond, 20*time.Millisecond)

				// The next drain is the call of the row.
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
			},
			validateFunc: func(types.AgentState) {
				s.Eventually(func() bool { return s.testAgent.State() == types.AgentCordoned },
					3*time.Second, 10*time.Millisecond)
			},
		},
		{
			name: "when the cordon of an upgrade comes, the agent keeps its consumers, " +
				"and is Cordoned when its jobs end",
			initialState: types.AgentReady,
			setupMock: func() {
				s.noLifecycle()
				s.release = agent.HoldConsumers(s.testAgent)
				agent.ExportTrack(s.testAgent, "job-1", "behavior.package.update", false)
				agent.ExportTrack(s.testAgent, "job-2", "behavior.install.update", true)
				agent.ExportTrack(s.testAgent, "job-3", "behavior.package.update", false)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("upgrade", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordon",
						"Cordoned for its upgrade: takes only the jobs of the system", gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordoned",
						"All jobs completed", gomock.Any()).
					DoAndReturn(func(context.Context, string, string, string, string, job.Actor) error {
						close(s.cordoned)

						return nil
					})
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentDraining, state)
				cordoned, consuming := agent.AgentCordoned(s.testAgent)
				s.True(cordoned)
				s.True(consuming)
				// The cordon wakes at the end of job-1, and waits for job-3.
				agent.ExportUntrack(s.testAgent, "job-1")
				s.Eventually(func() bool { return !agent.EndSignaled(s.testAgent) },
					3*time.Second, time.Millisecond)
				s.Equal(types.AgentDraining, s.testAgent.State())
				// The job of the system does not hold the cordon.
				agent.ExportUntrack(s.testAgent, "job-3")
				<-s.cordoned
				s.Equal(types.AgentCordoned, s.testAgent.State())
				agent.ExportUntrack(s.testAgent, "job-2")
			},
		},
		{
			name: "when a claimed job becomes a job of the system, " +
				"the cordon does not wait for it",
			initialState: types.AgentReady,
			setupMock: func() {
				s.noLifecycle()
				s.release = agent.HoldConsumers(s.testAgent)
				s.Require().True(agent.ExportClaim(s.testAgent, "job-sys"))
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("upgrade", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordon",
						gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordoned",
						"All jobs completed", gomock.Any()).
					DoAndReturn(func(context.Context, string, string, string, string, job.Actor) error {
						close(s.cordoned)

						return nil
					})
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentDraining, state)
				// The cordon counts the claimed job as a job of a user.
				time.Sleep(200 * time.Millisecond)
				agent.ExportTrack(s.testAgent, "job-sys", "behavior.install.update", true)
				s.Require().
					Eventually(func() bool { return s.testAgent.State() == types.AgentCordoned },
						2*time.Second, 10*time.Millisecond)
				<-s.cordoned
				agent.ExportUntrack(s.testAgent, "job-sys")
			},
		},
		{
			name:         "when the cordon ends, the agent takes each job again",
			initialState: types.AgentCordoned,
			setupMock: func() {
				agent.SetAgentCordoned(s.testAgent, true)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "uncordon",
						"Resumed accepting jobs", gomock.Any()).
					Return(nil)
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentReady, state)
				cordoned, _ := agent.AgentCordoned(s.testAgent)
				s.False(cordoned)
			},
		},
		{
			name:         "when the cordon stays, a cordoned agent stays as it is",
			initialState: types.AgentCordoned,
			setupMock: func() {
				agent.SetAgentCordoned(s.testAgent, true)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("upgrade", nil)
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentCordoned, state)
			},
		},
		{
			name:         "when a person drains a cordoned agent, its consumers stop",
			initialState: types.AgentCordoned,
			setupMock: func() {
				agent.SetAgentCordoned(s.testAgent, true)
				s.release = agent.HoldConsumers(s.testAgent)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "drain",
						"Drain initiated", gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordoned",
						"All jobs completed", gomock.Any()).
					DoAndReturn(func(context.Context, string, string, string, string, job.Actor) error {
						close(s.cordoned)

						return nil
					})
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentDraining, state)
				cordoned, consuming := agent.AgentCordoned(s.testAgent)
				s.False(cordoned)
				s.False(consuming)
				s.release()
				<-s.cordoned
				s.Equal(types.AgentCordoned, s.testAgent.State())
			},
		},
		{
			name:         "when the agent stops in its cordon, the wait for its jobs ends",
			initialState: types.AgentReady,
			setupMock: func() {
				ctx, cancel := context.WithCancel(context.Background())
				agent.SetAgentLifecycle(ctx, nil, s.testAgent, cancel, nil)
				agent.ExportTrack(s.testAgent, "job-1", "behavior.package.update", false)
				s.T().Cleanup(func() { agent.ExportUntrack(s.testAgent, "job-1") })
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("upgrade", nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "test-agent", "cordon",
						gomock.Any(), gomock.Any()).
					Return(nil)
				s.T().Cleanup(cancel)
			},
			validateFunc: func(state types.AgentState) {
				s.Equal(types.AgentDraining, state)
				agent.StopAgentContext(s.testAgent)
				agent.WaitAgentWG(s.testAgent)
				s.Equal(types.AgentDraining, s.testAgent.State())
			},
		},
		{
			name:         "when the agent stops in a drain, the wait for its consumers ends",
			initialState: types.AgentReady,
			setupMock: func() {
				s.noLifecycle()
				release := make(chan struct{})
				s.release = func() { close(release) }
				var started atomic.Int32
				// A consumer that runs a job past the stop.
				s.consumers(&started, func(context.Context) error {
					<-release
					return nil
				})
				agent.ExportStartConsumers(s.testAgent)
				s.wholeSet(&started)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentDraining, got)
				agent.StopAgentContext(s.testAgent)
				ended := make(chan struct{})
				go func() {
					agent.WaitAgentWG(s.testAgent)
					close(ended)
				}()
				s.Eventually(func() bool {
					select {
					case <-ended:
						return true
					default:
						return false
					}
				}, time.Second, 10*time.Millisecond)
				s.Equal(types.AgentDraining, s.testAgent.State())
				s.release()
			},
		},
		{
			name:         "when the agent stops in a stuck drain, the wait for its consumers ends",
			initialState: types.AgentReady,
			setupMock: func() {
				agent.SetDrainStuckAfter(50 * time.Millisecond)
				s.noLifecycle()
				release := make(chan struct{})
				s.release = func() { close(release) }
				var started atomic.Int32
				// A consumer that runs a job past the stop.
				s.consumers(&started, func(context.Context) error {
					<-release
					return nil
				})
				agent.ExportStartConsumers(s.testAgent)
				s.wholeSet(&started)
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("1", nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentDraining, got)
				s.Require().
					Eventually(func() bool { return agent.ExportDrainCondition(s.testAgent).Status },
						time.Second, 10*time.Millisecond)
				agent.StopAgentContext(s.testAgent)
				ended := make(chan struct{})
				go func() {
					agent.WaitAgentWG(s.testAgent)
					close(ended)
				}()
				s.Eventually(func() bool {
					select {
					case <-ended:
						return true
					default:
						return false
					}
				}, time.Second, 10*time.Millisecond)
				s.Equal(types.AgentDraining, s.testAgent.State())
				s.release()
			},
		},
		{
			// A consumer that does not stop never holds agent-config: the
			// drain returns at once in Draining, the agent reports
			// DrainStuck once the limit passes, and it reaches Cordoned and
			// clears the condition when the consumer stops at last.
			name:         "when a consumer does not stop, the drain returns and reports DrainStuck",
			initialState: types.AgentReady,
			setupMock: func() {
				agent.SetDrainStuckAfter(100 * time.Millisecond)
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
					Return("1", nil)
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
			// agent-config and an enrollment acceptance write the state
			// while the drain check reads it.
			name:         "when the state changes under the drain check, it keeps the state",
			initialState: types.AgentReady,
			setupMock: func() {
				s.mockJobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), "test-machine-id").
					Return("", nil).
					AnyTimes()

				const iterations = 50
				var wg sync.WaitGroup
				wg.Go(func() {
					for range iterations {
						s.NoError(agent.ExportHandleDrainDetection(
							context.Background(),
							s.testAgent,
							"test-machine-id",
							"test-agent",
						))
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
			// A call that does not return holds agent-config.
			done := make(chan error, 1)
			go func() {
				done <- agent.ExportHandleDrainDetection(
					context.Background(),
					s.testAgent,
					"test-machine-id",
					"test-agent",
				)
			}()
			select {
			case err := <-done:
				if tt.wantErr != "" {
					s.EqualError(err, tt.wantErr)
				} else {
					s.NoError(err)
				}
			case <-time.After(3 * time.Second):
				s.FailNow("the drain did not return")
			}
			tt.validateFunc(agent.GetAgentState(s.testAgent))
		})
	}
}

func TestDrainPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DrainPublicTestSuite))
}

// consumerSet is the number of consumers in the set of the test agent: for
// query jobs and for modify jobs, the one of _any and its own, which
// filters on its label group:web too.
const consumerSet = 4

// wholeSet waits until each consumer of a set started. A set starts each
// consumer on its own goroutine.
func (s *DrainPublicTestSuite) wholeSet(
	started *atomic.Int32,
) {
	s.Require().Eventually(func() bool { return started.Load() == consumerSet },
		5*time.Second, time.Millisecond)
}

func (s *DrainPublicTestSuite) TearDownSubTest() {
	agent.ResetDrainStuckAfter()
}
