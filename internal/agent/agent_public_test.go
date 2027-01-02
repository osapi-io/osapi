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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os/user"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/agent/identity"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/exec"
	execmocks "github.com/osapi-io/osapi/internal/exec/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/provider/node/disk"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	nodeHost "github.com/osapi-io/osapi/internal/provider/node/host"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	"github.com/osapi-io/osapi/internal/provider/node/memory"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/telemetry/metrics"
	"github.com/osapi-io/osapi/internal/telemetry/process"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AgentPublicTestSuite struct {
	suite.Suite

	mockCtrl      *gomock.Controller
	mockJobClient *mocks.MockJobClient
	appFs         avfs.VFS
	appConfig     config.Config
	logger        *slog.Logger
	// startLog is what an agent logs when a case gives it its own logger.
	startLog  *bytes.Buffer
	mockKV    *agentMocks.MockNATSClient
	testAgent *agent.Agent
	// calls is the order of the consumer and heartbeat writes of Start.
	callsMu sync.Mutex
	calls   []string
}

func (s *AgentPublicTestSuite) record(call string) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	s.calls = append(s.calls, call)
}

// recorded is the order of the writes so far.
func (s *AgentPublicTestSuite) recorded() []string {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()

	return slices.Clone(s.calls)
}

// consumersBefore checks the count of consumers that Start created before
// the first heartbeat.
func (s *AgentPublicTestSuite) consumersBefore(
	want int,
) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	first := slices.Index(s.calls, "heartbeat")
	s.Require().NotEqual(-1, first)
	s.Equal(want, strings.Count(strings.Join(s.calls[:first], ","), "consumer"))
}

// registryMocks are the mocks of one row that registers. A row has its
// own controller: an expectation with no upper bound, as the registration
// has, takes the calls of each later row on a shared controller.
type registryMocks struct {
	ctrl      *gomock.Controller
	jobClient *mocks.MockJobClient
	kv        *agentMocks.MockNATSClient
}

// newRegistryMocks allows the reads and writes of each heartbeat tick
// other than the registration.
func (s *AgentPublicTestSuite) newRegistryMocks() registryMocks {
	ctrl := gomock.NewController(s.T())
	m := registryMocks{
		ctrl:      ctrl,
		jobClient: mocks.NewMockJobClient(ctrl),
		kv:        agentMocks.NewMockNATSClient(ctrl),
	}
	enroll(s.appFs, m.jobClient)
	m.kv.EXPECT().Connection().
		Return(natsclient.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"}).AnyTimes()
	loopReads(m.jobClient)
	m.jobClient.EXPECT().WriteAgentSeen(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	// Start and Stop write started and stopped to the timeline.
	m.jobClient.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).
		AnyTimes()
	// The agent reads its previous registration and facts once, for
	// the timeline; there is none.
	m.kv.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()

	return m
}

// loopReads allows the reads of the loops of an agent that Start runs: its
// drain flag, its config, the deny list of the extensions and the key of the
// controller, which are not there.
func loopReads(
	jobs *mocks.MockJobClient,
) {
	jobs.EXPECT().CheckDrainFlag(gomock.Any(), gomock.Any()).Return("", nil).AnyTimes()
	jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil).AnyTimes()
	jobs.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(job.AgentConfig{}, nil).AnyTimes()
	jobs.EXPECT().ControllerKey(gomock.Any()).
		Return(pki.ControllerKeyRecord{}, false, nil).AnyTimes()
}

// registered waits until a wrote its registration: Start does not wait for the
// first run of a loop.
func (s *AgentPublicTestSuite) registered(
	a *agent.Agent,
) {
	s.Require().Eventually(func() bool { return !a.LastHeartbeatTime().IsZero() },
		5*time.Second, time.Millisecond)
}

