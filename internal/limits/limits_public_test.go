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
	"runtime"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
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
	tests := []struct {
		name string
		maps map[string]int
		want []string
	}{
		{
			name: "when the host has no systemd, each key that sets a directive has no effect, in order",
			maps: map[string]int{
				"agent.resources.systemd":        2,
				"agent.broker.resources.systemd": 1,
				"nats.resources.systemd":         0,
			},
			want: []string{"agent.broker.resources.systemd", "agent.resources.systemd"},
		},
		{
			name: "when no key sets a directive, there are none",
			maps: map[string]int{"agent.resources.systemd": 0},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if runtime.GOOS == "linux" {
				// Each Linux family of osapi has systemd.
				s.Empty(limits.Unapplied(tc.maps))

				return
			}
			s.Equal(tc.want, limits.Unapplied(tc.maps))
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

func (s *LimitsPublicTestSuite) TestValue() {
	tests := []struct {
		name   string
		read   string
		want   float64
		wantOK bool
	}{
		{
			name:   "when the read is bytes, it is them",
			read:   "536870912",
			want:   536870912,
			wantOK: true,
		},
		{
			name:   "when the read is infinity, it is +Inf",
			read:   "infinity",
			want:   math.Inf(1),
			wantOK: true,
		},
		{
			name:   "when the read is a time, it is its seconds",
			read:   "1min 30s",
			want:   90,
			wantOK: true,
		},
		{
			name:   "when the read is a time in ms, it is its seconds",
			read:   "500ms",
			want:   0.5,
			wantOK: true,
		},
		{name: "when the read is empty, it is no number", read: ""},
		{name: "when the read is no number, it is none", read: "[not set]"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := limits.Value(job.Limit{Read: tc.read})
			s.Equal(tc.wantOK, ok)
			if tc.wantOK {
				s.Equal(tc.want, got)
			}
		})
	}
}
