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

package health_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	endpoints "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	"github.com/osapi-io/osapi/internal/controller/health"
	healthmocks "github.com/osapi-io/osapi/internal/controller/health/mocks"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type HealthStatusGetPublicTestSuite struct {
	suite.Suite

	ctx       context.Context
	appConfig config.Config
	logger    *slog.Logger
	mockCtrl  *gomock.Controller
}

func (s *HealthStatusGetPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.appConfig = config.Config{}
	s.logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
	s.mockCtrl = gomock.NewController(s.T())
}

func (s *HealthStatusGetPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *HealthStatusGetPublicTestSuite) TestGetHealthStatus() {
	tests := []struct {
		name         string
		checker      health.Checker
		checkerFn    func() health.Checker
		metrics      health.MetricsProvider
		rollout      func() health.Rollout
		validateFunc func(r endpoints.StatusResponse, healthy bool)
	}{
		{
			name: "all components healthy",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("ok", r.Status)
				s.Equal("ok", checkOf(r, "nats").Status)
				s.Equal("ok", checkOf(r, "kv").Status)
				s.Equal("0.1.0", r.Version)
				s.NotEmpty(r.Uptime)
			},
		},
		{
			name: "NATS unhealthy returns 503",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return fmt.Errorf("nats not connected") },
				KVCheck:   func(context.Context) error { return nil },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := !healthy
				s.True(ok)
				s.Equal("degraded", r.Status)
				s.Equal("error", checkOf(r, "nats").Status)
				s.Require().NotNil(checkOf(r, "nats").Error)
				s.Contains(
					checkOf(r, "nats").Error,
					"nats not connected",
				)
				s.Equal("ok", checkOf(r, "kv").Status)
			},
		},
		{
			name: "KV unhealthy returns 503",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return fmt.Errorf("kv bucket not accessible") },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := !healthy
				s.True(ok)
				s.Equal("degraded", r.Status)
				s.Equal("ok", checkOf(r, "nats").Status)
				s.Equal("error", checkOf(r, "kv").Status)
				s.Require().NotNil(checkOf(r, "kv").Error)
				s.Contains(
					checkOf(r, "kv").Error,
					"kv bucket not accessible",
				)
			},
		},
		{
			name: "a job store near its limit degrades the status",
			checker: &health.NATSChecker{
				NATSCheck:  func(context.Context) error { return nil },
				KVCheck:    func(context.Context) error { return nil },
				StoreCheck: func(context.Context) error { return errors.New("the job store is 90 percent full") },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				s.False(healthy)
				s.Equal("degraded", r.Status)
				s.Equal("ok", checkOf(r, "kv").Status)
				s.Equal("error", checkOf(r, "job_store").Status)
				s.Equal("the job store is 90 percent full", checkOf(r, "job_store").Error)
			},
		},
		{
			name: "both unhealthy returns 503",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return fmt.Errorf("nats down") },
				KVCheck:   func(context.Context) error { return fmt.Errorf("kv down") },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := !healthy
				s.True(ok)
				s.Equal("degraded", r.Status)
				s.Equal("error", checkOf(r, "nats").Status)
				s.Equal("error", checkOf(r, "kv").Status)
			},
		},
		{
			name: "includes version and uptime",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("0.1.0", r.Version)
				s.NotEmpty(r.Uptime)
			},
		},
		{
			name: "any Checker reports its own checks",
			checkerFn: func() health.Checker {
				c := healthmocks.NewMockChecker(s.mockCtrl)
				c.EXPECT().CheckNATS(gomock.Any()).Return(nil)
				c.EXPECT().CheckKV(gomock.Any()).Return(fmt.Errorf("kv down"))
				c.EXPECT().CheckStore(gomock.Any()).Return(nil)

				return c
			},
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("degraded", r.Status)
				s.Equal("ok", checkOf(r, "nats").Status)
				s.Equal("error", checkOf(r, "kv").Status)
				s.Equal("kv down", checkOf(r, "kv").Error)
			},
		},
		{
			name: "nil MetricsProvider omits metrics",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: nil,
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Nil(r.NATS)
				s.Nil(r.Streams)
				s.Nil(r.KVBuckets)
				s.Nil(r.Jobs)
			},
		},
		{
			name: "successful metrics populated",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{
						{Name: "JOBS", Messages: 42, Bytes: 1024, Consumers: 1},
					}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{
						{Name: "job-queue", Keys: 10, Bytes: 2048},
					}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return []health.ObjectStoreMetrics{
						{Name: "file-objects", Size: 5242880},
					}, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return &health.JobMetrics{
						Total: 100, Submitted: 5, Processing: 2,
						Completed: 89, Failed: 3, NotFound: 1, DLQ: 0,
					}, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return &health.AgentMetrics{
						Total:    3,
						Ready:    3,
						Admitted: 4,
						Agents: []health.AgentDetail{
							{Hostname: "web-01", Labels: "group=web.prod", Registered: "15s ago"},
							{Hostname: "web-02", Labels: "group=web.prod", Registered: "8s ago"},
							{Hostname: "db-01", Labels: "", Registered: "2m ago"},
						},
					}, nil
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)

				s.Require().NotNil(r.NATS)
				s.Equal("nats://localhost:4222", r.NATS.URL)
				s.Equal("2.10.0", r.NATS.Version)

				s.Require().NotNil(r.Streams)
				s.Len(r.Streams, 1)
				s.Equal("JOBS", r.Streams[0].Name)
				s.Equal(42, r.Streams[0].Messages)

				s.Require().NotNil(r.KVBuckets)
				s.Len(r.KVBuckets, 1)
				s.Equal("job-queue", r.KVBuckets[0].Name)
				s.Equal(10, r.KVBuckets[0].Keys)

				s.Require().NotNil(r.ObjectStores)
				s.Len(r.ObjectStores, 1)
				s.Equal("file-objects", r.ObjectStores[0].Name)
				s.Equal(5242880, r.ObjectStores[0].Size)

				// The consumer count is the sum of the consumers of each
				// stream.
				s.Equal(1, r.Consumers)

				s.Require().NotNil(r.Jobs)
				s.Equal(100, r.Jobs.Total)
				s.Equal(5, r.Jobs.Submitted)
				s.Equal(89, r.Jobs.Completed)
				s.Equal(3, r.Jobs.Failed)
				s.Equal(1, r.Jobs.NotFound)

				s.Require().NotNil(r.Agents)
				s.Equal(3, r.Agents.Total)
				s.Equal(3, r.Agents.Ready)
				s.Equal(4, r.Agents.Admitted)
				s.Require().NotNil(r.Agents.Agents)
				s.Len(r.Agents.Agents, 3)
				s.Equal("web-01", r.Agents.Agents[0].Hostname)
				s.Require().NotNil(r.Agents.Agents[0].Labels)
				s.Equal("group=web.prod", r.Agents.Agents[0].Labels)
				s.Equal("15s ago", r.Agents.Agents[0].Registered)
				s.Equal("db-01", r.Agents.Agents[2].Hostname)
				s.Empty(r.Agents.Agents[2].Labels)
				s.Equal("2m ago", r.Agents.Agents[2].Registered)
			},
		},
		{
			name: "registry populated from component entries",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return []health.ObjectStoreMetrics{}, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return &health.JobMetrics{}, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return &health.AgentMetrics{}, nil
				},
				ComponentRegistryFn: func(_ context.Context) ([]health.ComponentEntry, error) {
					return []health.ComponentEntry{
						{
							Type:         "api",
							Hostname:     "api-server-01",
							Status:       "Ready",
							Conditions:   nil,
							Age:          "7h 6m",
							CPUPercent:   2.1,
							MemBytes:     134217728,
							Crypto:       &cryptoreport.Report{Mode: types.FIPSOn},
							NATS:         &natsconn.Connection{ServerName: "nats-1"},
							Extensions:   []types.Extension{{Name: "acme.backup"}},
							BinarySHA256: "9b74c989",
						},
						{
							Type:       "agent",
							Hostname:   "web-01",
							Status:     "Ready",
							Conditions: []types.ConditionType{types.ConditionDiskPressure},
							Reasons:    []string{"/ is 95% full"},
							Age:        "3h 0m",
							CPUPercent: 1.2,
							MemBytes:   100663296,
						},
					}, nil
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)

				s.Require().NotNil(r.Registry)
				s.Len(r.Registry, 2)

				first := r.Registry[0]
				s.Require().NotNil(first.Type)
				s.Equal("api", first.Type)
				s.Require().NotNil(first.Hostname)
				s.Equal("api-server-01", first.Hostname)
				s.Require().NotNil(first.Status)
				s.Equal("Ready", first.Status)
				s.Require().NotNil(first.Age)
				s.Equal("7h 6m", first.Age)
				s.Require().NotNil(first.CPUPercent)
				s.InDelta(2.1, float64(first.CPUPercent), 0.01)
				s.Require().NotNil(first.MemBytes)
				s.Equal(int64(134217728), first.MemBytes)
				s.Empty(first.Conditions)
				s.Equal("on · approved", first.FIPS)
				s.Equal(types.FIPSOn, first.Crypto.Mode)
				s.Equal(types.FIPSOn, first.FIPSMode)
				s.Require().NotNil(first.FIPSApproved)
				s.True(*first.FIPSApproved)
				s.Equal(&natsconn.Connection{ServerName: "nats-1"}, first.NATS)
				s.Equal([]types.Extension{{Name: "acme.backup"}}, first.Extensions)
				s.Equal("9b74c989", first.BinarySHA256)

				second := r.Registry[1]
				s.Empty(second.FIPS, "a component that reports no crypto has no verdict")
				s.Require().NotNil(second.Type)
				s.Equal("agent", second.Type)
				s.Require().NotNil(second.Conditions)
				s.Equal([]types.ConditionType{types.ConditionDiskPressure}, second.Conditions)
				s.Equal([]string{"/ is 95% full"}, second.Reasons)
			},
		},
		{
			name: "registry sub-components merged into components",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return []health.ObjectStoreMetrics{}, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return &health.JobMetrics{}, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return &health.AgentMetrics{}, nil
				},
				ComponentRegistryFn: func(_ context.Context) ([]health.ComponentEntry, error) {
					return []health.ComponentEntry{
						{
							Type:     "nats",
							Hostname: "nats-01",
							Status:   "Ready",
							Age:      "1h",
							SubComponents: map[string]health.SubComponentInfo{
								"nats.server": {
									Status:  "ok",
									Address: "nats://localhost:4222",
									URL:     "nats://hub.example.ts.net:4222",
								},
								"nats.heartbeat": {Status: "ok"},
								"nats.metrics":   {Status: "ok", Address: "http://0.0.0.0:9092"},
							},
						},
						{
							Type:     "agent",
							Hostname: "web-01",
							Status:   "Ready",
							Age:      "30m",
							SubComponents: map[string]health.SubComponentInfo{
								"agent.heartbeat": {Status: "ok"},
								"agent.metrics":   {Status: "disabled"},
							},
						},
					}, nil
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)

				// Each registry entry has its sub-components, named without
				// the component's type, and sorted.
				s.Require().Len(r.Registry, 2)
				s.Equal([]endpoints.ComponentEntry{
					{Type: "heartbeat", Status: "ok"},
					{Type: "metrics", Status: "ok", Address: "http://0.0.0.0:9092"},
					{
						Type:    "server",
						Status:  "ok",
						Address: "nats://localhost:4222",
						URL:     "nats://hub.example.ts.net:4222",
					},
				}, r.Registry[0].Components)
				s.Equal([]endpoints.ComponentEntry{
					{Type: "heartbeat", Status: "ok"},
					{Type: "metrics", Status: "disabled"},
				}, r.Registry[1].Components)
			},
		},
		{
			name: "registry failure degrades gracefully",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return []health.ObjectStoreMetrics{}, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return &health.JobMetrics{}, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return &health.AgentMetrics{}, nil
				},
				ComponentRegistryFn: func(_ context.Context) ([]health.ComponentEntry, error) {
					return nil, fmt.Errorf("registry unavailable")
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("ok", r.Status)
				s.Nil(r.Registry)
			},
		},
		{
			name: "nil ComponentRegistryFn omits registry",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return []health.ObjectStoreMetrics{}, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return &health.JobMetrics{}, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return &health.AgentMetrics{}, nil
				},
				// ComponentRegistryFn intentionally nil
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("ok", r.Status)
				s.Nil(r.Registry)
			},
		},
		{
			name: "partial metric failures degrade gracefully",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return nil, fmt.Errorf("nats info unavailable")
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return nil, fmt.Errorf("stream info unavailable")
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return []health.KVMetrics{
						{Name: "job-queue", Keys: 5, Bytes: 512},
					}, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return nil, fmt.Errorf("object store info unavailable")
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return nil, fmt.Errorf("job stats unavailable")
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return nil, fmt.Errorf("agent stats unavailable")
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("ok", r.Status)
				s.Nil(r.NATS)
				s.Nil(r.Streams)
				s.Require().NotNil(r.KVBuckets)
				s.Len(r.KVBuckets, 1)
				s.Nil(r.ObjectStores)
				s.Zero(r.Consumers)
				s.Nil(r.Jobs)
				s.Nil(r.Agents)
			},
		},
		{
			name: "all metric failures degrade gracefully",
			checker: &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			},
			metrics: &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return nil, fmt.Errorf("nats info unavailable")
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return nil, fmt.Errorf("stream info unavailable")
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return nil, fmt.Errorf("kv info unavailable")
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return nil, fmt.Errorf("object store info unavailable")
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return nil, fmt.Errorf("job stats unavailable")
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return nil, fmt.Errorf("agent stats unavailable")
				},
			},
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				ok := healthy
				s.True(ok)
				s.Equal("ok", r.Status)
				s.Nil(r.NATS)
				s.Nil(r.Streams)
				s.Nil(r.KVBuckets)
				s.Nil(r.ObjectStores)
				s.Zero(r.Consumers)
				s.Nil(r.Jobs)
				s.Nil(r.Agents)
			},
		},
		{
			name:    "when no reconciler has an error or is paused, the check of the reconcilers is ok",
			checker: &health.NATSChecker{},
			metrics: reconcilersOnly([]reconciler.Status{{Name: "cluster"}}, nil),
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				s.True(healthy)
				s.Equal(
					endpoints.Check{Name: "reconcilers", Status: "ok"},
					checkOf(r, "reconcilers"),
				)
			},
		},
		{
			name:    "when a reconciler is paused, the check names it and the status stays ok",
			checker: &health.NATSChecker{},
			metrics: reconcilersOnly([]reconciler.Status{{Name: "nats-cert", Paused: true}}, nil),
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				s.True(healthy)
				s.Equal(endpoints.Check{
					Name: "reconcilers", Status: "paused", Error: "1 paused: nats-cert",
				}, checkOf(r, "reconcilers"))
			},
		},
		{
			name:    "when reconcilers have an error, the check has the names and not the errors, and the status is degraded",
			checker: &health.NATSChecker{},
			metrics: reconcilersOnly([]reconciler.Status{
				{Name: "cluster", LastErr: "dial 192.0.2.1"},
				{Name: "conditions"},
				{Name: "hostname", LastErr: "boom", Paused: true},
				{Name: "nats-cert", Paused: true},
			}, nil),
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("degraded", r.Status)
				s.Equal(endpoints.Check{
					Name: "reconcilers", Status: "error",
					Error: "2 have an error: cluster, hostname; 1 paused: nats-cert",
				}, checkOf(r, "reconcilers"))
			},
		},
		{
			name:    "when only health-metrics has an error, a read that is complete ends it",
			checker: &health.NATSChecker{},
			metrics: reconcilersOnly([]reconciler.Status{
				{Name: "agent-facts", LastErr: "boom"},
				{Name: "health-metrics", LastErr: "the registry did not read in full"},
			}, nil),
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("1 has an error: agent-facts", checkOf(r, "reconcilers").Error)
			},
		},
		{
			name:    "when a gate of the rollout waits for an admin, the check is waiting and the status stays ok",
			checker: &health.NATSChecker{},
			rollout: func() health.Rollout { return s.rollout(clusterspec.GatePending, 0, nil, nil) },
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				s.True(healthy)
				s.Equal(endpoints.Check{
					Name: "rollout", Status: "waiting",
					Error: "revision 7 waits for the approval of gate 7-1",
				}, checkOf(r, "rollout"))
			},
		},
		{
			name:    "when the rollout stopped, the check is an error and the status is degraded",
			checker: &health.NATSChecker{},
			rollout: func() health.Rollout { return s.rollout(clusterspec.GateDenied, 0, nil, nil) },
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("degraded", r.Status)
				s.Equal(endpoints.Check{
					Name: "rollout", Status: "error",
					Error: "revision 7 stopped: 0 failed hosts of 0 allowed, or a denied gate",
				}, checkOf(r, "rollout"))
			},
		},
		{
			name:    "when the rollout runs, the check is ok",
			checker: &health.NATSChecker{},
			rollout: func() health.Rollout { return s.rollout(clusterspec.GateApproved, 0, nil, nil) },
			validateFunc: func(r endpoints.StatusResponse, healthy bool) {
				s.True(healthy)
				s.Equal(endpoints.Check{Name: "rollout", Status: "ok"}, checkOf(r, "rollout"))
			},
		},
		{
			name:    "when the spec does not read, the check is an error with no cause",
			checker: &health.NATSChecker{},
			rollout: func() health.Rollout { return s.rollout("", 0, errors.New("kv down"), nil) },
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("degraded", r.Status)
				s.Equal(
					"the rollout of the Cluster spec could not be read",
					checkOf(r, "rollout").Error,
				)
			},
		},
		{
			name:    "when the record does not read, the check is an error",
			checker: &health.NATSChecker{},
			rollout: func() health.Rollout { return s.rollout("", 0, nil, errors.New("kv down")) },
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("error", checkOf(r, "rollout").Status)
			},
		},
		{
			name:    "when the list of the reconcilers does not read, the check is an error with no cause",
			checker: &health.NATSChecker{},
			metrics: reconcilersOnly(nil, errors.New("read status.web: kv down")),
			validateFunc: func(r endpoints.StatusResponse, _ bool) {
				s.Equal("degraded", r.Status)
				s.Equal(endpoints.Check{
					Name: "reconcilers", Status: "error",
					Error: "the list of the reconcilers could not be read",
				}, checkOf(r, "reconcilers"))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			checker := tt.checker
			if checker == nil && tt.checkerFn != nil {
				checker = tt.checkerFn()
			}
			handler := health.New(slog.Default(), checker, time.Now(), "0.1.0", tt.metrics)
			if tt.rollout != nil {
				handler.Rollout = tt.rollout()
			}

			r := handler.Status(s.ctx)
			tt.validateFunc(r, r.Status == "ok")
		})
	}
}