// registryAgent builds an agent that registers in the registry bucket.
func (s *AgentPublicTestSuite) registryAgent(
	m registryMocks,
) *agent.Agent {
	cfg := s.appConfig
	cfg.NATS.Registry = config.NATSRegistry{
		Bucket:   "agent-registry",
		TTL:      "30s",
		Storage:  "file",
		Replicas: 1,
	}

	return newTestAgent(newTestAgentParams{
		appFs:           s.appFs,
		appConfig:       cfg,
		logger:          s.logger,
		jobClient:       m.jobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(m.ctrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(m.ctrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(m.ctrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(m.ctrl),
		processProvider: processMocks.NewDefaultMockProvider(m.ctrl),
		registryBucket:  "registry",
		natsClient:      m.kv,
	})
}

func (s *AgentPublicTestSuite) getFreePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

func (s *AgentPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)
	s.appFs = memfs.New()
	s.logger = slog.Default()

	// Mock identity so tests don't depend on /etc/machine-id existing.
	agent.SetGetIdentityFn(func(_ avfs.VFS, _ string) (*identity.Identity, error) {
		return &identity.Identity{
			MachineID: "test-machine-id",
			Hostname:  "test-agent",
		}, nil
	})

	s.appConfig = config.Config{
		NATS: config.NATS{
			Stream: config.NATSStream{Name: "test-stream"},
		},
		Agent: config.AgentConfig{
			Hostname: "test-agent",
			MaxJobs:  5,
			PKI:      config.AgentPKI{KeyDir: keyDir},
			Facts:    config.AgentFacts{Interval: testFactsInterval},
			Consumer: config.AgentConsumer{
				AckWait:       "30s",
				BackOff:       []string{"1s", "2s", "5s"},
				MaxDeliver:    3,
				MaxAckPending: 10,
				ReplayPolicy:  "instant",
			},
		},
	}
	enroll(s.appFs, s.mockJobClient)
	s.mockKV = agentMocks.NewMockNATSClient(s.mockCtrl)
	s.mockKV.EXPECT().
		Connection().
		Return(natsclient.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"}).
		AnyTimes()
	s.testAgent = newTestAgent(newTestAgentParams{
		appConfig:       config.Config{},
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

func (s *AgentPublicTestSuite) TearDownTest() {
	agent.ResetGetIdentityFn()
	s.mockCtrl.Finish()
}

// testFactsInterval is the interval of the facts of the config of the tests,
// which a row that changes it puts back.
const testFactsInterval = "60s"

// jobsActiveName is the name of the jobs-active instrument, which a row that
// breaks it puts back.
var jobsActiveName = instruments.JobsActive.Name

func (s *AgentPublicTestSuite) TearDownSubTest() {
	s.appConfig.Agent.Facts.Interval = testFactsInterval
	instruments.JobsActive.Name = jobsActiveName
	agent.ResetLookPath()
	agent.ResetJoinNATSFns()
	agent.ResetRenewFns()
	behavior.Reset()
	// Restore the default identity mock between table rows so tests
	// that override getIdentityFn (e.g., identity-fails) don't leak
	// into subsequent rows (e.g., pending-state).
	agent.SetGetIdentityFn(func(_ avfs.VFS, _ string) (*identity.Identity, error) {
		return &identity.Identity{
			MachineID: "test-machine-id",
			Hostname:  "test-agent",
		}, nil
	})
	agent.ResetConsumerFirstWait()
	agent.ResetGetAgentHostnameFn()
	agent.ResetCollectFactsFn()
	agent.ResetNewGohaiFn()
	agent.ResetNewManagerFn()
}

func (s *AgentPublicTestSuite) buildAgent() *agent.Agent {
	return newTestAgent(newTestAgentParams{
		appFs:           s.appFs,
		appConfig:       s.appConfig,
		logger:          s.logger,
		jobClient:       s.mockJobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
		processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
	})
}

func (s *AgentPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		validateFunc func(*agent.Agent)
	}{
		{
			name: "creates agent with all providers",
			validateFunc: func(a *agent.Agent) {
				s.NotNil(a)

				a.SetSubComponents(map[string]job.SubComponentInfo{
					"agent.heartbeat": {Status: "ok"},
				})
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(s.buildAgent())
		})
	}
}

func (s *AgentPublicTestSuite) TestStart() {
	// blockCh holds the consumers of the row whose stop times out.
	blockCh := make(chan struct{})
	tests := []struct {
		name      string
		setupFunc func() *agent.Agent
		wantErr   string
		stopFunc  func(a *agent.Agent)
	}{
		{
			name: "when the registry is not set, starts with no heartbeat and stops",
			setupFunc: func() *agent.Agent {
				// Start and Stop write started and stopped to the timeline.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "when the stale staged files cannot be removed, the agent warns and starts",
			setupFunc: func() *agent.Agent {
				// The staging directory is a file, so its read fails.
				s.Require().NoError(s.appFs.MkdirAll("/var/lib/osapi/agent", 0o755))
				s.Require().NoError(s.appFs.WriteFile("/var/lib/osapi/agent/staging", nil, 0o600))
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)
				s.startLog = &bytes.Buffer{}

				return newTestAgent(newTestAgentParams{
					appFs:           s.appFs,
					appConfig:       s.appConfig,
					logger:          slog.New(slog.NewTextHandler(s.startLog, nil)),
					jobClient:       s.mockJobClient,
					streamName:      "test-stream",
					hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
					diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
					memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
					loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
					processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
				})
			},
			stopFunc: func(a *agent.Agent) {
				s.Contains(s.startLog.String(), "remove the stale staged files")
				a.Stop(context.Background())
			},
		},
		{
			// A consumer that filtered on the labels of the file only would
			// pass the jobs of the labels of the controller that came while
			// the agent was away.
			name: "when the controller's config of the agent has a label, the first consumer filters on it",
			setupFunc: func() *agent.Agent {
				s.SetupTest()
				s.calls = nil
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(job.AgentConfig{Version: 1, Labels: map[string]string{"group": "web"}}, nil).
					AnyTimes()
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					DoAndReturn(func(_ context.Context, _ string, c jetstream.ConsumerConfig) error {
						s.record(strings.Join(c.FilterSubjects, " "))

						return nil
					}).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				s.Contains(s.recorded(),
					"jobs.query._all jobs.query.host.test_machine_id jobs.query.label.group.web")
				a.Stop(context.Background())
			},
		},
		{
			name: "when the controller's config of the agent does not read at the start, the agent still consumes",
			setupFunc: func() *agent.Agent {
				s.SetupTest()
				s.calls = nil
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(job.AgentConfig{}, errors.New("timeout")).
					AnyTimes()
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					DoAndReturn(func(_ context.Context, _ string, c jetstream.ConsumerConfig) error {
						s.record(strings.Join(c.FilterSubjects, " "))

						return nil
					}).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				s.Contains(s.recorded(), "jobs.query._all jobs.query.host.test_machine_id")
				a.Stop(context.Background())
			},
		},
		{
			name: "when the registry is set, registers and deregisters",
			setupFunc: func() *agent.Agent {
				m := s.newRegistryMocks()
				m.kv.EXPECT().
					KVPut(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					MinTimes(1)
				m.kv.EXPECT().
					KVDelete(gomock.Any(), "registry", gomock.Any()).
					Return(nil).
					Times(1)
				m.jobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				m.jobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.registryAgent(m)
			},
			stopFunc: func(a *agent.Agent) {
				s.registered(a)
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "when a heartbeat runs at the stop, the delete of the registration waits for it",
			setupFunc: func() *agent.Agent {
				s.calls = nil
				m := s.newRegistryMocks()
				m.kv.EXPECT().
					KVPut(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _, _ string, _ []byte) (uint64, error) {
						s.record("heartbeat")
						<-ctx.Done()
						time.Sleep(20 * time.Millisecond)
						s.record("heartbeat ends")

						return 1, nil
					}).
					MinTimes(1)
				m.kv.EXPECT().
					KVDelete(gomock.Any(), "registry", gomock.Any()).
					DoAndReturn(func(context.Context, string, string) error {
						s.record("delete")

						return nil
					})
				m.jobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				m.jobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.registryAgent(m)
			},
			stopFunc: func(a *agent.Agent) {
				s.Require().Eventually(func() bool { return len(s.recorded()) > 0 },
					5*time.Second, time.Millisecond)
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)

				calls := s.recorded()
				s.Contains(calls, "heartbeat ends")
				s.Equal("delete", calls[len(calls)-1])
			},
		},
		{
			// The consumers deliver only the jobs sent after they exist, so
			// Start creates each one before the first heartbeat makes the
			// agent Ready (osapi-io/osapi#1560).
			name: "when the registry is set, creates each job consumer before the first heartbeat",
			setupFunc: func() *agent.Agent {
				s.calls = nil
				m := s.newRegistryMocks()
				m.kv.EXPECT().
					KVPut(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte) (uint64, error) {
						s.record("heartbeat")

						return 1, nil
					}).
					MinTimes(1)
				m.kv.EXPECT().
					KVDelete(gomock.Any(), "registry", gomock.Any()).
					Return(nil).
					Times(1)
				m.jobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					DoAndReturn(func(context.Context, string, jetstream.ConsumerConfig) error {
						s.record("consumer")

						return nil
					}).
					Times(4)
				m.jobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.registryAgent(m)
			},
			stopFunc: func(a *agent.Agent) {
				s.registered(a)
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)

				s.consumersBefore(4)
			},
		},
		{
			name: "when the consumers are slow to create, the heartbeat starts after the wait",
			setupFunc: func() *agent.Agent {
				s.calls = nil
				agent.SetConsumerFirstWait(20 * time.Millisecond)
				m := s.newRegistryMocks()
				m.kv.EXPECT().
					KVPut(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte) (uint64, error) {
						s.record("heartbeat")

						return 1, nil
					}).
					MinTimes(1)
				m.kv.EXPECT().
					KVDelete(gomock.Any(), "registry", gomock.Any()).
					Return(nil).
					Times(1)
				m.jobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ string, _ jetstream.ConsumerConfig) error {
						<-ctx.Done()
						s.record("consumer")

						return ctx.Err()
					}).
					Times(4)
				m.jobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					MaxTimes(6)

				return s.registryAgent(m)
			},
			stopFunc: func(a *agent.Agent) {
				s.registered(a)
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)

				s.consumersBefore(0)
			},
		},
		{
			name: "warns when a behavior's program is missing, and starts",
			setupFunc: func() *agent.Agent {
				behavior.Register(behavior.Define("neighbors", "Neighbors", behavior.Node,
					behavior.Runs("ip"),
				))
				agent.SetLookPath(func(string) (string, error) {
					return "", errors.New("not found")
				})
				// Start and Stop write started and stopped to the timeline.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "when a job instrument has a bad name, returns its error",
			setupFunc: func() *agent.Agent {
				instruments.JobsActive.Name = "a bad name"
				a := s.buildAgent()
				a.SetMeterProvider(sdkmetric.NewMeterProvider())

				return a
			},
			wantErr: "the job metrics:",
			stopFunc: func(a *agent.Agent) {
				s.Error(a.IsReady(context.Background()))
			},
		},
		{
			name: "returns early when identity resolution fails",
			setupFunc: func() *agent.Agent {
				agent.SetGetIdentityFn(func(_ avfs.VFS, _ string) (*identity.Identity, error) {
					return nil, fmt.Errorf("machine-id not found")
				})

				return s.buildAgent()
			},
			wantErr: "resolve the agent's identity: machine-id not found",
			stopFunc: func(a *agent.Agent) {
				// The agent did not start: the identity failed.
				err := a.IsReady(context.Background())
				s.Error(err)

				// No stopped event: the mock job client has no
				// WriteAgentTimelineEvent expectation, so a write fails the
				// test.
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				a.Stop(stopCtx)
			},
		},
		{
			name: "returns early when PKI enrollment fails",
			setupFunc: func() *agent.Agent {
				cfg := s.appConfig
				cfg.Agent.PKI = config.AgentPKI{
					KeyDir: "/nonexistent/keys",
				}

				// Use failfs to make the key directory creation fail.
				ffs := failfs.New(memfs.New())
				_ = ffs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnMkdirAll {
						return errors.New("permission denied")
					}
					return nil
				})

				return newTestAgent(newTestAgentParams{
					appFs:           ffs,
					appConfig:       cfg,
					logger:          s.logger,
					jobClient:       s.mockJobClient,
					streamName:      "test-stream",
					hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
					diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
					memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
					loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
					processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
				})
			},
			wantErr: "PKI enrollment:",
			stopFunc: func(a *agent.Agent) {
				// The agent did not start: the PKI enrollment failed.
				err := a.IsReady(context.Background())
				s.Error(err)
			},
		},
		{
			name: "enters pending state when not enrolled skips consumers",
			setupFunc: func() *agent.Agent {
				fs := memfs.New()

				cfg := s.appConfig
				cfg.Agent.PKI = config.AgentPKI{
					KeyDir: "/keys",
				}

				// No CreateOrUpdateConsumer/ConsumeJobs expectations:
				// consumers must NOT be started in pending state.

				// PKI enrollment loads a keypair even while pending, and
				// wires it and the machine ID into the job client, as
				// enroll in SetupTest expects.

				// The loops run while it is pending: agent-enroll asks the
				// controller to admit it.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockKV.EXPECT().
					Subscribe(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&nats.Subscription{}, nil).
					AnyTimes()
				s.mockKV.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()

				return newTestAgent(newTestAgentParams{
					appFs:           fs,
					appConfig:       cfg,
					logger:          s.logger,
					jobClient:       s.mockJobClient,
					streamName:      "test-stream",
					hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
					diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
					memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
					loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
					processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
					natsClient:      s.mockKV,
				})
			},
			stopFunc: func(a *agent.Agent) {
				// The agent is pending, and the consumers did not start.
				state := agent.GetAgentState(a)
				s.Equal(types.AgentPending, state)

				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "returns early when preflight fails, and logs a host with no name",
			setupFunc: func() *agent.Agent {
				agent.SetGetIdentityFn(func(_ avfs.VFS, _ string) (*identity.Identity, error) {
					return &identity.Identity{
						MachineID:   "test-machine-id",
						Hostname:    "unknown",
						HostnameErr: errors.New("read the hostname: it is empty"),
					}, nil
				})
				// The agent runs as its own user, and its status cannot be
				// read: a fatal check.
				mockExecMgr := execmocks.NewMockManager(s.mockCtrl)
				agent.SetPlatformFns(
					func() string { return "debian" },
					func() bool { return false },
				)
				agent.SetPreflightHost(
					func() (*user.User, error) { return &user.User{Username: "osapi"}, nil },
					func() ([]string, error) { return nil, nil })
				s.T().Cleanup(func() {
					agent.ResetPlatformFns()
					agent.ResetPreflight()
				})

				cfg := s.appConfig

				agent.SetProcessGroups(func() ([]int, error) { return []int{0}, nil })
				s.T().Cleanup(agent.ResetProcessGroups)
				s.startLog = &bytes.Buffer{}

				return newTestAgent(newTestAgentParams{
					appFs:           s.appFs,
					appConfig:       cfg,
					logger:          slog.New(slog.NewTextHandler(s.startLog, nil)),
					jobClient:       s.mockJobClient,
					streamName:      "test-stream",
					hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
					diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
					memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
					loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
					processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
					execManager:     mockExecMgr,
				})
			},
			wantErr: "a preflight check failed, so the agent cannot start",
			stopFunc: func(a *agent.Agent) {
				s.Contains(s.startLog.String(), "read the hostname: it is empty")
				// Agent should not have started consumers, so IsReady fails.
				err := a.IsReady(context.Background())
				s.Error(err)
			},
		},
		{
			name: "starts when preflight passes",
			setupFunc: func() *agent.Agent {
				// The agent runs as a different user, as osapi agent start
				// in a test runs it: each finding is a warning.
				mockExecMgr := execmocks.NewMockManager(s.mockCtrl)
				agent.SetPreflightHost(
					func() (*user.User, error) { return &user.User{Username: "dev"}, nil },
					func() ([]string, error) { return nil, nil })
				// No group: the groups check passes, and the other
				// findings are warnings.
				agent.SetProcessGroups(func() ([]int, error) { return nil, nil })
				s.T().Cleanup(agent.ResetProcessGroups)
				s.T().Cleanup(agent.ResetPreflight)

				cfg := s.appConfig

				// Start and Stop write started and stopped to the timeline.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				return newTestAgent(newTestAgentParams{
					appFs:           s.appFs,
					appConfig:       cfg,
					logger:          s.logger,
					jobClient:       s.mockJobClient,
					streamName:      "test-stream",
					hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
					diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
					memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
					loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
					processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
					execManager:     mockExecMgr,
				})
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "stop times out when agents are slow to finish",
			setupFunc: func() *agent.Agent {
				// Start and Stop write started and stopped to the timeline.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						_ interface{},
						_ interface{},
					) error {
						<-blockCh
						return nil
					}).
					Times(4)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithCancel(context.Background())
				cancel()

				a.Stop(stopCtx)

				// The agent ends before TearDownSubTest puts back what its loops
				// read.
				close(blockCh)
				a.Stop(context.Background())
			},
		},
		{
			name: "when the loops cannot start, it is the error, and the agent is not ready, " +
				"but it read the deny list before them",
			setupFunc: func() *agent.Agent {
				// New mocks: the rows above allow each read of the deny list.
				s.SetupTest()
				s.mockJobClient.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{{Name: "acme.raid", Reason: "a bug", By: "alice"}}, nil)
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(job.AgentConfig{}, nil)
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)
				s.appConfig.Agent.Reconcilers = config.Reconcilers{Resync: "7m", Workers: 3}
				agent.SetNewManagerFn(func(
					c reconciler.Config, _ map[*reconciler.Definition]reconciler.Step,
				) (*reconciler.Manager, error) {
					// The keys of the agent give each reconciler with no value
					// of its own its resync and its workers.
					s.Equal(7*time.Minute, c.Resync)
					s.Equal(3, c.Workers)

					return nil, errors.New("no handler")
				})

				return s.buildAgent()
			},
			wantErr: "make the loops of the agent: no handler",
			stopFunc: func(a *agent.Agent) {
				s.Error(a.IsReady(context.Background()))
				s.Contains(agent.ExportRefused(a, "acme.raid"), "disabled in the fleet, by alice")
				a.Stop(context.Background())
			},
		},
		{
			name: "when the resync of the loops does not parse, it is the error",
			setupFunc: func() *agent.Agent {
				s.SetupTest()
				s.mockJobClient.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(job.AgentConfig{}, nil)
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)
				s.appConfig.Agent.Reconcilers = config.Reconcilers{Resync: "soon"}
				agent.SetNewManagerFn(func(
					reconciler.Config, map[*reconciler.Definition]reconciler.Step,
				) (*reconciler.Manager, error) {
					return nil, nil
				})

				return s.buildAgent()
			},
			wantErr: "make the loops of the agent: agent.reconcilers.resync: time: invalid duration",
			stopFunc: func(a *agent.Agent) {
				s.Error(a.IsReady(context.Background()))
				a.Stop(context.Background())
			},
		},
		{
			name: "when the deny list does not read at the start, the agent runs no extension",
			setupFunc: func() *agent.Agent {
				// New mocks: the rows above allow each read of the deny list.
				s.SetupTest()
				s.mockJobClient.EXPECT().ExtensionDenials(gomock.Any()).
					Return(nil, errors.New("timeout"))
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(job.AgentConfig{}, nil)
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)
				agent.SetNewManagerFn(func(
					reconciler.Config, map[*reconciler.Definition]reconciler.Step,
				) (*reconciler.Manager, error) {
					return nil, errors.New("no handler")
				})

				return s.buildAgent()
			},
			wantErr: "make the loops of the agent: no handler",
			stopFunc: func(a *agent.Agent) {
				s.Error(a.IsReady(context.Background()))
				s.Equal("the agent has not read the deny list of the extensions",
					agent.ExportRefused(a, "acme.raid"))
				a.Stop(context.Background())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := tt.setupFunc()
			err := a.Start()
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			tt.stopFunc(a)
		})
	}
}

