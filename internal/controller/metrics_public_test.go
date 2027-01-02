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

package controller_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/health"
	healthmocks "github.com/osapi-io/osapi/internal/controller/health/mocks"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MetricsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	nc   *mocks.MockNATSStatus
	jobs *jobmocks.MockJobClient
}

func TestMetricsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MetricsPublicTestSuite))
}

func (s *MetricsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = mocks.NewMockNATSStatus(s.ctrl)
	s.jobs = jobmocks.NewMockJobClient(s.ctrl)
}

var errBoom = errors.New("boom")

func (s *MetricsPublicTestSuite) provider(
	registryBucket string,
) *health.ClosureMetricsProvider {
	return controller.ExportNewMetricsProvider(
		s.nc,
		"test-JOBS",
		[]string{"kv-missing", "kv-broken", "kv-ok"},
		[]string{"obj-missing", "obj-broken", "obj-ok"},
		s.jobs,
		registryBucket,
		"ctl-01",
		nil,
	)
}

func (s *MetricsPublicTestSuite) TestNATSInfo() {
	tests := []struct {
		name    string
		url     string
		want    *natsconn.Connection
		wantErr string
	}{
		{
			name: "when connected returns the URL and the version",
			url:  "nats://127.0.0.1:4222",
			want: &natsconn.Connection{URL: "nats://127.0.0.1:4222", Version: "2.11.0"},
		},
		{
			name:    "when not connected returns the error",
			wantErr: "NATS client unavailable",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.nc.EXPECT().Connection().Return(natsclient.Connection{URL: tc.url, Version: "2.11.0"})

			got, err := s.provider("").NATSInfoFn(context.Background())

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MetricsPublicTestSuite) TestStreamInfo() {
	tests := []struct {
		name    string
		info    *jetstream.StreamInfo
		err     error
		want    []health.StreamMetrics
		wantErr string
	}{
		{
			name: "when the stream answers returns its state",
			info: &jetstream.StreamInfo{
				State: jetstream.StreamState{Msgs: 3, Bytes: 120, Consumers: 1},
			},
			want: []health.StreamMetrics{
				{Name: "test-JOBS", Messages: 3, Bytes: 120, Consumers: 1},
			},
		},
		{
			name:    "when the stream fails returns the error",
			err:     errBoom,
			wantErr: "stream info: boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.nc.EXPECT().StreamInfo(gomock.Any(), "test-JOBS").Return(tc.info, tc.err)

			got, err := s.provider("").StreamInfoFn(context.Background())

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MetricsPublicTestSuite) TestKVInfo() {
	s.Run("when a bucket fails leaves it out", func() {
		status := mocks.NewMockKeyValueStatus(s.ctrl)
		status.EXPECT().Bucket().Return("kv-ok")
		status.EXPECT().Values().Return(uint64(4))
		status.EXPECT().Bytes().Return(uint64(256))

		s.nc.EXPECT().KVStatus(gomock.Any(), "kv-missing").Return(nil, errBoom)
		s.nc.EXPECT().KVStatus(gomock.Any(), "kv-broken").Return(nil, errBoom)
		s.nc.EXPECT().KVStatus(gomock.Any(), "kv-ok").Return(status, nil)

		got, err := s.provider("").KVInfoFn(context.Background())

		s.Require().NoError(err)
		s.Equal([]health.KVMetrics{{Name: "kv-ok", Keys: 4, Bytes: 256}}, got)
	})
}

func (s *MetricsPublicTestSuite) TestObjectStoreInfo() {
	s.Run("when a bucket fails leaves it out", func() {
		status := mocks.NewMockObjectStoreStatus(s.ctrl)
		status.EXPECT().Bucket().Return("obj-ok")
		status.EXPECT().Size().Return(uint64(1024))

		s.nc.EXPECT().ObjectStoreStatus(gomock.Any(), "obj-missing").Return(nil, errBoom)
		s.nc.EXPECT().ObjectStoreStatus(gomock.Any(), "obj-broken").Return(nil, errBoom)
		s.nc.EXPECT().ObjectStoreStatus(gomock.Any(), "obj-ok").Return(status, nil)

		got, err := s.provider("").ObjectStoreInfoFn(context.Background())

		s.Require().NoError(err)
		s.Equal([]health.ObjectStoreMetrics{{Name: "obj-ok", Size: 1024}}, got)
	})
}

func (s *MetricsPublicTestSuite) TestJobStats() {
	tests := []struct {
		name    string
		stats   *job.QueueStats
		err     error
		want    *health.JobMetrics
		wantErr string
	}{
		{
			name: "when the queue answers returns the counts",
			stats: &job.QueueStats{
				TotalJobs: 10,
				StatusCounts: map[types.JobStatus]int{
					"submitted":  1,
					"processing": 2,
					"completed":  4,
					"failed":     2,
					"not_found":  1,
				},
				DLQCount: 1,
			},
			want: &health.JobMetrics{
				Total:      10,
				Submitted:  1,
				Processing: 2,
				Completed:  4,
				Failed:     2,
				NotFound:   1,
				DLQ:        1,
			},
		},
		{
			name:    "when the queue fails returns the error",
			err:     errBoom,
			wantErr: "job stats: boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().GetQueueSummary(gomock.Any()).Return(tc.stats, tc.err)

			got, err := s.provider("").JobStatsFn(context.Background())

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MetricsPublicTestSuite) TestAgentStats() {
	tests := []struct {
		name       string
		agents     []job.AgentInfo
		err        error
		wantTotal  int
		wantLabels string
		wantErr    string
	}{
		{
			name: "when agents answer returns each one with its labels",
			agents: []job.AgentInfo{
				{
					Hostname:     "web-01",
					Labels:       map[string]string{"group": "web"},
					RegisteredAt: time.Now(),
				},
			},
			wantTotal:  1,
			wantLabels: "group=web",
		},
		{
			name:    "when the agents fail returns the error",
			err:     errBoom,
			wantErr: "agent stats: boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.err)

			got, err := s.provider("").AgentStatsFn(context.Background())

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantTotal, got.Total)
			s.Equal(tc.wantTotal, got.Ready)
			s.Equal(tc.wantLabels, got.Agents[0].Labels)
			s.Equal("web-01", got.Agents[0].Hostname)
		})
	}

	s.Run("when an agent is drained counts it as registered, not ready", func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
			{Hostname: "web-01", State: types.AgentReady},
			{Hostname: "web-02", State: types.AgentCordoned},
			{Hostname: "web-03", State: types.AgentDraining},
			{Hostname: "web-04"},
		}, nil)

		got, err := s.provider("").AgentStatsFn(context.Background())

		s.Require().NoError(err)
		s.Equal(4, got.Total)
		s.Equal(2, got.Ready, "Ready and no state are ready; Cordoned and Draining are not")
	})

	s.Run("when the admission records list, it counts the admitted machines", func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{Hostname: "web-01"}}, nil)
		admissions := mocks.NewMockAdmissionLister(s.ctrl)
		admissions.EXPECT().List(gomock.Any()).Return([]admission.Record{
			{Hostname: "web-01", State: types.AdmissionAdmitted},
			{Hostname: "web-02", State: types.AdmissionAdmitted},
			{Hostname: "web-03", State: types.AdmissionPending},
			{Hostname: "web-04", State: types.AdmissionRevoked},
		}, nil)

		got, err := controller.ExportNewMetricsProvider(s.nc, "test-JOBS", nil, nil, s.jobs, "",
			"ctl-01", admissions).AgentStatsFn(context.Background())

		s.Require().NoError(err)
		s.Equal(1, got.Ready)
		s.Equal(2, got.Admitted)
	})

	s.Run("when the admission records do not list, it is the error", func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
		admissions := mocks.NewMockAdmissionLister(s.ctrl)
		admissions.EXPECT().List(gomock.Any()).Return(nil, errBoom)

		_, err := controller.ExportNewMetricsProvider(s.nc, "test-JOBS", nil, nil, s.jobs, "",
			"ctl-01", admissions).AgentStatsFn(context.Background())

		s.EqualError(err, "agent stats: boom")
	})

	s.Run("when an agent has two labels joins them", func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
			Hostname: "db-01",
			Labels:   map[string]string{"a": "1", "b": "2"},
		}}, nil)

		got, err := s.provider("").AgentStatsFn(context.Background())

		s.Require().NoError(err)
		s.Contains([]string{"a=1, b=2", "b=2, a=1"}, got.Agents[0].Labels)
	})
}

