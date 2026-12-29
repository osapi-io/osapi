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

package eval_test

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/skills/eval"
	"github.com/osapi-io/osapi/internal/skills/eval/mocks"
)

type CostPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	bin  *mocks.MockBinary
}

func (s *CostPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.bin = mocks.NewMockBinary(s.ctrl)
}

// skill is a skill of one SKILL.md that names a command and links a
// reference.
var skill = fstest.MapFS{
	"osapi/SKILL.md": {
		Data: []byte("Run `osapi client node sysctl get`. See [a](references/a.md).\n"),
	},
	"osapi/references/a.md": {Data: []byte("osapi dsl behavior list\n")},
	"osapi/references/b.md": {Data: []byte("not linked\n")},
	"stray.txt":             {Data: []byte("not a skill\n")},
}

// tasks is a skill whose SKILL.md has a table of common tasks, and a table
// after it that is not of common tasks.
var tasks = fstest.MapFS{
	"osapi/SKILL.md": {Data: []byte("# osapi\n\n## Common tasks\n\n" +
		"| Task | Command |\n| --- | --- |\n" +
		"| Read a kernel parameter | `osapi client node sysctl get --json` |\n\n" +
		"## Route\n\n| Need | Read |\n| --- | --- |\n| The agents | `osapi client agent list` |\n")},
}

// budget is the text of a budget of skill with one task, and the most
// bytes of the task.
func budget(
	bytes string,
	path string,
) []byte {
	return []byte(`osapi:
  skill: 100
  references: 100
  tasks:
    - task: read a kernel parameter
      steps: 4
      bytes: ` + bytes + `
      path:
` + path)
}

// path is the path of the task of skill that reads, asks and runs.
const path = `        - read: SKILL.md
        - read: references/a.md
        - ask: osapi dsl behavior list --json
        - run: osapi client node sysctl get --target web-01 --json
`

// brokenFS is skill with a path that does not read: a file, or a
// directory.
type brokenFS struct {
	fstest.MapFS
	bad string
}

func (b brokenFS) ReadFile(
	name string,
) ([]byte, error) {
	if name == b.bad {
		return nil, fs.ErrPermission
	}

	return b.MapFS.ReadFile(name)
}

func (b brokenFS) ReadDir(
	name string,
) ([]fs.DirEntry, error) {
	if name == b.bad {
		return nil, fs.ErrPermission
	}

	return b.MapFS.ReadDir(name)
}