func (s *AgentPublicTestSuite) TestStop() {
	tests := []struct {
		name string
		// shutdown is agent.shutdown_timeout.
		shutdown string
		// ends is when the job that runs at the stop ends.
		ends time.Duration
		// untracked is a consumer that runs past the stop with no job, such
		// as one that did not start yet.
		untracked bool
		// claimed is a job that the agent claimed and did not start.
		claimed      bool
		setup        func(m registryMocks)
		validateFunc func(events []string)
	}{
		{
			name:     "when a job runs at the stop, the agent waits for it before it leaves the registry",
			shutdown: "5s",
			ends:     100 * time.Millisecond,
			validateFunc: func(events []string) {
				s.Equal([]string{"job ended", "deregistered"}, events)
			},
		},
		{
			name: "when a job still runs at agent.shutdown_timeout, the agent cuts it and leaves, " +
				"and the stop does not wait for it, so NATS gives it to the next start",
			shutdown: "50ms",
			ends:     time.Second,
			setup: func(m registryMocks) {
				m.jobClient.EXPECT().
					WriteCut(gomock.Any(), "job-1", "test-machine-id", "behavior.package.update").
					Return(nil)
			},
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered"}, events)
			},
		},
		{
			name:     "when a stop cuts, it cuts the job that started, not the claim",
			shutdown: "50ms",
			ends:     time.Second,
			claimed:  true,
			setup: func(m registryMocks) {
				m.jobClient.EXPECT().
					WriteCut(gomock.Any(), "job-1", "test-machine-id", "behavior.package.update").
					Return(nil)
			},
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered"}, events)
			},
		},
		{
			name:     "when the marker of a cut does not write, the agent still leaves",
			shutdown: "50ms",
			ends:     time.Second,
			setup: func(m registryMocks) {
				m.jobClient.EXPECT().
					WriteCut(gomock.Any(), "job-1", "test-machine-id", "behavior.package.update").
					Return(errors.New("nats down"))
			},
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered"}, events)
			},
		},
		{
			name:     "when agent.shutdown_timeout does not parse, the stop cuts the job at once",
			shutdown: "soon",
			ends:     time.Second,
			setup: func(m registryMocks) {
				m.jobClient.EXPECT().
					WriteCut(gomock.Any(), "job-1", "test-machine-id", "behavior.package.update").
					Return(nil)
			},
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered"}, events)
			},
		},
		{
			name: "when a consumer runs past agent.shutdown_timeout with no job, " +
				"the stop cuts nothing and waits for it",
			shutdown:  "50ms",
			ends:      150 * time.Millisecond,
			untracked: true,
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered", "job ended"}, events)
			},
		},
		{
			name:      "when only a claim runs at agent.shutdown_timeout, the stop cuts nothing and waits",
			shutdown:  "50ms",
			ends:      150 * time.Millisecond,
			untracked: true,
			claimed:   true,
			validateFunc: func(events []string) {
				s.Equal([]string{"deregistered", "job ended"}, events)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := s.newRegistryMocks()
			var mu sync.Mutex
			var events []string
			event := func(e string) {
				mu.Lock()
				defer mu.Unlock()
				events = append(events, e)
			}
			release := make(chan struct{})
			// The job of a cut row ends after the stop, or at the cleanup.
			end := sync.OnceFunc(func() { close(release) })
			s.T().Cleanup(end)
			var started atomic.Int32
			m.jobClient.EXPECT().
				CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
				Return(nil).AnyTimes()
			// One consumer runs a job that ignores the stop until it ends.
			m.jobClient.EXPECT().
				ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, _, name string, _ any, _ any) error {
					started.Add(1)
					if strings.HasSuffix(name, "modify_any") {
						<-release
						event("job ended")

						return nil
					}
					<-ctx.Done()

					return ctx.Err()
				}).AnyTimes()
			m.kv.EXPECT().KVDelete(gomock.Any(), "registry", gomock.Any()).
				DoAndReturn(func(context.Context, string, string) error {
					event("deregistered")

					return nil
				})
			if tc.setup != nil {
				tc.setup(m)
			}
			a := s.registryAgent(m)
			cfg := agent.GetAgentAppConfig(a)
			cfg.Agent.ShutdownTimeout = tc.shutdown
			agent.SetAgentAppConfig(a, cfg)
			agent.SetAgentState(a, types.AgentReady)
			agent.SetAgentMachineID(a, "test-machine-id")
			agent.SetAgentStarted(a)
			ctx, cancel := context.WithCancel(context.Background())
			s.T().Cleanup(cancel)
			agent.SetAgentLifecycle(ctx, nil, a, cancel, nil)
			agent.ExportStartConsumers(a)
			s.Require().Eventually(func() bool { return started.Load() == 4 },
				time.Second, time.Millisecond)
			if !tc.untracked {
				agent.ExportTrack(a, "job-1", "behavior.package.update", false)
			}
			if tc.claimed {
				s.Require().True(agent.ExportClaim(a, "job-claimed"))
			}
			time.AfterFunc(tc.ends, end)

			stopCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			a.Stop(stopCtx)

			mu.Lock()
			defer mu.Unlock()
			tc.validateFunc(events)
		})
	}
}

