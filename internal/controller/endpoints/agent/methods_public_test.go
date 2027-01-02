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
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoints/agent"
	"github.com/osapi-io/osapi/internal/controller/endpoints/agent/mocks"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	"github.com/osapi-io/osapi/internal/provider/node/memory"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	jobs *mocks.MockJobs
	ctx  context.Context
	// denials and denialsErr are the deny list that the job client reads.
	denials    []types.ExtensionDenial
	denialsErr error
	// components and componentsErr are the registry of the controllers
	// and the NATS servers that the job client reads.
	components    []job.ComponentRegistration
	componentsErr error
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
	// List and Get read the controller's config of each agent.
	s.jobs.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(job.AgentConfig{}, nil).AnyTimes()
	s.denials, s.denialsErr = nil, nil
	s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
		DoAndReturn(func(context.Context) ([]types.ExtensionDenial, error) {
			return s.denials, s.denialsErr
		}).AnyTimes()
	s.components, s.componentsErr = nil, nil
	s.jobs.EXPECT().ListComponents(gomock.Any()).
		DoAndReturn(func(context.Context) ([]job.ComponentRegistration, error) {
			return s.components, s.componentsErr
		}).AnyTimes()
	s.ctx = context.Background()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	agent.ResetExtensionKeysErr()
}

func (s *MethodsPublicTestSuite) deps() agent.Deps {
	return agent.Deps{Jobs: s.jobs}
}

// storedSpec is a store that answers spec and err to one read, or nil, a
// controller that keeps no spec, when spec is nil.
func (s *MethodsPublicTestSuite) storedSpec(
	spec *clusterspec.Spec,
	err error,
) agent.Spec {
	if spec == nil {
		return nil
	}
	store := mocks.NewMockSpec(s.ctrl)
	store.EXPECT().Get(gomock.Any()).Return(*spec, uint64(4), err)

	return store
}

// labeled is an agent of server9 with two labels, and file is a spec that
// declares one of them for its host.
var (
	labeled = job.AgentInfo{
		MachineID: "m-1", Hostname: "server9",
		Labels: map[string]string{"distro": "ubuntu", "team": "a"},
	}
	file = clusterspec.Spec{Hosts: []clusterspec.Host{
		{MachineID: "m-1", Labels: map[string]string{"distro": "ubuntu"}},
	}}
)

var errBoom = errors.New("nats: timeout")

// missing is the registry's error for an agent it does not have.
func missing() error {
	return fmt.Errorf("agent server9 not found: %w", job.ErrNotFound)
}

func (s *MethodsPublicTestSuite) TestFacts() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(agent.FactKeysResponse, error)
	}{
		{
			name: "when the CLI prints the keys, each shows whether a reference takes it and its fields",
			validateFunc: func(got agent.FactKeysResponse, err error) {
				s.Require().NoError(err)
				m := &cli.Markdown{}
				s.Require().NoError(command.Render(m, "agent", got))
				out := m.String()
				s.Contains(out, "REFERENCE")
				s.Regexp(`\| cpu\.count +\|.*\| yes +\|`, out)
				s.Regexp(`\| interfaces +\|.*\| no +\| `+
					`family:\.Family, ipv4:\.IPv4, ipv6:\.IPv6, mac:\.MAC, name:\.Name`, out)
				s.Regexp(`\| test\.raid\.disks +\|.*\| no +\|`, out)
			},
		},
		{
			name: "when the binary has a gohai extension, each built-in key, then each key of the extension",
			validateFunc: func(got agent.FactKeysResponse, err error) {
				s.Require().NoError(err)
				s.Equal(len(got.Items), got.TotalItems)
				builtIn := len(facts.BuiltInKeys())
				s.Require().Len(got.Items, builtIn+2)
				for _, k := range got.Items[:builtIn] {
					s.True(k.Builtin)
					s.NotEmpty(k.Description, k.Key)
					s.NotEmpty(k.Type)
				}
				s.Equal(agent.FactKeyEntry{
					Key:         facts.KeyCPUCount,
					Description: "Number of logical CPUs",
					Type:        "int",
					Builtin:     true,
					Reference:   true,
				}, got.Items[6])
				s.False(got.Items[9].Reference)
				s.False(got.Items[builtIn].Reference)
				s.False(got.Items[builtIn+1].Reference)
				s.Equal(map[string]string{
					"name":   ".Name",
					"ipv4":   ".IPv4",
					"ipv6":   ".IPv6",
					"mac":    ".MAC",
					"family": ".Family",
				}, got.Items[9].Fields)
				s.Equal(map[string]string{"disks": ".Disks"}, got.Items[builtIn].Fields)
				s.Equal(agent.FactKeyEntry{
					Key:         collectorstest.Name + ".disks",
					Description: "The field disks of the fact of the gohai extension test.raid.",
					Type:        "[]string",
				}, got.Items[builtIn+1])
				s.Equal(collectorstest.Name, got.Items[builtIn].Key)
			},
		},
		{
			name:  "when gohai cannot describe the extensions, it is the error",
			setup: func() { agent.SetExtensionKeysErr(errors.New("no catalog")) },
			validateFunc: func(got agent.FactKeysResponse, err error) {
				s.EqualError(err, "no catalog")
				s.Empty(got.Items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			tc.validateFunc(agent.Facts(s.ctx, s.deps(), agent.FactsInput{}))
		})
	}
}

// ext is an extension of the tests, a behavior with a hash.
func ext(
	name string,
	version string,
) types.Extension {
	return types.Extension{
		Name: name, Kind: types.ExtensionBehavior,
		Module: "github.com/acme/osapi-" + name, ModuleVersion: version, Sum: "h1:" + version,
	}
}

