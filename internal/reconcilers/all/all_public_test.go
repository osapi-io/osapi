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

package all_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
	_ "github.com/osapi-io/osapi/internal/reconcilers/all"
)

type AllPublicTestSuite struct {
	suite.Suite
}

// TestValidate holds each registered reconciler to the rules of a
// definition, so just test fails on one that breaks a rule.
func (s *AllPublicTestSuite) TestValidate() {
	s.NotEmpty(reconciler.All())
	for _, d := range reconciler.All() {
		s.Run(d.Name, func() {
			s.Empty(reconciler.Validate(d))
			// The name rule takes <vendor>.<name> for an extension. A
			// built-in has no dot, so the two cannot clash.
			s.NotContains(d.Name, ".")
		})
	}
}

// TestLoops holds each background loop of osapi to the process, the source and
// the deadline that the design gives it: a heartbeat with no deadline, for
// example, can stop with no error.
func (s *AllPublicTestSuite) TestLoops() {
	tests := []struct {
		name     string
		process  reconciler.Process
		every    time.Duration
		deadline time.Duration
		noPause  bool
	}{
		{"agent-config", reconciler.ProcessAgent, 10 * time.Second, 10 * time.Second, false},
		{"agent-enroll", reconciler.ProcessAgent, 10 * time.Second, 10 * time.Second, true},
		// The config can change the interval of the facts: the source is Once.
		{"agent-facts", reconciler.ProcessAgent, 0, time.Minute, false},
		{"agent-follow", reconciler.ProcessAgent, 10 * time.Second, 10 * time.Second, false},
		{"agent-heartbeat", reconciler.ProcessAgent, 10 * time.Second, 10 * time.Second, true},
		{"agent-pending", reconciler.ProcessAgent, 5 * time.Second, 10 * time.Second, false},
		{"agent-renew", reconciler.ProcessAgent, time.Minute, time.Minute, false},
		{"auth-callout", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, true},
		{
			"controller-heartbeat", reconciler.ProcessController,
			10 * time.Second, 10 * time.Second, true,
		},
		{"controller-key", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, true},
		{
			"controller-key-requests",
			reconciler.ProcessNATS,
			10 * time.Second,
			10 * time.Second,
			true,
		},
		{"dead-letters", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, false},
		{"health-metrics", reconciler.ProcessController, 15 * time.Second, time.Minute, false},
		{"job-index", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, false},
		{"nats-follow", reconciler.ProcessNATS, 10 * time.Second, 10 * time.Second, false},
		{"nats-heartbeat", reconciler.ProcessNATS, 10 * time.Second, 10 * time.Second, true},
		{
			"enrollment-requests", reconciler.ProcessController,
			10 * time.Second, 10 * time.Second, true,
		},
		{"join-requests", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, true},
		{"renew-requests", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, true},
		{"rotate-requests", reconciler.ProcessController, 10 * time.Second, 10 * time.Second, true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := reconciler.Lookup(tc.name)

			s.Require().NotNil(d)
			s.Equal(tc.process, d.Process)
			s.Equal(reconciler.ModeEach, d.Mode)
			var every time.Duration
			for _, src := range d.Sources {
				every = max(every, src.Every)
			}
			s.Equal(tc.every, every)
			s.Equal(tc.deadline, d.Deadline)
			s.Equal(tc.noPause, d.NoPause)
		})
	}
}

func TestAllPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AllPublicTestSuite))
}
