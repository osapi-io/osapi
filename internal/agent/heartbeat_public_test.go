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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	diskProv "github.com/osapi-io/osapi/internal/provider/node/disk"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadProv "github.com/osapi-io/osapi/internal/provider/node/load"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memProv "github.com/osapi-io/osapi/internal/provider/node/memory"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// HeartbeatPublicTestSuite tests the heartbeat methods. TestStart in
// AgentPublicTestSuite has the heartbeat rows of Start.
type HeartbeatPublicTestSuite struct {
	suite.Suite

	mockCtrl      *gomock.Controller
	mockJobClient *mocks.MockJobClient
	mockKV        *agentMocks.MockNATSClient
	testAgent     *agent.Agent
}

func (s *HeartbeatPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)
	// The heartbeat reads the controller's config of the agent.
	s.mockJobClient.EXPECT().
		GetAgentConfig(gomock.Any(), gomock.Any()).
		Return(job.AgentConfig{}, nil).
		AnyTimes()
	// The heartbeat follows the rotation of the controller's key.
	s.mockJobClient.EXPECT().
		ControllerKey(gomock.Any()).
		Return(pki.ControllerKeyRecord{}, false, nil).
		AnyTimes()
	// The last-seen write is checked in TestWriteSeen; the rest allow it.
	s.mockJobClient.EXPECT().WriteAgentSeen(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	s.mockKV = agentMocks.NewMockNATSClient(s.mockCtrl)
	// The agent reads its previous registration and facts once, for
	// the timeline; there is none.
	s.mockKV.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()

	appConfig := config.Config{
		Agent: config.AgentConfig{
			Labels: map[string]string{"group": "web"},
		},
	}

	// Use DefaultMockProviders so provider calls during writeRegistration are satisfied.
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

	// writeRegistration now calls handleDrainDetection which checks drain flag.
	// Default: no drain flag present.
	s.mockJobClient.EXPECT().
		CheckDrainFlag(gomock.Any(), "test-machine-id").
		Return(false, nil).
		AnyTimes()
}

func (s *HeartbeatPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
	agent.ResetMarshalJSON()
	agent.ResetHeartbeatInterval()
}