// binary is the mock of the extensions of the controller: controller, and a
// check of the hash that says each is verified. Nil is no mock.
func (s *MethodsPublicTestSuite) binary(
	controller []types.Extension,
) agent.Extensions {
	if controller == nil {
		return nil
	}
	m := mocks.NewMockExtensions(s.ctrl)
	m.EXPECT().List().Return(controller).AnyTimes()
	m.EXPECT().Verify(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, items []types.Extension) []types.Extension {
			out := append([]types.Extension(nil), items...)
			for i := range out {
				out[i].SumStatus = types.SumVerified
			}

			return out
		}).AnyTimes()

	return m
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name   string
		scope  []string
		target string
		// extensions are the extensions of the controller, or nil when the
		// controller gives none.
		extensions []types.Extension
		// spec is the answer of the store, and nil is a controller with no store.
		spec         *clusterspec.Spec
		specErr      error
		setup        func()
		validateFunc func(agent.ListAgentsResponse, error)
	}{
		{
			name:   "when a label is the target, the agents whose value starts with it are listed",
			target: "group:web",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{
						MachineID: "m1",
						Hostname:  "web-01",
						Signed:    true,
						Labels:    map[string]string{"group": "web.dev"},
					},
					{
						MachineID: "m2", Hostname: "web-02", State: types.AgentDraining,
						Signed: true, Labels: map[string]string{"group": "web"},
					},
					{
						MachineID: "m3",
						Hostname:  "web-03",
						Signed:    true,
						Labels:    map[string]string{"group": "webapp"},
					},
					{
						MachineID: "m4", Hostname: "web-04", State: types.AgentPending,
						Signed: true, Labels: map[string]string{"group": "web"},
					},
					{
						MachineID: "m5", Hostname: "db-01", Signed: true,
						Labels: map[string]string{"group": "db"},
					},
				}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal("web-01", got.Items[0].Hostname)
				s.Equal("web-02", got.Items[1].Hostname)
				s.Equal(types.AgentDraining, got.Items[1].State)
			},
		},
		{
			name:   "when a hostname is the target, only its verified agent is listed",
			target: "web-02",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{MachineID: "m1", Hostname: "web-01", Verified: true},
					{MachineID: "m2", Hostname: "web-02", Verified: true},
				}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("web-02", got.Items[0].Hostname)
			},
		},
		{
			name: "when agents report, each is listed with the total",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "server1"}, {Hostname: "server2"},
				}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal("server1", got.Items[0].Hostname)
				s.Equal(
					types.AgentReady,
					got.Items[1].State,
					"an agent that reported no state is Ready",
				)
			},
		},
		{
			name:  "when the token has a scope, only the agents of its hosts are listed and counted",
			scope: []string{"server2"},
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "server1"}, {Hostname: "server2"},
				}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems)
				s.Require().Len(got.Items, 1)
				s.Equal("server2", got.Items[0].Hostname)
			},
		},
		{
			name: "when the agent and the controller have extensions, each row says how it " +
				"differs, with the status of its hash, and the count says differs",
			extensions: []types.Extension{
				ext(
					"acme.raid",
					"v1.2.0",
				),
				ext("acme.backup", "v0.5.0"),
				ext("acme.disk", "v0.2.0"),
			},
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					Hostname: "web-01",
					Extensions: []types.Extension{
						ext("acme.raid", "v1.2.0"), ext("acme.backup", "v0.4.0"),
						ext("acme.tape", "v0.1.0"),
					},
				}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				verified := func(e types.Extension, differs string) types.Extension {
					e.SumStatus, e.Differs = types.SumVerified, differs

					return e
				}
				s.Equal([]types.Extension{
					verified(ext("acme.raid", "v1.2.0"), ""),
					verified(ext("acme.backup", "v0.4.0"), "the controller has v0.5.0"),
					verified(ext("acme.tape", "v0.1.0"), "only on this agent"),
					{
						Name:    "acme.disk",
						Kind:    types.ExtensionBehavior,
						Module:  "github.com/acme/osapi-acme.disk",
						Differs: "only on the controller",
					},
				}, got.Items[0].Extensions)
				s.True(got.Items[0].ExtensionsDiffer)
				s.Equal("3 differs", got.Items[0].ExtensionCount)
			},
		},
		{
			name: "when a person disabled an extension of the agent at its version, its row " +
				"has who, when and why",
			extensions: []types.Extension{ext("acme.backup", "v0.4.0"), ext("acme.disk", "v0.2.0")},
			setup: func() {
				s.denials = []types.ExtensionDenial{
					{Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "alice"},
					{Name: "acme.disk", Reason: "no disks", By: "bob"},
				}
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					Hostname: "web-01", Extensions: []types.Extension{ext("acme.backup", "v0.4.0")},
				}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				rows := got.Items[0].Extensions
				s.Require().Len(rows, 2)
				s.Equal(&s.denials[0], rows[0].Disabled)
				s.Equal(&s.denials[1], rows[1].Disabled)
			},
		},
		{
			name:       "when the deny list cannot be read, the rows have no mark",
			extensions: []types.Extension{ext("acme.backup", "v0.4.0")},
			setup: func() {
				s.denialsErr = errBoom
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					Hostname: "web-01", Extensions: []types.Extension{ext("acme.backup", "v0.4.0")},
				}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items[0].Extensions, 1)
				s.Nil(got.Items[0].Extensions[0].Disabled)
			},
		},
		{
			name:       "when the agent has the extensions of the controller, none differs",
			extensions: []types.Extension{ext("acme.raid", "v1.2.0"), ext("acme.backup", "v0.4.0")},
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					Hostname: "web-01",
					Extensions: []types.Extension{
						ext("acme.backup", "v0.4.0"), ext("acme.raid", "v1.2.0"),
					},
				}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Len(got.Items[0].Extensions, 2)
				s.False(got.Items[0].ExtensionsDiffer)
				s.Equal("2", got.Items[0].ExtensionCount)
			},
		},
		{
			name:       "when the agent has none of the extensions of the controller, the count is 0",
			extensions: []types.Extension{ext("acme.raid", "v1.2.0")},
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).
					Return([]job.AgentInfo{{Hostname: "web-01"}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal("0 differs", got.Items[0].ExtensionCount)
				s.Equal(extensions.OnlyController, got.Items[0].Extensions[0].Differs)
			},
		},
		{
			name:       "when neither the agent nor the controller has an extension, there are none",
			extensions: []types.Extension{},
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).
					Return([]job.AgentInfo{{Hostname: "web-01"}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Nil(got.Items[0].Extensions)
				s.False(got.Items[0].ExtensionsDiffer)
				s.Empty(got.Items[0].ExtensionCount)
			},
		},
		{
			name: "when the spec declares a label key of the host, it is of the file, and each other of a person",
			spec: &file,
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{labeled}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]types.LabelOwner{
					"distro": types.LabelOwnerFile, "team": types.LabelOwnerHand,
				}, got.Items[0].LabelOwners)
			},
		},
		{
			name: "when the controller keeps no spec, each label is of a person",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{labeled}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]types.LabelOwner{
					"distro": types.LabelOwnerHand, "team": types.LabelOwnerHand,
				}, got.Items[0].LabelOwners)
			},
		},
		{
			name:    "when the spec cannot be read, the owners are left out, and the agents are there",
			spec:    &clusterspec.Spec{},
			specErr: errBoom,
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{labeled}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(labeled.Labels, got.Items[0].Labels)
				s.Nil(got.Items[0].LabelOwners)
			},
		},
		{
			name: "when the agent has no label, it has no owner",
			spec: &file,
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).
					Return([]job.AgentInfo{{MachineID: "m-1", Hostname: "server9"}}, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Nil(got.Items[0].LabelOwners)
			},
		},
		{
			name: "when no agents report, the list is empty, not null",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.NotNil(got.Items)
				s.Zero(got.TotalItems)
			},
		},
		{
			name: "when NATS nears a cap on the host of an agent, the host has the condition in limit_conditions",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{MachineID: "m-1", Hostname: "web-01", Conditions: []job.Condition{
						{Type: types.ConditionLimitsDiffer, Status: false},
						{Type: types.ConditionHighLoad, Status: true},
					}},
					{MachineID: "m-2", Hostname: "web-02"},
				}, nil)
				s.components = []job.ComponentRegistration{
					{Type: "nats", MachineID: "m-1", Conditions: []job.Condition{
						{Type: types.ConditionLimitsNear, Status: true, Reason: "MemoryHigh"},
					}},
				}
			},
			validateFunc: func(got agent.ListAgentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 2)
				s.Equal([]limits.HostCondition{
					{Component: "nats", Type: types.ConditionLimitsNear, Reason: "MemoryHigh"},
				}, got.Items[0].LimitConditions)
				s.Nil(got.Items[1].LimitConditions)
			},
		},
		{
			name: "when the components cannot be read, the error is returned",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.componentsErr = errBoom
			},
			validateFunc: func(_ agent.ListAgentsResponse, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "list the components of the hosts")
			},
		},
		{
			name: "when the registry cannot be read, the error is returned",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ agent.ListAgentsResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(s.ctx, tc.scope)
			d := s.deps()
			d.Extensions = s.binary(tc.extensions)
			d.Spec = s.storedSpec(tc.spec, tc.specErr)
			tc.validateFunc(agent.List(ctx, d, agent.ListInput{Target: tc.target}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestBuildAgentInfo() {
	at := time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		info         job.AgentInfo
		validateFunc func(agent.Info)
	}{
		{
			name: "when the registry has every field, each one is in the answer",
			info: job.AgentInfo{
				Hostname: "server1", MachineID: "m-1", Fingerprint: "SHA256:x",
				AgentVersion: "v1.4.0", Labels: map[string]string{"role": "web"},
				ReportedLabels: map[string]string{"env": "dev"},
				GohaiVersion:   "v1.33.0",
				RegisteredAt:   at, StartedAt: at.Add(-time.Hour),
				Uptime:       26*time.Hour + 1*time.Minute,
				OSInfo:       &host.Result{Distribution: "debian", Version: "13", Family: "debian"},
				LoadAverages: &load.Result{Load1: 0.5, Load5: 0.25, Load15: 0.125},
				MemoryStats:  &memory.Result{Total: 8, Available: 5, Free: 2, Cached: 1},
				Architecture: "arm64", KernelVersion: "6.12", CPUCount: 4,
				FQDN: "server1.lab", ServiceMgr: "systemd", PackageMgr: "apt",
				Interfaces: []types.NetworkInterface{{
					Name: "eth0", IPv4: "192.0.2.2", IPv6: "fe80::1", MAC: "aa:bb", Family: "dual",
				}},
				PrimaryInterface: "eth0",
				Routes: []types.Route{{
					Destination: "0.0.0.0", Gateway: "192.0.2.1", Interface: "eth0",
					Mask: "/0", Metric: 100,
				}},
				Facts:           map[string]any{"rack": "a1"},
				MissingPrograms: []string{"chronyc"},
				PendingChanges:  new(2),
				Migrations: []migration.Row{{
					Name: "move-key", Number: 1, Module: migration.Module, Time: at,
					Build: "v0.4.0", Result: migration.ResultOK,
				}},
				State: types.AgentDraining,
				Conditions: []job.Condition{{
					Type: "HighLoad", Status: true, Reason: "load", LastTransitionTime: at,
				}, {
					Type: "DiskPressure", Status: false, LastTransitionTime: at,
				}},
				Timeline: []job.TimelineEvent{{
					Timestamp: at, Event: "drain", Hostname: "server1", Message: "m", Error: "e",
					Actor: job.Actor{Kind: job.ActorUser, Name: "ops@example.com"},
				}},
				KeyStored: true,
				Verified:  true,
				Crypto:    &cryptoreport.Report{Mode: types.FIPSOn},
				NATS:      &natsconn.Connection{ServerName: "nats-1"},
			},
			validateFunc: func(got agent.Info) {
				s.Equal("m-1", got.MachineID)
				s.Equal("on · approved", got.FIPS)
				s.Equal(types.FIPSOn, got.Crypto.Mode)
				s.Equal(types.FIPSOn, got.FIPSMode)
				s.Require().NotNil(got.FIPSApproved)
				s.True(*got.FIPSApproved)
				s.Equal(&natsconn.Connection{ServerName: "nats-1"}, got.NATS)
				s.Equal("v1.4.0", got.Version)
				s.Equal("v1.33.0", got.GohaiVersion)
				s.Equal(map[string]string{"role": "web"}, got.Labels)
				s.Equal(map[string]string{"env": "dev"}, got.ReportedLabels)
				s.Equal(at, got.RegisteredAt)
				s.Equal("1 day, 2 hours, 1 minute", got.Uptime)
				s.Equal(
					&agent.OSInfoResponse{Distribution: "debian", Version: "13", Family: "debian"},
					got.OSInfo,
				)
				s.Equal(&agent.LoadAverageResponse{OneMin: 0.5, FiveMin: 0.25, FifteenMin: 0.125},
					got.LoadAverage)
				s.Equal(&agent.MemoryResponse{Total: 8, Free: 2, Used: 3}, got.Memory,
					"used is the total less the available, not the cached")
				s.Equal(4, got.CPUCount)
				s.Equal([]agent.NetworkInterfaceResponse{{
					Name: "eth0", IPv4: "192.0.2.2", IPv6: "fe80::1", MAC: "aa:bb", Family: "dual",
				}}, got.Interfaces)
				s.Equal("eth0", got.PrimaryInterface)
				s.Equal(100, got.Routes[0].Metric)
				s.Equal(map[string]any{"rack": "a1"}, got.Facts)
				s.Equal([]string{"chronyc"}, got.MissingPrograms)
				s.Equal(new(2), got.PendingChanges)
				s.Equal([]agent.MigrationRow{{
					Name: "move-key", Number: 1, Module: migration.Module, Time: at,
					Build: "v0.4.0", Result: migration.ResultOK,
				}}, got.Migrations)
				s.Equal(types.AgentDraining, got.State)
				s.Equal(
					[]agent.NodeCondition{
						{Type: "HighLoad", Reason: "load", LastTransitionTime: at},
					},
					got.Conditions,
					"a condition that does not hold is left out",
				)
				s.Equal("e", got.Timeline[0].Error)
				s.Equal(
					agent.TimelineActor{Kind: job.ActorUser, Name: "ops@example.com"},
					got.Timeline[0].Actor,
				)
				s.True(got.KeyStored)
				s.True(got.Verified)
			},
		},
		{
			name: "when the registry has only the hostname, the rest is left out, but key_stored and verified are false",
			info: job.AgentInfo{Hostname: "server1"},
			validateFunc: func(got agent.Info) {
				s.Empty(got.MachineID)
				s.Empty(got.FIPS)
				s.Nil(got.Crypto)
				s.Nil(got.FIPSApproved)
				s.Nil(got.Labels)
				s.Nil(got.ReportedLabels)
				s.Nil(got.Facts)
				s.Nil(got.MissingPrograms)
				s.Empty(got.Uptime)
				s.Nil(got.OSInfo)
				s.Nil(got.LoadAverage)
				s.Nil(got.Memory)
				s.Nil(got.Interfaces)
				s.Nil(got.Routes)
				s.Nil(got.Conditions)
				s.Nil(got.Timeline)
				s.False(got.KeyStored)
				s.False(got.Verified)
			},
		},
		{
			name: "when memory is past the largest int, it is the largest int",
			info: job.AgentInfo{
				Hostname:    "server1",
				MemoryStats: &memory.Result{Total: ^uint64(0)},
			},
			validateFunc: func(got agent.Info) {
				s.Equal(int(^uint(0)>>1), got.Memory.Total)
			},
		},
		{
			name: "when the uptime is one of each, the words are singular",
			info: job.AgentInfo{Hostname: "server1", Uptime: 25*time.Hour + time.Minute},
			validateFunc: func(got agent.Info) {
				s.Equal("1 day, 1 hour, 1 minute", got.Uptime)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			info := tc.info
			s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(&info, nil)

			got, err := agent.Get(s.ctx, s.deps(), agent.GetInput{Hostname: "server1"})

			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestKeyMismatch() {
	admitted := time.Date(2026, 11, 26, 7, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		agentFP   string
		record    *admission.Record
		wantState types.AgentState
		wantCond  bool
	}{
		{
			name: "keys that are the admitted keys", agentFP: "SHA256:aa",
			record:    &admission.Record{State: types.AdmissionAdmitted, Fingerprint: "SHA256:aa"},
			wantState: types.AgentReady,
		},
		{
			name: "keys that are not the admitted keys", agentFP: "SHA256:bb",
			record: &admission.Record{
				State: types.AdmissionAdmitted, Fingerprint: "SHA256:aa", AdmittedAt: admitted,
			},
			wantState: types.AgentRefused, wantCond: true,
		},
		{
			name: "a record that is not admitted", agentFP: "SHA256:bb",
			record:    &admission.Record{State: types.AdmissionPending, Fingerprint: "SHA256:aa"},
			wantState: types.AgentReady,
		},
		{name: "no record", agentFP: "SHA256:bb", wantState: types.AgentReady},
		{
			name:      "an agent that reports no keys",
			record:    &admission.Record{State: types.AdmissionAdmitted, Fingerprint: "SHA256:aa"},
			wantState: types.AgentReady,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			recs := mocks.NewMockAdmissions(s.ctrl)
			if tt.record != nil {
				recs.EXPECT().Get(gomock.Any(), "m-1").Return(*tt.record, nil).AnyTimes()
			} else {
				recs.EXPECT().Get(gomock.Any(), "m-1").
					Return(admission.Record{}, admission.ErrNotFound).AnyTimes()
			}
			s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
				{
					MachineID:   "m-1",
					Hostname:    "web-01",
					State:       types.AgentReady,
					Fingerprint: tt.agentFP,
				},
			}, nil)
			d := s.deps()
			d.Admissions = recs

			got, err := agent.List(s.ctx, d, agent.ListInput{})

			s.Require().NoError(err)
			s.Require().Len(got.Items, 1)
			s.Equal(tt.wantState, got.Items[0].State)
			if !tt.wantCond {
				s.Empty(got.Items[0].Conditions)
				return
			}
			s.Require().Len(got.Items[0].Conditions, 1)
			c := got.Items[0].Conditions[0]
			s.Equal(types.ConditionKeyMismatch, c.Type)
			s.Contains(c.Reason, "SHA256:bb")
			s.Contains(c.Reason, "SHA256:aa")
			s.Equal(admitted, c.LastTransitionTime)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	// built is an agent that reports the SHA-256 of its binary.
	built := &job.AgentInfo{Hostname: "server9", BinarySHA256: "9b74"}
	// signed gives the fleet the signature sig of the binary, with err, and
	// the keys, with keysErr, when the signature reads.
	signed := func(sig types.BuildSignature, err error, keysErr error) func() {
		return func() {
			s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(sig, err)
			if err == nil {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).
					Return([]types.BuildKey{{Number: 2}}, keysErr)
			}
		}
	}
	tests := []struct {
		name string
		info *job.AgentInfo
		err  error
		// spec is the answer of the store, and nil is a controller with no store.
		spec    *clusterspec.Spec
		specErr error
		// migrations are the migrations of the build of the controller.
		migrations   func() []*migration.Migration
		setup        func()
		validateFunc func(agent.Info, error)
	}{
		{
			name: "when the build of the controller has migrations, the agent has the state " +
				"of each one on its host",
			info: &job.AgentInfo{Hostname: "server9", Migrations: []migration.Row{
				{Name: "move-audit-log", Number: 5, Build: "v0.3.0", Result: migration.ResultOK},
			}},
			migrations: func() []*migration.Migration {
				return []*migration.Migration{
					migration.Define(5, "move-audit-log", "v0.3.0", "Move the log", nil, nil),
					migration.Define(6, "move-keys", "v0.3.0", "Move the keys", nil, nil),
				}
			},
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal([]clusterspec.HostMigration{
					{Number: 5, Name: "move-audit-log", State: "ran"},
					{
						Number: 6,
						Name:   "move-keys",
						State:  "pending",
						Why:    "the install did not run it yet",
					},
				}, got.BuildMigrations)
			},
		},
		{
			name: "when a controller runs on the host of the agent, the limits of the two are in limits",
			info: &job.AgentInfo{
				Hostname: "server9", MachineID: "m-9", ServiceMgr: "systemd",
				Limits: []job.Limit{
					{
						Unit:      "osapi-agent.service",
						Directive: "MemoryHigh",
						Set:       "512M",
						Read:      "536870912",
					},
				},
				Cgroup: &job.Cgroup{Info: cgroup.Info{Version: "v1"}},
			},
			setup: func() {
				s.components = []job.ComponentRegistration{
					{Type: "controller", MachineID: "m-9", Conditions: []job.Condition{
						{Type: types.ConditionLimitsDiffer, Status: true, Reason: "CPUWeight"},
					}, Limits: []job.Limit{
						{
							Unit:      "osapi-controller.service",
							Directive: "CPUWeight",
							Set:       "100",
							Read:      "100",
						},
					}},
					{Type: "nats", MachineID: "m-2", Limits: []job.Limit{
						{
							Unit:      "osapi-nats.service",
							Directive: "MemoryMax",
							Set:       "1G",
							Read:      "1073741824",
						},
					}},
				}
			},
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(got.Limits)
				s.True(got.Limits.Applies)
				s.Equal([]limits.Directive{
					{
						Component: "agent", Unit: "osapi-agent.service", Directive: "MemoryHigh",
						Set: "512M", Read: "536870912",
						NoEffect: "cgroup v1 has no MemoryHigh: it needs cgroup v2",
					},
					{
						Component: "controller", Unit: "osapi-controller.service",
						Directive: "CPUWeight", Set: "100", Read: "100",
					},
				}, got.Limits.Directives)
				s.Equal([]limits.HostCondition{
					{
						Component: "controller",
						Type:      types.ConditionLimitsDiffer,
						Reason:    "CPUWeight",
					},
				}, got.LimitConditions)
			},
		},
		{
			name: "when the components do not read, it is an error, not the limits of the agent only",
			info: &job.AgentInfo{
				Hostname: "server9", MachineID: "m-9",
				Limits: []job.Limit{
					{Unit: "osapi-agent.service", Directive: "TasksMax", Set: "512", Read: "512"},
				},
			},
			setup: func() { s.componentsErr = errBoom },
			validateFunc: func(got agent.Info, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "list the components of the host")
				s.Nil(got.Limits)
			},
		},
		{
			name:  "when a key of the fleet signed the binary of the agent, it is built by the fleet",
			info:  built,
			setup: signed(types.BuildSignature{Key: 2}, nil, nil),
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal("9b74", got.BinarySHA256)
				s.Equal("built by this fleet, key 2", got.Build)
			},
		},
		{
			name:  "when the fleet signed a release, it is the release",
			info:  built,
			setup: signed(types.BuildSignature{Key: 2, Release: "v1.4.0"}, nil, nil),
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal("release v1.4.0", got.Build)
			},
		},
		{
			name:  "when the fleet has no signature of the binary, it is not signed",
			info:  built,
			setup: signed(types.BuildSignature{}, missing(), nil),
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal("not signed", got.Build)
			},
		},
		{
			name:  "when the signatures do not read, the build is absent, and the agent is there",
			info:  built,
			setup: signed(types.BuildSignature{}, errBoom, nil),
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Empty(got.Build)
				s.Equal("9b74", got.BinarySHA256)
			},
		},
		{
			name:  "when the keys do not read, the build is absent",
			info:  built,
			setup: signed(types.BuildSignature{Key: 2}, nil, errBoom),
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Empty(got.Build)
			},
		},
		{
			name: "when the agent has an extension, it is in the answer with how it differs",
			info: &job.AgentInfo{
				Hostname: "server9", Extensions: []types.Extension{ext("acme.backup", "v0.4.0")},
			},
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal("server9", got.Hostname)
				s.Require().Len(got.Extensions, 1)
				s.Equal("the controller has v0.5.0", got.Extensions[0].Differs)
				s.Equal("1 differs", got.ExtensionCount)
			},
		},
		{
			name: "when the spec declares a label key of the host, it is of the file, and each other of a person",
			info: &labeled,
			spec: &file,
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]types.LabelOwner{
					"distro": types.LabelOwnerFile, "team": types.LabelOwnerHand,
				}, got.LabelOwners)
			},
		},
		{
			name: "when the controller keeps no spec, each label is of a person",
			info: &labeled,
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]types.LabelOwner{
					"distro": types.LabelOwnerHand, "team": types.LabelOwnerHand,
				}, got.LabelOwners)
			},
		},
		{
			name:    "when the spec cannot be read, the owners are left out, and the agent is there",
			info:    &labeled,
			spec:    &clusterspec.Spec{},
			specErr: errBoom,
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Equal(labeled.Labels, got.Labels)
				s.Nil(got.LabelOwners)
			},
		},
		{
			name: "when the agent has no label, it has no owner",
			info: &job.AgentInfo{MachineID: "m-1", Hostname: "server9"},
			spec: &file,
			validateFunc: func(got agent.Info, err error) {
				s.Require().NoError(err)
				s.Nil(got.LabelOwners)
			},
		},
		{
			name: "when the registry has no such agent, it is ErrNotFound",
			err:  missing(),
			validateFunc: func(_ agent.Info, err error) {
				s.ErrorIs(err, agent.ErrNotFound)
				s.EqualError(err, "agent server9 not found: not found")
			},
		},
		{
			name: "when the registry cannot be read, it is that error, a 500",
			err:  errBoom,
			validateFunc: func(_ agent.Info, err error) {
				s.ErrorIs(err, errBoom)
				s.EqualError(err, "nats: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().GetAgent(gomock.Any(), "server9").Return(tc.info, tc.err)
			if tc.setup != nil {
				tc.setup()
			}
			d := s.deps()
			d.Extensions = s.binary([]types.Extension{ext("acme.backup", "v0.5.0")})
			d.Spec = s.storedSpec(tc.spec, tc.specErr)
			d.Migrations, d.Build = tc.migrations, "v0.3.0"

			tc.validateFunc(agent.Get(s.ctx, d, agent.GetInput{Hostname: "server9"}))
		})
	}
}

