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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/kernel"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/services"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/osapi-io/gohai/pkg/gohai/sourcetest"
	"github.com/stretchr/testify/suite"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type FactsPublicTestSuite struct {
	suite.Suite

	mockCtrl         *gomock.Controller
	mockJobClient    *mocks.MockJobClient
	mockFactsKV      *agentMocks.MockNATSClient
	mockHostProvider *hostMocks.MockProvider
	testAgent        *agent.Agent
	// logs are what testAgent logged in the subtest.
	logs bytes.Buffer
}

func (s *FactsPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)
	s.mockFactsKV = agentMocks.NewMockNATSClient(s.mockCtrl)
	// The agent reads its previous registration and facts once, for
	// the timeline; there is none.
	s.mockFactsKV.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()
	s.mockHostProvider = hostMocks.NewDefaultMockProvider(s.mockCtrl)

	s.testAgent = s.newAgent(
		config.AgentFacts{Disabled: []string{"init"}},
		slog.New(slog.NewTextHandler(&s.logs, nil)),
	)
	// The agent read the deny list of the extensions, and it is empty.
	agent.SetDenied(s.testAgent, nil)
}

func (s *FactsPublicTestSuite) SetupSubTest() {
	s.logs.Reset()
}

// collectExtension makes the agent collect only the gohai extension of
// collectorstest, on a host with files.
func (s *FactsPublicTestSuite) collectExtension(
	files map[string]string,
) {
	agent.SetCollectFactsFn(func(ctx context.Context) (*gohai.Facts, error) {
		return agent.ExportGohaiFacts(ctx,
			gohai.WithCollectors(collectorstest.Name),
			gohai.WithSources(source.Sources{FS: sourcetest.FS(s.T(), files), Family: "debian"}),
		)
	})
}

// expectFacts expects one write of the facts entry, with the facts want.
func (s *FactsPublicTestSuite) expectFacts(
	want map[string]any,
) {
	s.mockFactsKV.EXPECT().
		KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
			var reg types.Facts
			s.NoError(json.Unmarshal(data, &reg))
			s.Equal(want, reg.Facts)

			return uint64(1), nil
		})
}

// newAgent is an agent with mock providers and the facts bucket, and the
// facts settings of its config file. It logs to logger, or to the default
// logger when logger is nil.
func (s *FactsPublicTestSuite) newAgent(
	facts config.AgentFacts,
	logger *slog.Logger,
) *agent.Agent {
	appConfig := config.Config{
		Agent: config.AgentConfig{
			Labels: map[string]string{"group": "web"},
			Facts:  facts,
		},
	}

	return newTestAgent(newTestAgentParams{
		appConfig:       appConfig,
		jobClient:       s.mockJobClient,
		streamName:      "test-stream",
		hostProvider:    s.mockHostProvider,
		diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
		processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
		factsBucket:     "facts",
		natsClient:      s.mockFactsKV,
		logger:          logger,
	})
}

func (s *FactsPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *FactsPublicTestSuite) TearDownSubTest() {
	agent.ResetMarshalJSON()
	agent.ResetUnmarshalJSON()
	agent.ResetCollectFactsFn()
}

// The gohai fixtures of the cgroups: a cgroup v2 host whose disk vda has
// no BFQ, and a RHEL 8 host with cgroup v1.
var (
	cgroupV2Files = map[string]string{
		"/sys/fs/cgroup/cgroup.controllers":         "cpu io memory pids\n",
		"/sys/fs/cgroup/osapi.slice/memory.current": "4096\n",
		"/sys/fs/cgroup/osapi.slice/pids.current":   "37\n",
		"/sys/fs/cgroup/io.cost.qos":                "253:0 enable=1 ctrl=auto\n7:0 enable=0 ctrl=auto\n",
		"/sys/block/vda/dev":                        "253:0\n",
		"/sys/block/vda/queue/scheduler":            "[mq-deadline] none\n",
		"/sys/block/loop0/dev":                      "7:0\n",
		"/sys/block/loop0/queue/scheduler":          "[none]\n",
	}
	cgroupV1Files = map[string]string{
		"/proc/cgroups": "#subsys_name\thierarchy\tnum_cgroups\tenabled\n" +
			"cpu\t2\t64\t1\nblkio\t9\t64\t1\nmemory\t3\t92\t1\npids\t8\t69\t1\n",
		"/sys/block/sda/queue/scheduler": "mq-deadline kyber [bfq] none\n",
	}
)

