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

package cluster_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster/mocks"
)

// The machine IDs of the hosts of the spec of the tests.
const (
	controllerID = "eccbc87e4b5ce2fe28308fd9f2a7baf3"
	agentID      = "d530664edc1c431eb5ef1e9dfd6617a5"
)

// spec has a host of the controller and a host of an agent, with a binary
// of each platform.
var spec = clusterspec.Spec{
	URL:     "https://ops.example.com",
	Version: "0.3.0",
	Binaries: []clusterspec.Binary{
		{Platform: clusterspec.PlatformLinuxAMD64, Object: "osapi-0.3.0-linux-amd64", SHA256: "a1"},
		{Platform: clusterspec.PlatformLinuxARM64, Object: "osapi-0.3.0-linux-arm64", SHA256: "b2"},
	},
	Config: clusterspec.Config{
		NATS:       map[string]string{"nats.server.port": "4222"},
		Controller: map[string]string{"controller.api.job_timeout": "5m"},
		Agent:      map[string]string{"agent.max_jobs": "8"},
	},
	Hosts: []clusterspec.Host{
		{
			Address: "192.0.2.10", MachineID: controllerID,
			Roles: []clusterspec.HostRole{
				clusterspec.RoleAgent, clusterspec.RoleController, clusterspec.RoleNATS,
			},
		},
		{
			Address: "192.0.2.11", MachineID: agentID,
			Roles:   []clusterspec.HostRole{clusterspec.RoleAgent},
			Labels:  map[string]string{"group": "web"},
			Enabled: []string{"package", "install"},
		},
	},
}

type ReconcilePublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	spec    *mocks.MockSpec
	agents  *mocks.MockAgents
	install *mocks.MockInstaller
}

func (s *ReconcilePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.spec = mocks.NewMockSpec(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.install = mocks.NewMockInstaller(s.ctrl)
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		key          string
		setup        func()
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the agent of the host is admitted, it runs install update with the input of the host",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
					MachineID:    agentID,
					Verified:     true,
					AgentVersion: "0.3.0",
					Architecture: "x86_64",
				}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Labels:     map[string]string{"group": "web"},
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]string{"agent.max_jobs": "8"},
				}).Return(nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name: "when the install fails, it is the error, for a retry",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: true, AgentVersion: "0.3.0"}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(errors.New("the fix failed on web-01"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-01")
			},
		},
		{
			name: "when the host has no agent in the registry, it runs again after a minute",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(time.Minute, res.RequeueAfter)
			},
		},
		{
			name: "when the agent of the host is not admitted, it runs again after a minute",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: false}, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(time.Minute, res.RequeueAfter)
			},
		},
		{
			name: "when the registry cannot be read, it is the error",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
			},
		},
		{
			name: "when the spec does not name the machine, the key goes: the first build removes " +
				"nothing from the host",
			key: "c4ca4238a0b923820dcc509a6f75849b",
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true}, res)
			},
		},
		{
			name: "when the key names no host with an agent, such as an external host, the key goes",
			key:  "",
			setup: func() {
				external := spec
				external.Hosts = []clusterspec.Host{{Address: "hub.example.com", External: true}}
				s.spec.EXPECT().Get(gomock.Any()).Return(external, uint64(3), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true}, res)
			},
		},
		{
			name: "when the controller has no spec, the key goes",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), clusterspec.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true}, res)
			},
		},
		{
			name: "when the spec cannot be read, it is the error",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), errors.New("no NATS"))
			},
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(cluster.Reconcile(context.Background(),
				cluster.Deps{Spec: s.spec, Agents: s.agents, Install: s.install},
				reconciler.Request{Key: tc.key}))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestInput() {
	tests := []struct {
		name  string
		host  clusterspec.Host
		agent job.AgentInfo
		want  install.UpdateInput
	}{
		{
			name:  "when the host has the controller, the input has each component and the URL",
			host:  spec.Hosts[0],
			agent: job.AgentInfo{AgentVersion: "0.3.0", Architecture: "aarch64"},
			want: install.UpdateInput{
				Components:     []install.Part{install.NATS, install.Controller, install.Agent},
				Binary:         install.Binary,
				URL:            "https://ops.example.com",
				Privileged:     []string{"install"},
				Managed:        true,
				NATSKeys:       map[string]string{"nats.server.port": "4222"},
				ControllerKeys: map[string]string{"controller.api.job_timeout": "5m"},
				AgentKeys:      map[string]string{"agent.max_jobs": "8"},
			},
		},
		{
			name:  "when the agent reports another version, the input has the binary of its platform",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "aarch64"},
			want: install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Labels:     map[string]string{"group": "web"},
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]string{"agent.max_jobs": "8"},
				Object:     "osapi-0.3.0-linux-arm64",
				SHA256:     "b2",
			},
		},
		{
			name:  "when the agent is arm64 by its Go name, the binary is linux/arm64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "arm64"},
			want: install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Labels:     map[string]string{"group": "web"},
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]string{"agent.max_jobs": "8"},
				Object:     "osapi-0.3.0-linux-arm64",
				SHA256:     "b2",
			},
		},
		{
			name:  "when the platform of the agent has no binary, the input has no upgrade",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "riscv64"},
			want: install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Labels:     map[string]string{"group": "web"},
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]string{"agent.max_jobs": "8"},
			},
		},
		{
			name:  "when the agent is amd64 by its Go name, the binary is linux/amd64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "amd64"},
			want: install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Labels:     map[string]string{"group": "web"},
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]string{"agent.max_jobs": "8"},
				Object:     "osapi-0.3.0-linux-amd64",
				SHA256:     "a1",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, cluster.Input(spec, tc.host, tc.agent))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestSources() {
	data, _ := json.Marshal(spec)
	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "when the spec changes, it maps to each machine ID that it names",
			got:  cluster.Hosts("spec", data),
			want: []string{controllerID, agentID},
		},
		{
			name: "when the host of the controller is external, the spec maps only to the agents",
			got: cluster.Hosts("spec", []byte(`{"hosts":[{"address":"hub.example.com",`+
				`"external":true,"roles":["nats","controller"]},{"machine_id":"`+agentID+`"}]}`)),
			want: []string{agentID},
		},
		{
			name: "when the spec is deleted, it maps to none",
			got:  cluster.Hosts("spec", nil),
		},
		{
			name: "when an agent is admitted, it maps to its machine ID",
			got:  cluster.Accepted("accepted."+agentID, nil),
			want: []string{agentID},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.got)
		})
	}
}

func (s *ReconcilePublicTestSuite) TestInstall() {
	tests := []struct {
		name string
	}{
		{name: "when the request has no reconciler, the fix refuses it, and sends no job"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := cluster.Install{}.Update(context.Background(),
				reconciler.Request{Key: agentID}, agentID, install.UpdateInput{})

			s.ErrorIs(err, reconciler.ErrDeps)
		})
	}
}

func (s *ReconcilePublicTestSuite) TestReconciler() {
	tests := []struct {
		name string
	}{
		{name: "when it is read, it is a leader of 4 workers that may run install update"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := cluster.Reconciler
			s.Equal("Cluster", d.Kind)
			s.Equal(4, d.Workers)
			s.Equal(time.Hour, d.Resync)
			s.Contains(d.Allows, install.Behavior.Permission("write"))
			s.Empty(reconciler.Validate(d))
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
