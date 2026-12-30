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

package heartbeat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/heartbeat"
	heartbeatmocks "github.com/osapi-io/osapi/internal/heartbeat/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/telemetry/process"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type HeartbeatPublicTestSuite struct {
	suite.Suite

	mockCtrl    *gomock.Controller
	mockKV      *heartbeatmocks.MockRegistryStore
	mockProcess *processMocks.MockProvider
	heartbeat   *heartbeat.Heartbeat
}

func (s *HeartbeatPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockKV = heartbeatmocks.NewMockRegistryStore(s.mockCtrl)
	s.mockKV.EXPECT().
		Connection().
		Return(natsclient.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"}).
		AnyTimes()
	s.mockProcess = processMocks.NewMockProvider(s.mockCtrl)

	s.heartbeat = heartbeat.New(slog.Default(), heartbeat.Options{
		KV:             s.mockKV,
		RegistryBucket: "registry",
		Hostname:       "web-server-01",
		Version:        "0.1.0",
		Component:      "api",
		Process:        s.mockProcess,
		Thresholds:     process.ConditionThresholds{},
		SubComponents:  none,
	})
}

func (s *HeartbeatPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
	heartbeat.ResetHeartbeatMarshalFn()
}

// none is a component with no sub-component.
func none() map[string]job.SubComponentInfo { return nil }

func (s *HeartbeatPublicTestSuite) TestWrite() {
	report := &cryptoreport.Report{Go: "go1.27.3", Mode: types.FIPSOff}
	loops := []job.Loop{{Name: "nats-follow", LastErr: "no bucket", Retries: 2}}

	// written is the registration that the row's write put, if any.
	var written []byte
	capture := func(_ context.Context, _ string, _ string, data []byte) (uint64, error) {
		written = data

		return 1, nil
	}
	// event and eventKey are the last event of the timeline that a write put.
	var event job.ComponentEvent
	var eventKey string
	captureEvent := func(_ context.Context, _ string, key string, data []byte) (uint64, error) {
		eventKey = key
		s.Require().NoError(json.Unmarshal(data, &event))

		return 1, nil
	}
	// parts are the sub-components of timelined, which a row changes between
	// two writes.
	var parts map[string]job.SubComponentInfo
	timelined := heartbeat.New(slog.Default(), heartbeat.Options{
		KV: s.mockKV, RegistryBucket: "registry", StateBucket: "state",
		Hostname: "web-server-01", Component: "controller", Process: s.mockProcess,
		SubComponents: func() map[string]job.SubComponentInfo { return parts },
	})

	tests := []struct {
		name string
		// heartbeat, when set, is the heartbeat of the row in place of
		// the suite's.
		heartbeat *heartbeat.Heartbeat
		setupMock func()
		// wantErr is the error of the write, which the status of the loop has.
		wantErr      string
		validateFunc func(reg *job.ComponentRegistration)
	}{
		{
			name: "when the component sets a condition of its own, it follows the conditions of the process",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "controller", Process: s.mockProcess, SubComponents: none,
				Conditions: func(context.Context) []job.Condition {
					return []job.Condition{
						{
							Type:   types.ConditionAuditSinkBehind,
							Status: true,
							Reason: "siem has 1500 entries to send",
						},
					}
				},
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "controller.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Require().Len(reg.Conditions, 1)
				s.Equal(types.ConditionAuditSinkBehind, reg.Conditions[0].Type)
				s.True(reg.Conditions[0].Status)
				s.Equal("siem has 1500 entries to send", reg.Conditions[0].Reason)
			},
		},
		{
			name: "when the heartbeat has a crypto report, the registration has it",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "nats", Process: s.mockProcess, SubComponents: none, Crypto: report,
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Equal(report, reg.Crypto)
				s.Equal(
					&natsconn.Connection{ServerName: "nats-1", Addr: "192.0.2.10:4222"},
					reg.NATS,
				)
			},
		},
		{
			name: "when the component has limits, the registration has them and the condition LimitsDiffer names each that differs",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "nats", Process: s.mockProcess, SubComponents: none,
				Limits: func() ([]job.Limit, error) {
					return []job.Limit{{
						Unit: "osapi-nats.service", Directive: "MemoryHigh", Set: "512M", Read: "",
						Differs: "this systemd has no MemoryHigh",
					}}, nil
				},
				Unapplied: []string{"nats.resources.systemd"},
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Equal([]job.Limit{{
					Unit: "osapi-nats.service", Directive: "MemoryHigh", Set: "512M",
					Differs: "this systemd has no MemoryHigh",
				}}, reg.Limits)
				s.Require().Len(reg.Conditions, 2)
				s.Equal(types.ConditionLimitsNear, reg.Conditions[1].Type)
				s.False(reg.Conditions[1].Status)
				s.Equal(types.ConditionLimitsDiffer, reg.Conditions[0].Type)
				s.True(reg.Conditions[0].Status)
				s.Equal("osapi-nats.service MemoryHigh: this systemd has no MemoryHigh; "+
					"the host has no systemd, so nats.resources.systemd sets no limit",
					reg.Conditions[0].Reason)
			},
		},
		{
			name: "when the limits do not read, the condition LimitsDiffer has the error",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "nats", Process: s.mockProcess, SubComponents: none,
				Limits: func() ([]job.Limit, error) {
					return nil, errors.New("read the limits: permission denied")
				},
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Empty(reg.Limits)
				s.Require().Len(reg.Conditions, 2)
				s.True(reg.Conditions[0].Status)
				s.Equal("read the limits: permission denied", reg.Conditions[0].Reason)
			},
		},
		{
			name: "when the RSS of the process nears MemoryHigh of its unit, the condition LimitsNear names it",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "nats", Process: s.mockProcess, SubComponents: none,
				Limits: func() ([]job.Limit, error) {
					return []job.Limit{
						{
							Unit:      "osapi-nats.service",
							Directive: "MemoryHigh",
							Set:       "1000",
							Read:      "1000",
						},
					}, nil
				},
				NearPercent: 90,
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(&process.Metrics{RSSBytes: 950}, nil)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				byType := map[types.ConditionType]job.Condition{}
				for _, c := range reg.Conditions {
					byType[c.Type] = c
				}
				s.True(byType[types.ConditionLimitsNear].Status)
				s.Equal("osapi-nats.service: RSS 950 bytes is 95% of MemoryHigh 1000 bytes, "+
					"at or over 90%", byType[types.ConditionLimitsNear].Reason)
				s.False(byType[types.ConditionLimitsDiffer].Status)
			},
		},
		{
			name: "when the component has extensions, the registration has them, gohai and the SHA-256",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "controller", Process: s.mockProcess, SubComponents: none,
				Extensions: []types.Extension{{
					Name: "acme.backup", Kind: types.ExtensionEndpoint,
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
				}},
				GohaiVersion: "v1.33.0",
				BinarySHA256: "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "controller.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Equal([]types.Extension{{
					Name: "acme.backup", Kind: types.ExtensionEndpoint,
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
				}}, reg.Extensions)
				s.Equal("v1.33.0", reg.GohaiVersion)
				s.Equal(
					"9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
					reg.BinarySHA256,
				)
			},
		},
		{
			name: "when the process has loops and a machine ID, the registration has them",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				MachineID: "m-1", Component: "nats", Process: s.mockProcess, SubComponents: none,
				Loops: func() []job.Loop { return loops },
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Equal("m-1", reg.MachineID)
				s.Equal(loops, reg.Loops)
			},
		},
		{
			name: "writes registration to KV with correct key and fields",
			setupMock: func() {
				s.mockProcess.EXPECT().
					GetMetrics().
					Return(nil, errors.New("no metrics"))

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Equal("api", reg.Type)
				s.Equal("web-server-01", reg.Hostname)
				s.Equal("0.1.0", reg.Version)
			},
		},
		{
			name: "includes process metrics when provider succeeds",
			setupMock: func() {
				s.mockProcess.EXPECT().
					GetMetrics().
					Return(&process.Metrics{
						CPUPercent: 2.5,
						RSSBytes:   1024 * 1024 * 100,
						Goroutines: 20,
					}, nil)

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Require().NotNil(reg.Process)
				s.InDelta(2.5, reg.Process.CPUPercent, 0.001)
				s.Equal(int64(1024*1024*100), reg.Process.RSSBytes)
				s.Equal(20, reg.Process.Goroutines)
			},
		},
		{
			name: "evaluates process conditions when thresholds are set",
			setupMock: func() {
				heartbeat.SetHeartbeatThresholds(s.heartbeat, process.ConditionThresholds{
					MemoryPressureBytes: 1, // a 1 byte threshold: RSS exceeds it
					HighCPUPercent:      0, // disabled
				})
				s.T().Cleanup(func() {
					heartbeat.SetHeartbeatThresholds(s.heartbeat, process.ConditionThresholds{})
				})

				s.mockProcess.EXPECT().
					GetMetrics().
					Return(&process.Metrics{
						CPUPercent: 0,
						RSSBytes:   1024 * 1024 * 100,
						Goroutines: 10,
					}, nil)

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Require().Len(reg.Conditions, 1)
				s.Equal(types.ConditionProcessMemoryPressure, reg.Conditions[0].Type)
				s.True(reg.Conditions[0].Status)
			},
		},
		{
			name: "emits no conditions when thresholds are zero",
			setupMock: func() {
				s.mockProcess.EXPECT().
					GetMetrics().
					Return(&process.Metrics{
						CPUPercent: 99.9,
						RSSBytes:   1024 * 1024 * 1024,
						Goroutines: 100,
					}, nil)

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Empty(reg.Conditions)
			},
		},
		{
			name: "omits process metrics when provider fails",
			setupMock: func() {
				s.mockProcess.EXPECT().
					GetMetrics().
					Return(nil, errors.New("process unavailable"))

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Nil(reg.Process)
			},
		},
		{
			name: "includes sub-components when configured",
			setupMock: func() {
				heartbeat.SetHeartbeatSubComponents(s.heartbeat, map[string]job.SubComponentInfo{
					"api.server":    {Status: "ok", Address: "http://0.0.0.0:8080"},
					"api.heartbeat": {Status: "ok"},
				})
				s.T().Cleanup(func() {
					heartbeat.SetHeartbeatSubComponents(s.heartbeat, nil)
				})

				s.mockProcess.EXPECT().
					GetMetrics().
					Return(nil, errors.New("no metrics"))

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					DoAndReturn(capture)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.Require().Len(reg.SubComponents, 2)
				s.Equal("ok", reg.SubComponents["api.server"].Status)
				s.Equal("http://0.0.0.0:8080", reg.SubComponents["api.server"].Address)
				s.Equal("ok", reg.SubComponents["api.heartbeat"].Status)
				s.Empty(reg.SubComponents["api.heartbeat"].Address)
			},
		},
		{
			name: "when the heartbeat has a state bucket, its first registration is the event started",
			heartbeat: heartbeat.New(slog.Default(), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", StateBucket: "state",
				Hostname: "web-server-01", Version: "0.1.0", Component: "nats",
				Process: s.mockProcess, SubComponents: none,
			}),
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics"))
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "nats.web_server_01", gomock.Any()).
					DoAndReturn(capture)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "state", gomock.Any(), gomock.Any()).
					DoAndReturn(captureEvent)
			},
			validateFunc: func(reg *job.ComponentRegistration) {
				s.Require().NotNil(reg)
				s.True(strings.HasPrefix(eventKey, "component.nats.web_server_01.started."))
				s.Equal("nats", event.Component)
				s.Equal("web-server-01", event.Hostname)
				s.Equal("Started version 0.1.0", event.Message)
			},
		},
		{
			name:      "when a part changes its status, it is the event health_changed with the old and the new status and the error",
			heartbeat: timelined,
			setupMock: func() {
				s.mockProcess.EXPECT().GetMetrics().Return(nil, errors.New("no metrics")).Times(2)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "controller.web_server_01", gomock.Any()).
					DoAndReturn(capture).Times(2)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "state", gomock.Any(), gomock.Any()).
					DoAndReturn(captureEvent).Times(2)
				parts = map[string]job.SubComponentInfo{
					"controller.api": {Status: "ok"}, "controller.pki": {Status: "ok"},
				}
				s.Require().NoError(timelined.Write(context.Background()))
				// The api keeps its status, so it is no event.
				parts = map[string]job.SubComponentInfo{
					"controller.api": {Status: "ok"},
					"controller.pki": {Status: "error", Error: "authcallout: no account"},
				}
			},
			validateFunc: func(*job.ComponentRegistration) {
				s.True(
					strings.HasPrefix(
						eventKey,
						"component.controller.web_server_01.health_changed.",
					),
				)
				s.Equal("controller.pki: ok → error: authcallout: no account", event.Message)
			},
		},
		{
			name: "when the put fails, it is the error",
			setupMock: func() {
				s.mockProcess.EXPECT().
					GetMetrics().
					Return(nil, errors.New("no metrics"))

				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "registry", "api.web_server_01", gomock.Any()).
					Return(uint64(0), errors.New("put failed"))
			},
			wantErr: "write the registration api.web_server_01: put failed",
			validateFunc: func(reg *job.ComponentRegistration) {
				// No registration is written.
				s.Nil(reg)
			},
		},
		{
			name: "when the marshal fails, it is the error",
			setupMock: func() {
				heartbeat.SetHeartbeatMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal failed")
				})

				s.mockProcess.EXPECT().
					GetMetrics().
					Return(nil, errors.New("no metrics"))
				// Put should not be called when marshal fails.
			},
			wantErr: "marshal the registration of api: marshal failed",
			validateFunc: func(reg *job.ComponentRegistration) {
				// No registration is written.
				s.Nil(reg)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			hb := s.heartbeat
			if tt.heartbeat != nil {
				hb = tt.heartbeat
			}
			written = nil
			err := hb.Write(context.Background())

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			var reg *job.ComponentRegistration
			if written != nil {
				reg = &job.ComponentRegistration{}
				s.Require().NoError(json.Unmarshal(written, reg))
			}
			tt.validateFunc(reg)
		})
	}
}