// collectCgroups makes the agent collect only the cgroup and block_device
// facts, on a host of family with files, whose systemctl --version is
// systemd.
func (s *FactsPublicTestSuite) collectCgroups(
	family string,
	files map[string]string,
	systemd string,
) {
	src := gohaitest.Linux(s.T(), files, map[string]string{"systemctl --version": systemd})
	src.Family = family
	agent.SetCollectFactsFn(func(ctx context.Context) (*gohai.Facts, error) {
		return agent.ExportGohaiFacts(ctx,
			gohai.WithCollectors("cgroup", "block_device"), gohai.WithSources(src))
	})
}

// expectCgroupFacts expects one write of the facts entry, with the cgroup
// version version and the version of systemd systemd, the fact keys
// cgroup.version and systemd.version.
func (s *FactsPublicTestSuite) expectCgroupFacts(
	version string,
	systemd int,
) {
	s.mockFactsKV.EXPECT().
		KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
			var reg types.Facts
			s.NoError(json.Unmarshal(data, &reg))
			s.Equal(version, reg.CgroupVersion)
			s.Equal(systemd, reg.SystemdVersion)

			return uint64(1), nil
		})
}

func (s *FactsPublicTestSuite) TestWriteFacts() {
	tests := []struct {
		name         string
		setupMock    func()
		teardownMock func()
		// wantErr is the error of the run, which the status of agent-facts has.
		wantErr string
		// wantLeftOut is in the warning and the span event of the gohai
		// extension that the entry leaves out, or "" for none.
		wantLeftOut  string
		validateFunc func()
	}{
		{
			name: "when Put succeeds writes facts",
			setupMock: func() {
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						data []byte,
					) (uint64, error) {
						var reg types.Facts
						err := json.Unmarshal(data, &reg)
						s.NoError(err)
						s.Equal("x86_64", reg.Architecture)
						s.Equal(4, reg.CPUCount)
						s.Equal("default-hostname.local", reg.FQDN)
						s.Equal("5.15.0-91-generic", reg.KernelVersion)
						s.Equal("systemd", reg.ServiceMgr)
						s.Equal("apt", reg.PackageMgr)
						s.True(reg.Containerized)
						s.Equal("eth0", reg.PrimaryInterface)
						s.Equal([]types.NetworkInterface{
							{
								Name:   "eth0",
								IPv4:   "192.0.2.5",
								IPv6:   "fe80::1",
								MAC:    "02:42:ac:11:00:02",
								Family: "dual",
							},
							{Name: "wg0", IPv6: "2001:db8::2", Family: "inet6"},
							{Name: "eth2", IPv4: "198.51.100.2", Family: "inet"},
						}, reg.Interfaces, "up, not loopback; the first address of each family")
						s.Equal([]types.Route{
							{
								Destination: "0.0.0.0",
								Gateway:     "192.0.2.1",
								Interface:   "eth0",
								Mask:        "/0",
								Metric:      100,
							},
							{Destination: "192.0.2.0", Interface: "eth0", Mask: "/24"},
							{Destination: "127", Gateway: "127.0.0.1", Interface: "lo"},
						}, reg.Routes, "IPv4 only")
						return uint64(1), nil
					})
			},
		},
		{
			name: "when Put fails it is the error",
			setupMock: func() {
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(0), errors.New("put failed"))
			},
			wantErr: "write the facts facts.test-machine-id: put failed",
		},
		{
			name: "when marshal fails it is the error",
			setupMock: func() {
				agent.SetMarshalJSON(func(_ interface{}) ([]byte, error) {
					return nil, fmt.Errorf("marshal failure")
				})
			},
			teardownMock: func() {
				agent.ResetMarshalJSON()
			},
			wantErr:     "marshal the facts: marshal failure",
			wantLeftOut: "decode the facts: marshal failure",
		},
		{
			name: "when a unit is stopped for memory after the last read, the timeline has the event",
			setupMock: func() {
				agent.ExportNoteWorkloads(s.testAgent)
				agent.SetCollectUnitsFn(func(context.Context) (*gohai.Facts, error) {
					return &gohai.Facts{Services: &services.Info{Services: []services.Service{
						{Name: "osapi-app", Kind: "service", Result: "oom-kill"},
					}}}, nil
				})
				s.mockJobClient.EXPECT().WriteAgentTimelineEvent(
					gomock.Any(),
					gomock.Any(), gomock.Any(), "oom_killed", "unit osapi-app.service",
					job.Actor{Kind: job.ActorAgent, Name: "test-machine-id"},
				).
					Return(nil)
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(1), nil)
			},
		},
		{
			name: "when the read of the units fails, the facts are written with no event",
			setupMock: func() {
				agent.SetCollectUnitsFn(func(context.Context) (*gohai.Facts, error) {
					return nil, errors.New("refused")
				})
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(1), nil)
			},
		},
		{
			name: "when the config disables a collector, the agent does not name it to gohai",
			setupMock: func() {
				agent.SetCollectFactsNamesFn(
					func(ctx context.Context, names []string) (*gohai.Facts, error) {
						s.Contains(names, "kernel")
						s.Contains(names, collectorstest.Name)
						s.NotContains(names, "init")

						return agent.FakeFacts(ctx)
					},
				)
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(1), nil)
			},
		},
		{
			name: "when the gohai extension gives its fact, the entry has it under its name",
			setupMock: func() {
				s.collectExtension(map[string]string{collectorstest.File: "sda sdb"})
				s.expectFacts(map[string]any{
					collectorstest.Name: map[string]any{"disks": []any{"sda", "sdb"}},
				})
			},
			validateFunc: func() {
				cond := agent.ExportFactsCondition(s.testAgent)
				s.Equal(types.ConditionFactsIncomplete, cond.Type)
				s.False(cond.Status)
				s.Empty(cond.Reason)
			},
		},
		{
			name: "when the fact of the gohai extension is partial, the entry has it and the condition names it",
			setupMock: func() {
				s.collectExtension(map[string]string{collectorstest.File: "\n"})
				s.expectFacts(map[string]any{collectorstest.Name: map[string]any{"disks": []any{}}})
			},
			validateFunc: func() {
				cond := agent.ExportFactsCondition(s.testAgent)
				s.True(cond.Status)
				s.Equal("gohai extensions with no full fact: test.raid (partial): "+
					collectorstest.File+" names no disk", cond.Reason)
			},
		},
		{
			name: "when the gohai extension fails, the entry leaves it out and the run goes on",
			setupMock: func() {
				s.collectExtension(map[string]string{})
				s.expectFacts(nil)
			},
			wantLeftOut: "read " + collectorstest.File,
			validateFunc: func() {
				cond := agent.ExportFactsCondition(s.testAgent)
				s.True(cond.Status)
				s.Contains(
					cond.Reason,
					"gohai extensions with no full fact: test.raid (failed): read "+
						collectorstest.File,
				)
			},
		},
		{
			name: "when the fact of the gohai extension is over 64 KiB, the entry leaves it out",
			setupMock: func() {
				s.collectExtension(map[string]string{
					collectorstest.File: strings.Repeat("sda ", 20000),
				})
				s.expectFacts(nil)
			},
			wantLeftOut: "over the limit of 65536",
			validateFunc: func() {
				s.Contains(
					agent.ExportFactsCondition(s.testAgent).Reason,
					"test.raid (too large): ",
				)
			},
		},
		{
			name: "when the facts of gohai do not encode, the entry leaves each extension out",
			setupMock: func() {
				s.collectExtension(map[string]string{collectorstest.File: "sda"})
				agent.SetMarshalJSON(func(v interface{}) ([]byte, error) {
					if _, ok := v.(*gohai.Facts); ok {
						return nil, errors.New("no JSON")
					}

					return json.Marshal(v)
				})
				s.expectFacts(nil)
			},
			wantLeftOut: "decode the facts: no JSON",
		},
		{
			name: "when the fact of an extension does not decode, the entry leaves it out",
			setupMock: func() {
				s.collectExtension(map[string]string{collectorstest.File: "sda"})
				agent.SetUnmarshalJSON(func(data []byte, v any) error {
					if _, ok := v.(*any); ok {
						return errors.New("no fact")
					}

					return json.Unmarshal(data, v)
				})
				s.expectFacts(nil)
			},
			wantLeftOut: "decode the fact: no fact",
		},
		{
			name: "when gohai fails the last facts stay, in the cache and in the bucket",
			setupMock: func() {
				last := &types.Facts{Architecture: "arm64", CPUCount: 8}
				agent.SetAgentCachedFacts(s.testAgent, last)
				agent.SetCollectFactsFn(func(context.Context) (*gohai.Facts, error) {
					return nil, errors.New("collect failed")
				})
				// No KVPut: the bucket keeps the last facts.
			},
			validateFunc: func() {
				got := agent.GetAgentCachedFacts(s.testAgent)
				s.Require().NotNil(got)
				s.Equal("arm64", got.Architecture)
				s.Equal(8, got.CPUCount)
			},
			wantErr: "collect the facts, the last ones stay: collect failed",
		},
		{
			name: "when there is no facts bucket the facts are cached and put nowhere",
			setupMock: func() {
				agent.SetAgentCachedFacts(s.testAgent, nil)
				agent.SetFactsBucket(s.testAgent, "")
				agent.SetCollectFactsFn(func(context.Context) (*gohai.Facts, error) {
					return &gohai.Facts{}, nil
				})
			},
			teardownMock: func() {
				agent.SetFactsBucket(s.testAgent, "facts")
			},
			validateFunc: func() {
				s.NotNil(agent.GetAgentCachedFacts(s.testAgent))
			},
		},
		{
			name: "when a collector failed the last facts stay, in the cache and in the bucket",
			setupMock: func() {
				last := &types.Facts{Architecture: "arm64", CPUCount: 8}
				agent.SetAgentCachedFacts(s.testAgent, last)
				agent.SetCollectFactsFn(func(context.Context) (*gohai.Facts, error) {
					return &gohai.Facts{
						Kernel: &kernel.Info{Machine: "x86_64"},
						Status: map[string]gohai.Status{
							"kernel": gohai.StatusOK,
							"cpu":    gohai.StatusFailed,
						},
						Errors: map[string]string{"cpu": "read /proc/cpuinfo: denied"},
					}, nil
				})
				// No KVPut: the bucket keeps the last facts.
			},
			validateFunc: func() {
				got := agent.GetAgentCachedFacts(s.testAgent)
				s.Require().NotNil(got)
				s.Equal("arm64", got.Architecture)
				s.Equal(8, got.CPUCount)
			},
			wantErr: "the fact collector cpu failed, the last facts stay: read /proc/cpuinfo: denied",
		},
		{
			name: "when a collector is partial or has nothing to read its fact is what it has",
			setupMock: func() {
				agent.SetCollectFactsFn(func(context.Context) (*gohai.Facts, error) {
					return &gohai.Facts{
						Kernel: &kernel.Info{Machine: "x86_64"},
						Status: map[string]gohai.Status{
							"kernel":         gohai.StatusPartial,
							"virtualization": gohai.StatusAbsent,
							"package_mgr":    gohai.StatusUnsupported,
						},
					}, nil
				})
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func() {
				s.Equal("x86_64", agent.GetAgentCachedFacts(s.testAgent).Architecture)
			},
		},
		{
			name: "when a collector has no fact its fields stay empty",
			setupMock: func() {
				agent.SetCollectFactsFn(func(context.Context) (*gohai.Facts, error) {
					return &gohai.Facts{}, nil
				})
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						data []byte,
					) (uint64, error) {
						var reg types.Facts
						s.NoError(json.Unmarshal(data, &reg))
						s.Equal(types.Facts{}, reg)
						return uint64(1), nil
					})
			},
		},
		{
			name: "when the host has cgroup v2 and a disk with no BFQ and with io.cost, the facts and the registration get them",
			setupMock: func() {
				s.collectCgroups("debian", cgroupV2Files, "systemd 255 (255.4-1ubuntu8)\n")
				s.expectCgroupFacts("v2", 255)
			},
			validateFunc: func() {
				cg := s.testAgent.Cgroup()
				s.Require().NotNil(cg)
				s.Equal("v2", cg.Version)
				s.Equal(255, cg.SystemdVersion)
				s.Equal([]string{"cpu", "io", "memory", "pids"}, cg.Controllers)
				s.Equal(map[string]string{"vda": "mq-deadline", "loop0": "none"}, cg.Schedulers)
				s.Equal([]string{"vda"}, cg.IOCostDisks)
				s.Equal(new(uint64(4096)), cg.Slices["osapi.slice"].MemoryCurrent)
				s.Equal(new(uint64(37)), cg.Slices["osapi.slice"].PidsCurrent)
			},
		},
		{
			name: "when the host has cgroup v1, as RHEL 8, the facts and the registration get it",
			setupMock: func() {
				s.collectCgroups("rhel", cgroupV1Files, "systemd 239 (239-74.el8_8)\n")
				s.expectCgroupFacts("v1", 239)
			},
			validateFunc: func() {
				cg := s.testAgent.Cgroup()
				s.Require().NotNil(cg)
				s.Equal("v1", cg.Version)
				s.Equal(239, cg.SystemdVersion)
				s.Equal(map[string]string{"sda": "bfq"}, cg.Schedulers)
			},
		},
		{
			name: "when a macOS host has no cgroups, the facts and the registration have none",
			setupMock: func() {
				s.collectCgroups("darwin", nil, "")
				s.expectCgroupFacts("", 0)
			},
			validateFunc: func() {
				s.Nil(s.testAgent.Cgroup())
			},
		},
		{
			name: "when the host has cgroups and no block devices, the cgroups have no schedulers",
			setupMock: func() {
				src := gohaitest.Linux(s.T(), cgroupV2Files, nil)
				agent.SetCollectFactsFn(func(ctx context.Context) (*gohai.Facts, error) {
					return agent.ExportGohaiFacts(ctx,
						gohai.WithCollectors("cgroup"), gohai.WithSources(src))
				})
				s.mockFactsKV.EXPECT().
					KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
					Return(uint64(1), nil)
			},
			validateFunc: func() {
				cg := s.testAgent.Cgroup()
				s.Require().NotNil(cg)
				s.Nil(cg.Schedulers)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			if tt.teardownMock != nil {
				defer tt.teardownMock()
			}
			rec := tracetest.NewSpanRecorder()
			ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).
				Tracer("test").Start(context.Background(), "reconciler.reconcile")
			err := agent.ExportWriteFacts(
				ctx,
				s.testAgent,
				"test-machine-id",
			)
			span.End()
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			events := rec.Ended()[0].Events()
			if tt.wantLeftOut == "" {
				s.Empty(events)
			} else {
				s.Require().Len(events, 1)
				s.Equal("facts.extension_left_out", events[0].Name)
				s.Equal(collectorstest.Name, attrs(events[0].Attributes)["osapi.extension"])
				s.Contains(attrs(events[0].Attributes)["osapi.error"], tt.wantLeftOut)
				s.NotEmpty(attrs(events[0].Attributes)["osapi.status"])
				s.Contains(s.logs.String(), "leave out the fact of a gohai extension")
				s.Contains(s.logs.String(), "extension="+collectorstest.Name)
			}
			if tt.validateFunc != nil {
				tt.validateFunc()
			}
		})
	}
}