// check holds an action's answer to the message, or its error to the
// sentinel and the text.
func (s *MethodsPublicTestSuite) check(
	err error,
	wantErr error,
	wantErrMsg string,
) {
	if wantErr == nil && wantErrMsg == "" {
		s.Require().NoError(err)

		return
	}
	if wantErr != nil {
		s.ErrorIs(err, wantErr)
	}
	if wantErrMsg != "" {
		s.EqualError(err, wantErrMsg)
	}
}

func (s *MethodsPublicTestSuite) TestDrain() {
	ready := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentReady}
	draining := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentDraining}
	cordoned := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentCordoned}

	tests := []struct {
		name       string
		setup      func()
		wantErr    error
		wantErrMsg string
	}{
		{
			name: "when a ready agent is drained, its flag and timeline are written",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(ready, nil)
				s.jobs.EXPECT().SetDrainFlag(gomock.Any(), "m-1").Return(nil)
				s.jobs.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "server1", "drain",
						"drain requested",
						job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}).
					Return(nil)
			},
		},
		{
			name: "when the agent is not in the registry, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, missing())
			},
			wantErr:    agent.ErrNotFound,
			wantErrMsg: missing().Error(),
		},
		{
			name: "when the registry cannot be read, it is that error, a 500, not a 404 or a 409",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the agent is already draining, it is ErrState",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(draining, nil)
			},
			wantErr:    agent.ErrState,
			wantErrMsg: "agent server1 is already in Draining state",
		},
		{
			name: "when the agent is cordoned, draining it is ErrState",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(cordoned, nil)
			},
			wantErr: agent.ErrState,
		},
		{
			name: "when the drain flag cannot be written, it is that error, a 500",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(ready, nil)
				s.jobs.EXPECT().SetDrainFlag(gomock.Any(), "m-1").Return(errBoom)
			},
			wantErr:    errBoom,
			wantErrMsg: "failed to set drain flag: nats: timeout",
		},
		{
			name: "when the timeline cannot be written, it is that error, a 500",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(ready, nil)
				s.jobs.EXPECT().SetDrainFlag(gomock.Any(), "m-1").Return(nil)
				s.jobs.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "server1", "drain",
						"drain requested",
						job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}).
					Return(errBoom)
			},
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			_, err := agent.Drain(
				authtoken.WithSubject(s.ctx, "ops@example.com"),
				s.deps(),
				agent.DrainInput{Hostname: "server1"},
			)

			s.check(err, tc.wantErr, tc.wantErrMsg)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUndrain() {
	ready := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentReady}
	draining := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentDraining}
	cordoned := &job.AgentInfo{Hostname: "server1", MachineID: "m-1", State: types.AgentCordoned}

	tests := []struct {
		name       string
		setup      func()
		wantErr    error
		wantErrMsg string
	}{
		{
			name: "when a draining agent is undrained, its flag goes and the timeline is written",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(draining, nil)
				s.jobs.EXPECT().DeleteDrainFlag(gomock.Any(), "m-1").Return(nil)
				s.jobs.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "server1", "undrain",
						"undrain requested",
						job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}).
					Return(nil)
			},
		},
		{
			name: "when a cordoned agent is undrained, it is allowed",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(cordoned, nil)
				s.jobs.EXPECT().DeleteDrainFlag(gomock.Any(), "m-1").Return(nil)
				s.jobs.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "server1", "undrain",
						"undrain requested",
						job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}).
					Return(nil)
			},
		},
		{
			name: "when undrain finds no agent, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, missing())
			},
			wantErr: agent.ErrNotFound,
		},
		{
			name: "when a ready agent is undrained, it is ErrState",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(ready, nil)
			},
			wantErr:    agent.ErrState,
			wantErrMsg: "agent server1 is not in draining or cordoned state (current: Ready)",
		},
		{
			name: "when the drain flag cannot be deleted, it is that error, a 500",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(draining, nil)
				s.jobs.EXPECT().DeleteDrainFlag(gomock.Any(), "m-1").Return(errBoom)
			},
			wantErr:    errBoom,
			wantErrMsg: "failed to delete drain flag: nats: timeout",
		},
		{
			name: "when the undrain timeline cannot be written, it is that error, a 500",
			setup: func() {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(draining, nil)
				s.jobs.EXPECT().DeleteDrainFlag(gomock.Any(), "m-1").Return(nil)
				s.jobs.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), "server1", "undrain",
						"undrain requested",
						job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}).
					Return(errBoom)
			},
			wantErr: errBoom,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			_, err := agent.Undrain(
				authtoken.WithSubject(s.ctx, "ops@example.com"),
				s.deps(),
				agent.UndrainInput{Hostname: "server1"},
			)

			s.check(err, tc.wantErr, tc.wantErrMsg)
		})
	}
}

