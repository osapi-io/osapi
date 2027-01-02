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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/pki"
	diskProv "github.com/osapi-io/osapi/internal/provider/node/disk"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadProv "github.com/osapi-io/osapi/internal/provider/node/load"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memProv "github.com/osapi-io/osapi/internal/provider/node/memory"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	rescueMocks "github.com/osapi-io/osapi/internal/rescue/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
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
	// The last-seen write is checked in TestWriteSeen; the rest allow it.
	s.mockJobClient.EXPECT().WriteAgentSeen(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	s.mockKV = agentMocks.NewMockNATSClient(s.mockCtrl)
	s.mockKV.EXPECT().
		Connection().
		Return(natsclient.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"}).
		AnyTimes()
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
}

func (s *HeartbeatPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
	agent.ResetMarshalJSON()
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
		name string
		// ctx is the context of the heartbeat, Background when nil.
		ctx   context.Context
		setup func()
		// writes is how many registrations the row writes, and putErr the
		// error of each write.
		writes int
		putErr error
		// wantErr is the error of each write, which the status of
		// agent-heartbeat has.
		wantErr string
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
			wantErr: "marshal the registration of the agent: marshal failure",
			validateFunc: func([]job.AgentRegistration, time.Time, time.Time) {
				s.True(s.testAgent.LastHeartbeatTime().IsZero())
			},
		},
		{
			name:    "when Put fails it keeps no heartbeat time",
			writes:  1,
			putErr:  errors.New("put failed"),
			wantErr: "write the registration agents.test-machine-id: put failed",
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
			name: "when the agent read the SHA-256 of its binary its registration has it",
			setup: func() {
				agent.SetBinarySum(s.testAgent, "9b74")
				s.T().Cleanup(func() { agent.SetBinarySum(s.testAgent, "") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal("9b74", regs[0].BinarySHA256)
			},
		},
		{
			name: "when the binary has an extension the registration has it, and the gohai version",
			setup: func() {
				behavior.Register(behavior.Define("acme.hello", "The greeting", behavior.Node))
				s.T().Cleanup(behavior.Reset)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				names := make([]string, 0, len(regs[0].Extensions))
				for _, e := range regs[0].Extensions {
					names = append(names, e.Name)
				}
				s.Contains(names, "acme.hello")
				s.Equal(extensions.List(), regs[0].Extensions)
				s.Equal(gohai.Version(), regs[0].GohaiVersion)
				s.NotEmpty(regs[0].GohaiVersion)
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
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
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
			name: "when the host has pending changes the registration has their count",
			setup: func() {
				run := rescueMocks.NewMockRunner(s.mockCtrl)
				run.EXPECT().RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
					Return("", nil)
				store := rescue.NewAt(memfs.New(), run, rescue.Dir, time.Now)
				s.Require().NoError(store.Begin(context.Background(), rescue.Change{
					JobID:    "0f8fad5b-d9cb-469f-a165-70867728950e",
					RescueAt: time.Now().Add(time.Minute),
				}))
				s.testAgent.SetPending(store, time.Minute, nil, "")
				s.T().Cleanup(func() { s.testAgent.SetPending(nil, 0, nil, "") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal(new(1), regs[0].PendingChanges)
			},
		},
		{
			name: "when the agent cannot read its pending changes the count is absent, not 0",
			setup: func() {
				// The directory of the store is a file, so its read fails.
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(filepath.Dir(rescue.Dir), 0o755))
				s.Require().NoError(fs.WriteFile(rescue.Dir, []byte("x"), 0o600))
				store := rescue.NewAt(
					fs,
					rescueMocks.NewMockRunner(s.mockCtrl),
					rescue.Dir,
					time.Now,
				)
				s.testAgent.SetPending(store, time.Minute, nil, "")
				s.T().Cleanup(func() { s.testAgent.SetPending(nil, 0, nil, "") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Nil(regs[0].PendingChanges)
			},
		},
		{
			name: "when the heartbeat is in a trace, the registration names it",
			ctx: trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(
				trace.SpanContextConfig{
					TraceID: trace.TraceID{
						0x0a,
						0xf7,
						0x65,
						0x19,
						0x16,
						0xcd,
						0x43,
						0xdd,
						0x84,
						0x48,
						0xeb,
						0x21,
						0x1c,
						0x80,
						0x31,
						0x9c,
					},
					SpanID:     trace.SpanID{0xb7, 0xad, 0x6b, 0x71, 0x69, 0x20, 0x33, 0x31},
					TraceFlags: trace.FlagsSampled,
				})),
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal("00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", regs[0].Trace)
			},
		},
		{
			name: "when the agent runs a job the registration has the count of its jobs",
			setup: func() {
				agent.ExportTrack(s.testAgent, "job-1", "behavior.package.update", false)
				s.T().Cleanup(func() { agent.ExportUntrack(s.testAgent, "job-1") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal(new(1), regs[0].RunningJobs)
			},
		},
		{
			name: "when the host has no pending change the count is 0",
			setup: func() {
				store := rescue.NewAt(
					memfs.New(), rescueMocks.NewMockRunner(s.mockCtrl), rescue.Dir, time.Now,
				)
				s.testAgent.SetPending(store, time.Minute, nil, "")
				s.T().Cleanup(func() { s.testAgent.SetPending(nil, 0, nil, "") })
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal(new(0), regs[0].PendingChanges)
			},
		},
		{
			// The registration has the certificate of the agent's metrics
			// server, which this agent has not made, and the crypto of the
			// agent's process, with no use for that certificate.
			name:   "when the registration is written it has the certificates, the crypto and the NATS server",
			setup:  func() { agent.SetAppFs(s.testAgent, memfs.New()) },
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal(
					&natsconn.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"},
					regs[0].NATS,
				)
				s.Require().Len(regs[0].Certificates, 1)
				s.Equal("agent-metrics", regs[0].Certificates[0].Name)
				s.Equal(pki.CertNotMade, regs[0].Certificates[0].State)
				s.Require().NotNil(regs[0].Crypto)
				s.Len(regs[0].Crypto.Algorithms, 3)
				s.Equal("job, join and admission signatures", regs[0].Crypto.Algorithms[0].Name)
			},
		},
		{
			name: "when a gohai extension has no full fact the registration has FactsIncomplete",
			setup: func() {
				// The condition stays on, and its start is an event of the
				// timeline.
				agent.SetIncompleteFacts(s.testAgent,
					"gohai extensions with no full fact: acme.raid (failed): no mdstat")
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.Require().Contains(byType, types.ConditionFactsIncomplete)
				s.True(byType[types.ConditionFactsIncomplete].Status)
				s.Equal("gohai extensions with no full fact: acme.raid (failed): no mdstat",
					byType[types.ConditionFactsIncomplete].Reason)
			},
		},
		{
			name: "when the host has a ledger of the migrations, the registration has its rows",
			setup: func() {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(filepath.Dir(migration.LedgerFile), 0o755))
				s.Require().NoError(fs.WriteFile(migration.LedgerFile, []byte(`{"rows":[`+
					`{"name":"move-key","number":1,"module":"github.com/osapi-io/osapi",`+
					`"time":"2026-12-30T10:00:00Z","build":"v0.4.0","result":"ok"}]}`), 0o644))
				agent.SetAppFs(s.testAgent, fs)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal([]migration.Row{{
					Name: "move-key", Number: 1, Module: migration.Module,
					Time:  time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
					Build: "v0.4.0", Result: migration.ResultOK,
				}}, regs[0].Migrations)
			},
		},
		{
			name: "when the ledger of the migrations does not parse, the registration has no rows",
			setup: func() {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(filepath.Dir(migration.LedgerFile), 0o755))
				s.Require().NoError(fs.WriteFile(migration.LedgerFile, []byte(`{`), 0o644))
				agent.SetAppFs(s.testAgent, fs)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Nil(regs[0].Migrations)
			},
		},
		{
			name: "when the install read back a limit that differs, the registration has the limits and LimitsDiffer",
			setup: func() {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(filepath.Dir(initsys.AgentLimits), 0o755))
				s.Require().
					NoError(fs.WriteFile(initsys.AgentLimits, []byte(`[{"unit":"osapi-work.slice",`+
						`"directive":"IOWeight","set":"200","read":"200",`+
						`"differs":"the host has no io controller"}]`), 0o600))
				agent.SetAppFs(s.testAgent, fs)
				// The start of the condition is an event of the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal([]job.Limit{{
					Unit: "osapi-work.slice", Directive: "IOWeight", Set: "200", Read: "200",
					Differs: "the host has no io controller",
				}}, regs[0].Limits)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.True(byType[types.ConditionLimitsDiffer].Status)
				s.Equal("osapi-work.slice IOWeight: the host has no io controller",
					byType[types.ConditionLimitsDiffer].Reason)
			},
		},
		{
			name: "when a pressure of the host is at the threshold, the registration has LimitsNear",
			setup: func() {
				agent.SetCachedCgroup(s.testAgent, &job.Cgroup{Info: cgroup.Info{
					Version: "v2",
					Pressure: &cgroup.Pressure{Memory: &cgroup.PressureResource{
						Some: &cgroup.Stall{Avg60: 31.2},
					}},
				}})
				cfg := agent.GetAgentAppConfig(s.testAgent)
				s.T().Cleanup(func() {
					agent.SetAgentAppConfig(s.testAgent, cfg)
					agent.SetCachedCgroup(s.testAgent, nil)
				})
				with := cfg
				with.Agent.Conditions.PressureThreshold = 20
				agent.SetAgentAppConfig(s.testAgent, with)
				// The start of the condition is an event of the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.True(byType[types.ConditionLimitsNear].Status)
				s.Equal("memory pressure some avg60 31.20%, at or over 20%",
					byType[types.ConditionLimitsNear].Reason)
			},
		},
		{
			name: "when the agent collected the cgroup facts, the registration has them",
			setup: func() {
				// LimitsNear of the row before clears, an event of the timeline.
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				agent.SetCachedCgroup(s.testAgent, &job.Cgroup{
					Info:       cgroup.Info{Version: "v2", Controllers: []string{"cpu", "memory"}},
					Schedulers: map[string]string{"vda": "mq-deadline"},
				})
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Equal(&job.Cgroup{
					Info: cgroup.Info{
						Version: "v2", Controllers: []string{"cpu", "memory"},
						Slices: map[string]cgroup.Slice(nil),
					},
					Schedulers: map[string]string{"vda": "mq-deadline"},
				}, regs[0].Cgroup)
				agent.SetCachedCgroup(s.testAgent, nil)
			},
		},
		{
			name: "when the file of the limits does not parse, LimitsDiffer has the error",
			setup: func() {
				fs := memfs.New()
				s.Require().NoError(fs.MkdirAll(filepath.Dir(initsys.AgentLimits), 0o755))
				s.Require().NoError(fs.WriteFile(initsys.AgentLimits, []byte("{"), 0o600))
				agent.SetAppFs(s.testAgent, fs)
				// LimitsDiffer stays on from the row before, so the timeline
				// has no new event.
			},
			writes: 1,
			validateFunc: func(regs []job.AgentRegistration, _ time.Time, _ time.Time) {
				s.Require().Len(regs, 1)
				s.Empty(regs[0].Limits)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range regs[0].Conditions {
					byType[c.Type] = c
				}
				s.True(byType[types.ConditionLimitsDiffer].Status)
				s.Contains(byType[types.ConditionLimitsDiffer].Reason,
					"read the limits "+initsys.AgentLimits+": unexpected end of JSON input")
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
				KVPut(gomock.Any(), "registry", "agents.test-machine-id", gomock.Any()).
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
				ctx := tt.ctx
				if ctx == nil {
					ctx = context.Background()
				}
				err := agent.ExportWriteRegistration(
					ctx,
					s.testAgent,
					"test-machine-id",
					"test-agent",
				)
				if tt.wantErr != "" {
					s.EqualError(err, tt.wantErr)
				} else {
					s.NoError(err)
				}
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
					KVDelete(gomock.Any(), "registry", "agents.test-machine-id").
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
					KVDelete(gomock.Any(), "registry", "agents.test-machine-id").
					Return(nil)
			},
			validateFunc: func(deregister assert.PanicTestFunc) {
				s.NotPanics(deregister)
			},
		},
		{
			// A NATS that is gone does not hold the stop of the agent.
			name: "when Delete runs it has a deadline",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "registry", "agents.test-machine-id").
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
	mockKV.EXPECT().
		Connection().
		Return(natsclient.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"}).
		AnyTimes()
	// The agent reads its previous registration and facts once, for the
	// timeline; there is none.
	mockKV.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()
	mockJobClient := mocks.NewMockJobClient(ctrl)
	mockJobClient.EXPECT().WriteAgentSeen(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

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

func (s *HeartbeatPublicTestSuite) TestHeartbeat() {
	tests := []struct {
		name            string
		initialHostname string
		hostnameReply   string
		hostnameErr     error
		putErr          error
		wantErr         string
		// want is the hostname of the registration.
		want string
	}{
		{
			// Consumers use the machine ID, so a new hostname does not
			// start them again: only the hostname of the registration and
			// the log changes.
			name:            "when the hostname changes it registers with the new hostname",
			initialHostname: "old-host",
			hostnameReply:   "new-host",
			want:            "new-host",
		},
		{
			name:            "when the hostname read fails it keeps the last hostname",
			initialHostname: "old-host",
			hostnameReply:   "unknown",
			hostnameErr:     errors.New("read the hostname: provider error"),
			want:            "old-host",
		},
		{
			name:            "when the registration does not write it is the error",
			initialHostname: "web-01",
			hostnameReply:   "web-01",
			putErr:          errors.New("no bucket"),
			wantErr:         "write the registration agents.test-machine-id: no bucket",
			want:            "web-01",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a, mockKV := heartbeatAgent(gomock.NewController(s.T()), tt.initialHostname)
			agent.SetGetAgentHostnameFn(func(_ string) (string, error) {
				return tt.hostnameReply, tt.hostnameErr
			})
			s.T().Cleanup(agent.ResetGetAgentHostnameFn)
			var got job.AgentRegistration
			mockKV.EXPECT().
				KVPut(gomock.Any(), "registry", "agents.test-machine-id", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
					s.Require().NoError(json.Unmarshal(data, &got))

					return 1, tt.putErr
				})

			err := agent.ExportHeartbeat(context.Background(), a)

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tt.want, got.Hostname)
			s.Equal(tt.want, agent.GetAgentHostname(a))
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
			agent.SetRenameWait(tt.wait)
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

func TestHeartbeatPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatPublicTestSuite))
}

