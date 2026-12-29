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

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The machine IDs of the hosts of the spec of the tests.
const (
	controllerID = "eccbc87e4b5ce2fe28308fd9f2a7baf3"
	agentID      = "d530664edc1c431eb5ef1e9dfd6617a5"
	leavingID    = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46"
)

// spec has a host of the controller, a host of an agent and a host that
// leaves, with a binary of each platform.
var spec = clusterspec.Spec{
	URL:     "https://ops.example.com",
	Version: "0.3.0",
	Binaries: []clusterspec.Binary{
		{Platform: clusterspec.PlatformLinuxAMD64, Object: "osapi-0.3.0-linux-amd64", SHA256: "a1"},
		{Platform: clusterspec.PlatformLinuxARM64, Object: "osapi-0.3.0-linux-arm64", SHA256: "b2"},
	},
	Config: clusterspec.Config{
		NATS:       map[string]any{"nats.server.port": 4222},
		Controller: map[string]any{"controller.api.job_timeout": "5m"},
		Agent:      map[string]any{"agent.max_jobs": 8},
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
		{
			Address: "192.0.2.12", MachineID: leavingID,
			Roles:  []clusterspec.HostRole{clusterspec.RoleAgent},
			Remove: true,
		},
	},
}

// split is spec with NATS on the first host and the controller on the second.
func split() clusterspec.Spec {
	sp := spec
	sp.Hosts = []clusterspec.Host{
		{
			Address: "192.0.2.10", MachineID: controllerID,
			Roles: []clusterspec.HostRole{clusterspec.RoleNATS, clusterspec.RoleAgent},
		},
		{
			Address: "192.0.2.11", MachineID: agentID,
			Roles: []clusterspec.HostRole{clusterspec.RoleController, clusterspec.RoleAgent},
		},
	}

	return sp
}

type ReconcilePublicTestSuite struct {
	suite.Suite

	ctrl      *gomock.Controller
	spec      *mocks.MockSpec
	agents    *mocks.MockAgents
	install   *mocks.MockInstaller
	admission *mocks.MockAdmission
}