// TestSpecEnums: the spec's AgentState and ConditionType have each value
// of their type, so a client checks a value when it compiles.
func (s *MethodsPublicTestSuite) TestJoin() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	in := agent.JoinInput{Body: agent.JoinRequest{
		Token:         "osapi_jt_t1.secret",
		MachineID:     "m-1",
		Hostname:      "web-01",
		PublicKey:     base64.StdEncoding.EncodeToString(pub),
		EncryptionKey: "XKEY",
		Signature:     base64.StdEncoding.EncodeToString(pki.Sign(priv, []byte("x"))),
	}}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the token admits, the answer is the controller's key",
			validateFunc: func() {
				joiner := mocks.NewMockJoiner(s.ctrl)
				ctrlKey := make(pki.PublicKey, ed25519.PublicKeySize)
				joiner.EXPECT().
					Join(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, req pki.JoinRequest) (pki.PublicKey, error) {
						s.Equal("osapi_jt_t1.secret", req.Token)
						s.Equal(pub, req.PublicKey, "the key, decoded from base64")
						s.Equal("XKEY", req.EncryptionKey)

						return ctrlKey, nil
					})

				got, err := agent.Join(s.ctx, agent.Deps{Joiner: joiner}, in)

				s.Require().NoError(err)
				s.Equal(base64.StdEncoding.EncodeToString(ctrlKey), got.ControllerPublicKey)
			},
		},
		{
			name: "when the token does not admit, it is the error",
			validateFunc: func() {
				joiner := mocks.NewMockJoiner(s.ctrl)
				joiner.EXPECT().Join(gomock.Any(), gomock.Any()).Return(nil, jointoken.ErrExpired)

				_, err := agent.Join(s.ctx, agent.Deps{Joiner: joiner}, in)

				s.ErrorIs(err, jointoken.ErrExpired)
			},
		},
		{
			name: "when the controller takes no join, it says so",
			validateFunc: func() {
				_, err := agent.Join(s.ctx, agent.Deps{}, in)

				s.ErrorIs(err, admission.ErrNoJoinTokens)
			},
		},
		{
			name: "when the public key is not base64, it is the error",
			validateFunc: func() {
				bad := in
				bad.Body.PublicKey = "not base64"

				_, err := agent.Join(s.ctx, agent.Deps{Joiner: mocks.NewMockJoiner(s.ctrl)}, bad)

				s.ErrorContains(err, "decode the public key: illegal base64 data")
			},
		},
		{
			name: "when the signature is not base64, it is the error",
			validateFunc: func() {
				bad := in
				bad.Body.Signature = "not base64"

				_, err := agent.Join(s.ctx, agent.Deps{Joiner: mocks.NewMockJoiner(s.ctrl)}, bad)

				s.ErrorContains(err, "decode the signature: illegal base64 data")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestSpecEnums() {
	doc, err := endpoint.OpenAPI(endpoint.Lookup(agent.Group.Name()))
	s.Require().NoError(err)

	states := make([]any, 0, len(types.AgentState("").Values()))
	for _, v := range types.AgentState("").Values() {
		states = append(states, string(v))
	}
	s.Equal(states, doc.Components.Schemas["AgentState"].Value.Enum)
	conditions := make([]any, 0, len(types.ConditionType("").Values()))
	for _, v := range types.ConditionType("").Values() {
		conditions = append(conditions, string(v))
	}
	s.Equal(conditions, doc.Components.Schemas["ConditionType"].Value.Enum)
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) TestConfig() {
	s.Run("list and get report the version that the controller holds, and behind", func() {
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().ListAgents(gomock.Any()).
			Return([]job.AgentInfo{{MachineID: "m-1", Hostname: "server1", ConfigVersion: 2}}, nil)
		s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
		s.jobs.EXPECT().
			GetAgentConfig(gomock.Any(), "m-1", "server1").
			Return(job.AgentConfig{Version: 3}, nil)
		got, err := agent.List(context.Background(), s.deps(), agent.ListInput{})
		s.Require().NoError(err)
		s.Equal(3, got.Items[0].ConfigWanted)
		s.True(got.Items[0].ConfigBehind)

		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").
			Return(&job.AgentInfo{MachineID: "m-1", Hostname: "server1", ConfigVersion: 3}, nil)
		s.jobs.EXPECT().
			GetAgentConfig(gomock.Any(), "m-1", "server1").
			Return(job.AgentConfig{Version: 3}, nil)
		s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil).Times(2)
		one, err := agent.Get(context.Background(), s.deps(), agent.GetInput{Hostname: "server1"})
		s.Require().NoError(err)
		s.False(one.ConfigBehind)

		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").
			Return(&job.AgentInfo{MachineID: "m-1", Hostname: "server1"}, nil)
		s.jobs.EXPECT().
			GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
			Return(job.AgentConfig{}, errBoom)
		one, err = agent.Get(context.Background(), s.deps(), agent.GetInput{Hostname: "server1"})
		s.Require().NoError(err, "a config that cannot be read leaves it out")
		s.Zero(one.ConfigWanted)
	})

	ctx := context.Background()
	host := &job.AgentInfo{MachineID: "m-1", Hostname: "server1"}
	at := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	s.Run("get: the config that the controller holds", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
			Return(job.AgentConfig{Version: 2, Labels: map[string]string{"group": "web"}, UpdatedAt: at}, nil)
		got, err := agent.GetConfig(ctx, s.deps(), agent.ConfigGetInput{Hostname: "server1"})
		s.Require().NoError(err)
		s.Equal(2, got.Version)
		s.Equal(at, *got.UpdatedAt)
	})
	s.Run("get: an agent with none has version 0, and no time", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
			Return(job.AgentConfig{}, nil)
		got, err := agent.GetConfig(ctx, s.deps(), agent.ConfigGetInput{Hostname: "server1"})
		s.Require().NoError(err)
		s.Zero(got.Version)
		s.Nil(got.UpdatedAt)
	})
	s.Run("get: an agent that is not there", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, missing())
		_, err := agent.GetConfig(ctx, s.deps(), agent.ConfigGetInput{Hostname: "server1"})
		s.ErrorIs(err, agent.ErrNotFound)
	})
	s.Run("get: a config that cannot be read", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
			Return(job.AgentConfig{}, errBoom)
		_, err := agent.GetConfig(ctx, s.deps(), agent.ConfigGetInput{Hostname: "server1"})
		s.ErrorIs(err, errBoom)
	})
	s.Run("update: the next version", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		labels := map[string]string{"group": "web"}
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1",
				job.AgentConfig{
					Labels: labels, MaxJobs: 4, LogLevel: types.LogWarn, FactsInterval: "5m",
				}).
			Return(job.AgentConfig{
				Version: 3, Labels: labels, MaxJobs: 4, LogLevel: types.LogWarn,
				FactsInterval: "5m", UpdatedAt: at,
			}, nil)
		sink := audit.WithJobIDSink(ctx)
		got, err := agent.SetConfig(sink, s.deps(), agent.ConfigSetInput{
			Hostname: "server1",
			Body: agent.ConfigRequest{
				Labels: labels, MaxJobs: 4, LogLevel: types.LogWarn, FactsInterval: "5m",
			},
		})
		s.Require().NoError(err)
		steps, _ := audit.StepsFrom(sink)
		s.Require().Len(steps, 1)
		s.Equal("server1", steps[0].Hostname)
		s.Equal("agent config.set version 3 (changed)", types.FormatSteps(steps[0].Steps))
		s.Equal(3, got.Version)
		s.Equal(4, got.MaxJobs)
		s.Equal(types.LogWarn, got.LogLevel)
		s.Equal("5m", got.FactsInterval)
	})
	s.Run("update: the labels of the spec of the host stay, with the labels of a person", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		spec := mocks.NewMockSpec(s.ctrl)
		spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{Hosts: []clusterspec.Host{
			{MachineID: "m-1", Labels: map[string]string{"distro": "ubuntu"}},
		}}, uint64(4), nil)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", job.AgentConfig{
				Labels: map[string]string{"distro": "ubuntu", "team": "a"},
			}).
			Return(job.AgentConfig{Version: 3}, nil)
		d := s.deps()
		d.Spec = spec
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{
			Hostname: "server1",
			Body:     agent.ConfigRequest{Labels: map[string]string{"team": "a"}},
		})
		s.Require().NoError(err)
	})
	// joined is the store of a spec with hosts, and the admission records of
	// m-1, whose join token had joinLabels, or err.
	joined := func(
		hosts []clusterspec.Host,
		joinLabels map[string]string,
		err error,
	) agent.Deps {
		spec := mocks.NewMockSpec(s.ctrl)
		spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{Hosts: hosts}, uint64(4), nil)
		recs := mocks.NewMockAdmissions(s.ctrl)
		recs.EXPECT().Get(gomock.Any(), "m-1").
			Return(admission.Record{JoinLabels: joinLabels}, err).AnyTimes()
		d := s.deps()
		d.Spec, d.Admissions = spec, recs

		return d
	}
	s.Run("update: on a host of the spec, a key of the join that nobody sets goes", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", job.AgentConfig{
				Labels:        map[string]string{"distro": "ubuntu", "team": "a"},
				RemovedLabels: []string{"group", "zone"},
			}).
			Return(job.AgentConfig{Version: 3}, nil)
		d := joined([]clusterspec.Host{
			{MachineID: "m-1", Labels: map[string]string{"distro": "ubuntu"}},
		}, map[string]string{"distro": "ubuntu", "group": "web", "team": "b", "zone": "a"}, nil)
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{
			Hostname: "server1",
			Body:     agent.ConfigRequest{Labels: map[string]string{"team": "a"}},
		})
		s.Require().NoError(err)
	})
	s.Run("update: on a host of the spec with no labels, each key of the join goes", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", job.AgentConfig{RemovedLabels: []string{"group"}}).
			Return(job.AgentConfig{Version: 3}, nil)
		d := joined([]clusterspec.Host{{MachineID: "m-1"}}, map[string]string{"group": "web"}, nil)
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{Hostname: "server1"})
		s.Require().NoError(err)
	})
	s.Run("update: on a host that is not in the spec, the join keeps its labels", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", job.AgentConfig{}).
			Return(job.AgentConfig{Version: 3}, nil)
		d := joined([]clusterspec.Host{{MachineID: "m-2"}}, map[string]string{"group": "web"}, nil)
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{Hostname: "server1"})
		s.Require().NoError(err)
	})
	s.Run("update: on a host of the spec with no admission record, nothing goes", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", job.AgentConfig{}).
			Return(job.AgentConfig{Version: 3}, nil)
		d := joined([]clusterspec.Host{{MachineID: "m-1"}}, nil, admission.ErrNotFound)
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{Hostname: "server1"})
		s.Require().NoError(err)
	})
	s.Run("update: an admission record that cannot be read writes no config", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		d := joined([]clusterspec.Host{{MachineID: "m-1"}}, nil, errBoom)
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{Hostname: "server1"})
		s.ErrorIs(err, errBoom)
		s.ErrorContains(err, "read the admission record of m-1")
	})
	s.Run("update: a spec that cannot be read writes no config", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		spec := mocks.NewMockSpec(s.ctrl)
		spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), errBoom)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		d := s.deps()
		d.Spec = spec
		_, err := agent.SetConfig(ctx, d, agent.ConfigSetInput{Hostname: "server1"})
		s.ErrorIs(err, errBoom)
	})
	s.Run("update: an agent that is not there", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, missing())
		_, err := agent.SetConfig(ctx, s.deps(), agent.ConfigSetInput{Hostname: "server1"})
		s.ErrorIs(err, agent.ErrNotFound)
	})
	s.Run("update: a config that cannot be written", func() {
		// A mock with no default read of the config.
		s.jobs = mocks.NewMockJobs(s.ctrl)
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(host, nil)
		s.jobs.EXPECT().
			SetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
			Return(job.AgentConfig{}, errBoom)
		sink := audit.WithJobIDSink(ctx)
		_, err := agent.SetConfig(sink, s.deps(), agent.ConfigSetInput{Hostname: "server1"})
		s.ErrorIs(err, errBoom)
		steps, _ := audit.StepsFrom(sink)
		s.Require().Len(steps, 1)
		s.Equal("agent config.set (failed)", types.FormatSteps(steps[0].Steps))
	})
}