func (s *HeartbeatPublicTestSuite) TestWriteRegistration() {
	// withPKI gives the agent a PKI manager for the row, and returns it.
	withPKI := func() *pki.Manager {
		m := pki.New(memfs.New(), "/keys", "agent")
		s.Require().NoError(m.LoadOrGenerate(context.Background()))
		agent.SetAgentPKIManager(s.testAgent, m)
		s.T().Cleanup(func() { agent.SetAgentPKIManager(s.testAgent, nil) })

		return m
	}
	// withSources gives the agent the condition providers and CPU count
	// for the row, with no condition holding, and puts the defaults back
	// after it.
	withSources := func(
		mem *memoryMocks.MockProvider,
		ld *loadMocks.MockProvider,
		dk *diskMocks.MockProvider,
	) {
		defMem := agent.ExportGetMemProvider(s.testAgent)
		defLoad := agent.ExportGetLoadProvider(s.testAgent)
		defDisk := agent.ExportGetDiskProvider(s.testAgent)
		agent.SetAgentConditionSources(s.testAgent, mem, ld, dk, 2)
		agent.ResetAgentConditions(s.testAgent, true)
		s.T().Cleanup(func() {
			agent.SetAgentConditionSources(s.testAgent, defMem, defLoad, defDisk, 0)
			agent.ResetAgentConditions(s.testAgent, false)
		})
	}
	// pkiOf is the PKI manager that the row gave the agent.
	var pkiOf *pki.Manager
	// installed is whether the program of the ntp behavior is on the host.
	var installed bool

	tests := []struct {
		name  string
		setup func()
		// writes is how many registrations the row writes, and putErr the
		// error of each write.
		writes int
		putErr error
		// between runs between two writes.
		between      func()
		validateFunc func(regs []job.AgentRegistration, before time.Time, after time.Time)
	}{
		{
			name: "when marshal fails it writes nothing and keeps no heartbeat time",
			setup: func() {
				agent.SetMarshalJSON(func(_ interface{}) ([]byte, error) {
					return nil, fmt.Errorf("marshal failure")
				})
				s.T().Cleanup(agent.ResetMarshalJSON)
			},
			validateFunc: func([]job.AgentRegistration, time.Time, time.Time) {
				s.True(s.testAgent.LastHeartbeatTime().IsZero())
			},
		},
		{
			name:   "when Put fails it keeps no heartbeat time",
			writes: 1,
			putErr: errors.New("put failed"),
			validateFunc: func([]job.AgentRegistration, time.Time, time.Time) {
				s.True(s.testAgent.LastHeartbeatTime().IsZero())
			},
		},
		{
			name:   "when Put succeeds it stores the time of the heartbeat",
			writes: 1,
			validateFunc: func(_ []job.AgentRegistration, before time.Time, after time.Time) {
				got := s.testAgent.LastHeartbeatTime()
				s.False(got.IsZero())
				s.False(got.Before(before))
				s.False(got.After(after))
			},
		},
		{
			name:   "when PKI is enabled the registration has the fingerprint",
			setup:  func() { withPKI() },
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.True(strings.HasPrefix(regs[0].Fingerprint, "SHA256:"))
			},
		},
		{
			name:   "when PKI is enabled the registration is signed over its routing fields",
			setup:  func() { pkiOf = withPKI() },
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.NotEmpty(regs[0].Signature)
				s.True(job.VerifyRegistration(&regs[0], pkiOf.PublicKey()))
			},
		},
		{
			// Whoever rewrites the hostname has to sign it again, and
			// cannot.
			name:   "when PKI is enabled the signature does not cover a hostname it did not claim",
			setup:  func() { pkiOf = withPKI() },
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				regs[0].Hostname = "web-99"
				s.False(job.VerifyRegistration(&regs[0], pkiOf.PublicKey()))
			},
		},
		{
			name:   "when PKI is not enabled the registration is not signed",
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Empty(regs[0].Signature)
			},
		},
		{
			name: "when the agent has a version its registration has it",
			setup: func() {
				s.testAgent.SetVersion("v1.4.0")
				s.T().Cleanup(func() { s.testAgent.SetVersion("") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal("v1.4.0", regs[0].AgentVersion)
			},
		},
		{
			name: "when the OS info is written it has the family that the agent picks providers by",
			setup: func() {
				agent.SetPlatformFns(func() string { return "suse" }, func() bool { return false })
				s.T().Cleanup(agent.ResetPlatformFns)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Require().NotNil(regs[0].OSInfo)
				s.Equal("suse", regs[0].OSInfo.Family)
			},
		},
		{
			name: "when a program is installed after the start it leaves the list at the next heartbeat",
			setup: func() {
				installed = false
				agent.SetPlatformFns(
					func() string { return "debian" },
					func() bool { return false },
				)
				s.T().Cleanup(agent.ResetPlatformFns)
				behavior.Register(
					behavior.Define("ntp", "NTP", behavior.Node, behavior.Runs("chronyc")),
				)
				s.T().Cleanup(behavior.Reset)
				agent.SetLookPath(func(p string) (string, error) {
					if installed || !strings.HasSuffix(p, "chronyc") {
						return "/usr/bin/" + p, nil
					}

					return "", errors.New("not found")
				})
				s.T().Cleanup(agent.ResetLookPath)
				agent.SetAppFs(s.testAgent, memfs.New())
			},
			writes:  2,
			between: func() { installed = true },
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 2)
				s.Equal([]string{"chronyc"}, regs[0].MissingPrograms)
				s.Empty(regs[1].MissingPrograms)
			},
		},
		{
			name: "when memory, load and a disk are above their limits each condition says why",
			setup: func() {
				mem := memoryMocks.NewMockProvider(s.mockCtrl)
				mem.EXPECT().GetStats(gomock.Any()).
					Return(&memProv.Result{Total: 100 << 30, Available: 5 << 30}, nil)
				ld := loadMocks.NewMockProvider(s.mockCtrl)
				ld.EXPECT().GetAverageStats(gomock.Any()).
					Return(&loadProv.Result{Load1: 9}, nil)
				dk := diskMocks.NewMockProvider(s.mockCtrl)
				dk.EXPECT().GetLocalUsageStats(gomock.Any()).Return([]diskProv.Result{
					{Name: "/empty"},
					{Name: "/", Total: 100 << 30, Used: 95 << 30},
				}, nil)
				withSources(mem, ld, dk)
				// A condition that turns true starts an event of the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				cfg := agent.GetAgentAppConfig(s.testAgent)
				s.T().Cleanup(func() { agent.SetAgentAppConfig(s.testAgent, cfg) })
				with := cfg
				with.Agent.Conditions = config.AgentConditions{
					MemoryPressureThreshold: 90,
					HighLoadMultiplier:      2,
					DiskPressureThreshold:   90,
				}
				agent.SetAgentAppConfig(s.testAgent, with)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.True(byType[types.ConditionMemoryPressure].Status)
				s.Equal(
					"memory 95% used (95.0/100.0 GB)",
					byType[types.ConditionMemoryPressure].Reason,
				)
				s.True(byType[types.ConditionHighLoad].Status)
				s.Equal(
					"load 9.00, threshold 4.00 for 2 CPUs",
					byType[types.ConditionHighLoad].Reason,
				)
				s.True(byType[types.ConditionDiskPressure].Status)
				s.Equal("/ 95% used (95.0/100.0 GB)", byType[types.ConditionDiskPressure].Reason)
			},
		},
		{
			// A condition holds only above its limit.
			name: "when memory, load and a disk are at their limits no condition holds",
			setup: func() {
				mem := memoryMocks.NewMockProvider(s.mockCtrl)
				mem.EXPECT().GetStats(gomock.Any()).
					Return(&memProv.Result{Total: 100 << 30, Available: 10 << 30}, nil)
				ld := loadMocks.NewMockProvider(s.mockCtrl)
				ld.EXPECT().GetAverageStats(gomock.Any()).
					Return(&loadProv.Result{Load1: 4}, nil)
				dk := diskMocks.NewMockProvider(s.mockCtrl)
				dk.EXPECT().GetLocalUsageStats(gomock.Any()).Return([]diskProv.Result{
					{Name: "/", Total: 100 << 30, Used: 90 << 30},
				}, nil)
				withSources(mem, ld, dk)
				cfg := agent.GetAgentAppConfig(s.testAgent)
				s.T().Cleanup(func() { agent.SetAgentAppConfig(s.testAgent, cfg) })
				with := cfg
				with.Agent.Conditions = config.AgentConditions{
					MemoryPressureThreshold: 90,
					HighLoadMultiplier:      2,
					DiskPressureThreshold:   90,
				}
				agent.SetAgentAppConfig(s.testAgent, with)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.Contains(byType, types.ConditionMemoryPressure)
				s.Contains(byType, types.ConditionHighLoad)
				s.Contains(byType, types.ConditionDiskPressure)
				s.False(byType[types.ConditionMemoryPressure].Status)
				s.False(byType[types.ConditionHighLoad].Status)
				s.False(byType[types.ConditionDiskPressure].Status)
			},
		},
		{
			name: "when memory, load and the disks cannot be read each condition is false",
			setup: func() {
				mem := memoryMocks.NewMockProvider(s.mockCtrl)
				mem.EXPECT().GetStats(gomock.Any()).Return(nil, errors.New("no memory"))
				ld := loadMocks.NewMockProvider(s.mockCtrl)
				ld.EXPECT().GetAverageStats(gomock.Any()).Return(nil, errors.New("no load"))
				dk := diskMocks.NewMockProvider(s.mockCtrl)
				dk.EXPECT().GetLocalUsageStats(gomock.Any()).Return(nil, errors.New("no disks"))
				withSources(mem, ld, dk)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				for _, c := range regs[0].Conditions {
					switch c.Type {
					case types.ConditionMemoryPressure,
						types.ConditionHighLoad,
						types.ConditionDiskPressure:
						s.False(c.Status)
						s.Empty(c.Reason)
						s.False(c.LastTransitionTime.IsZero())
					}
				}
			},
		},
		{
			// The registration has the certificate of the agent's metrics
			// server, which this agent has not made, and the crypto of the
			// agent's process, with no use for that certificate.
			name:   "when the registration is written it has the certificates and the crypto",
			setup:  func() { agent.SetAppFs(s.testAgent, memfs.New()) },
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Require().Len(regs[0].Certificates, 1)
				s.Equal("agent-metrics", regs[0].Certificates[0].Name)
				s.Equal(pki.CertNotMade, regs[0].Certificates[0].State)
				s.Require().NotNil(regs[0].Crypto)
				s.Len(regs[0].Crypto.Algorithms, 3)
				s.Equal("job, join and admission signatures", regs[0].Crypto.Algorithms[0].Name)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			var regs []job.AgentRegistration
			s.mockKV.EXPECT().
				KVPut(gomock.Any(), "registry", "agents.test_machine_id", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
					var reg job.AgentRegistration
					s.Require().NoError(json.Unmarshal(data, &reg))
					regs = append(regs, reg)

					return 1, tt.putErr
				}).
				Times(tt.writes)

			before := time.Now()
			for i := range max(tt.writes, 1) {
				if i > 0 {
					tt.between()
				}
				agent.ExportWriteRegistration(
					context.Background(),
					s.testAgent,
					"test-machine-id",
					"test-agent",
				)
			}
			tt.validateFunc(regs, before, time.Now())
		})
	}
}

