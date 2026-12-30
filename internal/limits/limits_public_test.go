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
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type LimitsPublicTestSuite struct {
	suite.Suite
}

func TestLimitsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LimitsPublicTestSuite))
}

func (s *LimitsPublicTestSuite) TestRead() {
	const path = "/var/lib/osapi/nats/limits.json"
	tests := []struct {
		name string
		// data is the file at path, and dir whether path is a directory.
		data         string
		dir          bool
		validateFunc func([]job.Limit, error)
	}{
		{
			name: "when the install wrote the limits, they are the limits of the file",
			data: `[{"unit":"osapi-nats.service","directive":"MemoryHigh","set":"512M",` +
				`"read":"536870912"},{"unit":"osapi-work.slice","directive":"TasksMax",` +
				`"set":"64","read":"64","differs":"the host has no pids controller"}]`,
			validateFunc: func(got []job.Limit, err error) {
				s.Require().NoError(err)
				s.Equal([]job.Limit{
					{
						Unit:      "osapi-nats.service",
						Directive: "MemoryHigh",
						Set:       "512M",
						Read:      "536870912",
					},
					{
						Unit: "osapi-work.slice", Directive: "TasksMax", Set: "64", Read: "64",
						Differs: "the host has no pids controller",
					},
				}, got)
			},
		},
		{
			name: "when the host has no file, there are none and no error",
			validateFunc: func(got []job.Limit, err error) {
				s.NoError(err)
				s.Nil(got)
			},
		},
		{
			name: "when the file does not parse, it is the error",
			data: "{",
			validateFunc: func(got []job.Limit, err error) {
				s.ErrorContains(err, "read the limits "+path+": unexpected end of JSON input")
				s.Nil(got)
			},
		},
		{
			name: "when the file does not read, it is the error",
			dir:  true,
			validateFunc: func(got []job.Limit, err error) {
				s.ErrorContains(err, "read the limits: ")
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(filepath.Dir(path), 0o755))
			if tc.dir {
				s.Require().NoError(fs.MkdirAll(path, 0o755))
			}
			if tc.data != "" {
				s.Require().NoError(fs.WriteFile(path, []byte(tc.data), 0o600))
			}
			tc.validateFunc(limits.Read(fs, path))
		})
	}
}

func (s *LimitsPublicTestSuite) TestUnapplied() {
	maps := map[string]int{
		"agent.resources.systemd":        2,
		"agent.broker.resources.systemd": 1,
		"nats.resources.systemd":         0,
	}
	tests := []struct {
		name         string
		goos         string
		maps         map[string]int
		validateFunc func([]string)
	}{
		{
			name: "when the host has no systemd, each key that sets a directive has no effect, in order",
			goos: "darwin",
			maps: maps,
			validateFunc: func(got []string) {
				s.Equal([]string{"agent.broker.resources.systemd", "agent.resources.systemd"}, got)
			},
		},
		{
			name: "when the host is Linux, which has systemd, each key has its effect",
			goos: "linux",
			maps: maps,
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
		{
			name: "when no key sets a directive, there are none",
			goos: "darwin",
			maps: map[string]int{"agent.resources.systemd": 0},
			validateFunc: func(got []string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(limits.Unapplied(tc.goos, tc.maps))
		})
	}
}

func (s *LimitsPublicTestSuite) TestCondition() {
	then := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		limits       []job.Limit
		readErr      error
		unapplied    []string
		prev         []job.Condition
		validateFunc func(job.Condition)
	}{
		{
			name: "when each limit applies, the condition is false",
			limits: []job.Limit{
				{Unit: "osapi-agent.service", Directive: "CPUWeight", Set: "1", Read: "1"},
			},
			validateFunc: func(c job.Condition) {
				s.Equal(types.ConditionLimitsDiffer, c.Type)
				s.False(c.Status)
				s.Empty(c.Reason)
			},
		},
		{
			name: "when limits differ or a key has no systemd, the condition names each one",
			limits: []job.Limit{
				{
					Unit:      "osapi-agent.service",
					Directive: "MemoryHigh",
					Differs:   "set 1G, read infinity",
				},
				{
					Unit:      "osapi-work.slice",
					Directive: "IOWeight",
					Differs:   "the host has no io controller",
				},
				{Unit: "osapi-work.slice", Directive: "TasksMax"},
			},
			unapplied: []string{"agent.resources.systemd"},
			validateFunc: func(c job.Condition) {
				s.True(c.Status)
				s.Equal("osapi-agent.service MemoryHigh: set 1G, read infinity; "+
					"osapi-work.slice IOWeight: the host has no io controller; "+
					"the host has no systemd, so agent.resources.systemd sets no limit", c.Reason)
			},
		},
		{
			name:    "when the limits do not read, the condition names the error",
			readErr: errors.New("read the limits: permission denied"),
			validateFunc: func(c job.Condition) {
				s.True(c.Status)
				s.Equal("read the limits: permission denied", c.Reason)
			},
		},
		{
			name:   "when the status is the one of the last registration, it keeps the time of its change",
			limits: []job.Limit{{Unit: "u", Directive: "d", Differs: "x"}},
			prev: []job.Condition{
				{Type: types.ConditionDiskPressure, Status: true},
				{Type: types.ConditionLimitsDiffer, Status: true, LastTransitionTime: then},
			},
			validateFunc: func(c job.Condition) {
				s.Equal(then, c.LastTransitionTime)
			},
		},
		{
			name: "when the status changed, the time is now",
			prev: []job.Condition{
				{Type: types.ConditionLimitsDiffer, Status: true, LastTransitionTime: then},
			},
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
				s.True(c.LastTransitionTime.After(then))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(limits.Condition(tc.limits, tc.readErr, tc.unapplied, tc.prev))
		})
	}
}

