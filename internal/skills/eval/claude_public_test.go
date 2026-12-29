//go:build trigger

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

// The trigger eval: just skill-trigger-eval runs it on the machine of a
// person. It has the build tag trigger, so CI does not run it: each prompt is
// a session of a model that the person pays for, and its result can change
// between two runs.
package eval_test

import (
	"bytes"
	"errors"
	"flag"
	"os/exec"
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/skills"
	"github.com/osapi-io/osapi/internal/skills/eval"
)

var (
	sessionModel  = flag.String("model", "sonnet", "the model of the sessions")
	sessionBudget = flag.String(
		"budget",
		"0.25",
		"the most that one session can cost, in US dollars",
	)
)

type ClaudePublicTestSuite struct {
	suite.Suite
}

func TestClaudePublicTestSuite(t *testing.T) { suite.Run(t, new(ClaudePublicTestSuite)) }

// TestTrigger installs the skills of this build in a temporary directory,
// as osapi skill install --tool claude does, and runs each prompt of
// prompts.yaml there in one claude -p session, with only the Skill tool, no
// settings file of the user and no MCP server.
func (s *ClaudePublicTestSuite) TestTrigger() {
	dir := s.T().TempDir()
	_, err := skills.Install(
		osfs.New(),
		dir,
		[]skills.Tool{skills.Tools["claude"]},
		skills.Installed(),
		false,
	)
	s.Require().NoError(err)
	results, err := eval.Trigger(
		skills.Installed(),
		eval.PromptsFile,
		func(prompt string) (eval.Session, error) {
			c := exec.CommandContext(s.T().Context(), "claude", "-p", prompt,
				"--model", *sessionModel,
				"--max-budget-usd", *sessionBudget,
				"--output-format", "stream-json", "--verbose",
				"--tools", "Skill",
				"--allowedTools", "Skill",
				"--setting-sources", "project",
				"--strict-mcp-config",
				"--no-session-persistence",
			)
			c.Dir = dir
			var stderr bytes.Buffer
			c.Stderr = &stderr
			out, runErr := c.Output()
			got, err := eval.Parse(bytes.NewReader(out))
			if err != nil {
				return got, errors.Join(runErr, err, errors.New(strings.TrimSpace(stderr.String())))
			}

			return got, nil
		},
	)
	s.Require().NoError(err)
	s.T().Log("\n" + strings.Join(eval.Report(results), "\n"))
	for _, r := range results {
		kind := "skip"
		if r.Load {
			kind = "load"
		}
		s.Run(r.Skill+" "+kind+": "+r.Prompt, func() {
			s.True(r.Pass)
		})
	}
}