func (s *MethodsPublicTestSuite) TestRefuseFileLabels() {
	file := clusterspec.Spec{Hosts: []clusterspec.Host{
		{MachineID: "m-1", Labels: map[string]string{"distro": "ubuntu"}},
	}}
	agentOf := func() {
		s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").
			Return(&job.AgentInfo{MachineID: "m-1", Hostname: "server1"}, nil)
	}
	tests := []struct {
		name   string
		labels map[string]string
		setup  func(spec *mocks.MockSpec)
		// status is the status of the span of the check; none is no check.
		status       codes.Code
		validateFunc func(error)
	}{
		{
			name:   "when each key is of a person, it passes",
			labels: map[string]string{"team": "a"},
			setup: func(spec *mocks.MockSpec) {
				agentOf()
				spec.EXPECT().Get(gomock.Any()).Return(file, uint64(4), nil)
			},
			status:       codes.Unset,
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:   "when a key is of the cluster file, it is refused, with the key and the file",
			labels: map[string]string{"team": "a", "distro": "debian"},
			setup: func(spec *mocks.MockSpec) {
				agentOf()
				spec.EXPECT().Get(gomock.Any()).Return(file, uint64(4), nil)
			},
			status: codes.Unset,
			validateFunc: func(err error) {
				s.ErrorContains(err, "the cluster file sets the label distro of server1: change "+
					"it in the cluster file, then run osapi cluster apply (rule hand_labels)")
			},
		},
		{
			name:         "when the request has no labels, it passes with no read",
			setup:        func(*mocks.MockSpec) {},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:   "when the agent is not there, it passes, and the handler answers 404",
			labels: map[string]string{"distro": "debian"},
			setup: func(*mocks.MockSpec) {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, missing())
			},
			status:       codes.Unset,
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:   "when the agent cannot be read, it is refused",
			labels: map[string]string{"team": "a"},
			setup: func(*mocks.MockSpec) {
				s.jobs.EXPECT().GetAgent(gomock.Any(), "server1").Return(nil, errBoom)
			},
			status: codes.Error,
			validateFunc: func(err error) {
				s.ErrorContains(err, "the controller could not read the agent or the Cluster spec")
			},
		},
		{
			name:   "when the spec cannot be read, it is refused",
			labels: map[string]string{"team": "a"},
			setup: func(spec *mocks.MockSpec) {
				agentOf()
				spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), errBoom)
			},
			status: codes.Error,
			validateFunc: func(err error) {
				s.ErrorContains(err, "the controller could not read the agent or the Cluster spec")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			spec := mocks.NewMockSpec(s.ctrl)
			tc.setup(spec)
			d := s.deps()
			d.Spec = spec
			validation.RegisterLookup(validation.RuleHandLabels, agent.RefuseFileLabels(d))
			defer validation.RegisterLookup(validation.RuleHandLabels, nil)
			previous, recorder := otel.GetTracerProvider(), tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			// The check is a child span of the request.
			request, _ := otel.Tracer("test").Start(s.ctx, "request")
			err := validation.Check(request, agent.ConfigSetInput{
				Hostname: "server1", Body: agent.ConfigRequest{Labels: tc.labels},
			})

			tc.validateFunc(err)
			var checks []sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "validate.hand_labels" {
					checks = append(checks, sp)
				}
			}
			if tc.labels == nil {
				s.Empty(checks)

				return
			}
			s.Require().Len(checks, 1)
			s.Equal(tc.status, checks[0].Status().Code)
		})
	}
}
