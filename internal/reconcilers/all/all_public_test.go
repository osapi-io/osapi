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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

// TestAuditsTested holds each action that a reconciler declares with Audits
// to a test of the repository that names it, such as a test of the package
// that writes the entry: the enrollment, the join and the controller key are
// changes that an agent and a process make on their own. The validate rule
// fails a reconciler that declares neither Audits nor NoAudit; this fails
// an action that no test expects.
func (s *AllPublicTestSuite) TestAuditsTested() {
	root := filepath.Join("..", "..", "..")
	named := map[string]bool{}
	// An action is a string of a test, or the start of one before a space:
	// the action and the target.
	quoted := regexp.MustCompile(`"([a-z_]+(?:\.[a-z_]+)+)[" ]`)
	// The sweeps name actions that they do not expect as entries: this file,
	// and the sweep of the routes, which names the action of each public
	// route.
	sweeps := map[string]bool{
		filepath.Join(root, "internal", "reconcilers", "all", "all_public_test.go"): true,
		filepath.Join(root, "internal", "controller", "handlers_public_test.go"):    true,
	}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && path != root && strings.HasPrefix(e.Name(), ".") ||
			e.IsDir() && (e.Name() == "node_modules" || e.Name() == "ui" || e.Name() == "docs") {
			return filepath.SkipDir
		}
		if e.IsDir() || !strings.HasSuffix(path, "_test.go") || sweeps[path] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range quoted.FindAllStringSubmatch(string(data), -1) {
			named[m[1]] = true
		}

		return nil
	})
	s.Require().NoError(err)
	count := 0
	for _, d := range reconciler.All() {
		for _, action := range d.Audits {
			count++
			s.Run(d.Name+": "+action, func() {
				s.True(named[action])
			})
		}
	}
	s.Greater(count, 10)
}

func TestAllPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AllPublicTestSuite))
}