func (s *HeartbeatPublicTestSuite) TestDeregister() {
	tests := []struct {
		name         string
		setupMock    func()
		validateFunc func(assert.PanicTestFunc)
	}{
		{
			name: "when Delete fails logs warning",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "registry", "agents.test_machine_id").
					Return(errors.New("delete failed"))
			},
			validateFunc: func(deregister assert.PanicTestFunc) {
				s.NotPanics(deregister)
			},
		},
		{
			name: "when Delete succeeds logs deregistration",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "registry", "agents.test_machine_id").
					Return(nil)
			},
			validateFunc: func(deregister assert.PanicTestFunc) {
				s.NotPanics(deregister)
			},
		},
		{
			// The agent's context has ended when it deregisters, so the
			// delete needs a deadline of its own.
			name: "when Delete runs it has a deadline",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "registry", "agents.test_machine_id").
					DoAndReturn(func(ctx context.Context, _ string, _ string) error {
						_, ok := ctx.Deadline()
						s.True(ok)

						return nil
					})
			},
			validateFunc: func(deregister assert.PanicTestFunc) {
				s.NotPanics(deregister)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()

			// Deregister is best-effort (fire-and-forget). It deletes a
			// KV key and logs the outcome but does not mutate agent state.
			// The gomock expectations above verify the correct KV call was
			// made; beyond that, we only verify the function completes
			// without panicking.
			tt.validateFunc(func() {
				agent.ExportDeregister(s.testAgent, "test-machine-id")
			})
		})
	}
}