// entry returns a registry entry whose value is v as JSON, or raw when v is
// a string.
func (s *MetricsPublicTestSuite) entry(
	v any,
) jetstream.KeyValueEntry {
	data, ok := v.(string)
	if !ok {
		b, err := json.Marshal(v)
		s.Require().NoError(err)
		data = string(b)
	}
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return([]byte(data)).AnyTimes()

	return e
}

func (s *MetricsPublicTestSuite) TestComponentRegistry() {
	started := time.Now().Add(-time.Hour)
	conditions := []job.Condition{
		{Type: "HighCPU", Status: true, Reason: "cpu 95%"},
		{Type: "MemoryPressure", Status: false},
	}
	process := &job.ProcessMetrics{CPUPercent: 1.5, RSSBytes: 2048}
	subs := map[string]job.SubComponentInfo{"agent.heartbeat": {Status: "ok"}}

	s.Run("when the registry has components returns each one, sorted", func() {
		s.nc.EXPECT().KVKeys(gomock.Any(), "registry").Return([]string{
			"agents.web-01", "agents.bad-json", "controller.ctl_01",
			"nats.bad-json", "nodot", "unknown.x", "agents.gone", "agents.app-01",
			"agents.drain-01", "agents.forged",
		}, nil)
		// registration is the registration of key that the job client
		// reads and checks.
		registration := func(key string, reg job.AgentRegistration) {
			s.jobs.EXPECT().AgentRegistration(gomock.Any(), key).Return(&reg, true, nil)
		}
		// Only drain-01 has its drain flag set, and it has not applied it.
		// The flags of the others cannot be read, so they keep the state
		// that they reported.
		s.jobs.EXPECT().CheckDrainFlag(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, machineID string) (string, error) {
				if machineID == "m-drain" {
					return "1", nil
				}

				return "", errBoom
			}).
			AnyTimes()
		registration("agents.drain-01", job.AgentRegistration{
			Hostname:  "drain-01",
			MachineID: "m-drain",
			State:     types.AgentReady,
		})
		registration("agents.web-01", job.AgentRegistration{
			Hostname:      "web-01",
			AgentVersion:  "v1.2.3-agent",
			StartedAt:     started,
			Conditions:    conditions,
			Process:       process,
			SubComponents: subs,
			Crypto:        &cryptoreport.Report{Mode: types.FIPSOn},
			NATS:          &natsconn.Connection{ServerName: "nats-1"},
		})
		registration("agents.app-01", job.AgentRegistration{
			Hostname: "app-01",
			State:    types.AgentCordoned,
		})
		s.jobs.EXPECT().AgentRegistration(gomock.Any(), "agents.bad-json").
			Return(nil, false, errors.New("decode the registration agents.bad-json: unexpected EOF"))
		// A registration that the job client ignores is counted there, and
		// is not a row.
		s.jobs.EXPECT().AgentRegistration(gomock.Any(), "agents.forged").
			Return(nil, false, fmt.Errorf("%w: bad signature", jobclient.ErrRecordIgnored))
		s.nc.EXPECT().
			KVGet(gomock.Any(), "registry", "controller.ctl_01").
			Return(s.entry(job.ComponentRegistration{
				Type:          "controller",
				Hostname:      "ctl-01",
				Version:       "v1.2.3-ctl",
				StartedAt:     started,
				Conditions:    conditions,
				Process:       process,
				SubComponents: map[string]job.SubComponentInfo{"controller.api": {Status: "ok"}},
				Crypto:        &cryptoreport.Report{Mode: types.FIPSOff},
				NATS:          &natsconn.Connection{ServerName: "nats-2"},
				Extensions:    []types.Extension{{Name: "acme.backup"}},
				BinarySHA256:  "9b74c989",
			}), nil)
		s.nc.EXPECT().KVGet(gomock.Any(), "registry", "nats.bad-json").Return(s.entry("{"), nil)
		s.jobs.EXPECT().AgentRegistration(gomock.Any(), "agents.gone").Return(nil, false, errBoom)

		got, err := s.provider("registry").ComponentRegistryFn(context.Background())

		// Each entry that could not be read or decoded is in the error,
		// and the read keeps the others.
		var skipped *health.SkippedEntriesError
		s.Require().ErrorAs(err, &skipped)
		s.ElementsMatch(
			[]string{"agents.bad-json", "nats.bad-json", "agents.gone"},
			slices.Collect(maps.Keys(skipped.Keys)),
		)
		s.Equal(errBoom, skipped.Keys["agents.gone"])
		s.EqualError(err, "left out 3 registry entries that could not be read")
		s.Require().Len(got, 4)
		s.Equal("agent", got[0].Type)
		s.Equal("app-01", got[0].Hostname)
		s.Equal("Cordoned", got[0].Status, "a drained agent shows its state")
		s.Nil(got[0].SubComponents)
		s.Equal("drain-01", got[1].Hostname)
		s.Equal("Draining", got[1].Status, "a drain the agent has not applied is Draining")
		got = append(got[:1], got[2:]...)
		s.Equal("web-01", got[1].Hostname)
		s.Equal("Ready", got[1].Status, "an agent with no state is Ready")
		s.Equal([]types.ConditionType{"HighCPU"}, got[1].Conditions)
		s.Equal([]string{"cpu 95%"}, got[1].Reasons)
		s.Equal("v1.2.3-agent", got[1].Version, "an agent's entry has its binary's version")
		s.Equal(types.FIPSOn, got[1].Crypto.Mode, "an agent's entry has its crypto")
		s.Equal("nats-1", got[1].NATS.ServerName)
		s.Equal(1.5, got[1].CPUPercent)
		s.Equal(int64(2048), got[1].MemBytes)
		s.Equal(
			map[string]health.SubComponentInfo{"agent.heartbeat": {Status: "ok"}},
			got[1].SubComponents,
		)
		s.Equal("controller", got[2].Type)
		s.Equal("ctl-01", got[2].Hostname)
		s.Equal("Ready", got[2].Status)
		s.Equal([]types.ConditionType{"HighCPU"}, got[2].Conditions)
		s.Equal([]string{"cpu 95%"}, got[2].Reasons)
		s.Equal("v1.2.3-ctl", got[2].Version, "a controller's entry has its binary's version")
		s.Equal([]types.Extension{{Name: "acme.backup"}}, got[2].Extensions)
		s.Equal("9b74c989", got[2].BinarySHA256)
		s.Equal(types.FIPSOff, got[2].Crypto.Mode, "a controller's entry has its crypto")
		s.Equal("nats-2", got[2].NATS.ServerName)
	})

	s.Run("when the list of keys misses the controller's own key reads that key", func() {
		s.nc.EXPECT().KVKeys(gomock.Any(), "registry").Return([]string{}, nil)
		s.nc.EXPECT().
			KVGet(gomock.Any(), "registry", "controller.ctl_01").
			Return(s.entry(job.ComponentRegistration{
				Type:     "controller",
				Hostname: "ctl-01",
				Crypto:   &cryptoreport.Report{Mode: types.FIPSOff},
			}), nil)

		got, err := s.provider("registry").ComponentRegistryFn(context.Background())

		s.Require().NoError(err)
		s.Require().Len(got, 1)
		s.Equal("ctl-01", got[0].Hostname)
		s.Equal(types.FIPSOff, got[0].Crypto.Mode)
	})

	s.Run("when the controller's own key is not there skips it", func() {
		s.nc.EXPECT().KVKeys(gomock.Any(), "registry").Return([]string{}, nil)
		s.nc.EXPECT().
			KVGet(gomock.Any(), "registry", "controller.ctl_01").
			Return(nil, jetstream.ErrKeyNotFound)

		got, err := s.provider("registry").ComponentRegistryFn(context.Background())

		var skipped *health.SkippedEntriesError
		s.Require().ErrorAs(err, &skipped)
		s.ErrorIs(skipped.Keys["controller.ctl_01"], jetstream.ErrKeyNotFound)
		s.Empty(got)
	})

	s.Run("when the registry fails returns the error", func() {
		s.nc.EXPECT().KVKeys(gomock.Any(), "registry").Return(nil, errBoom)

		_, err := s.provider("registry").ComponentRegistryFn(context.Background())

		s.EqualError(err, "list registry keys: boom")
	})

	s.Run("when there is no registry returns the error", func() {
		_, err := s.provider("").ComponentRegistryFn(context.Background())

		s.EqualError(err, "registry KV not configured")
	})
}