func (s *ReconcilePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.spec = mocks.NewMockSpec(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
	s.install = mocks.NewMockInstaller(s.ctrl)
	s.admission = mocks.NewMockAdmission(s.ctrl)
	cluster.SetRestartWait(50*time.Millisecond, time.Millisecond)
}

func (s *ReconcilePublicTestSuite) TearDownSubTest() {
	cluster.ResetRestartWait()
}

// leaving makes the spec name the host that leaves, and the admission give
// its record in state, or err.
func (s *ReconcilePublicTestSuite) leaving(
	state types.AdmissionState,
	err error,
) {
	s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
	s.admission.EXPECT().Get(gomock.Any(), leavingID).Return(admission.Record{State: state}, err)
}

// online makes the registry give the agent of the host that leaves.
func (s *ReconcilePublicTestSuite) online() {
	s.agents.EXPECT().GetAgent(gomock.Any(), leavingID).Return(&job.AgentInfo{Verified: true}, nil)
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	written := time.Date(2026, 12, 20, 12, 54, 4, 0, time.UTC)
	// update expects install update with object and sum, from the spec that was
	// written then.
	update := func(object string, sum string) func() {
		return func() {
			sp := spec
			sp.Written = written
			s.spec.EXPECT().Get(gomock.Any()).Return(sp, uint64(3), nil)
			s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
				Return(&job.AgentInfo{Verified: true, Architecture: "x86_64"}, nil)
			s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, install.UpdateInput{
				Components: []install.Part{install.Agent},
				Binary:     install.Binary,
				Privileged: []string{"package", "install"},
				Managed:    true,
				AgentKeys:  map[string]any{"agent.max_jobs": 8},
				Object:     object,
				SHA256:     sum,
			}).Return(reconciler.Fixed{}, nil)
		}
	}
	// alone expects install update with no binary on the host key of split, whose
	// agent has version.
	alone := func(key string, version string) func() {
		return func() {
			sp := split()
			sp.Written = written
			s.spec.EXPECT().Get(gomock.Any()).Return(sp, uint64(3), nil)
			s.agents.EXPECT().GetAgent(gomock.Any(), key).Return(&job.AgentInfo{
				Verified: true, AgentVersion: version, Architecture: "x86_64",
			}, nil)
			s.install.EXPECT().Update(gomock.Any(), gomock.Any(), key, gomock.Any()).
				DoAndReturn(func(
					_ context.Context, _ reconciler.Request, _ string, in install.UpdateInput,
				) (reconciler.Fixed, error) {
					s.Empty(in.Object)
					s.Empty(in.SHA256)

					return reconciler.Fixed{}, nil
				})
		}
	}
	// restarted is the row of an update that started the services of names again.
	restarted := func(names ...any) reconciler.Fixed {
		return reconciler.Fixed{Results: []map[string]any{
			{"hostname": "web-02", "status": "ok", "restarted": names},
		}}
	}
	tests := []struct {
		name string
		key  string
		// build is the binary of the controller.
		build        cluster.Build
		setup        func()
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the controller was installed after the spec, it sends no binary of the spec",
			key:  agentID,
			build: cluster.Build{
				SHA256: "c3", Installed: written.Add(time.Minute),
			},
			setup: update("", ""),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					Note: "no upgrade: the controller is newer than the spec", Revision: 3,
				}, res)
			},
		},
		{
			name: "when the spec upgraded the controller, it sends the binary to the other hosts",
			key:  agentID,
			build: cluster.Build{
				SHA256: "b2", Installed: written.Add(time.Minute),
			},
			setup: update("osapi-0.3.0-linux-amd64", "a1"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the spec came after the controller, it sends the binary of the spec",
			key:  agentID,
			build: cluster.Build{
				SHA256: "c3", Installed: written.Add(-time.Minute),
			},
			setup: update("osapi-0.3.0-linux-amd64", "a1"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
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
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-amd64",
					SHA256:     "a1",
				}).Return(reconciler.Fixed{}, nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name:  "when the host has only nats and the version of the spec, it is done",
			key:   controllerID,
			setup: alone(controllerID, "0.3.0"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name:  "when the host has only nats and a different version, the error names apply",
			key:   controllerID,
			setup: alone(controllerID, "0.2.9"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "the host runs osapi 0.2.9, and the spec has 0.3.0: "+
					"run osapi cluster apply")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name:  "when the host has only the controller and a different version, the error names apply",
			key:   agentID,
			setup: alone(agentID, "0.2.9"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorContains(err, "run osapi cluster apply")
			},
		},
		{
			name:  "when apply is at work on two hosts, a different version is no error",
			key:   controllerID,
			build: cluster.Build{SHA256: "c3", Installed: written.Add(time.Minute)},
			setup: alone(controllerID, "0.4.0"),
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(cluster.NoteNewer, res.Note)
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
					Return(reconciler.Fixed{}, errors.New("the fix failed on web-01"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-01")
				s.Equal(uint64(3), res.Revision)
			},
		},
		{
			name: "when the update restarts the agent, it is done when the registry has the new process",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				old := &job.AgentInfo{Verified: true, AgentVersion: "0.3.0", StartedAt: written}
				gomock.InOrder(
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(old, nil),
					s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
						Return(restarted(install.Service(install.Agent)), nil),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(old, nil),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(nil, job.ErrNotFound),
					s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
						Verified: true, AgentVersion: "0.3.0", StartedAt: written.Add(time.Minute),
					}, nil),
				)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
			},
		},
		{
			name: "when the restarted agent does not start again, it is the error, for a retry",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).Return(&job.AgentInfo{
					Verified: true, AgentVersion: "0.3.0", StartedAt: written,
				}, nil).MinTimes(2)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Agent)), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the agent did not start again in ")
				s.ErrorIs(err, context.DeadlineExceeded)
				s.Equal(uint64(3), res.Revision)
			},
		},
		{
			name: "when the update restarts only the controller, it does not wait for the agent",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), agentID).
					Return(&job.AgentInfo{Verified: true, AgentVersion: "0.3.0"}, nil)
				s.install.EXPECT().Update(gomock.Any(), gomock.Any(), agentID, gomock.Any()).
					Return(restarted(install.Service(install.Controller)), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Revision: 3}, res)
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
			name: "when the spec does not name the machine, the key goes, and the host keeps osapi",
			key:  "c4ca4238a0b923820dcc509a6f75849b",
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true, Revision: 3}, res)
			},
		},
		{
			name: "when the controller has no spec, the key goes",
			key:  agentID,
			setup: func() {
				s.spec.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Forget: true}, res)
			},
		},
		{
			name: "when a host leaves and its agent answers, it removes osapi, and then the record",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				gomock.InOrder(
					s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID,
						install.DeleteInput{
							Components: []install.Part{
								install.NATS, install.Controller, install.Agent,
							},
							Purge: true,
						}).Return(nil),
					s.admission.EXPECT().
						DeleteBy(gomock.Any(), internalreconciler.Lookup(cluster.Reconciler.Name()).Principal(), leavingID).
						Return(nil),
				)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name:  "when a host that leaves has no admission record, it is removed",
			key:   leavingID,
			setup: func() { s.leaving("", admission.ErrNotFound) },
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name:  "when the agent of a host that leaves is revoked, it is removed",
			key:   leavingID,
			setup: func() { s.leaving(types.AdmissionRevoked, nil) },
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{Note: "removed", Revision: 3}, res)
			},
		},
		{
			name: "when a host that leaves does not answer, its removal is pending, each minute",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.agents.EXPECT().GetAgent(gomock.Any(), leavingID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{
					RequeueAfter: time.Minute, Note: "pending removal", Revision: 3,
				}, res)
			},
		},
		{
			name:  "when the record of a host that leaves cannot be read, it is the error",
			key:   leavingID,
			setup: func() { s.leaving("", errors.New("no NATS")) },
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the agent of a host that leaves cannot be read, it is the error",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.agents.EXPECT().
					GetAgent(gomock.Any(), leavingID).
					Return(nil, errors.New("no NATS"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the uninstall of a host that leaves fails, its record stays",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(errors.New("the fix failed on web-02"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-02")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when the record of a host that leaves cannot be deleted, it is the error",
			key:  leavingID,
			setup: func() {
				s.leaving(types.AdmissionAdmitted, nil)
				s.online()
				s.install.EXPECT().
					Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(nil)
				s.admission.EXPECT().DeleteBy(gomock.Any(), gomock.Any(), leavingID).
					Return(errors.New("no NATS"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "no NATS")
				s.Equal("pending removal", res.Note)
			},
		},
		{
			name: "when an admitted host that leaves asked again, osapi is removed from it first",
			key:  leavingID,
			setup: func() {
				// What Watcher.Get gives: the merge of accepted.<id> and pending.<id>.
				r := admission.Merge([]admission.Record{
					{MachineID: leavingID, State: types.AdmissionAdmitted, Fingerprint: "SHA256:a"},
					{MachineID: leavingID, State: types.AdmissionPending, Fingerprint: "SHA256:b"},
				})
				s.spec.EXPECT().Get(gomock.Any()).Return(spec, uint64(3), nil)
				s.admission.EXPECT().Get(gomock.Any(), leavingID).Return(r, nil)
				s.online()
				s.install.EXPECT().Delete(gomock.Any(), gomock.Any(), leavingID, gomock.Any()).
					Return(errors.New("the fix failed on web-02"))
			},
			validateFunc: func(res reconciler.Result, err error) {
				s.ErrorContains(err, "the fix failed on web-02")
				s.Equal("pending removal", res.Note)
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
				cluster.Deps{
					Spec: s.spec, Agents: s.agents, Install: s.install, Admission: s.admission,
					Build: tc.build,
				},
				reconciler.Request{Key: tc.key}))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestBuildOf() {
	installed := time.Date(2026, 12, 20, 12, 52, 54, 0, time.UTC)
	tests := []struct {
		name    string
		path    string
		want    cluster.Build
		wantErr string
	}{
		{
			name: "when the binary is there, it is its SHA-256 and the time of its install",
			path: install.Binary,
			want: cluster.Build{
				SHA256:    "282721ce79a6517f6c85b31c7b3bbdbaab1122e21c2fb82f562333838d6756c9",
				Installed: installed,
			},
		},
		{
			name:    "when the binary is not there, it is the error",
			path:    "/gone",
			wantErr: "read the binary of the controller",
		},
		{
			name:    "when the binary cannot be read, it is the error",
			path:    "/usr/local/bin",
			wantErr: "read the binary of the controller",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
			s.Require().NoError(fs.WriteFile(install.Binary, []byte("osapi 1.1.0"), 0o755))
			s.Require().NoError(fs.Chtimes(install.Binary, installed, installed))

			got, err := cluster.BuildOf(fs, tc.path)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Zero(got)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want.SHA256, got.SHA256)
			s.True(tc.want.Installed.Equal(got.Installed))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestInput() {
	// unsigned is the spec of a development build.
	unsigned := spec
	unsigned.AllowUnsigned = true
	tests := []struct {
		name         string
		spec         *clusterspec.Spec
		host         clusterspec.Host
		agent        job.AgentInfo
		validateFunc func(got install.UpdateInput)
	}{
		{
			// The agent reports the version of the spec, but an earlier job can
			// still put an older binary on the host.
			name:  "when the host has the controller, the input has each component, the URL and the binary",
			host:  spec.Hosts[0],
			agent: job.AgentInfo{AgentVersion: "0.3.0", Architecture: "aarch64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components:     []install.Part{install.NATS, install.Controller, install.Agent},
					Binary:         install.Binary,
					URL:            "https://ops.example.com",
					Privileged:     []string{"install"},
					Managed:        true,
					NATSKeys:       map[string]any{"nats.server.port": 4222},
					ControllerKeys: map[string]any{"controller.api.job_timeout": "5m"},
					AgentKeys:      map[string]any{"agent.max_jobs": 8},
					Object:         "osapi-0.3.0-linux-arm64",
					SHA256:         "b2",
				}, got)
			},
		},
		{
			name:  "when the agent is arm64 as uname names it, the binary is linux/arm64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "aarch64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-arm64",
					SHA256:     "b2",
				}, got)
			},
		},
		{
			name:  "when the agent is arm64 by its Go name, the binary is linux/arm64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "arm64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-arm64",
					SHA256:     "b2",
				}, got)
			},
		},
		{
			name:  "when the platform of the agent has no binary, the input has no upgrade",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "riscv64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
				}, got)
			},
		},
		{
			name:  "when the agent is amd64 by its Go name, the binary is linux/amd64",
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(install.UpdateInput{
					Components: []install.Part{install.Agent},
					Binary:     install.Binary,
					Privileged: []string{"package", "install"},
					Managed:    true,
					AgentKeys:  map[string]any{"agent.max_jobs": 8},
					Object:     "osapi-0.3.0-linux-amd64",
					SHA256:     "a1",
				}, got)
			},
		},
		{
			name: "when the host has its own config, a key of the host replaces the key of the spec",
			host: func() clusterspec.Host {
				h := spec.Hosts[1]
				h.Config = clusterspec.Config{Agent: map[string]any{
					"agent.max_jobs": 16, "agent.facts.disabled": []any{"docker"},
				}}

				return h
			}(),
			agent: job.AgentInfo{AgentVersion: "0.3.0", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal(map[string]any{
					"agent.max_jobs": 16, "agent.facts.disabled": []any{"docker"},
				}, got.AgentKeys)
				s.Equal(map[string]any{"agent.max_jobs": 8}, spec.Config.Agent)
			},
		},
		{
			name:  "when the spec allows a development build, the binary has allow_unsigned",
			spec:  &unsigned,
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "amd64"},
			validateFunc: func(got install.UpdateInput) {
				s.Equal("osapi-0.3.0-linux-amd64", got.Object)
				s.True(got.AllowUnsigned)
			},
		},
		{
			name: "when the spec allows a development build and the platform has no binary, " +
				"the input has no upgrade",
			spec:  &unsigned,
			host:  spec.Hosts[1],
			agent: job.AgentInfo{AgentVersion: "0.2.9", Architecture: "riscv64"},
			validateFunc: func(got install.UpdateInput) {
				s.Empty(got.Object)
				s.False(got.AllowUnsigned)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sp := spec
			if tc.spec != nil {
				sp = *tc.spec
			}

			tc.validateFunc(cluster.Input(sp, tc.host, tc.agent))
		})
	}
}

