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
	"encoding/json"
	"errors"
	"slices"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/services"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	dockerMocks "github.com/osapi-io/osapi/internal/behaviors/container/docker/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// events records the timeline events that the agent writes.
func (s *AgentPublicTestSuite) events() *[]string {
	var got []string
	s.mockJobClient.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _, event, msg string, _ job.Actor) error {
			got = append(got, event+": "+msg)
			return nil
		}).
		AnyTimes()

	return &got
}

// previous is a NATS client whose bucket holds v under each key, or none.
func (s *AgentPublicTestSuite) previous(v any) *agentMocks.MockNATSClient {
	nc := agentMocks.NewMockNATSClient(s.mockCtrl)
	if v == nil {
		nc.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, jetstream.ErrKeyNotFound).AnyTimes()

		return nc
	}
	data, err := json.Marshal(v)
	s.Require().NoError(err)
	entry := mocks.NewMockKeyValueEntry(s.mockCtrl)
	entry.EXPECT().Value().Return(data).AnyTimes()
	nc.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).Return(entry, nil).AnyTimes()

	return nc
}

func reg(os string, labels map[string]string, conds ...job.Condition) job.AgentRegistration {
	return job.AgentRegistration{
		MachineID: "m-1", Labels: labels, Conditions: conds,
		OSInfo: &host.Result{Distribution: "ubuntu", Version: os},
	}
}

func (s *AgentPublicTestSuite) TestNoteRegistration() {
	memory := job.Condition{Type: types.ConditionMemoryPressure, Status: true, Reason: "92% used"}
	tests := []struct {
		name     string
		previous any
		version  int
		regs     []job.AgentRegistration
		want     []string
	}{
		{
			name: "the first report with none before is the baseline",
			regs: []job.AgentRegistration{reg("24.04", nil, memory)},
		},
		{
			name:     "an OS upgrade against the report before the start",
			previous: reg("22.04", nil),
			regs:     []job.AgentRegistration{reg("24.04", nil)},
			want:     []string{"os_changed: ubuntu 22.04 → ubuntu 24.04"},
		},
		{
			name: "new labels from the agent's own config",
			regs: []job.AgentRegistration{
				reg("24.04", map[string]string{"group": "db"}),
				reg("24.04", map[string]string{"group": "web"}),
			},
			want: []string{"labels_changed: group=db → group=web"},
		},
		{
			name:     "new labels from the controller's config are config_applied's",
			version:  2,
			previous: reg("24.04", map[string]string{"group": "db"}),
			regs:     []job.AgentRegistration{reg("24.04", map[string]string{"group": "web"})},
		},
		{
			name:     "a condition starts and clears",
			previous: reg("24.04", nil),
			regs: []job.AgentRegistration{
				reg("24.04", nil, memory),
				reg("24.04", nil, job.Condition{Type: types.ConditionMemoryPressure}),
			},
			want: []string{
				"condition_started: MemoryPressure: 92% used",
				"condition_cleared: MemoryPressure",
			},
		},
		{
			name:     "a report with no OS keeps the OS",
			previous: reg("24.04", nil),
			regs:     []job.AgentRegistration{{MachineID: "m-1"}, reg("24.04", nil)},
		},
		{
			name:     "a previous report that is not JSON is no baseline",
			previous: "not a registration",
			regs:     []job.AgentRegistration{reg("24.04", nil, memory)},
		},
	}
	got := s.events()
	for _, tt := range tests {
		s.Run(tt.name, func() {
			*got = nil
			a := s.buildAgent()
			nc := s.previous(tt.previous)
			for _, r := range tt.regs {
				agent.ExportNoteRegistration(a, nc, "registry", tt.version, r)
			}
			s.Equal(tt.want, *got)
		})
	}

	s.Run("an agent with no registry bucket starts from its first report", func() {
		*got = nil
		a := s.buildAgent()
		agent.ExportNoteRegistration(a, nil, "", 0, reg("22.04", nil))
		agent.ExportNoteRegistration(a, nil, "", 0, reg("24.04", nil))
		s.Equal([]string{"os_changed: ubuntu 22.04 → ubuntu 24.04"}, *got)
	})
}