func (s *CostPublicTestSuite) TestCost() {
	tests := []struct {
		name         string
		src          fs.FS
		budget       []byte
		setup        func()
		validateFunc func([]eval.Skill, error)
	}{
		{
			name:   "when each part is in its budget, it gives the numbers and nothing over",
			src:    skill,
			budget: budget("200", path),
			setup: func() {
				s.bin.EXPECT().Command([]string{"dsl", "behavior", "list", "--json"}).
					Return("osapi dsl behavior list", nil)
				s.bin.EXPECT().Ask([]string{"dsl", "behavior", "list", "--json"}).
					Return([]byte("0123456789"), nil)
				s.bin.EXPECT().
					Command([]string{"client", "node", "sysctl", "get", "--target", "web-01", "--json"}).
					Return("osapi client node sysctl get", nil)
			},
			validateFunc: func(got []eval.Skill, err error) {
				s.Require().NoError(err)
				s.Equal([]eval.Skill{{
					Name: "osapi",
					Lines: []string{
						"SKILL.md: 62 bytes, budget 100",
						"references: 35 bytes, budget 100",
						"  references/a.md: 24 bytes",
						"  references/b.md: 11 bytes",
						"read a kernel parameter: 4 steps, budget 4; 96 bytes, budget 200",
					},
				}}, got)
			},
		},
		{
			name: "when a part costs more than its budget, over has its numbers",
			src:  skill,
			budget: []byte(
				"osapi:\n  skill: 10\n  references: 10\n  tasks:\n    - task: t\n      steps: 0\n      bytes: 1\n      path:\n        - read: SKILL.md\n",
			),
			validateFunc: func(got []eval.Skill, err error) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal([]string{
					"SKILL.md: 62 bytes, budget 10",
					"references: 35 bytes, budget 10",
					"t: 1 steps, budget 0; 62 bytes, budget 1",
				}, got[0].Over)
			},
		},
		{
			name:   "when the binary has the command of each common task, it gives the numbers",
			src:    tasks,
			budget: []byte("osapi:\n  skill: 300\n  references: 0\n"),
			setup: func() {
				s.bin.EXPECT().Command([]string{"client", "node", "sysctl", "get", "--json"}).
					Return("osapi client node sysctl get", nil)
			},
			validateFunc: func(got []eval.Skill, err error) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Empty(got[0].Over)
			},
		},
		{
			name:   "when the binary does not have the command of a common task, it fails",
			src:    tasks,
			budget: []byte("osapi: {}\n"),
			setup: func() {
				s.bin.EXPECT().Command(gomock.Any()).Return("", errors.New("no flag --json"))
			},
			validateFunc: func(_ []eval.Skill, err error) {
				s.EqualError(err, "skill osapi: common task osapi client node sysctl get --json: "+
					"no flag --json")
			},
		},
		{
			name:   "when the budget does not parse, it fails",
			src:    skill,
			budget: []byte("osapi: ["),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "budget:")
			},
		},
		{
			name:   "when the skills cannot be listed, it fails",
			src:    brokenFS{skill, "."},
			budget: []byte("{}"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorIs(err, fs.ErrPermission)
			},
		},
		{
			name:   "when a skill has no budget, it fails",
			src:    skill,
			budget: []byte("{}"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.EqualError(err, "skill osapi has no budget")
			},
		},
		{
			name:   "when a budget names no skill, it fails",
			src:    skill,
			budget: []byte("osapi: {}\nosapi-x: {}\nosapi-y: {}\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.EqualError(err, "budget of osapi-x, osapi-y: no such skill")
			},
		},
		{
			name:   "when a file of the skill does not read, it fails",
			src:    brokenFS{skill, "osapi/SKILL.md"},
			budget: []byte("osapi: {}\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorIs(err, fs.ErrPermission)
			},
		},
		{
			name:   "when a path does not start with SKILL.md, it fails",
			src:    skill,
			budget: budget("200", "        - read: references/a.md\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.EqualError(err, `skill osapi: task "read a kernel parameter": `+
					"the path does not start with read: SKILL.md")
			},
		},
		{
			name:   "when a path reads a file that the skill does not have, it fails",
			src:    skill,
			budget: budget("200", "        - read: SKILL.md\n        - read: references/c.md\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 2: read references/c.md: no such file in the skill")
			},
		},
		{
			name:   "when a path reads a file that no earlier step links, it fails",
			src:    skill,
			budget: budget("200", "        - read: SKILL.md\n        - read: references/b.md\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 2: read references/b.md: no earlier step links it")
			},
		},
		{
			name: "when a step is of two kinds, it fails",
			src:  skill,
			budget: budget(
				"200",
				"        - read: SKILL.md\n        - read: references/a.md\n          run: osapi x\n",
			),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 2: give one of read, ask and run")
			},
		},
		{
			name:   "when a step runs a command that is not of osapi, it fails",
			src:    skill,
			budget: budget("200", "        - read: SKILL.md\n        - run: curl example.com\n"),
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, `step 2: "curl example.com" is not a command of osapi`)
			},
		},
		{
			name: "when the binary has no such command or flag, it fails",
			src:  skill,
			budget: budget(
				"200",
				"        - read: SKILL.md\n        - run: osapi client node sysctl get --nope\n",
			),
			setup: func() {
				s.bin.EXPECT().Command(gomock.Any()).Return("", errors.New("no flag --nope"))
			},
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 2: osapi client node sysctl get --nope: no flag --nope")
			},
		},
		{
			name: "when no earlier step names the command, it fails",
			src:  skill,
			budget: budget(
				"200",
				"        - read: SKILL.md\n        - ask: osapi dsl behavior list --json\n",
			),
			setup: func() {
				s.bin.EXPECT().Command(gomock.Any()).Return("osapi dsl behavior list", nil)
			},
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 2: osapi dsl behavior list --json: "+
					"no earlier step names osapi dsl behavior list")
			},
		},
		{
			name:   "when an ask fails, it fails",
			src:    skill,
			budget: budget("200", path),
			setup: func() {
				s.bin.EXPECT().Command(gomock.Any()).Return("osapi dsl behavior list", nil)
				s.bin.EXPECT().Ask(gomock.Any()).Return(nil, errors.New("exit 1"))
			},
			validateFunc: func(_ []eval.Skill, err error) {
				s.ErrorContains(err, "step 3: osapi dsl behavior list --json: exit 1")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			tc.validateFunc(eval.Cost(tc.src, tc.budget, s.bin))
		})
	}
}

func TestCostPublicTestSuite(t *testing.T) { suite.Run(t, new(CostPublicTestSuite)) }