// heartbeatAgent is an agent of its own mocks on ctrl, Ready, with
// hostname, and the mock of its registry bucket.
func heartbeatAgent(
	ctrl *gomock.Controller,
	hostname string,
) (*agent.Agent, *agentMocks.MockNATSClient) {
	mockKV := agentMocks.NewMockNATSClient(ctrl)
	// The agent reads its previous registration and facts once, for the
	// timeline; there is none.
	mockKV.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()
	mockJobClient := mocks.NewMockJobClient(ctrl)
	mockJobClient.EXPECT().
		GetAgentConfig(gomock.Any(), gomock.Any()).
		Return(job.AgentConfig{}, nil).
		AnyTimes()
	// The heartbeat follows the rotation of the controller's key.
	mockJobClient.EXPECT().
		ControllerKey(gomock.Any()).
		Return(pki.ControllerKeyRecord{}, false, nil).
		AnyTimes()
	mockJobClient.EXPECT().WriteAgentSeen(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	mockJobClient.EXPECT().
		CheckDrainFlag(gomock.Any(), "test-machine-id").
		Return(false, nil).
		AnyTimes()

	a := newTestAgent(newTestAgentParams{
		appConfig: config.Config{
			Agent: config.AgentConfig{
				Labels: map[string]string{"group": "web"},
			},
		},
		jobClient:       mockJobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(ctrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(ctrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(ctrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(ctrl),
		processProvider: processMocks.NewDefaultMockProvider(ctrl),
		registryBucket:  "registry",
		natsClient:      mockKV,
	})
	agent.SetAgentState(a, types.AgentReady)
	agent.SetAgentMachineID(a, "test-machine-id")
	agent.SetAgentHostname(a, hostname)

	return a, mockKV
}

func (s *HeartbeatPublicTestSuite) TestStartHeartbeat() {
	tests := []struct {
		name            string
		initialHostname string
		hostnameReply   string
		hostnameErr     error
		interval        time.Duration
		// renamed signals a completed hostname update after the first
		// registration.
		renamed      bool
		validateFunc func(hostname string)
	}{
		{
			name:            "when the ticker fires it registers again",
			initialHostname: "test-agent",
			hostnameReply:   "test-agent",
			interval:        10 * time.Millisecond,
			validateFunc: func(got string) {
				s.Equal("test-agent", got)
			},
		},
		{
			// Consumers use the machine ID, so a new hostname does not
			// start them again: only the hostname of the registration and
			// the log changes.
			name:            "when the hostname changes it keeps the new hostname",
			initialHostname: "old-host",
			hostnameReply:   "new-host",
			interval:        10 * time.Millisecond,
			validateFunc: func(got string) {
				s.Equal("new-host", got)
			},
		},
		{
			name:            "when the hostname read fails it keeps the last hostname",
			initialHostname: "old-host",
			hostnameReply:   "unknown",
			hostnameErr:     errors.New("read the hostname: provider error"),
			interval:        10 * time.Millisecond,
			validateFunc: func(got string) {
				s.Equal("old-host", got)
			},
		},
		{
			// A tick never comes in this row, so only the rename registers
			// again.
			name:            "when a hostname update completes it registers with the new hostname at once",
			initialHostname: "web-01",
			hostnameReply:   "db-01",
			interval:        time.Hour,
			renamed:         true,
			validateFunc: func(got string) {
				s.Equal("db-01", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Each row has its own mocks: the AnyTimes of one row would
			// answer the next.
			ctrl := gomock.NewController(s.T())
			a, mockKV := heartbeatAgent(ctrl, tt.initialHostname)
			agent.SetGetAgentHostnameFn(func(_ string) (string, error) {
				return tt.hostnameReply, tt.hostnameErr
			})
			s.T().Cleanup(agent.ResetGetAgentHostnameFn)

			var puts atomic.Int32
			mockKV.EXPECT().
				KVPut(gomock.Any(), "registry", "agents.test_machine_id", gomock.Any()).
				DoAndReturn(func(context.Context, string, string, []byte) (uint64, error) {
					puts.Add(1)
					return 1, nil
				}).
				MinTimes(2)
			// It deregisters on cancel.
			mockKV.EXPECT().
				KVDelete(gomock.Any(), "registry", "agents.test_machine_id").
				Return(nil)

			agent.SetHeartbeatInterval(tt.interval)
			ctx, cancel := context.WithCancel(context.Background())
			agent.ExportStartHeartbeat(ctx, a, "test-machine-id", tt.initialHostname)

			// A job goroutine reads the hostname while the heartbeat may
			// change it. -race finds an unguarded field here.
			readerDone := make(chan struct{})
			go func() {
				defer close(readerDone)
				for ctx.Err() == nil {
					_ = agent.GetAgentHostname(a)
				}
			}()

			s.Require().Eventually(func() bool { return puts.Load() >= 1 },
				5*time.Second, time.Millisecond)
			if tt.renamed {
				agent.SignalRenamed(a)
			}
			s.Eventually(func() bool { return puts.Load() >= 2 }, 5*time.Second, time.Millisecond)
			cancel()
			<-readerDone
			agent.WaitAgentWG(a)

			tt.validateFunc(agent.GetAgentHostname(a))
		})
	}
}

// TestNoteRename: only a hostname update tells the heartbeat, and a second
// one before the heartbeat reads the first is the same news.
func (s *HeartbeatPublicTestSuite) TestNoteRename() {
	get := job.Request{Category: job.CategoryBehavior, Operation: "hostname.get"}
	update := job.Request{Category: job.CategoryBehavior, Operation: "hostname.update"}

	tests := []struct {
		name string
		// wait is how long an update waits for the registration.
		wait time.Duration
		// before runs before the call, such as an update before it.
		before func(a *agent.Agent)
		// answer registers the agent while the call waits.
		answer       bool
		req          job.Request
		validateFunc func(renamed bool)
	}{
		{
			name: "when the request is a read, it is not a rename",
			wait: time.Millisecond,
			req:  get,
			validateFunc: func(renamed bool) {
				s.False(renamed)
			},
		},
		{
			name: "when the request is an update, the heartbeat has a rename to read",
			wait: time.Millisecond,
			req:  update,
			validateFunc: func(renamed bool) {
				s.True(renamed)
			},
		},
		{
			name: "when a second update comes before the heartbeat reads the first, it is the same news",
			wait: time.Millisecond,
			before: func(a *agent.Agent) {
				agent.ExportNoteRename(a, update)
			},
			req: update,
			validateFunc: func(renamed bool) {
				s.True(renamed)
			},
		},
		{
			// The loop fails a call that does not return in time.
			name:   "when the agent registers, the update returns before the whole wait",
			wait:   time.Hour,
			answer: true,
			req:    update,
			validateFunc: func(renamed bool) {
				s.False(renamed)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			a := newTestAgent(newTestAgentParams{
				jobClient:       mocks.NewMockJobClient(ctrl),
				hostProvider:    hostMocks.NewDefaultMockProvider(ctrl),
				diskProvider:    diskMocks.NewDefaultMockProvider(ctrl),
				memoryProvider:  memoryMocks.NewDefaultMockProvider(ctrl),
				loadProvider:    loadMocks.NewDefaultMockProvider(ctrl),
				processProvider: processMocks.NewDefaultMockProvider(ctrl),
			})
			s.T().Cleanup(agent.SetRenameWait(tt.wait))
			if tt.before != nil {
				tt.before(a)
			}
			if tt.answer {
				go agent.AnswerRename(a)
			}

			got := make(chan bool, 1)
			go func() { got <- agent.ExportNoteRename(a, tt.req) }()
			select {
			case renamed := <-got:
				tt.validateFunc(renamed)
			case <-time.After(5 * time.Second):
				s.FailNow("the call did not return")
			}
		})
	}
}

func (s *HeartbeatPublicTestSuite) TestRegistryKey() {
	tests := []struct {
		name         string
		machineID    string
		validateFunc func(string)
	}{
		{
			name:      "simple machine ID",
			machineID: "abc-123-def",
			validateFunc: func(got string) {
				s.Equal("agents.abc_123_def", got)
			},
		},
		{
			name:      "machine ID with dots",
			machineID: "A1B2C3D4-E5F6.7890",
			validateFunc: func(got string) {
				s.Equal("agents.A1B2C3D4_E5F6_7890", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			result := agent.ExportRegistryKey(tt.machineID)
			tt.validateFunc(result)
		})
	}
}

func TestHeartbeatPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(HeartbeatPublicTestSuite))
}

// TestWriteSeen records when the agent last reported at most once each
// seenInterval, and tries again at the next heartbeat when a write fails.
func (s *HeartbeatPublicTestSuite) TestWriteSeen() {
	tests := []struct {
		name string
		// errs are the answers to the writes of the last-seen time, in
		// order. The row makes two heartbeats, one after the other.
		errs         []error
		validateFunc func(writes int)
	}{
		{
			name: "when the interval has passed, it writes, then not again until it passes",
			errs: []error{nil},
			validateFunc: func(writes int) {
				s.Equal(1, writes)
			},
		},
		{
			name: "when the write fails, it tries again at the next heartbeat",
			errs: []error{errors.New("kv down"), nil},
			validateFunc: func(writes int) {
				s.Equal(2, writes)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			jobs := mocks.NewMockJobClient(ctrl)
			jobs.EXPECT().
				GetAgentConfig(gomock.Any(), gomock.Any()).
				Return(job.AgentConfig{}, nil).
				AnyTimes()
			// The heartbeat follows the rotation of the controller's key.
			jobs.EXPECT().
				ControllerKey(gomock.Any()).
				Return(pki.ControllerKeyRecord{}, false, nil).
				AnyTimes()
			writes := 0
			jobs.EXPECT().
				WriteAgentSeen(gomock.Any(), "m-1").
				DoAndReturn(func(context.Context, string) error {
					writes++
					if writes > len(tt.errs) {
						return nil
					}

					return tt.errs[writes-1]
				}).
				AnyTimes()
			a := newTestAgent(newTestAgentParams{jobClient: jobs})

			agent.ExportWriteSeen(context.Background(), a, "m-1")
			agent.ExportWriteSeen(context.Background(), a, "m-1")

			tt.validateFunc(writes)
		})
	}
}
