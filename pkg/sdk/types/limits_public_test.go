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

package types_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type LimitsPublicTestSuite struct {
	suite.Suite
}

func (s *LimitsPublicTestSuite) TestSystemd() {
	tests := []struct {
		name         string
		limits       types.Limits
		validateFunc func(lines []string)
	}{
		{
			name: "when each limit is given, each is a directive, in the order of the fields",
			limits: types.Limits{
				Memory: "512M", MemoryReservation: "256M", CPUs: "1.5",
				CPUWeight: 200, Tasks: 64, IOWeight: 50,
			},
			validateFunc: func(lines []string) {
				s.Equal([]string{
					"MemoryMax=512M", "MemoryLow=256M", "CPUQuota=150%",
					"CPUWeight=200", "TasksMax=64", "IOWeight=50",
				}, lines)
			},
		},
		{
			name:   "when only the CPUs are given, the quota is a percent of one CPU",
			limits: types.Limits{CPUs: "0.25"},
			validateFunc: func(lines []string) {
				s.Equal([]string{"CPUQuota=25%"}, lines)
			},
		},
		{
			name:   "when no limit is given, there is no directive",
			limits: types.Limits{},
			validateFunc: func(lines []string) {
				s.Empty(lines)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.limits.Systemd())
		})
	}
}

func (s *LimitsPublicTestSuite) TestSystemdLimits() {
	tests := []struct {
		name         string
		unit         string
		validateFunc func(l types.Limits)
	}{
		{
			name: "when a unit has each directive, it gives each limit, the inverse of Systemd",
			unit: "[Service]\nExecStart=/bin/app\nMemoryMax=512M\nMemoryLow = 256M\n" +
				"CPUQuota=150%\nCPUWeight=200\nTasksMax=64\nIOWeight=50\n",
			validateFunc: func(l types.Limits) {
				s.Equal(types.Limits{
					Memory: "512M", MemoryReservation: "256M", CPUs: "1.5",
					CPUWeight: 200, Tasks: 64, IOWeight: 50,
				}, l)
				s.Equal(l, types.SystemdLimits(strings.Join(l.Systemd(), "\n")))
			},
		},
		{
			name: "when a value is not a number, it keeps a size and sets no count",
			unit: "MemoryMax=50%\nTasksMax=infinity\nCPUQuota=lots\nCPUWeight=idle\n",
			validateFunc: func(l types.Limits) {
				s.Equal(types.Limits{Memory: "50%"}, l)
			},
		},
		{
			name: "when a unit has no directive, it gives no limit",
			unit: "[Service]\nExecStart=/bin/app\n",
			validateFunc: func(l types.Limits) {
				s.Zero(l)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(types.SystemdLimits(tc.unit))
		})
	}
}

func (s *LimitsPublicTestSuite) TestCPUPercent() {
	tests := []struct {
		name         string
		cpus         string
		validateFunc func(percent int)
	}{
		{
			name:         "when a whole count, it is 100 for each CPU",
			cpus:         "2",
			validateFunc: func(percent int) { s.Equal(200, percent) },
		},
		{
			name:         "when one decimal, it is tens of a percent",
			cpus:         "1.5",
			validateFunc: func(percent int) { s.Equal(150, percent) },
		},
		{
			name:         "when two decimals, it is a whole percent",
			cpus:         "0.05",
			validateFunc: func(percent int) { s.Equal(5, percent) },
		},
		{
			name:         "when three decimals, it is 0",
			cpus:         "0.125",
			validateFunc: func(percent int) { s.Zero(percent) },
		},
		{
			name:         "when no whole part, it is 0",
			cpus:         ".5",
			validateFunc: func(percent int) { s.Zero(percent) },
		},
		{
			name:         "when a sign, it is 0",
			cpus:         "+1",
			validateFunc: func(percent int) { s.Zero(percent) },
		},
		{
			name:         "when not a number, it is 0",
			cpus:         "two",
			validateFunc: func(percent int) { s.Zero(percent) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(types.CPUPercent(tc.cpus))
		})
	}
}

func TestLimitsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LimitsPublicTestSuite))
}