// TestWriteSeen records when the agent last reported at most once each
// seenInterval, and tries again at the next heartbeat when a write fails.
func (s *HeartbeatPublicTestSuite) TestWriteSeen() {
	tests := []struct {
		name string
		// errs are the answers to the writes of the last-seen time, in
		// order. The row makes two heartbeats, one after the other.
		errs []error
		// want is the error of each heartbeat, or "".
		want         []string
		validateFunc func(writes int)
	}{
		{
			name: "when the interval has passed, it writes, then not again until it passes",
			errs: []error{nil},
			want: []string{"", ""},
			validateFunc: func(writes int) {
				s.Equal(1, writes)
			},
		},
		{
			name: "when the write fails, it tries again at the next heartbeat",
			errs: []error{errors.New("kv down"), nil},
			want: []string{"write when the agent last reported: kv down", ""},
			validateFunc: func(writes int) {
				s.Equal(2, writes)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			jobs := mocks.NewMockJobClient(ctrl)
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

			for _, want := range tt.want {
				err := agent.ExportWriteSeen(context.Background(), a, "m-1")
				if want != "" {
					s.EqualError(err, want)
				} else {
					s.NoError(err)
				}
			}

			tt.validateFunc(writes)
		})
	}
}

func (s *HeartbeatPublicTestSuite) TearDownSubTest() {
	agent.ResetRenameWait()
}
