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

package types

import (
	"strconv"
	"strings"
)

// Limits are the resource limits of a workload that a behavior deploys,
// such as a schedule or a container. They name no runtime: each provider
// maps them, a unit of systemd to its resource directives and docker to
// the HostConfig of the container. Thus a new runtime adds a mapping and
// no new input. An empty field sets no limit.
type Limits struct {
	// Memory is the most memory of the workload, such as 512M.
	Memory string `json:"memory,omitempty" validate:"omitempty,limit_size" doc:"The most memory, such as 512M, with K, M, G or T; the kernel stops the workload above it" prefix:"memory="`
	// MemoryReservation is the memory that the kernel keeps for the
	// workload when the host is short of memory, such as 256M.
	MemoryReservation string `json:"memory_reservation,omitempty" validate:"omitempty,limit_size,limit_reserve" doc:"The memory that the kernel keeps for the workload when the host is short of memory, such as 256M" prefix:"memory_reservation="`
	// CPUs is the most CPUs of the workload, such as 1.5.
	CPUs string `json:"cpus,omitempty" validate:"omitempty,limit_cpus" doc:"The most CPUs, such as 1.5, with at most two decimals" prefix:"cpus="`
	// CPUWeight is the share of the CPU of the workload against the other
	// workloads, from 1 to 10000.
	CPUWeight int `json:"cpu_weight,omitempty" validate:"omitempty,min=1,max=10000" doc:"The share of the CPU against the other workloads, from 1 to 10000; the kernel gives each workload 100" prefix:"cpu_weight="`
	// Tasks is the most processes and threads of the workload.
	Tasks int `json:"tasks,omitempty" validate:"omitempty,min=1" doc:"The most processes and threads" prefix:"tasks="`
	// IOWeight is the share of the disks of the workload against the other
	// workloads, from 1 to 10000.
	IOWeight int `json:"io_weight,omitempty" validate:"omitempty,min=1,max=10000" doc:"The share of the disks against the other workloads, from 1 to 10000; the kernel gives each workload 100" prefix:"io_weight="`
}

// Systemd are the lines of l in the [Service] section of a unit, in the
// order of the fields: MemoryMax, MemoryLow, CPUQuota, CPUWeight, TasksMax
// and IOWeight. CPUQuota is a percent of one CPU, so 1.5 CPUs is 150%.
func (l Limits) Systemd() []string {
	var lines []string
	add := func(directive, value string) {
		if value != "" && value != "0" {
			lines = append(lines, directive+"="+value)
		}
	}
	add("MemoryMax", l.Memory)
	add("MemoryLow", l.MemoryReservation)
	if l.CPUs != "" {
		add("CPUQuota", strconv.Itoa(CPUPercent(l.CPUs))+"%")
	}
	add("CPUWeight", strconv.Itoa(l.CPUWeight))
	add("TasksMax", strconv.Itoa(l.Tasks))
	add("IOWeight", strconv.Itoa(l.IOWeight))

	return lines
}

// SystemdLimits are the limits that the resource directives of unit give,
// the inverse of Systemd: MemoryMax, MemoryLow, CPUQuota, CPUWeight,
// TasksMax and IOWeight. A size keeps the form of the unit, such as 50%,
// and a value that is not a number, such as infinity, sets no count.
func SystemdLimits(
	unit string,
) Limits {
	var l Limits
	for _, line := range strings.Split(unit, "\n") {
		key, value, _ := strings.Cut(line, "=")
		value = strings.TrimSpace(value)
		//nolint:errcheck // a value that is not a number, such as infinity, sets no count
		n, _ := strconv.Atoi(value)
		switch strings.TrimSpace(key) {
		case "MemoryMax":
			l.Memory = value
		case "MemoryLow":
			l.MemoryReservation = value
		case "CPUQuota":
			if p, err := strconv.Atoi(strings.TrimSuffix(value, "%")); err == nil && p > 0 {
				l.CPUs = strconv.FormatFloat(float64(p)/100, 'f', -1, 64)
			}
		case "CPUWeight":
			l.CPUWeight = n
		case "TasksMax":
			l.Tasks = n
		case "IOWeight":
			l.IOWeight = n
		}
	}

	return l
}

// CPUPercent is cpus, such as 1.5, as a whole percent of one CPU, such as
// 150, or 0 when cpus is not a number with at most two decimals.
func CPUPercent(
	cpus string,
) int {
	whole, frac, _ := strings.Cut(cpus, ".")
	if whole == "" || len(frac) > 2 {
		return 0
	}
	n, err := strconv.Atoi(whole + (frac + "00")[:2])
	if err != nil || n < 0 || strings.ContainsAny(cpus, "+-") {
		return 0
	}

	return n
}