// TestClaim is the record of a job that the agent takes: a second delivery
// of a job that runs gets no claim.
func (s *AgentPublicTestSuite) TestClaim() {
	tests := []struct {
		name         string
		validateFunc func(a *agent.Agent)
	}{
		{
			name: "when the agent does not run the job, it claims it",
			validateFunc: func(a *agent.Agent) {
				s.True(agent.ExportClaim(a, "job-1"))
			},
		},
		{
			name: "when the agent claimed the job, a second claim fails",
			validateFunc: func(a *agent.Agent) {
				s.Require().True(agent.ExportClaim(a, "job-1"))
				s.False(agent.ExportClaim(a, "job-1"))
				s.True(agent.ExportClaim(a, "job-2"))
			},
		},
		{
			name: "when the job runs, a second claim fails until the job ends",
			validateFunc: func(a *agent.Agent) {
				s.Require().True(agent.ExportClaim(a, "job-1"))
				agent.ExportTrack(a, "job-1", "behavior.package.update", false)
				s.False(agent.ExportClaim(a, "job-1"))
				agent.ExportUntrack(a, "job-1")
				s.True(agent.ExportClaim(a, "job-1"))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(s.buildAgent())
		})
	}
}

func (s *AgentPublicTestSuite) TestIsReady() {
	tests := []struct {
		name      string
		setupFunc func() *agent.Agent
		// started is an agent that setupFunc started.
		started      bool
		validateFunc func(error)
	}{
		{
			name: "returns error when agent not started",
			setupFunc: func() *agent.Agent {
				return s.buildAgent()
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "agent not started")
			},
		},
		{
			name: "returns nil when agent is started",
			setupFunc: func() *agent.Agent {
				// Start and Stop write started and stopped to the timeline.
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				a := s.buildAgent()
				s.Require().NoError(a.Start())

				return a
			},
			started: true,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// A health check reads IsReady from its own goroutine while the
			// agent starts. With -race, a read of the context with no lock
			// fails the row.
			name: "returns nil when read while the agent starts",
			setupFunc: func() *agent.Agent {
				loopReads(s.mockJobClient)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(4)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(4)

				a := s.buildAgent()
				read := make(chan struct{})
				go func() {
					defer close(read)
					_ = a.IsReady(context.Background())
				}()
				s.Require().NoError(a.Start())
				<-read

				return a
			},
			started: true,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := tt.setupFunc()
			if tt.started {
				// The agent stops before TearDownSubTest puts back what its
				// loops read.
				defer a.Stop(context.Background())
			}

			tt.validateFunc(a.IsReady(context.Background()))
		})
	}
}

