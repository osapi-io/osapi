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
	"testing"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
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
	}{
		{
			name:    "when the delete succeeds, it logs it",
			wantLog: "component deregistered",
		},
		{
			name:    "when the delete fails, it logs the error",
			err:     errors.New("delete failed"),
			wantLog: "failed to deregister component",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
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
				KV: s.mockKV, RegistryBucket: "registry", Hostname: "web-server-01",
				Component: "api", Process: s.mockProcess, SubComponents: none,
			})

			hb.Deregister(context.Background())

			s.Contains(logs.String(), tt.wantLog)
		})
	}
}

func TestHeartbeatPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatPublicTestSuite))
}