func (s *MetricsPublicTestSuite) TestHealthChecker() {
	tests := []struct {
		name    string
		url     string
		kvErr   error
		wantErr string
	}{
		{name: "when NATS and the bucket answer reports healthy", url: "nats://x"},
		{name: "when NATS is not connected reports it", wantErr: "nats not connected"},
		{
			name:    "when the bucket fails reports it",
			url:     "nats://x",
			kvErr:   errBoom,
			wantErr: "kv bucket not accessible: boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.nc.EXPECT().Connection().Return(natsclient.Connection{URL: tc.url})
			s.nc.EXPECT().KVStatus(gomock.Any(), "jobs").Return(nil, tc.kvErr).AnyTimes()
			checker := controller.ExportNewHealthChecker(s.nc, "jobs")

			err := checker.NATSCheck(context.Background())
			if err == nil {
				err = checker.KVCheck(context.Background())
			}

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.NoError(err)
		})
	}
}

func (s *MetricsPublicTestSuite) TestConfiguredBuckets() {
	s.Run("when buckets have names returns them with the namespace", func() {
		cfg := natsConfig()
		cfg.Facts.Bucket = ""

		kvs := controller.ExportConfiguredKVBuckets("ns", cfg)
		objs := controller.ExportConfiguredObjectBuckets("ns", cfg)

		s.Contains(kvs, "ns-job-queue")
		s.NotContains(kvs, "ns-")
		s.Equal([]string{"ns-file-objects"}, objs)
	})

	s.Run("when no bucket has a name returns none", func() {
		s.Empty(controller.ExportConfiguredObjectBuckets("ns", config.NATS{}))
	})
}