func (s *HealthStatusGetPublicTestSuite) TestReady() {
	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "when the dependencies answer, it is ready"},
		{name: "when a dependency fails, it says why", err: errors.New("nats down"), wantErr: true},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			checker := healthmocks.NewMockChecker(s.mockCtrl)
			checker.EXPECT().CheckHealth(gomock.Any()).Return(tc.err)
			var log bytes.Buffer
			h := health.New(
				slog.New(slog.NewTextHandler(&log, nil)),
				checker,
				time.Now(),
				"0.1.0",
				nil,
			)

			err := h.Ready(s.ctx)
			if tc.wantErr {
				s.EqualError(err, "nats down")
				// The probe does not give the cause, so the log has it.
				s.Contains(
					log.String(),
					`msg="the controller is not ready" subsystem=controller.health error="nats down"`,
				)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *HealthStatusGetPublicTestSuite) TestMetricsCache() {
	webEntry := health.ComponentEntry{
		Type:     "agent",
		Hostname: "web-01",
		Status:   "Ready",
		SubComponents: map[string]health.SubComponentInfo{
			"agent.heartbeat": {Status: "ok"},
		},
	}
	tests := []struct {
		name         string
		registry     func(read int) ([]health.ComponentEntry, error)
		validateFunc func(handler *health.Health, reads *int, log *bytes.Buffer)
	}{
		{
			name: "when cache is fresh serves cached metrics",
			registry: func(int) ([]health.ComponentEntry, error) {
				return []health.ComponentEntry{webEntry}, nil
			},
			validateFunc: func(handler *health.Health, reads *int, _ *bytes.Buffer) {
				// First call populates cache.
				resp1 := handler.Status(s.ctx)

				// Second call should serve from cache with identical data.
				resp2 := handler.Status(s.ctx)
				s.Equal(resp1.NATS, resp2.NATS)
				s.Equal(resp1.KVBuckets, resp2.KVBuckets)
				s.Equal(1, *reads)
			},
		},
		{
			name: "when the registry read left out an entry, it logs the key and is not cached",
			registry: func(int) ([]health.ComponentEntry, error) {
				return []health.ComponentEntry{webEntry}, &health.SkippedEntriesError{
					Keys: map[string]error{"controller.ctl-01": errors.New("kv: timeout")},
				}
			},
			validateFunc: func(handler *health.Health, reads *int, log *bytes.Buffer) {
				resp := handler.Status(s.ctx)
				s.Require().Len(resp.Registry, 1)
				s.Equal("web-01", resp.Registry[0].Hostname)
				s.Contains(log.String(), "left a registry entry out of status")
				s.Contains(log.String(), "key=controller.ctl-01")
				s.Contains(log.String(), "kv: timeout")

				handler.Status(s.ctx)
				s.Equal(2, *reads)
			},
		},
		{
			name: "when a registry read lost a component that the last read had, it is not cached",
			registry: func(read int) ([]health.ComponentEntry, error) {
				ctl := health.ComponentEntry{Type: "controller", Hostname: "ctl-01"}
				skip := &health.SkippedEntriesError{
					Keys: map[string]error{"nats.nats-01": errors.New("kv: timeout")},
				}
				switch read {
				case 1:
					return []health.ComponentEntry{webEntry, ctl}, skip
				case 2:
					// A read with a skip keeps the components of the last
					// read, as its skip can be one of them.
					return []health.ComponentEntry{webEntry}, skip
				default:
					return []health.ComponentEntry{webEntry}, nil
				}
			},
			validateFunc: func(handler *health.Health, reads *int, log *bytes.Buffer) {
				handler.Status(s.ctx)
				handler.Status(s.ctx)

				// The third read lost ctl-01: it is not cached.
				resp := handler.Status(s.ctx)
				s.Require().Len(resp.Registry, 1)
				s.Contains(log.String(), "a registry read lost a component that the last read had")
				s.Contains(log.String(), "key=controller.ctl-01")

				// The fourth read has the components of the third: it is
				// cached, as after a component left.
				handler.Status(s.ctx)
				handler.Status(s.ctx)
				s.Equal(4, *reads)
			},
		},
		{
			name: "when the registry read failed, it is not cached",
			registry: func(int) ([]health.ComponentEntry, error) {
				return nil, errors.New("list registry keys: boom")
			},
			validateFunc: func(handler *health.Health, reads *int, _ *bytes.Buffer) {
				resp := handler.Status(s.ctx)
				s.Nil(resp.Registry)

				handler.Status(s.ctx)
				s.Equal(2, *reads)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			checker := &health.NATSChecker{
				NATSCheck: func(context.Context) error { return nil },
				KVCheck:   func(context.Context) error { return nil },
			}
			var reads int
			metrics := &health.ClosureMetricsProvider{
				NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
					return &natsconn.Connection{
						URL:     "nats://localhost:4222",
						Version: "2.10.0",
					}, nil
				},
				StreamInfoFn: func(_ context.Context) ([]health.StreamMetrics, error) {
					return []health.StreamMetrics{{Name: "JOBS", Consumers: 5}}, nil
				},
				KVInfoFn: func(_ context.Context) ([]health.KVMetrics, error) {
					return nil, nil
				},
				ObjectStoreInfoFn: func(_ context.Context) ([]health.ObjectStoreMetrics, error) {
					return nil, nil
				},
				JobStatsFn: func(_ context.Context) (*health.JobMetrics, error) {
					return nil, nil
				},
				AgentStatsFn: func(_ context.Context) (*health.AgentMetrics, error) {
					return nil, nil
				},
				ComponentRegistryFn: func(_ context.Context) ([]health.ComponentEntry, error) {
					reads++

					return tc.registry(reads)
				},
			}
			var log bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&log, nil))
			handler := health.New(logger, checker, time.Now(), "0.1.0", metrics)

			tc.validateFunc(handler, &reads, &log)
		})
	}
}