func factsOf(
	iface string,
	ip string,
) types.Facts {
	return types.Facts{
		PrimaryInterface: iface,
		Interfaces: []types.NetworkInterface{
			{Name: "lo", IPv4: "127.0.0.1"},
			{Name: iface, IPv4: ip},
		},
	}
}

func (s *AgentPublicTestSuite) TestNoteFacts() {
	tests := []struct {
		name     string
		previous any
		bucket   string
		facts    []types.Facts
		want     []string
	}{
		{
			name:     "a new address against the facts before the start",
			previous: factsOf("eth0", "192.0.2.5"),
			bucket:   "facts",
			facts:    []types.Facts{factsOf("eth0", "192.0.2.9")},
			want:     []string{"address_changed: eth0 192.0.2.5 → eth0 192.0.2.9"},
		},
		{
			name:   "the same address writes nothing",
			bucket: "facts",
			facts: []types.Facts{
				factsOf("eth0", "192.0.2.5"),
				factsOf("eth0", "192.0.2.5"),
			},
		},
		{
			name:   "facts with no primary address keep the address",
			bucket: "facts",
			facts: []types.Facts{
				factsOf(
					"eth0",
					"192.0.2.5",
				),
				{PrimaryInterface: "eth0"},
				factsOf("eth0", "192.0.2.5"),
			},
		},
		{
			name:     "previous facts that are not JSON are no baseline",
			previous: "not facts",
			bucket:   "facts",
			facts:    []types.Facts{factsOf("eth0", "192.0.2.5")},
		},
		{
			name:  "an agent with no facts bucket starts from its first facts",
			facts: []types.Facts{factsOf("eth0", "192.0.2.5"), factsOf("eth1", "192.0.2.6")},
			want:  []string{"address_changed: eth0 192.0.2.5 → eth1 192.0.2.6"},
		},
	}
	got := s.events()
	for _, tt := range tests {
		s.Run(tt.name, func() {
			*got = nil
			a := s.buildAgent()
			nc := s.previous(tt.previous)
			for _, f := range tt.facts {
				agent.ExportNoteFacts(a, nc, tt.bucket, "m-1", f)
			}
			s.Equal(tt.want, *got)
		})
	}
}

// read is one read of the workloads of a host: the units that gohai gives
// and the containers that the provider of docker gives, each with its error.
type read struct {
	units         *gohai.Facts
	unitsErr      error
	containers    []docker.Entry
	containersErr error
}

// killed is a read of the container web and the unit osapi-app.service,
// with each that kill names stopped for memory.
func killed(
	kill ...string,
) read {
	result := "exit-code"
	if slices.Contains(kill, "osapi-app") {
		result = "oom-kill"
	}

	return read{
		units: &gohai.Facts{Services: &services.Info{Services: []services.Service{
			{Name: "osapi-app", Kind: "service", State: "failed", Result: result},
		}}},
		containers: []docker.Entry{{Name: "web", OOMKilled: slices.Contains(kill, "web")}},
	}
}

// failedUnits is r with a read of the units whose status is status.
func failedUnits(
	r read,
	status gohai.Status,
) read {
	r.units = &gohai.Facts{Status: map[string]gohai.Status{"services": status}}

	return r
}

// failedContainers is r with a read of the containers that failed.
func failedContainers(
	r read,
) read {
	r.containers, r.containersErr = nil, errors.New("docker does not answer on this host")

	return r
}

