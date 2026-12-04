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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	sourcemocks "github.com/osapi-io/gohai/pkg/gohai/source/mocks"
	"github.com/stretchr/testify/suite"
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

func (s *AgentPublicTestSuite) TearDownSubTest() {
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
	tests := []struct {
		name      string
		setupFunc func() *agent.Agent
		wantErr   string
		stopFunc  func(a *agent.Agent)
	}{
		{
			name: "starts and stops gracefully",
			setupFunc: func() *agent.Agent {
				// Start and Stop write started and stopped to the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(6)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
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
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(6)

				return s.buildAgent()
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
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
				// Agent should not have started — identity failed.
				err := a.IsReady()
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
				// Agent should not have started — PKI enrollment failed.
				err := a.IsReady()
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
				})
			},
			stopFunc: func(a *agent.Agent) {
				// Agent should be in pending state — consumers not started.
				state := agent.GetAgentState(a)
				s.Equal(types.AgentPending, state)

				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				a.Stop(stopCtx)
			},
		},
		{
			name: "returns early when preflight fails",
			setupFunc: func() *agent.Agent {
				mockExecMgr := execmocks.NewMockManager(s.mockCtrl)
				mockExecMgr.EXPECT().
					RunCmd(gomock.Any(), "sudo", gomock.Any()).
					Return("", fmt.Errorf("sudo: a password is required")).
					AnyTimes()

				cfg := s.appConfig
				cfg.Agent.PrivilegeEscalation = config.PrivilegeEscalation{
					Enabled: true,
				}

				// The kernel default permits no group a ping: the agent warns
				// at each start, before the preflight.
				runner := sourcemocks.NewMockRunner(gomock.NewController(s.T()))
				runner.EXPECT().Execute(gomock.Any(), "sysctl", "-a").
					Return([]byte("net.ipv4.ping_group_range = 1\t0\n"), nil)
				agent.SetPingSources(source.Sources{Exec: runner, Family: "debian"})
				agent.SetProcessGroups(func() ([]int, error) { return []int{0}, nil })
				s.T().Cleanup(func() {
					agent.ResetPingSources()
					agent.ResetProcessGroups()
				})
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
				// Agent should not have started consumers, so IsReady fails.
				err := a.IsReady()
				s.Error(err)
				s.Contains(s.startLog.String(), "a ping from this agent fails")
				s.Contains(s.startLog.String(), "net.ipv4.ping_group_range (1 0)")
			},
		},
		{
			name: "starts when preflight passes",
			setupFunc: func() *agent.Agent {
				mockExecMgr := execmocks.NewMockManager(s.mockCtrl)
				mockExecMgr.EXPECT().
					RunCmd(gomock.Any(), "sudo", gomock.Any()).
					Return("/usr/bin/something", nil).
					AnyTimes()

				// Write a fake proc status file with all capabilities set.
				tmpDir := s.T().TempDir()
				path := filepath.Join(tmpDir, "status")
				err := os.WriteFile(
					path,
					[]byte("Name:\tosapi\nCapEff:\t000000000000102f\n"),
					0o644,
				)
				s.Require().NoError(err)
				agent.SetProcStatusPath(path)
				s.T().Cleanup(func() {
					agent.ResetProcStatusPath()
				})

				cfg := s.appConfig
				cfg.Agent.PrivilegeEscalation = config.PrivilegeEscalation{
					Enabled: true,
				}

				// Start and Stop write started and stopped to the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(6)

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
				blockCh := make(chan struct{})

				// Start and Stop write started and stopped to the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)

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
					Times(6)

				a := s.buildAgent()

				// Schedule cleanup after Stop returns
				s.T().Cleanup(func() {
					close(blockCh)
					time.Sleep(10 * time.Millisecond)
				})

				return a
			},
			stopFunc: func(a *agent.Agent) {
				stopCtx, cancel := context.WithCancel(context.Background())
				cancel()

				a.Stop(stopCtx)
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

func (s *AgentPublicTestSuite) TestIsReady() {
	tests := []struct {
		name         string
		setupFunc    func() *agent.Agent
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
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)

				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(6)

				a := s.buildAgent()
				s.Require().NoError(a.Start())
				s.T().Cleanup(func() {
					stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()

					a.Stop(stopCtx)
				})

				return a
			},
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
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					Times(6)
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					Times(6)

				a := s.buildAgent()
				read := make(chan struct{})
				go func() {
					defer close(read)
					_ = a.IsReady()
				}()
				s.Require().NoError(a.Start())
				<-read
				s.T().Cleanup(func() {
					stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()

					a.Stop(stopCtx)
				})

				return a
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := tt.setupFunc()
			tt.validateFunc(a.IsReady())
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

func TestAgentPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(AgentPublicTestSuite))
}

