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

package limits_test

import (
	"context"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ShowPublicTestSuite struct {
	suite.Suite
}

func TestShowPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ShowPublicTestSuite))
}

// systemd255 is the systemctl --version of an Ubuntu 24.04 host.
const systemd255 = "systemd 255 (255.4-1ubuntu8)\n+PAM +AUDIT default-hierarchy=unified\n"

// v2Host is the cgroup fact that gohai reads on a cgroup v2 host with
// osapi.slice and PSI.
func (s *ShowPublicTestSuite) v2Host() *job.Cgroup {
	psi := "some avg10=1.50 avg60=0.75 avg300=0.25 total=1200\n" +
		"full avg10=0.50 avg60=0.25 avg300=0.10 total=400\n"
	src := gohaitest.Linux(s.T(), map[string]string{
		"/sys/fs/cgroup/cgroup.controllers":         "cpu io memory pids\n",
		"/sys/fs/cgroup/osapi.slice/cpu.stat":       "user_usec 40\nusage_usec 4200000\n",
		"/sys/fs/cgroup/osapi.slice/memory.current": "4096\n",
		"/sys/fs/cgroup/osapi.slice/pids.current":   "37\n",
		"/sys/fs/cgroup/osapi.slice/memory.peak":    "8192\n",
		"/sys/fs/cgroup/osapi.slice/io.stat": "8:0 rbytes=1 wbytes=2 rios=3 wios=4\n" +
			"253:0 rbytes=10 wbytes=20 rios=3 wios=4\n",
		"/sys/fs/cgroup/system.slice/memory.current": "1\n",
		"/proc/pressure/cpu":                         "some avg10=2.00 avg60=1.00 avg300=0.50 total=9\n",
		"/proc/pressure/memory":                      psi,
	}, map[string]string{"systemctl --version": systemd255})
	info, err := cgroup.Key.Collect(context.Background(), src, nil)
	s.Require().NoError(err)

	return &job.Cgroup{Info: *info, Schedulers: map[string]string{"vda": "bfq"}}
}

// v1Host is the cgroup fact that gohai reads on a RHEL 8 host with cgroup
// v1.
func (s *ShowPublicTestSuite) v1Host() *job.Cgroup {
	src := gohaitest.Linux(s.T(), map[string]string{
		"/proc/cgroups": "#subsys_name\thierarchy\tnum_cgroups\tenabled\n" +
			"cpu\t2\t64\t1\ncpuacct\t2\t64\t1\nblkio\t9\t64\t1\nmemory\t3\t92\t1\npids\t8\t69\t1\n",
	}, map[string]string{"systemctl --version": "systemd 239 (239-74.el8_8)\n"})
	info, err := cgroup.Key.Collect(context.Background(), src, nil)
	s.Require().NoError(err)

	return &job.Cgroup{Info: *info, Schedulers: map[string]string{"sda": "bfq"}}
}