// rollout is a store of a spec at revision 7 with a plan of one batch, whose
// gate has state, or whose spec or record does not read.
func (s *HealthStatusGetPublicTestSuite) rollout(
	state clusterspec.GateState,
	maxFailures int,
	specErr error,
	recordErr error,
) health.Rollout {
	r := healthmocks.NewMockRollout(s.mockCtrl)
	plan := clusterspec.Rollout{MaxFailures: maxFailures, Batches: []clusterspec.Batch{{
		Gates: []clusterspec.Gate{{Kind: clusterspec.GateApproval}},
		Hosts: []string{"0cc175b9c0f1b6a831c399e269772661"},
	}}}
	r.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{Rollout: &plan}, uint64(7), specErr)
	if specErr != nil {
		return r
	}
	p := clusterspec.NewProgress(7, plan)
	p.Batches[0].Gates[0].State = state
	r.EXPECT().Progress(gomock.Any()).Return(p, uint64(1), recordErr)

	return r
}

func TestHealthStatusGetPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HealthStatusGetPublicTestSuite))
}

// reconcilersOnly are metrics that have only the list of the reconcilers.
func reconcilersOnly(
	list []reconciler.Status,
	err error,
) *health.ClosureMetricsProvider {
	return &health.ClosureMetricsProvider{
		NATSInfoFn:        func(context.Context) (*natsconn.Connection, error) { return nil, nil },
		StreamInfoFn:      func(context.Context) ([]health.StreamMetrics, error) { return nil, nil },
		KVInfoFn:          func(context.Context) ([]health.KVMetrics, error) { return nil, nil },
		ObjectStoreInfoFn: func(context.Context) ([]health.ObjectStoreMetrics, error) { return nil, nil },
		JobStatsFn:        func(context.Context) (*health.JobMetrics, error) { return nil, nil },
		AgentStatsFn:      func(context.Context) (*health.AgentMetrics, error) { return nil, nil },
		ReconcilersFn:     func(context.Context) ([]reconciler.Status, error) { return list, err },
	}
}

// checkOf is the check of r with the name, such as nats.
func checkOf(
	r endpoints.StatusResponse,
	name string,
) endpoints.Check {
	for _, c := range r.Checks {
		if c.Name == name {
			return c
		}
	}

	return endpoints.Check{}
}