func (s *ReconcilePublicTestSuite) TestSources() {
	data, err := json.Marshal(spec)
	s.Require().NoError(err)
	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "when the spec changes, it maps to each machine ID that it names",
			got:  cluster.Hosts("spec", data),
			want: []string{controllerID, agentID, leavingID},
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
	ctx, r := context.Background(), reconciler.Request{Key: agentID}
	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "when the request of an update has no reconciler, the fix refuses it, and sends no job",
			run: func() error {
				_, err := cluster.Install{}.Update(ctx, r, agentID, install.UpdateInput{})

				return err
			},
		},
		{
			name: "when the request of a delete has no reconciler, the fix refuses it, and sends no job",
			run: func() error {
				return cluster.Install{}.Delete(ctx, r, agentID, install.DeleteInput{})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.ErrorIs(tc.run(), internalreconciler.ErrDeps)
		})
	}
}

func (s *ReconcilePublicTestSuite) TestReconciler() {
	tests := []struct {
		name string
	}{
		{name: "when it is read, it is a leader of 4 workers that may run install"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := internalreconciler.Lookup(cluster.Reconciler.Name())
			s.Equal("Cluster", d.Kind)
			s.Equal(4, d.Workers)
			s.Equal(time.Hour, d.Resync)
			s.Contains(
				d.Allows,
				behavior.Lookup(install.Behavior.Name()).Permission("write"),
			)
			s.Empty(internalreconciler.Validate(d))
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}
