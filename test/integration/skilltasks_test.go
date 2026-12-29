//go:build integration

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

package integration_test

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/cmd"
	"github.com/osapi-io/osapi/internal/cli/reference"
	"github.com/osapi-io/osapi/internal/skills/eval"
)

// SkillTasksSuite runs the commands of the common tasks of the skills that
// osapi skill install writes, as an agent runs them from the table of a
// skill: each read answers with JSON. The paths are those of the cost
// check, in eval.BudgetFile. A write and an action run in the smoke suites,
// from the examples of their commands.
type SkillTasksSuite struct {
	suite.Suite
}

func TestSkillTasksSuite(t *testing.T) { suite.Run(t, new(SkillTasksSuite)) }

// TestTasks runs each step of a path that runs a read of the controller,
// with the target of the suite in place of the host of the skill.
func (s *SkillTasksSuite) TestTasks() {
	var budgets map[string]struct {
		Tasks []struct {
			Name string `yaml:"task"`
			Path []struct {
				Run string `yaml:"run"`
			} `yaml:"path"`
		} `yaml:"tasks"`
	}
	s.Require().NoError(yaml.Unmarshal(eval.BudgetFile, &budgets))
	names := make([]string, 0, len(budgets))
	for name := range budgets {
		names = append(names, name)
	}
	sort.Strings(names)
	root := cmd.Root()
	count := 0
	for _, name := range names {
		for _, t := range budgets[name].Tasks {
			for _, st := range t.Path {
				if st.Run == "" {
					continue
				}
				count++
				s.Run(name+": "+t.Name+": "+st.Run, func() {
					args := strings.Fields(st.Run)[1:]
					c, _, err := commandOf(root, args)
					s.Require().NoError(err)
					if !strings.HasSuffix(c.Annotations[reference.Permission], ":read") {
						s.T().Skip("not a read of the controller: the smoke suites run it")
					}
					for i := range args[:len(args)-1] {
						if args[i] == "--target" {
							args[i+1] = target
						}
					}
					stdout, stderr, code := runCLI(args...)
					s.T().Logf("%s: %s", strings.Join(args, " "), stderr)
					s.Zero(code)
					s.T().Logf("%s: the output is JSON: %s", strings.Join(args, " "), clip(stdout))
					s.True(json.Valid([]byte(stdout)))
				})
			}
		}
	}
	s.NotZero(count)
}