func (s *FactsPublicTestSuite) TestCollectFacts() {
	tests := []struct {
		name string
		// disabled is agent.facts.disabled.
		disabled     []string
		validateFunc func(f *gohai.Facts, err error)
	}{
		{
			name: "when it runs on this host, gohai collects the kernel and each extension",
			validateFunc: func(f *gohai.Facts, err error) {
				s.Require().NoError(err)
				s.NotNil(f.Kernel)
				// The extension is opt-in: it runs because the agent names it.
				s.Contains(f.Status, collectorstest.Name)
			},
		},
		{
			name:     "when agent.facts.disabled names a collector, gohai does not run it",
			disabled: []string{collectorstest.Name, "network"},
			validateFunc: func(f *gohai.Facts, err error) {
				s.Require().NoError(err)
				s.NotNil(f.Kernel)
				s.NotContains(f.Status, collectorstest.Name)
				s.NotContains(f.Status, "network")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(agent.ExportCollectFacts(context.Background(), tt.disabled))
		})
	}
}

// TestFactsRun: each run of agent-facts gives the interval that the config has
// then, also when the collection fails.
func (s *FactsPublicTestSuite) TestFactsRun() {
	tests := []struct {
		name     string
		interval string
		// config is the interval of the controller's config, or "" for none.
		config  string
		putErr  error
		want    time.Duration
		wantErr string
	}{
		{
			name:     "when the facts interval is configured, it is the next run",
			interval: "10m",
			want:     10 * time.Minute,
		},
		{
			name:     "when the controller's config gives a new interval, it replaces the file's",
			interval: "10m", config: "5m", want: 5 * time.Minute,
		},
		{
			name:     "when the write fails, it is the error, with the interval",
			interval: "10m", putErr: errors.New("put failed"), want: 10 * time.Minute,
			wantErr: "write the facts facts.test-machine-id: put failed",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			a := s.newAgent(config.AgentFacts{Interval: tt.interval}, nil)
			agent.SetAgentMachineID(a, "test-machine-id")
			s.mockFactsKV.EXPECT().
				KVPut(gomock.Any(), "facts", "facts.test-machine-id", gomock.Any()).
				Return(uint64(1), tt.putErr)
			if tt.config != "" {
				agent.SetAppFs(a, memfs.New())
				s.mockJobClient.EXPECT().
					GetAgentConfig(gomock.Any(), "test-machine-id", gomock.Any()).
					Return(job.AgentConfig{Version: 1, FactsInterval: tt.config}, nil)
				s.mockJobClient.EXPECT().WriteAgentTimelineEvent(gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				_, _, err := agent.ExportApplyConfig(a, "test-machine-id")
				s.Require().NoError(err)
			}

			got, err := agent.ExportFactsRun(context.Background(), a)

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tt.want, got)
		})
	}
}