func (s *ShowPublicTestSuite) TestShow() {
	agentLimits := []job.Limit{
		{Unit: "osapi-agent.service", Directive: "MemoryHigh", Set: "512M", Read: "536870912"},
		{Unit: "osapi-work.slice", Directive: "TasksMax", Set: "512", Read: "512"},
	}
	components := []job.ComponentRegistration{
		{Type: "nats", MachineID: "m-1", Limits: []job.Limit{
			{Unit: "osapi-nats.service", Directive: "MemoryMax", Set: "1G", Read: "1073741824"},
		}},
		{Type: "controller", MachineID: "m-2", Limits: []job.Limit{
			{Unit: "osapi-controller.service", Directive: "CPUWeight", Set: "100", Read: "100"},
		}},
	}
	tests := []struct {
		name         string
		machineID    string
		cg           func() *job.Cgroup
		serviceMgr   string
		validateFunc func(*limits.Host)
	}{
		{
			name:      "when a v2 host has NATS, its directives, the use of osapi.slice and the PSI are there",
			machineID: "m-1",
			cg:        s.v2Host,
			validateFunc: func(h *limits.Host) {
				s.True(h.Applies)
				s.Empty(h.Reason)
				s.Equal("v2", h.CgroupVersion)
				s.Equal(255, h.SystemdVersion)
				s.Equal([]limits.Directive{
					{
						Component: "agent", Unit: "osapi-agent.service", Directive: "MemoryHigh",
						Set: "512M", Read: "536870912",
					},
					{
						Component: "broker", Unit: "osapi-work.slice", Directive: "TasksMax",
						Set: "512", Read: "512",
					},
					{
						Component: "nats", Unit: "osapi-nats.service", Directive: "MemoryMax",
						Set: "1G", Read: "1073741824",
					},
				}, h.Directives)
				s.Equal(&limits.SliceUse{
					Name: "osapi.slice", MemoryCurrent: new(uint64(4096)),
					MemoryPeak: new(uint64(8192)), Tasks: new(uint64(37)), CPUSeconds: new(4.2),
					IOReadBytes: 11, IOWriteBytes: 22,
				}, h.Slice)
				s.Equal([]limits.Pressure{
					{Resource: "cpu", SomeAvg10: 2, SomeAvg60: 1},
					{Resource: "memory", SomeAvg10: 1.5, SomeAvg60: 0.75, FullAvg60: new(0.25)},
				}, h.Pressure)
			},
		},
		{
			name:      "when a v1 host has no osapi.slice and no PSI, the limits apply with no use",
			machineID: "m-9",
			cg:        s.v1Host,
			validateFunc: func(h *limits.Host) {
				s.True(h.Applies)
				s.Equal("v1", h.CgroupVersion)
				s.Equal(239, h.SystemdVersion)
				s.Len(h.Directives, 2)
				s.Equal("cgroup v1 has no MemoryHigh: it needs cgroup v2", h.Directives[0].NoEffect)
				s.Nil(h.Slice)
				s.Nil(h.Pressure)
			},
		},
		{
			name:       "when a macOS host has no cgroups, the limits do not apply, with the reason",
			cg:         func() *job.Cgroup { return nil },
			serviceMgr: "launchd",
			validateFunc: func(h *limits.Host) {
				s.Equal(&limits.Host{
					Reason: "the host has no cgroups: its service manager is launchd",
				}, h)
			},
		},
		{
			name:       "when a systemd host reports no cgroup facts, the directives apply, and the reason names the key that leaves them out",
			machineID:  "m-1",
			cg:         func() *job.Cgroup { return nil },
			serviceMgr: "systemd",
			validateFunc: func(h *limits.Host) {
				s.True(h.Applies)
				s.Equal(
					"the agent reports no cgroup facts: agent.facts.disabled can leave out cgroup",
					h.Reason,
				)
				s.Len(h.Directives, 3)
				for _, d := range h.Directives {
					s.Empty(d.NoEffect)
				}
				s.Empty(h.CgroupVersion)
				s.Nil(h.Slice)
			},
		},
		{
			name: "when the host has no facts at all, the reason says that it has no cgroups",
			cg:   func() *job.Cgroup { return nil },
			validateFunc: func(h *limits.Host) {
				s.Equal("the host has no cgroups", h.Reason)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var agent []job.Limit
			if tt.machineID != "" {
				agent = agentLimits
			}
			tt.validateFunc(limits.Show(agent, components, tt.machineID, tt.cg(), tt.serviceMgr))
		})
	}
}