func (s *HeartbeatPublicTestSuite) TestDeregister() {
	tests := []struct {
		name    string
		err     error
		wantLog string
		// state is the state bucket of the heartbeat, which gets the event
		// stopped, or "" for none.
		state string
	}{
		{
			name:    "when the delete succeeds, it logs it",
			wantLog: "component deregistered",
		},
		{
			name:    "when the heartbeat has a state bucket, the stop is the event stopped",
			wantLog: "component deregistered",
			state:   "state",
		},
		{
			name:    "when the delete fails, it logs the error",
			err:     errors.New("delete failed"),
			wantLog: "failed to deregister component",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.state != "" {
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), tt.state, gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _, key string, _ []byte) (uint64, error) {
						s.True(strings.HasPrefix(key, "component.api.web_server_01.stopped."))

						return 1, nil
					})
			}
			s.mockKV.EXPECT().
				KVDelete(gomock.Any(), "registry", "api.web_server_01").
				DoAndReturn(func(ctx context.Context, _, _ string) error {
					// A NATS that is gone does not hold the shutdown.
					_, ok := ctx.Deadline()
					s.True(ok)

					return tt.err
				})
			var logs bytes.Buffer
			hb := heartbeat.New(slog.New(slog.NewTextHandler(&logs, nil)), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", StateBucket: tt.state,
				Hostname: "web-server-01", Component: "api", Process: s.mockProcess,
				SubComponents: none,
			})

			hb.Deregister(context.Background())

			s.Contains(logs.String(), tt.wantLog)
		})
	}
}