func (s *FactsPublicTestSuite) TestGetFacts() {
	tests := []struct {
		name         string
		setupFunc    func()
		validateFunc func(result *types.Facts)
	}{
		{
			name:      "when cachedFacts is nil returns nil",
			setupFunc: func() {},
			validateFunc: func(result *types.Facts) {
				s.Nil(result)
			},
		},
		{
			name: "when cachedFacts populated returns the typed facts",
			setupFunc: func() {
				agent.SetAgentCachedFacts(s.testAgent, &types.Facts{
					Architecture: "amd64",
					CPUCount:     4,
					FQDN:         "test.local",
				})
			},
			validateFunc: func(result *types.Facts) {
				s.Equal(&types.Facts{
					Architecture: "amd64",
					CPUCount:     4,
					FQDN:         "test.local",
				}, result)
			},
		},
		{
			// The facts refresh replaces the cached facts while a job in
			// flight reads them.
			name: "when the facts are replaced while it reads, it gives the last facts",
			setupFunc: func() {
				const iterations = 50
				var wg sync.WaitGroup
				wg.Go(func() {
					for i := range iterations {
						agent.SetAgentCachedFacts(s.testAgent, &types.Facts{
							FQDN:     "test-agent",
							CPUCount: i,
						})
					}
				})
				wg.Go(func() {
					for range iterations {
						// Nil until the first write lands, which is itself a
						// valid answer.
						_ = s.testAgent.GetFacts()
					}
				})
				wg.Wait()
			},
			validateFunc: func(result *types.Facts) {
				s.Require().NotNil(result)
				s.Equal("test-agent", result.FQDN)
				s.Equal(49, result.CPUCount)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetAgentCachedFacts(s.testAgent, nil)
			tt.setupFunc()
			result := s.testAgent.GetFacts()
			tt.validateFunc(result)
		})
	}
}