func (s *AgentPublicTestSuite) TestSetMeterProvider() {
	tests := []struct {
		name         string
		validateFunc func(*metrics.Server, *agent.Agent)
	}{
		{
			name: "creates OTEL instruments without panic",
			validateFunc: func(srv *metrics.Server, a *agent.Agent) {
				s.Require().NotNil(srv)

				s.NotPanics(func() {
					a.SetMeterProvider(srv.MeterProvider())
				})
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := s.buildAgent()

			port := s.getFreePort()
			srv, err := metrics.New("127.0.0.1", port, slog.Default())
			s.Require().NoError(err)
			tt.validateFunc(srv, a)

			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			srv.Stop(ctx)
		})
	}
}

func (s *AgentPublicTestSuite) TestLastHeartbeatTime() {
	tests := []struct {
		name         string
		validateFunc func(time.Time)
	}{
		{
			name: "returns zero time before any heartbeat",
			validateFunc: func(got time.Time) {
				s.True(got.IsZero())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := s.buildAgent()

			tt.validateFunc(a.LastHeartbeatTime())
		})
	}
}

func TestAgentPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentPublicTestSuite))
}

// TestLifecycle: an event goes to the agent's timeline under its machine
// ID, and a write that fails is logged, not fatal.
func (s *AgentPublicTestSuite) TestLifecycle() {
	tests := []struct {
		name         string
		writeErr     error
		event        string
		message      string
		validateFunc func(written []string)
	}{
		{
			name:    "when the write succeeds, it writes the event to the timeline",
			event:   "started",
			message: "started, version v1.2.3",
			validateFunc: func(written []string) {
				s.Equal(
					[]string{"m-1", "web-01", "started", "started, version v1.2.3", "agent m-1"},
					written,
				)
			},
		},
		{
			// lifecycle logs the error and returns: Start and Stop go on.
			name:     "when the write fails, it logs and goes on",
			writeErr: errors.New("kv down"),
			event:    "stopped",
			message:  "stopped",
			validateFunc: func(written []string) {
				s.Equal([]string{"m-1", "web-01", "stopped", "stopped", "agent m-1"}, written)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var written []string
			s.mockJobClient.EXPECT().
				WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, machineID, hostname, event, message string, actor job.Actor) error {
					written = []string{
						machineID,
						hostname,
						event,
						message,
						actor.Kind + " " + actor.Name,
					}

					return tt.writeErr
				})

			agent.ExportLifecycle(s.buildAgent(), "m-1", "web-01", tt.event, tt.message)

			tt.validateFunc(written)
		})
	}
}