// TestLifecycle: an event goes to the agent's timeline under its machine
// ID, and a write that fails is logged, not fatal.
func (s *AgentPublicTestSuite) TestLifecycle() {
	a := s.buildAgent()
	s.mockJobClient.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), "m-1", "web-01", "started", "started, version v1.2.3").
		Return(nil)
	a.SetVersion("v1.2.3")
	agent.ExportLifecycle(
		a,
		"m-1",
		"web-01",
		"started",
		"started, version "+agent.ExportVersionOrUnknown(a),
	)

	s.mockJobClient.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), "m-1", "web-01", "stopped", "stopped").
		Return(errors.New("kv down"))
	s.NotPanics(func() { agent.ExportLifecycle(a, "m-1", "web-01", "stopped", "stopped") })

	s.Equal("unknown", agent.ExportVersionOrUnknown(s.buildAgent()))
}

// TestStateUnderConcurrentAccess runs the drain check against a state another
// goroutine is writing, which is what the heartbeat goroutine and an enrollment
// acceptance do to each other.
func (s *AgentPublicTestSuite) TestStateUnderConcurrentAccess() {
	s.mockJobClient.EXPECT().
		CheckDrainFlag(gomock.Any(), "test-machine-id").
		Return(false, nil).
		AnyTimes()

	const iterations = 50

	var wg sync.WaitGroup

	wg.Add(3)

	go func() {
		defer wg.Done()

		for range iterations {
			agent.ExportHandleDrainDetection(
				context.Background(),
				s.testAgent,
				"test-machine-id",
				"test-agent",
			)
		}
	}()

	go func() {
		defer wg.Done()

		for range iterations {
			agent.SetAgentState(s.testAgent, types.AgentReady)
		}
	}()

	go func() {
		defer wg.Done()

		for range iterations {
			s.NotEmpty(agent.GetAgentState(s.testAgent))
		}
	}()

	wg.Wait()

	s.Equal(types.AgentReady, agent.GetAgentState(s.testAgent))
}

// TestCachedFactsUnderConcurrentAccess replaces the cached facts while another
// goroutine reads them, which is what the facts refresh does to a job in flight.
func (s *AgentPublicTestSuite) TestCachedFactsUnderConcurrentAccess() {
	const iterations = 50

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		for i := range iterations {
			agent.SetAgentCachedFacts(s.testAgent, &job.FactsRegistration{
				FQDN:     "test-agent",
				CPUCount: i,
			})
		}
	}()

	go func() {
		defer wg.Done()

		for range iterations {
			// Nil until the first write lands, which is itself a valid answer.
			_ = s.testAgent.GetFacts()
		}
	}()

	wg.Wait()

	s.NotNil(agent.GetAgentCachedFacts(s.testAgent))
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
// constructs an Agent — replacing the old 19-argument agent.New() call used
// across all test suites.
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
		p.execManager,
		p.natsClient,
	)
	// The agent is enrolled: it trusts testControllerKey, and verifies
	// each job that signedJob signs with it.
	agent.SetAgentPKIManager(a, trustedPKI())

	return a
}

// testControllerKey signs the jobs of the tests, as the controller does.
var testControllerPub, testControllerPriv, _ = ed25519.GenerateKey(rand.Reader)

// trustedPKI is the keys of an enrolled agent, which trusts
// testControllerKey.
func trustedPKI() *pki.Manager {
	m := pki.New(memfs.New(), keyDir, "agent", pki.WithEncryptionKey())
	_ = m.LoadOrGenerate()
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
		Signature:   ed25519.Sign(testControllerPriv, []byte(payload)),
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
	ctrlPub, _, _ := ed25519.GenerateKey(rand.Reader)
	_ = fs.MkdirAll(keyDir, 0o700)
	_ = fs.WriteFile(keyDir+"/enrolled-controller.pub", pem.EncodeToMemory(&pem.Block{
		Type:  "ED25519 PUBLIC KEY",
		Bytes: ctrlPub,
	}), 0o644)
	jobClient.EXPECT().SetPKISigner(gomock.Any()).AnyTimes()
	jobClient.EXPECT().SetMachineID(gomock.Any()).AnyTimes()
}