func (s *MetricsPublicTestSuite) TestStoreCheck() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the bucket does not answer returns the error",
			validateFunc: func() {
				s.nc.EXPECT().KVStatus(gomock.Any(), "jobs").Return(nil, errBoom)

				err := controller.ExportNewHealthChecker(s.nc, "jobs").
					StoreCheck(context.Background())

				s.ErrorContains(err, "kv bucket not accessible")
			},
		},
		{
			name: "when the status names no limit returns nil",
			validateFunc: func() {
				status := mocks.NewMockKeyValueStatus(s.ctrl)
				status.EXPECT().Bytes().Return(uint64(1 << 30))
				s.nc.EXPECT().KVStatus(gomock.Any(), "jobs").Return(status, nil)

				s.NoError(
					controller.ExportNewHealthChecker(s.nc, "jobs").
						StoreCheck(context.Background()),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MetricsPublicTestSuite) TestStoreWarning() {
	tests := []struct {
		name     string
		used     uint64
		maxBytes int64
		wantErr  string
	}{
		{name: "a bucket with no limit is never near it", used: 1 << 40, maxBytes: -1},
		{name: "a bucket under the warning is ok", used: 79, maxBytes: 100},
		{
			name: "a bucket at the warning says how full it is", used: 80, maxBytes: 100,
			wantErr: "the job store is 80% full: 80 of 100 bytes",
		},
		{
			name: "a full bucket says the oldest finished jobs go", used: 100, maxBytes: 100,
			wantErr: "the oldest finished jobs are removed",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := controller.ExportStoreWarning(tc.used, tc.maxBytes)
			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

// failingProvider gives a failingMeter that does not make the instrument
// named fail.
type failingProvider struct {
	noop.MeterProvider
	fail string
}

func (p failingProvider) Meter(
	string,
	...metric.MeterOption,
) metric.Meter {
	return failingMeter{fail: p.fail}
}

// failingMeter is a meter that does not make the instrument named fail.
type failingMeter struct {
	noop.Meter
	fail string
}

func (m failingMeter) Int64Counter(
	name string,
	opts ...metric.Int64CounterOption,
) (metric.Int64Counter, error) {
	if name == m.fail {
		return nil, errBoom
	}

	return m.Meter.Int64Counter(name, opts...)
}

func (m failingMeter) Int64ObservableGauge(
	name string,
	opts ...metric.Int64ObservableGaugeOption,
) (metric.Int64ObservableGauge, error) {
	if name == m.fail {
		return nil, errBoom
	}

	return m.Meter.Int64ObservableGauge(name, opts...)
}

func (s *MetricsPublicTestSuite) TestJobStoreMetrics() {
	tests := []struct {
		name  string
		setup func()
		// fail is the instrument that the meter does not make.
		fail    string
		want    map[string]int64
		wantErr string
	}{
		{
			name:    "when the size gauge is not made returns the error",
			setup:   func() {},
			fail:    instruments.JobStoreBytes.Name,
			wantErr: "the instrument " + instruments.JobStoreBytes.Name + ": boom",
		},
		{
			name:    "when the limit gauge is not made returns the error",
			setup:   func() {},
			fail:    instruments.JobStoreMaxBytes.Name,
			wantErr: "the instrument " + instruments.JobStoreMaxBytes.Name + ": boom",
		},
		{
			name: "when the bucket answers reports its size and its limit",
			setup: func() {
				status := mocks.NewMockKeyValueStatus(s.ctrl)
				status.EXPECT().Bytes().Return(uint64(2048))
				s.nc.EXPECT().KVStatus(gomock.Any(), "jobs").Return(status, nil).Times(2)
			},
			want: map[string]int64{"job_store_bytes": 2048, "job_store_max_bytes": 0},
		},
		{
			name: "when the bucket does not answer reports nothing",
			setup: func() {
				s.nc.EXPECT().KVStatus(gomock.Any(), "jobs").Return(nil, errBoom).Times(2)
			},
			want: map[string]int64{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			if tc.fail != "" {
				s.EqualError(controller.ExportRegisterJobStoreMetrics(
					failingMeter{fail: tc.fail}, s.nc, "jobs"), tc.wantErr)

				return
			}
			s.Require().
				NoError(controller.ExportRegisterJobStoreMetrics(mp.Meter("osapi"), s.nc, "jobs"))

			var rm metricdata.ResourceMetrics
			s.Require().NoError(reader.Collect(context.Background(), &rm))

			got := map[string]int64{}
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					if g, ok := m.Data.(metricdata.Gauge[int64]); ok {
						for _, dp := range g.DataPoints {
							got[m.Name] = dp.Value
						}
					}
				}
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *MetricsPublicTestSuite) TestRolloutMetrics() {
	plan := clusterspec.Rollout{Batches: []clusterspec.Batch{{
		Hosts: []string{"0cc175b9c0f1b6a831c399e269772661", "92eb5ffee6ae2fec3ad71c777531578f"},
	}}}
	gated := clusterspec.Rollout{Batches: []clusterspec.Batch{
		{Hosts: []string{"0cc175b9c0f1b6a831c399e269772661"}},
		{
			Hosts: []string{"92eb5ffee6ae2fec3ad71c777531578f"},
			Gates: []clusterspec.Gate{{Kind: clusterspec.GateApproval}},
		},
	}}
	tests := []struct {
		name  string
		setup func(r *healthmocks.MockRollout)
		want  map[string]int64
		// rollout is the revision, the batch and the least wait of the gate,
		// in seconds, or nil for no rollout.
		rollout []int64
		// fail is a meter that does not make the gauge.
		fail bool
	}{
		{
			name:  "when the gauge is not made returns the error",
			setup: func(*healthmocks.MockRollout) {},
			fail:  true,
		},
		{
			name: "when the spec has a plan, it reports the hosts in each state, its revision and its batch",
			setup: func(r *healthmocks.MockRollout) {
				p := clusterspec.NewProgress(7, plan)
				p.Batches[0].Started = time.Now()
				p.Hosts = map[string]clusterspec.HostEnd{
					"0cc175b9c0f1b6a831c399e269772661": {State: clusterspec.HostHeld},
				}
				r.EXPECT().
					Get(gomock.Any()).
					Return(clusterspec.Spec{Rollout: &plan}, uint64(7), nil)
				r.EXPECT().Progress(gomock.Any()).Return(p, uint64(1), nil)
			},
			want: map[string]int64{
				"waiting": 0,
				"running": 1,
				"done":    0,
				"failed":  0,
				"held":    1,
			},
			rollout: []int64{7, 1, 0},
		},
		{
			name: "when a gate is pending, it reports how long it has waited",
			setup: func(r *healthmocks.MockRollout) {
				p := clusterspec.NewProgress(8, gated)
				p.Batches[0].Started = time.Now().Add(-time.Hour)
				p.Hosts = map[string]clusterspec.HostEnd{
					"0cc175b9c0f1b6a831c399e269772661": {State: clusterspec.HostDone},
				}
				p.Batches[1].Gates[0].State = clusterspec.GatePending
				p.Batches[1].Gates[0].At = time.Now().Add(-90 * time.Second)
				r.EXPECT().
					Get(gomock.Any()).
					Return(clusterspec.Spec{Rollout: &gated}, uint64(8), nil)
				r.EXPECT().Progress(gomock.Any()).Return(p, uint64(1), nil)
			},
			want: map[string]int64{
				"waiting": 1,
				"running": 0,
				"done":    1,
				"failed":  0,
				"held":    0,
			},
			rollout: []int64{8, 2, 90},
		},
		{
			name: "when the spec has no plan, it reports nothing",
			setup: func(r *healthmocks.MockRollout) {
				r.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(7), nil)
				r.EXPECT().Progress(gomock.Any()).Return(clusterspec.Progress{}, uint64(0), nil)
			},
			want: map[string]int64{},
		},
		{
			name: "when the spec does not read, it reports nothing",
			setup: func(r *healthmocks.MockRollout) {
				r.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), errBoom)
			},
			want: map[string]int64{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := healthmocks.NewMockRollout(s.ctrl)
			tc.setup(r)
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			if tc.fail {
				s.EqualError(controller.ExportRegisterRolloutMetrics(
					failingMeter{fail: instruments.ClusterRolloutHosts.Name}, r),
					"the instruments of the rollout: boom")

				return
			}
			s.Require().NoError(controller.ExportRegisterRolloutMetrics(mp.Meter("osapi"), r))

			var rm metricdata.ResourceMetrics
			s.Require().NoError(reader.Collect(context.Background(), &rm))

			got := map[string]int64{}
			var rollout []int64
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					switch g := m.Data.(type) {
					case metricdata.Gauge[int64]:
						for _, dp := range g.DataPoints {
							if m.Name != "cluster_rollout_hosts" {
								rollout = append(rollout, dp.Value)

								continue
							}
							state, _ := dp.Attributes.Value("state")
							got[state.AsString()] = dp.Value
						}
					case metricdata.Gauge[float64]:
						for _, dp := range g.DataPoints {
							rollout = append(rollout, int64(dp.Value))
						}
					}
				}
			}
			s.Equal(tc.want, got)
			s.Equal(tc.rollout, rollout)
		})
	}
}