func (s *HeartbeatPublicTestSuite) TestEvent() {
	tests := []struct {
		name string
		// state is the state bucket of the heartbeat, or "" for none.
		state   string
		err     error
		wantPut bool
		wantLog string
		// inTrace is true when the caller has a span, such as a reconcile.
		inTrace bool
		// wantCode is the status of the span component.event.
		wantCode codes.Code
	}{
		{
			name:    "when the heartbeat has a state bucket, the event is under its key, with its fields",
			state:   "state",
			wantPut: true,
		},
		{
			name:    "when the caller has a span, the event span is its child",
			state:   "state",
			wantPut: true,
			inTrace: true,
		},
		{
			name: "when the heartbeat has no state bucket, it writes nothing",
		},
		{
			name:     "when the put fails, it logs the error, and the component runs on",
			state:    "state",
			err:      errors.New("no bucket"),
			wantPut:  true,
			wantLog:  "failed to write an event of the timeline",
			wantCode: codes.Error,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			var key string
			var got job.ComponentEvent
			var putSpan trace.SpanContext
			if tt.wantPut {
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), tt.state, gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _, k string, data []byte) (uint64, error) {
						key = k
						putSpan = trace.SpanContextFromContext(ctx)
						s.Require().NoError(json.Unmarshal(data, &got))

						return 1, tt.err
					})
			}
			var logs bytes.Buffer
			hb := heartbeat.New(slog.New(slog.NewTextHandler(&logs, nil)), heartbeat.Options{
				KV: s.mockKV, RegistryBucket: "registry", StateBucket: tt.state,
				Hostname: "web-server-01", Component: "controller", Process: s.mockProcess,
				SubComponents: none,
			})

			// A lease, a timer or a stop has no span of the caller.
			ctx := context.Background()
			var caller trace.Span
			if tt.inTrace {
				ctx, caller = otel.Tracer("test").Start(ctx, "reconcile")
				defer caller.End()
			}

			hb.Event(ctx, "lease_taken", "hostname")

			if !tt.wantPut {
				s.Empty(recorder.Ended())

				return
			}
			s.Require().Len(recorder.Ended(), 1)
			span := recorder.Ended()[0]
			s.Equal("component.event", span.Name())
			if tt.inTrace {
				s.Equal(caller.SpanContext().SpanID(), span.Parent().SpanID())
			} else {
				s.False(span.Parent().IsValid())
			}
			s.Equal(span.SpanContext().SpanID(), putSpan.SpanID())
			s.Contains(span.Attributes(), attribute.String("osapi.component.type", "controller"))
			s.Contains(span.Attributes(), attribute.String("osapi.component.event", "lease_taken"))
			s.Equal(tt.wantCode, span.Status().Code)
			s.True(strings.HasPrefix(key, "component.controller.web_server_01.lease_taken."))
			s.Equal("controller", got.Component)
			s.Equal("web-server-01", got.Hostname)
			s.Equal("lease_taken", got.Event)
			s.Equal("hostname", got.Message)
			s.False(got.Timestamp.IsZero())
			if tt.wantLog != "" {
				s.Contains(logs.String(), tt.wantLog)
			}
		})
	}
}

func TestHeartbeatPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatPublicTestSuite))
}
