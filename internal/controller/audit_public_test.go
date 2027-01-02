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
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AuditPublicTestSuite struct {
	suite.Suite
}

func (s *AuditPublicTestSuite) TestAuditConditions() {
	tests := []struct {
		name string
		// server makes the API server, or nil for none yet.
		server       func(ctrl *gomock.Controller) *api.Server
		validateFunc func(got []job.Condition)
	}{
		{
			name: "with no server yet and no sinks there is no condition",
			validateFunc: func(got []job.Condition) {
				s.Empty(got)
			},
		},
		{
			name: "a server that keeps the audit log gives AuditBehind",
			server: func(ctrl *gomock.Controller) *api.Server {
				var cfg config.Config
				cfg.Controller.Audit.StoreTimeout = "5s"

				return api.New(
					context.Background(),
					cfg,
					slog.Default(),
					api.WithAuditStore(auditmocks.NewMockStore(ctrl)),
				)
			},
			validateFunc: func(got []job.Condition) {
				s.Require().Len(got, 1)
				s.Equal(types.ConditionAuditBehind, got[0].Type)
				s.False(got[0].Status)
			},
		},
		{
			name: "a server with no audit store gives none",
			server: func(*gomock.Controller) *api.Server {
				return api.New(context.Background(), config.Config{}, slog.Default())
			},
			validateFunc: func(got []job.Condition) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var srv *api.Server
			if tc.server != nil {
				srv = tc.server(gomock.NewController(s.T()))
			}

			tc.validateFunc(controller.ExportAuditConditions(srv, nil)(context.Background()))
		})
	}
}

func TestAuditPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AuditPublicTestSuite))
}

func (s *AuditPublicTestSuite) TestNewAuditStore() {
	tests := []struct {
		name      string
		stream    string
		maxAge    string
		setup     func(*mocks.MockAuditStreams, *gomock.Controller)
		wantStore bool
		wantErr   string
	}{
		{
			name:    "when the config names no stream returns the error",
			wantErr: audit.ErrNoStream.Error(),
		},
		{
			name:   "when the stream opens returns a store",
			stream: "AUDIT",
			setup: func(nc *mocks.MockAuditStreams, _ *gomock.Controller) {
				nc.EXPECT().StreamCreateOrUpdate(gomock.Any(), gomock.Any()).Return(nil)
			},
			wantStore: true,
		},
		{
			name:   "when the stream is not made returns the error",
			stream: "AUDIT",
			setup: func(nc *mocks.MockAuditStreams, _ *gomock.Controller) {
				nc.EXPECT().StreamCreateOrUpdate(gomock.Any(), gomock.Any()).Return(errBoom)
			},
			wantErr: "create audit stream: boom",
		},
		{
			name:    "when the max age does not parse returns the error",
			stream:  "AUDIT",
			maxAge:  "soon",
			wantErr: `nats.audit.max_age: time: invalid duration "soon"`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			nc := mocks.NewMockAuditStreams(ctrl)
			if tc.setup != nil {
				tc.setup(nc, ctrl)
			}

			store, err := controller.ExportNewAuditStore(
				context.Background(),
				slog.Default(),
				nc,
				"ns",
				config.NATSAudit{Stream: tc.stream, Subject: "audit", MaxAge: tc.maxAge},
			)

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantStore, store != nil)
		})
	}
}

func (s *AuditPublicTestSuite) TestNewSinks() {
	audits := config.ControllerAudit{
		Batch: 100, Wait: "1s", Timeout: "10s", RetryMin: "1s", RetryMax: "5m", Behind: 1000,
	}
	tests := []struct {
		name       string
		store      *audit.StreamStore
		audit      config.ControllerAudit
		wantRunner bool
		wantErr    string
	}{
		{
			name: "when the controller keeps no audit log there is no runner",
		},
		{
			name:       "when the controller keeps an audit log the runner pushes it",
			store:      audit.NewStreamStore(slog.Default(), nil, "AUDIT", "audit"),
			audit:      audits,
			wantRunner: true,
		},
		{
			name:  "when a wait is not a duration returns the error",
			store: audit.NewStreamStore(slog.Default(), nil, "AUDIT", "audit"),
			audit: func() config.ControllerAudit {
				a := audits
				a.Timeout = "soon"
				return a
			}(),
			wantErr: "controller.audit.timeout",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var cfg config.Config
			cfg.Controller.Audit = tc.audit
			r, err := controller.ExportNewSinks(cfg, tc.store)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantRunner, r != nil)
			s.Equal(!tc.wantRunner, controller.ExportSinkStatus(r))
		})
	}
}
