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

package limits

import (
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"

	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Host is the resource limits of the components of one host, with the use
// of their slice and the pressure of the host, as the API shows them (ADR
// 0050). The API computes each value, so the CLI and the UI show the same.
type Host struct {
	_ struct{} `schema:"HostLimits"`

	Applies        bool        `json:"applies"                   doc:"Whether systemd and cgroups limit the components of the host. False on a host with no cgroups and no systemd, such as macOS."`
	Reason         string      `json:"reason,omitempty"          doc:"Why the limits do not apply on the host, such as the host has no cgroups: its service manager is launchd. On a systemd host with no cgroup facts, why no_effect, the slice and the pressure are absent."`
	CgroupVersion  string      `json:"cgroup_version,omitempty"  doc:"The cgroup version of the host: v1, v2 or hybrid."                                                                                                                                                       label:"cgroup version"  example:"v2"`
	SystemdVersion int         `json:"systemd_version,omitempty" doc:"The version of systemd of the host."                                                                                                                                                                     label:"systemd version" example:"255"`
	Directives     []Directive `json:"directives,omitempty"      doc:"Each resource directive of each component on the host, as the install wrote it and as systemd read it back."`
	Slice          *SliceUse   `json:"slice,omitempty"           doc:"The use of osapi.slice, which holds each component, from the cgroup facts of the host. Absent when the host has no such slice."`
	Pressure       []Pressure  `json:"pressure,omitempty"        doc:"The pressure stall information (PSI) of the host, for each resource. Absent on a kernel with no PSI."`
}

// Directive is one resource directive of a unit of a component on the
// host, with why it has no effect there.
type Directive struct {
	_ struct{} `schema:"LimitDirective"`

	Component string `json:"component"           doc:"The component of the unit: agent, broker, controller or nats."                                                                                                        example:"nats"`
	Unit      string `json:"unit"                doc:"The unit, such as osapi-nats.service, or osapi-work.slice for the broker."                                                                                            example:"osapi-nats.service"`
	Directive string `json:"directive"           doc:"The resource directive of systemd."                                                                                                                                   example:"MemoryHigh"`
	Set       string `json:"set"                 doc:"The value in the unit."                                                                                                                                               example:"1G"`
	Read      string `json:"read,omitempty"      doc:"The value that systemctl show read back after the restart. Absent when the systemd of the host does not have the directive."                                          example:"1073741824"`
	Differs   string `json:"differs,omitempty"   doc:"Why systemd does not apply the value as set, such as the host has no memory controller."`
	NoEffect  string `json:"no_effect,omitempty" doc:"Why the directive has no effect on the host, from its cgroup facts, such as a directive of cgroup v2 on cgroup v1, or IOWeight on a disk with no BFQ and no io.cost."                              label:"No effect"`
}

// SliceUse is the use of one systemd slice, from the cgroup facts of the
// host. A value that the host does not give is absent.
type SliceUse struct {
	Name          string   `json:"name"                     doc:"The slice."                                                             example:"osapi.slice"`
	MemoryCurrent *uint64  `json:"memory_current,omitempty" doc:"The memory of the slice now, in bytes."                                 example:"734003200"   render:"bytes" label:"Memory"`
	MemoryPeak    *uint64  `json:"memory_peak,omitempty"    doc:"The most memory of the slice since it started, in bytes."               example:"1073741824"  render:"bytes" label:"Memory peak"`
	Tasks         *uint64  `json:"tasks,omitempty"          doc:"The tasks of the slice now. Absent when the pids controller is not on." example:"37"                         label:"Tasks"`
	CPUSeconds    *float64 `json:"cpu_seconds,omitempty"    doc:"The CPU time of the slice since it started, in seconds."                example:"5120.5"                     label:"CPU seconds"`
	IOReadBytes   uint64   `json:"io_read_bytes"            doc:"The bytes that the slice read, on all disks."                           example:"10485760"    render:"bytes" label:"IO read"`
	IOWriteBytes  uint64   `json:"io_write_bytes"           doc:"The bytes that the slice wrote, on all disks."                          example:"524288000"   render:"bytes" label:"IO write"`
}

// Pressure is the pressure stall information of one resource of the host:
// the percent of the time that a task stalled.
type Pressure struct {
	_ struct{} `schema:"HostPressure"`

	Resource  string   `json:"resource"             doc:"The resource: cpu, memory or io."                                                                                            example:"memory"`
	SomeAvg10 float64  `json:"some_avg10"           doc:"The percent of the last 10 seconds in which at least one task stalled on the resource."                                      example:"0.5"    label:"Some 10s"`
	SomeAvg60 float64  `json:"some_avg60"           doc:"The percent of the last 60 seconds in which at least one task stalled on the resource."                                      example:"0.2"    label:"Some 60s"`
	FullAvg60 *float64 `json:"full_avg60,omitempty" doc:"The percent of the last 60 seconds in which each task that was not idle stalled. A kernel before 5.13 has none for the CPU." example:"0.1"    label:"Full 60s"`
}

// HostCondition is a condition of the limits that holds now on a host, with
// the component that has it.
type HostCondition struct {
	_ struct{} `schema:"LimitCondition"`

	Component string              `json:"component"        doc:"The component that has the condition: agent, controller or nats." example:"nats"`
	Type      types.ConditionType `json:"type"             doc:"LimitsDiffer or LimitsNear."                                      example:"LimitsNear"`
	Reason    string              `json:"reason,omitempty" doc:"Why the condition holds, as the component reports it."`
}

// HostConditions is each condition of the limits, LimitsDiffer and
// LimitsNear, that holds now on the host with the machine ID machineID: of
// its agent, whose conditions are agent, then of each component of
// components on the host. The API gives them, so a list of the hosts finds
// a host whose NATS nears a cap, which the conditions of its agent do not
// have (ADR 0030).
func HostConditions(
	agent []job.Condition,
	components []job.ComponentRegistration,
	machineID string,
) []HostCondition {
	var out []HostCondition
	add := func(component string, conds []job.Condition) {
		for _, c := range conds {
			if c.Status &&
				(c.Type == types.ConditionLimitsDiffer || c.Type == types.ConditionLimitsNear) {
				out = append(
					out,
					HostCondition{Component: component, Type: c.Type, Reason: c.Reason},
				)
			}
		}
	}
	add("agent", agent)
	for _, c := range components {
		if machineID != "" && c.MachineID == machineID {
			add(c.Type, c.Conditions)
		}
	}

	return out
}

// componentOf is the component of a unit of osapi: broker for
// osapi-work.slice, and agent for osapi-agent.service.
func componentOf(
	unit string,
) string {
	if unit == initsys.WorkSlice {
		return "broker"
	}

	return strings.TrimSuffix(strings.TrimPrefix(unit, "osapi-"), ".service")
}

// Show is the limits of the host of the agent whose limits are agent, with
// the limits of each component of components with the machine ID
// machineID, and the cgroup facts cg of the host. serviceMgr is the service
// manager of the host, which the reason names when the host has no
// cgroups. systemd applies the directives also when the agent reports no
// cgroup facts, so a systemd host has limits that apply.
func Show(
	agent []job.Limit,
	components []job.ComponentRegistration,
	machineID string,
	cg *job.Cgroup,
	serviceMgr string,
) *Host {
	all := slices.Clone(agent)
	for _, c := range components {
		if machineID != "" && c.MachineID == machineID {
			all = append(all, c.Limits...)
		}
	}
	h := &Host{Applies: cg != nil || serviceMgr == "systemd"}
	for _, l := range all {
		h.Directives = append(h.Directives, Directive{
			Component: componentOf(l.Unit), Unit: l.Unit, Directive: l.Directive,
			Set: l.Set, Read: l.Read, Differs: l.Differs, NoEffect: NoEffect(l, cg),
		})
	}
	switch {
	case cg == nil && serviceMgr == "systemd":
		h.Reason = "the agent reports no cgroup facts: agent.facts.disabled can leave out cgroup"
	case cg == nil && serviceMgr != "":
		h.Reason = "the host has no cgroups: its service manager is " + serviceMgr
	case cg == nil:
		h.Reason = "the host has no cgroups"
	default:
		h.CgroupVersion, h.SystemdVersion = cg.Version, cg.SystemdVersion
		h.Slice = sliceUse(initsys.Slice, cg.Slices)
		h.Pressure = pressureOf(cg.Pressure)
	}

	return h
}

// sliceUse is the use of the slice name in slices, the sum of its IO on
// each device, or nil when slices has no such slice.
func sliceUse(
	name string,
	slices map[string]cgroup.Slice,
) *SliceUse {
	s, ok := slices[name]
	if !ok {
		return nil
	}
	u := &SliceUse{
		Name: name, MemoryCurrent: s.MemoryCurrent, MemoryPeak: s.MemoryPeak, Tasks: s.PidsCurrent,
	}
	if s.CPUUsageUsec != nil {
		sec := float64(*s.CPUUsageUsec) / 1e6
		u.CPUSeconds = &sec
	}
	for _, io := range s.IO {
		u.IOReadBytes += io.RBytes
		u.IOWriteBytes += io.WBytes
	}

	return u
}

// pressureOf is each resource of p that the kernel reports, or nil with no
// PSI.
func pressureOf(
	p *cgroup.Pressure,
) []Pressure {
	if p == nil {
		return nil
	}
	var out []Pressure
	for _, r := range []struct {
		name string
		res  *cgroup.PressureResource
	}{{"cpu", p.CPU}, {"memory", p.Memory}, {"io", p.IO}} {
		if r.res == nil || r.res.Some == nil {
			continue
		}
		row := Pressure{Resource: r.name, SomeAvg10: r.res.Some.Avg10, SomeAvg60: r.res.Some.Avg60}
		if r.res.Full != nil {
			row.FullAvg60 = &r.res.Full.Avg60
		}
		out = append(out, row)
	}

	return out
}

// v2Only are the directives that only cgroup v2 has. On cgroup v1, systemd
// applies MemoryMax, CPUWeight and IOWeight as MemoryLimit, CPUShares and
// BlockIOWeight, and these have nothing to apply as.
var v2Only = []string{"MemoryMin", "MemoryLow", "MemoryHigh", "MemorySwapMax"}

// ioWeights are the directives that only the BFQ scheduler or io.cost
// apply.
var ioWeights = []string{"IOWeight", "StartupIOWeight"}

// virtualDisks are the prefixes of the disks with no scheduler of their
// own: a loop device, a RAM disk, a device mapper, a RAID, a CD-ROM.
var virtualDisks = []string{"loop", "ram", "zram", "dm-", "md", "sr"}

// NoEffect is why l has no effect on the host of cg: systemd takes it, and
// the kernel does nothing with it. It is "" when l has an effect, when it
// differs, which Differs says, and when the host has no cgroup facts.
func NoEffect(
	l job.Limit,
	cg *job.Cgroup,
) string {
	if l.Differs != "" || cg == nil {
		return ""
	}
	switch {
	case slices.Contains(v2Only, l.Directive) && cg.Version != "v2":
		return fmt.Sprintf("cgroup %s has no %s: it needs cgroup v2", cg.Version, l.Directive)
	case slices.Contains(ioWeights, l.Directive):
		var off []string
		for name, sched := range cg.Schedulers {
			virtual := slices.ContainsFunc(virtualDisks, func(p string) bool {
				return strings.HasPrefix(name, p)
			})
			if !virtual && sched != "bfq" && !slices.Contains(cg.IOCostDisks, name) {
				off = append(off, name+" has the scheduler "+sched)
			}
		}
		if len(off) == 0 {
			return ""
		}
		slices.Sort(off)

		return strings.Join(off, ", ") + ": " + l.Directive + " needs BFQ or io.cost"
	}

	return ""
}