func (s *AgentPublicTestSuite) TestNoteWorkloads() {
	tests := []struct {
		name string
		// noDocker is a host with no provider of docker.
		noDocker bool
		reads    []read
		want     []string
	}{
		{
			name:  "the first read is where the comparison starts",
			reads: []read{killed("web", "osapi-app")},
		},
		{
			name:  "a container that the kernel stops for memory is an event",
			reads: []read{killed(), killed("web")},
			want:  []string{"oom_killed: container web"},
		},
		{
			name:  "a unit whose run ends with oom-kill is an event",
			reads: []read{killed(), killed("osapi-app")},
			want:  []string{"oom_killed: unit osapi-app.service"},
		},
		{
			name:  "a workload that stays stopped is one event",
			reads: []read{killed(), killed("web", "osapi-app"), killed("web", "osapi-app")},
			want:  []string{"oom_killed: unit osapi-app.service", "oom_killed: container web"},
		},
		{
			name:  "a workload that runs again and is stopped again is two events",
			reads: []read{killed(), killed("web"), killed(), killed("web")},
			want:  []string{"oom_killed: container web", "oom_killed: container web"},
		},
		{
			name: "a read of docker that failed is no comparison",
			reads: []read{
				killed(), killed("web"), failedContainers(killed()), killed("web"),
			},
			want: []string{"oom_killed: container web"},
		},
		{
			name: "a read of docker in part, where docker inspect fails, is no comparison",
			reads: []read{
				killed(), killed("web"),
				{
					units:         killed().units,
					containers:    killed().containers,
					containersErr: behavior.Partial(errors.New("docker inspect: refused")),
				},
				killed("web"),
			},
			want: []string{"oom_killed: container web"},
		},
		{
			name:  "a read of docker that failed keeps the units",
			reads: []read{failedContainers(killed()), failedContainers(killed("osapi-app"))},
			want:  []string{"oom_killed: unit osapi-app.service"},
		},
		{
			name: "a read of the units that gave a part is no comparison",
			reads: []read{
				killed(), killed("osapi-app"), failedUnits(killed(), gohai.StatusPartial),
				killed("osapi-app"),
			},
			want: []string{"oom_killed: unit osapi-app.service"},
		},
		{
			name: "a read of the units that failed keeps the containers",
			reads: []read{
				failedUnits(killed(), gohai.StatusFailed),
				failedUnits(killed("web"), gohai.StatusFailed),
			},
			want: []string{"oom_killed: container web"},
		},
		{
			name: "a read of the units with an error is no comparison",
			reads: []read{
				killed(), killed("osapi-app"),
				{unitsErr: errors.New("refused"), containers: killed().containers},
				killed("osapi-app"),
			},
			want: []string{"oom_killed: unit osapi-app.service"},
		},
		{
			name:     "a host with no provider of docker compares the units",
			noDocker: true,
			reads:    []read{killed(), killed("osapi-app")},
			want:     []string{"oom_killed: unit osapi-app.service"},
		},
		{
			name:  "a host with no containers and no units has no event",
			reads: []read{{units: &gohai.Facts{}}, {units: &gohai.Facts{}}},
		},
	}
	got := s.events()
	for _, tt := range tests {
		s.Run(tt.name, func() {
			*got = nil
			a := s.buildAgent()
			containers := dockerMocks.NewMockProvider(s.mockCtrl)
			if !tt.noDocker {
				agent.SetContainers(a, containers)
			}
			for _, r := range tt.reads {
				agent.SetCollectUnitsFn(func(context.Context) (*gohai.Facts, error) {
					return r.units, r.unitsErr
				})
				if !tt.noDocker {
					containers.EXPECT().List(gomock.Any(), types.ContainerState("")).
						Return(r.containers, r.containersErr)
				}
				agent.ExportNoteWorkloads(a)
			}
			s.Equal(tt.want, *got)
		})
	}
}

func (s *AgentPublicTestSuite) TestCollectUnits() {
	tests := []struct {
		name         string
		newGohai     func(opts ...gohai.Option) (*gohai.Gohai, error)
		validateFunc func(f *gohai.Facts, err error)
	}{
		{
			name: "when gohai refuses its options, the read fails",
			newGohai: func(...gohai.Option) (*gohai.Gohai, error) {
				return nil, errors.New("refused")
			},
			validateFunc: func(f *gohai.Facts, err error) {
				s.EqualError(err, "refused")
				s.Nil(f)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetNewGohaiFn(tt.newGohai)
			tt.validateFunc(agent.ExportCollectUnits(context.Background()))
		})
	}
}
