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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionmocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	healthEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	pkiEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/pki"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/telemetry/traces"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type HandlersPublicTestSuite struct {
	suite.Suite
}

func TestHandlersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HandlersPublicTestSuite))
}

func (s *HandlersPublicTestSuite) TestExtensionDeps() {
	tests := []struct {
		name         string
		separate     bool
		validateFunc func(error)
	}{
		{
			name:     "when separate_approver is on, an approval by the requester is refused",
			separate: true,
			validateFunc: func(err error) {
				s.ErrorContains(err, "alice")
				s.ErrorContains(err, "separate_approver")
			},
		},
		{
			name: "when it is off, the requester approves",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer validation.RegisterLookup(validation.RuleSeparateApprover, nil)
			jobs := jobmocks.NewMockJobClient(gomock.NewController(s.T()))
			jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
				{ID: "cb9d237c8a48b7f7", RequestedBy: "alice"},
			}, nil).AnyTimes()

			controller.ExportExtensionDeps(jobs, tc.separate)

			tc.validateFunc(validation.Check(authtoken.WithSubject(context.Background(), "alice"),
				extension.ApproveInput{ID: "cb9d237c8a48b7f7"}))
		})
	}
}

func (s *HandlersPublicTestSuite) TestSecretsDeps() {
	set, err := vault.Open(context.Background(), vault.Env{}, nil)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when there is no set of vaults, there are no vaults",
			validateFunc: func() {
				s.Nil(controller.ExportSecretsDeps(nil).Vaults, "no vault set is no vaults")
			},
		},
		{
			name: "when there is a set of vaults, it is the set",
			validateFunc: func() {
				s.Equal(set, controller.ExportSecretsDeps(set).Vaults)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HandlersPublicTestSuite) TestSecretDeps() {
	set, err := vault.Open(context.Background(), vault.Env{}, nil)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when there is no set of vaults, it is a nil interface",
			validateFunc: func() {
				s.Nil(controller.ExportSecretDeps(nil).Vaults, "no set is a nil interface")
			},
		},
		{
			name: "when there is a set of vaults, it is the set",
			validateFunc: func() {
				s.Equal(set, controller.ExportSecretDeps(set).Vaults)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HandlersPublicTestSuite) TestPKIDeps() {
	report := &cryptoreport.Report{Mode: types.FIPSOff}
	tests := []struct {
		name         string
		hostErr      error
		regs         []job.ComponentRegistration
		listErr      error
		validateFunc func(pkiEndpoint.Deps, []pkiEndpoint.Process, error)
	}{
		{
			name: "the controllers and the NATS servers of the registry, and this host's certificates",
			regs: []job.ComponentRegistration{
				{Type: "controller", Hostname: "hub", Crypto: report},
				{Type: "nats", Hostname: "hub"},
				{Type: "agent", Hostname: "web-01"},
				{Type: "other", Hostname: "web-02"},
			},
			validateFunc: func(d pkiEndpoint.Deps, got []pkiEndpoint.Process, err error) {
				s.Require().NoError(err)
				s.Equal([]pkiEndpoint.Process{
					{Component: pkiEndpoint.ComponentController, Hostname: "hub", Crypto: report},
					{Component: pkiEndpoint.ComponentNATS, Hostname: "hub"},
				}, got)
				s.Equal("hub", d.Hostname)
				certs := d.Local()
				names := make([]string, 0, len(certs))
				for _, c := range certs {
					names = append(names, c.Name)
					s.Equal("not made", c.State)
				}
				s.Equal([]string{"api", "controller-metrics", "nats", "nats-metrics"}, names)
			},
		},
		{
			name:    "a registry that cannot be read is the error",
			listErr: errors.New("kv down"),
			validateFunc: func(_ pkiEndpoint.Deps, _ []pkiEndpoint.Process, err error) {
				s.ErrorContains(err, "kv down")
			},
		},
		{
			name:    "a host with no name is unknown, as its heartbeat names it",
			hostErr: errors.New("no name"),
			validateFunc: func(d pkiEndpoint.Deps, _ []pkiEndpoint.Process, err error) {
				s.Require().NoError(err)
				s.Equal("unknown", d.Hostname)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetHostnameFn(func() (string, error) { return "hub", tc.hostErr })
			defer controller.SetHostnameFn(os.Hostname)
			var cfg config.Config
			cfg.Controller.PKI.KeyDir = s.T().TempDir()
			cfg.NATS.Server.KeyDir = s.T().TempDir()
			jobs := jobmocks.NewMockJobClient(gomock.NewController(s.T()))
			jobs.EXPECT().ListComponents(gomock.Any()).Return(tc.regs, tc.listErr)

			d := controller.ExportPKIDeps(cfg, jobs)
			got, err := d.Processes(context.Background())

			tc.validateFunc(d, got, err)
		})
	}
}

func (s *HandlersPublicTestSuite) TestExpiring() {
	// cert is a certificate that osapi read, which expires after d.
	cert := func(name string, d time.Duration, days *int) pki.Cert {
		return pki.Cert{
			Name: name, State: pki.CertOK, Expires: time.Now().Add(d), DaysLeft: days,
		}
	}
	day := 24 * time.Hour
	tests := []struct {
		name    string
		targets []string
		agents  []job.AgentInfo
		listErr error
		want    []healthEndpoint.Cert
		wantErr string
	}{
		{
			name: "the certificates that expire soon or that expired, and no other",
			agents: []job.AgentInfo{{
				Hostname: "web-01",
				Certificates: []pki.Cert{
					cert("api", 5*day+time.Hour, new(5)),
					cert("agent", -time.Hour, new(0)),
					cert("metrics", 90*day, new(90)),
					cert("old", 2*day+time.Hour, nil),
					{Name: "none", State: "not made"},
				},
			}},
			want: []healthEndpoint.Cert{
				{Hostname: "web-01", Name: "api", DaysLeft: 5},
				{Hostname: "web-01", Name: "agent", Expired: true},
				{Hostname: "web-01", Name: "old"},
			},
		},
		{
			name:    "a scoped token gets only those of its hosts",
			targets: []string{"web-01"},
			agents: []job.AgentInfo{
				{
					Hostname:     "web-01",
					Certificates: []pki.Cert{cert("api", 5*day+time.Hour, new(5))},
				},
				{
					Hostname:     "web-02",
					Certificates: []pki.Cert{cert("api", 5*day+time.Hour, new(5))},
				},
			},
			want: []healthEndpoint.Cert{{Hostname: "web-01", Name: "api", DaysLeft: 5}},
		},
		{
			name:    "a registry that cannot be read is the error",
			listErr: errors.New("kv down"),
			wantErr: "kv down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var cfg config.Config
			cfg.Controller.PKI.KeyDir = s.T().TempDir()
			cfg.NATS.Server.KeyDir = s.T().TempDir()
			jobs := jobmocks.NewMockJobClient(gomock.NewController(s.T()))
			jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.listErr)

			ctx := context.Background()
			if tc.targets != nil {
				ctx = authtoken.WithTargets(ctx, tc.targets)
			}

			got, err := controller.ExportExpiring(cfg, jobs)(ctx)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *HandlersPublicTestSuite) TestHostnames() {
	tests := []struct {
		name string
		// admitted are the records of the admission watcher, and keysErr the
		// error of its read. With neither, the controller has no watcher.
		admitted []admission.AcceptedAgent
		keysErr  error
		// agents are the agents of the registry, and listErr the error of
		// its read. With noJobs, the controller has no job client.
		agents  []job.AgentInfo
		listErr error
		noJobs  bool
		want    map[string]string
	}{
		{
			name: "each agent of the registry names its machine ID",
			agents: []job.AgentInfo{
				{MachineID: "d530664edc1c431e", Hostname: "web-01"},
				{Hostname: "web-02"},
			},
			want: map[string]string{"d530664edc1c431e": "web-01"},
		},
		{
			name:    "a registry that cannot be read names nothing",
			listErr: errors.New("kv down"),
			want:    map[string]string{},
		},
		{
			name: "an admission record names its machine ID, and an agent's name wins",
			admitted: []admission.AcceptedAgent{
				{MachineID: "d530664edc1c431e", Hostname: "web-old"},
				{MachineID: "7f3e2a1b9c8d4e5f", Hostname: "db-01"},
			},
			agents: []job.AgentInfo{{MachineID: "d530664edc1c431e", Hostname: "web-01"}},
			want:   map[string]string{"d530664edc1c431e": "web-01", "7f3e2a1b9c8d4e5f": "db-01"},
		},
		{
			name:    "admission records that cannot be read name nothing",
			keysErr: errors.New("kv down"),
			agents:  []job.AgentInfo{{MachineID: "d530664edc1c431e", Hostname: "web-01"}},
			want:    map[string]string{"d530664edc1c431e": "web-01"},
		},
		{
			name:   "a controller with no watcher and no job client names nothing",
			noJobs: true,
			want:   map[string]string{},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			var watcher *admission.Watcher
			if tc.admitted != nil || tc.keysErr != nil {
				kv := admissionmocks.NewMockKVStore(ctrl)
				keys := []string{}
				for _, a := range tc.admitted {
					key := admission.AcceptedKVPrefix + a.MachineID
					keys = append(keys, key)
					value, err := json.Marshal(a)
					s.Require().NoError(err)
					e := jobmocks.NewMockKeyValueEntry(ctrl)
					e.EXPECT().Value().Return(value).AnyTimes()
					kv.EXPECT().KVGet(gomock.Any(), "enrollment", key).Return(e, nil)
				}
				kv.EXPECT().KVKeys(gomock.Any(), "enrollment").Return(keys, tc.keysErr)
				watcher = admission.NewWatcher(
					slog.New(slog.DiscardHandler), nil, kv, "enrollment", nil, false, "")
			}
			var jobs jobclient.JobClient
			if !tc.noJobs {
				m := jobmocks.NewMockJobClient(ctrl)
				m.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.listErr)
				jobs = m
			}

			s.Equal(tc.want, controller.ExportHostnames(watcher, jobs)(context.Background()))
		})
	}
}

func (s *HandlersPublicTestSuite) TestTraceReader() {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when there is no URL, there is no backend",
			validateFunc: func() {
				s.Nil(
					controller.ExportTraceReader(log, config.TracingConfig{}),
					"no URL is no backend",
				)
			},
		},
		{
			name: "when there is a URL, it is Jaeger",
			validateFunc: func() {
				s.IsType(
					&traces.Jaeger{},
					controller.ExportTraceReader(
						log,
						config.TracingConfig{URL: "http://jaeger:16686"},
					),
				)
			},
		},
		{
			name: "when there is a URL with TLS of its own, it is Jaeger",
			validateFunc: func() {
				s.IsType(&traces.Jaeger{}, controller.ExportTraceReader(log, config.TracingConfig{
					URL: "https://jaeger:16686",
					TLS: config.ClientTLS{InsecureSkipVerify: true},
				}), "with TLS of its own")
			},
		},
		{
			name: "when the TLS does not load, there is no backend, and it logs why",
			validateFunc: func() {
				s.Nil(controller.ExportTraceReader(log, config.TracingConfig{
					URL: "https://jaeger:16686",
					TLS: config.ClientTLS{CAFile: "/no/such/ca.crt"},
				}), "TLS that does not load is no backend")
				s.Contains(buf.String(), "read traces: telemetry.tracing.tls")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HandlersPublicTestSuite) TestHandlers() {
	ctrl := gomock.NewController(s.T())
	var cfg config.Config
	cfg.Controller.UI.Enabled = true
	cfg.Controller.API.Security.SigningKeys = []config.SigningKey{
		{ID: "test", Key: "test-key-of-at-least-32-characters"},
	}
	cfg.Controller.API.Security.Roles = map[types.Role]config.CustomRole{
		"reader": {Permissions: []types.Permission{"status:read"}},
	}
	base := len(controller.ExportHandlers(slog.Default(), cfg, nil, nil, ""))

	tests := []struct {
		name  string
		cfg   func() config.Config
		audit bool
		files bool
		want  int
	}{
		{
			name:  "when the audit store is there the endpoint groups serve it, with no handler of its own",
			cfg:   func() config.Config { return cfg },
			audit: true,
			want:  base,
		},
		{
			name:  "when the Object Store is there the endpoint groups serve it, with no handler of its own",
			cfg:   func() config.Config { return cfg },
			files: true,
			want:  base,
		},
		{
			name: "when the UI is off leaves the UI handler out",
			cfg: func() config.Config {
				c := cfg
				c.Controller.UI.Enabled = false
				return c
			},
			want: base - 1,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var store *auditmocks.MockStore
			if tc.audit {
				store = auditmocks.NewMockStore(ctrl)
			}
			var objStore *mocks.MockFileBuckets
			if tc.files {
				objStore = mocks.NewMockFileBuckets(ctrl)
			}

			var got int
			switch {
			case tc.audit:
				got = len(controller.ExportHandlers(slog.Default(), tc.cfg(), store, nil, ""))
			case tc.files:
				got = len(
					controller.ExportHandlers(slog.Default(), tc.cfg(), nil, objStore, "objects"),
				)
			default:
				got = len(controller.ExportHandlers(slog.Default(), tc.cfg(), nil, nil, ""))
			}

			s.Equal(tc.want, got)
		})
	}
}