func (s *FactsPublicTestSuite) TestAgentFacts() {
	tests := []struct {
		name         string
		agent        *agent.Agent
		validateFunc func(result *types.Facts)
	}{
		{
			name:  "when the agent is not made yet returns nil",
			agent: nil,
			validateFunc: func(result *types.Facts) {
				s.Nil(result)
			},
		},
		{
			name:  "when the agent is made returns its facts",
			agent: s.testAgent,
			validateFunc: func(result *types.Facts) {
				s.Require().NotNil(result)
				s.Equal("amd64", result.Architecture)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetAgentCachedFacts(s.testAgent, &types.Facts{
				Architecture: "amd64",
			})
			defer agent.SetAgentCachedFacts(s.testAgent, nil)

			tt.validateFunc(agent.ExportAgentFacts(tt.agent)())
		})
	}
}

func (s *FactsPublicTestSuite) TestAgentFactsHostname() {
	tests := []struct {
		name  string
		agent *agent.Agent
		want  string
	}{
		{
			name:  "when the agent is not made yet returns no name",
			agent: nil,
			want:  "",
		},
		{
			name:  "when the agent is renamed after the host is made returns the new name",
			agent: s.testAgent,
			want:  "web-02",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetAgentHostname(s.testAgent, "web-01")
			hostname := agent.ExportAgentHostname(tt.agent)
			agent.SetAgentHostname(s.testAgent, "web-02")

			s.Equal(tt.want, hostname())
		})
	}
}