func (s *AgentPublicTestSuite) TestVersionOrUnknown() {
	tests := []struct {
		name         string
		version      string
		validateFunc func(got string)
	}{
		{
			name:    "when the version is set, it gives the version",
			version: "v1.2.3",
			validateFunc: func(got string) {
				s.Equal("v1.2.3", got)
			},
		},
		{
			name: "when the version is not set, it gives unknown",
			validateFunc: func(got string) {
				s.Equal("unknown", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := s.buildAgent()
			if tt.version != "" {
				a.SetVersion(tt.version)
			}

			tt.validateFunc(agent.ExportVersionOrUnknown(a))
		})
	}
}

// In order for `go test` to run this suite, we need to create
// a normal test function and pass our suite to suite.Run.
// newTestAgentParams holds all provider dependencies for building a test agent.
// This mirrors the old agent.New() parameter list, making test migration mechanical.
type newTestAgentParams struct {
	appFs           avfs.VFS
	appConfig       config.Config
	logger          *slog.Logger
	jobClient       client.JobClient
	streamName      string
	hostProvider    nodeHost.Provider
	diskProvider    disk.Provider
	memoryProvider  memory.Provider
	loadProvider    load.Provider
	processProvider process.Provider
	execManager     exec.Manager
	registryBucket  string
	factsBucket     string
	natsClient      agent.NATSClient
}

// newTestAgent builds a ProviderRegistry from the supplied providers and
// constructs an Agent. Each test suite uses it in place of the old
// 19-argument agent.New() call.
func newTestAgent(
	p newTestAgentParams,
) *agent.Agent {
	logger := p.logger
	if logger == nil {
		logger = slog.Default()
	}

	streamName := p.streamName
	if streamName == "" {
		streamName = "test-stream"
	}

	execManager := p.execManager

	registry := agent.NewProviderRegistry()

	registry.Register("node", agent.NewNodeProcessor(logger))

	// The handler tests send network.ping.do as a sample job. The network
	// domain is a behavior now, so a test processor answers it.
	registry.Register(
		"network",
		func(context.Context, job.Request) (json.RawMessage, error) {
			return json.RawMessage(`{"packets_sent":3,"packets_received":3,"packet_loss":0}`), nil
		},
	)

	a := agent.New(
		p.appFs,
		p.appConfig,
		logger,
		p.jobClient,
		streamName,
		p.hostProvider,
		p.diskProvider,
		p.memoryProvider,
		p.loadProvider,
		p.processProvider,
		registry,
		p.registryBucket,
		p.factsBucket,
		execManager,
		p.natsClient,
	)
	// The agent is enrolled: it trusts testControllerKey, and verifies
	// each job that signedJob signs with it.
	agent.SetAgentPKIManager(a, trustedPKI())

	return a
}

// testControllerKey signs the jobs of the tests, as the controller does. A key
// from crypto/rand does not fail.
var testControllerPub, testControllerPriv, _ = pki.GenerateKey()

// trustedPKI is the keys of an enrolled agent, which trusts
// testControllerKey.
func trustedPKI() *pki.Manager {
	m := pki.New(memfs.New(), keyDir, "agent", pki.WithEncryptionKey())
	_ = m.LoadOrGenerate(context.Background())
	m.SetControllerPublicKey(testControllerPub)

	return m
}

// signedJob is the job data payload in the envelope that the controller
// writes, signed with testControllerKey.
func signedJob(
	payload string,
) []byte {
	data, _ := json.Marshal(job.SignedEnvelope{
		Payload:     []byte(payload),
		Signature:   pki.Sign(testControllerPriv, []byte(payload)),
		Fingerprint: "SHA256:test-controller",
	})

	return data
}

// keyDir is the PKI key directory of the test agents.
const keyDir = "/keys"

// enroll makes the agent of fs enrolled: keyDir has the controller's public
// key, so Start takes jobs at once and does not wait for admission. The
// enrollment gives the job client the agent's signer and machine ID.
func enroll(
	fs avfs.VFS,
	jobClient *mocks.MockJobClient,
) {
	ctrlPub, _, _ := pki.GenerateKey()
	_ = fs.MkdirAll(keyDir, 0o700)
	_ = fs.WriteFile(keyDir+"/enrolled-controller.pub", pki.PublicKeyPEM(ctrlPub), 0o644)
	jobClient.EXPECT().SetPKISigner(gomock.Any()).AnyTimes()
	jobClient.EXPECT().SetMachineID(gomock.Any()).AnyTimes()
}
