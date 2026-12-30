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

package initsys_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
)

type ResourcesPublicTestSuite struct {
	suite.Suite
}

func TestResourcesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ResourcesPublicTestSuite))
}

func (s *ResourcesPublicTestSuite) TestResourceNames() {
	tests := []struct {
		name         string
		validateFunc func(got []string)
	}{
		{
			name: "when the allowlist is read, it has the resource directives in order, and no directive of what a unit runs",
			validateFunc: func(got []string) {
				s.Equal([]string{
					"CPUWeight", "IOWeight", "LogRateLimitBurst", "LogRateLimitIntervalSec",
					"MemoryHigh", "MemoryLow", "MemoryMax", "MemoryMin", "MemorySwapMax",
					"StartupCPUWeight", "StartupIOWeight", "TasksMax",
				}, got)
				s.NotContains(got, "ExecStart")
				s.NotContains(got, "Environment")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(initsys.ResourceNames())
		})
	}
}

func (s *ResourcesPublicTestSuite) TestProblem() {
	tests := []struct {
		name         string
		d            initsys.Directives
		validateFunc func(string)
	}{
		{
			name: "when the map is empty, there is no problem",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when each directive has a value of its kind, as YAML and JSON give them, there is no problem",
			d: initsys.Directives{
				"MemoryHigh": "512M", "memorymax": "50%", "MemoryLow": 1048576,
				"MemorySwapMax": "infinity", "CPUWeight": 1, "IOWeight": float64(10000),
				"TasksMax": "infinity", "StartupCPUWeight": "100",
				"LogRateLimitIntervalSec": "30s", "LogRateLimitBurst": 1000,
			},
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when a directive is not in the allowlist, it is refused with the directives that it takes",
			d:    initsys.Directives{"ExecStart": "/bin/sh"},
			validateFunc: func(got string) {
				s.Equal("ExecStart is not a resource directive that osapi takes; give one of "+
					strings.Join(initsys.ResourceNames(), ", "), got)
			},
		},
		{
			name: "when a value has a line break, it is refused, as it adds a line to the unit",
			d:    initsys.Directives{"MemoryHigh": "1G\nUser=root"},
			validateFunc: func(got string) {
				s.Equal(
					"the value of MemoryHigh has a line break, which adds a line to the unit",
					got,
				)
			},
		},
		{
			name: "when a value has a carriage return, it is refused",
			d:    initsys.Directives{"CPUWeight": "100\r"},
			validateFunc: func(got string) {
				s.Equal(
					"the value of CPUWeight has a line break, which adds a line to the unit",
					got,
				)
			},
		},
		{
			name: "when a value is not a text or a whole number of zero or more, it is refused",
			d: initsys.Directives{
				"TasksMax": true, "CPUWeight": -1, "IOWeight": 1.5, "MemoryHigh": []any{"1G"},
			},
			validateFunc: func(got string) {
				s.Equal("the value of CPUWeight is not a text or a whole number of zero or more; "+
					"the value of IOWeight is not a text or a whole number of zero or more; "+
					"the value of MemoryHigh is not a text or a whole number of zero or more; "+
					"the value of TasksMax is not a text or a whole number of zero or more", got)
			},
		},
		{
			name: "when a size is not a size, a percent of 100 or less, or infinity, it is refused",
			d:    initsys.Directives{"MemoryHigh": "1GB", "MemoryMax": "101%"},
			validateFunc: func(got string) {
				s.Equal(
					"MemoryHigh=1GB is not a size in bytes, with K, M, G or T, a percent of the memory, "+
						"such as 50%, or infinity; MemoryMax=101% is not a size in bytes, with K, M, G or T, "+
						"a percent of the memory, such as 50%, or infinity",
					got,
				)
			},
		},
		{
			name: "when a weight is out of 1 to 10000, it is refused",
			d:    initsys.Directives{"CPUWeight": 0, "IOWeight": "10001"},
			validateFunc: func(got string) {
				s.Equal(
					"CPUWeight=0 is not a weight from 1 to 10000; IOWeight=10001 is not a weight from 1 to 10000",
					got,
				)
			},
		},
		{
			name: "when a count of tasks is a percent, or a count is infinity, it is refused",
			d:    initsys.Directives{"TasksMax": "10%", "LogRateLimitBurst": "infinity"},
			validateFunc: func(got string) {
				s.Equal(
					"LogRateLimitBurst=infinity is not a count; TasksMax=10% is not a count of tasks, or infinity",
					got,
				)
			},
		},
		{
			name: "when a time has a unit that the allowlist does not take, it is refused",
			d:    initsys.Directives{"LogRateLimitIntervalSec": "1w"},
			validateFunc: func(got string) {
				s.Equal(
					"LogRateLimitIntervalSec=1w is not a time in seconds, or a number with us, ms, s, min "+
						"or h, such as 30s",
					got,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.d.Problem())
		})
	}
}

func (s *ResourcesPublicTestSuite) TestLines() {
	tests := []struct {
		name         string
		d            initsys.Directives
		validateFunc func([]string)
	}{
		{
			name: "when the map is empty, there are no lines",
			validateFunc: func(got []string) {
				s.NotNil(got)
				s.Empty(got)
			},
		},
		{
			name: "when the map has directives in lower case, each line has the name that systemd gives it, in order",
			d: initsys.Directives{
				"memoryhigh": "512M", "cpuweight": 100, "tasksmax": float64(64),
			},
			validateFunc: func(got []string) {
				s.Equal([]string{"CPUWeight=100", "MemoryHigh=512M", "TasksMax=64"}, got)
			},
		},
		{
			name: "when a number is an int64 or a uint64, as a decoder can give it, the line has it",
			d: initsys.Directives{
				"TasksMax": int64(64), "MemoryHigh": uint64(1 << 30),
			},
			validateFunc: func(got []string) {
				s.Equal([]string{"MemoryHigh=1073741824", "TasksMax=64"}, got)
			},
		},
		{
			name: "when a directive is refused, it has no line",
			d: initsys.Directives{
				"User":       "root",
				"MemoryHigh": "1G\nUser=root",
				"IOWeight":   200,
			},
			validateFunc: func(got []string) {
				s.Equal([]string{"IOWeight=200"}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.d.Lines())
		})
	}
}