func (s *ShowPublicTestSuite) TestHostConditions() {
	near := job.Condition{Type: types.ConditionLimitsNear, Status: true, Reason: "MemoryHigh"}
	differs := job.Condition{Type: types.ConditionLimitsDiffer, Status: true, Reason: "CPUWeight"}
	tests := []struct {
		name         string
		agent        []job.Condition
		components   []job.ComponentRegistration
		machineID    string
		validateFunc func([]limits.HostCondition)
	}{
		{
			name: "when the agent and a NATS server on the host hold a condition of the limits, each is in the list",
			agent: []job.Condition{
				differs,
				{Type: types.ConditionHighLoad, Status: true},
				{Type: types.ConditionLimitsNear, Status: false},
			},
			components: []job.ComponentRegistration{
				{Type: "nats", MachineID: "m-1", Conditions: []job.Condition{near}},
				{Type: "controller", MachineID: "m-2", Conditions: []job.Condition{near}},
			},
			machineID: "m-1",
			validateFunc: func(got []limits.HostCondition) {
				s.Equal([]limits.HostCondition{
					{Component: "agent", Type: types.ConditionLimitsDiffer, Reason: "CPUWeight"},
					{Component: "nats", Type: types.ConditionLimitsNear, Reason: "MemoryHigh"},
				}, got)
			},
		},
		{
			name: "when the agent has no machine ID, no component is on its host",
			components: []job.ComponentRegistration{
				{Type: "nats", Conditions: []job.Condition{near}},
			},
			validateFunc: func(got []limits.HostCondition) {
				s.Nil(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(limits.HostConditions(tt.agent, tt.components, tt.machineID))
		})
	}
}

func (s *ShowPublicTestSuite) TestNoEffect() {
	tests := []struct {
		name         string
		limit        job.Limit
		cg           func() *job.Cgroup
		validateFunc func(string)
	}{
		{
			name:  "when a directive of cgroup v2 is on a v1 host, it has no effect",
			limit: job.Limit{Directive: "MemoryLow", Set: "64M", Read: "67108864"},
			cg:    s.v1Host,
			validateFunc: func(got string) {
				s.Equal("cgroup v1 has no MemoryLow: it needs cgroup v2", got)
			},
		},
		{
			name:  "when a directive of cgroup v2 is on a hybrid host, it has no effect",
			limit: job.Limit{Directive: "MemorySwapMax", Set: "0", Read: "0"},
			cg: func() *job.Cgroup {
				return &job.Cgroup{Info: cgroup.Info{Version: "hybrid"}}
			},
			validateFunc: func(got string) {
				s.Equal("cgroup hybrid has no MemorySwapMax: it needs cgroup v2", got)
			},
		},
		{
			name:  "when MemoryMax is on a v1 host, systemd applies it as MemoryLimit",
			limit: job.Limit{Directive: "MemoryMax", Set: "1G", Read: "1073741824"},
			cg:    s.v1Host,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:  "when MemoryHigh is on a v2 host, it has an effect",
			limit: job.Limit{Directive: "MemoryHigh", Set: "1G", Read: "1073741824"},
			cg:    s.v2Host,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:  "when IOWeight is on disks with no BFQ, it names each such disk, and skips a virtual one",
			limit: job.Limit{Directive: "IOWeight", Set: "200", Read: "200"},
			cg: func() *job.Cgroup {
				cg := s.v2Host()
				cg.Schedulers = map[string]string{
					"vdb": "none", "vda": "mq-deadline", "nvme0n1": "bfq",
					"loop0": "none", "dm-0": "none",
				}

				return cg
			},
			validateFunc: func(got string) {
				s.Equal("vda has the scheduler mq-deadline, vdb has the scheduler none: "+
					"IOWeight needs BFQ or io.cost", got)
			},
		},
		{
			name:  "when IOWeight is on a disk with no BFQ and with io.cost, it has an effect there",
			limit: job.Limit{Directive: "IOWeight", Set: "200", Read: "200"},
			cg: func() *job.Cgroup {
				cg := s.v2Host()
				cg.Schedulers = map[string]string{"vda": "mq-deadline", "vdb": "none"}
				cg.IOCostDisks = []string{"vda"}

				return cg
			},
			validateFunc: func(got string) {
				s.Equal("vdb has the scheduler none: IOWeight needs BFQ or io.cost", got)
			},
		},
		{
			name:  "when StartupIOWeight is on a host whose each disk has BFQ, it has an effect",
			limit: job.Limit{Directive: "StartupIOWeight", Set: "200", Read: "200"},
			cg:    s.v2Host,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when a directive differs, differs says why, and it has no no_effect",
			limit: job.Limit{
				Directive: "MemoryHigh", Set: "1G", Differs: "the host has no memory controller",
			},
			cg: s.v1Host,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:  "when the host has no cgroup facts, nothing is known",
			limit: job.Limit{Directive: "MemoryHigh", Set: "1G", Read: "1073741824"},
			cg:    func() *job.Cgroup { return nil },
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(limits.NoEffect(tt.limit, tt.cg()))
		})
	}
}