func (s *FactsPublicTestSuite) TestAgentFactsMachineID() {
	tests := []struct {
		name         string
		agent        *agent.Agent
		validateFunc func(machineID string)
	}{
		{
			name:  "when the agent is not made yet returns no machine ID",
			agent: nil,
			validateFunc: func(machineID string) {
				s.Empty(machineID)
			},
		},
		{
			name:  "when the agent reads its machine ID after the host is made returns it",
			agent: s.testAgent,
			validateFunc: func(machineID string) {
				s.Equal("3b8e1f0a6c2d4e5f9a7b1c3d5e7f9a0b", machineID)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetAgentMachineID(s.testAgent, "")
			machineID := agent.ExportAgentMachineID(tt.agent)
			agent.SetAgentMachineID(s.testAgent, "3b8e1f0a6c2d4e5f9a7b1c3d5e7f9a0b")

			tt.validateFunc(machineID())
		})
	}
}

func (s *FactsPublicTestSuite) TestAgentFactsRefused() {
	tests := []struct {
		name         string
		agent        *agent.Agent
		validateFunc func(refused func(string) string)
	}{
		{
			name: "when the agent is not made yet, it refuses nothing",
			validateFunc: func(refused func(string) string) {
				s.Empty(refused(collectorstest.Name))
			},
		},
		{
			name:  "when a person disabled an extension, the agent refuses it",
			agent: s.testAgent,
			validateFunc: func(refused func(string) string) {
				s.Contains(refused(collectorstest.Name), "the extension test.raid is disabled")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetDenied(s.testAgent, []types.ExtensionDenial{{Name: collectorstest.Name}})
			tt.validateFunc(agent.ExportAgentRefused(tt.agent))
		})
	}
}

func TestFactsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FactsPublicTestSuite))
}