func (s *LimitsPublicTestSuite) TestNear() {
	then := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	nats := []job.Limit{
		{Unit: "osapi-nats.service", Directive: "MemoryHigh", Set: "1G", Read: "1000"},
		{Unit: "osapi-nats.service", Directive: "MemoryMax", Set: "infinity", Read: "infinity"},
		{Unit: "osapi-nats.service", Directive: "TasksMax", Set: "512", Read: "512"},
		{Unit: "osapi-work.slice", Directive: "MemoryHigh", Set: "1", Read: "1"},
		{Unit: "osapi-nats.service", Directive: "MemoryLow", Set: "1", Read: "1"},
		{Unit: "osapi-agent.service", Directive: "MemoryMax", Set: "1G", Read: ""},
		{Unit: "osapi-agent.service", Directive: "MemoryMax", Set: "0", Read: "0"},
	}
	stall := func(avg60 float64) *cgroup.PressureResource {
		return &cgroup.PressureResource{Some: &cgroup.Stall{Avg60: avg60}}
	}
	tests := []struct {
		name         string
		limits       []job.Limit
		rss          int64
		percent      int
		pressure     *cgroup.Pressure
		threshold    int
		prev         []job.Condition
		validateFunc func(job.Condition)
	}{
		{
			name:    "when the RSS is at the percent of MemoryHigh of the unit, it is near the cap",
			limits:  nats,
			rss:     950,
			percent: 90,
			validateFunc: func(c job.Condition) {
				s.Equal(types.ConditionLimitsNear, c.Type)
				s.True(c.Status)
				s.Equal("osapi-nats.service: RSS 950 bytes is 95% of MemoryHigh 1000 bytes, "+
					"at or over 90%", c.Reason)
			},
		},
		{
			name:    "when the RSS is under the percent, a slice, infinity and a value that is not read are no cap",
			limits:  nats,
			rss:     800,
			percent: 90,
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
				s.Empty(c.Reason)
			},
		},
		{
			name:    "when the percent is 0, the RSS is not checked",
			limits:  nats,
			rss:     5000,
			percent: 0,
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
			},
		},
		{
			name:    "when the RSS does not read, it is not checked",
			limits:  nats,
			percent: 90,
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
			},
		},
		{
			name: "when a pressure of the host is at the threshold, the condition names each such one",
			pressure: &cgroup.Pressure{
				CPU: stall(5), Memory: stall(31.2), IO: stall(20),
			},
			threshold: 20,
			validateFunc: func(c job.Condition) {
				s.True(c.Status)
				s.Equal("memory pressure some avg60 31.20%, at or over 20%; "+
					"io pressure some avg60 20.00%, at or over 20%", c.Reason)
			},
		},
		{
			name:      "when a resource has no PSI or no some line, it is not checked",
			pressure:  &cgroup.Pressure{CPU: &cgroup.PressureResource{}},
			threshold: 20,
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
			},
		},
		{
			name:      "when the threshold is 0, the pressure is not checked",
			pressure:  &cgroup.Pressure{Memory: stall(90)},
			threshold: 0,
			validateFunc: func(c job.Condition) {
				s.False(c.Status)
			},
		},
		{
			name:    "when the status is the one of the last registration, it keeps the time of its change",
			limits:  nats,
			rss:     999,
			percent: 90,
			prev: []job.Condition{
				{Type: types.ConditionLimitsDiffer, Status: true},
				{Type: types.ConditionLimitsNear, Status: true, LastTransitionTime: then},
			},
			validateFunc: func(c job.Condition) {
				s.Equal(then, c.LastTransitionTime)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(limits.Near(
				tc.limits, tc.rss, tc.percent, tc.pressure, tc.threshold, tc.prev,
			))
		})
	}
}

func (s *LimitsPublicTestSuite) TestValue() {
	isNumber := func(want float64) func(float64, bool) {
		return func(got float64, ok bool) {
			s.True(ok)
			s.Equal(want, got)
		}
	}
	noNumber := func(_ float64, ok bool) {
		s.False(ok)
	}
	tests := []struct {
		name         string
		read         string
		validateFunc func(float64, bool)
	}{
		{
			name:         "when the read is bytes, it is them",
			read:         "536870912",
			validateFunc: isNumber(536870912),
		},
		{
			name:         "when the read is infinity, it is +Inf",
			read:         "infinity",
			validateFunc: isNumber(math.Inf(1)),
		},
		{
			name:         "when the read is a time, it is its seconds",
			read:         "1min 30s",
			validateFunc: isNumber(90),
		},
		{
			name:         "when the read is a time in ms, it is its seconds",
			read:         "500ms",
			validateFunc: isNumber(0.5),
		},
		{name: "when the read is empty, it is no number", read: "", validateFunc: noNumber},
		{name: "when the read is no number, it is none", read: "[not set]", validateFunc: noNumber},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(limits.Value(job.Limit{Read: tc.read}))
		})
	}
}
