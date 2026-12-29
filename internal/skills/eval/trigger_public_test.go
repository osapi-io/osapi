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
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/skills"
	"github.com/osapi-io/osapi/internal/skills/eval"
)

type TriggerPublicTestSuite struct {
	suite.Suite
}

// session is the stream-json output of a claude -p session that loads the
// skill osapi, runs a different tool, and ends, in the shape of a session of
// claude 2.1.
const session = `{"type":"system","subtype":"init","session_id":"s1","tools":["Skill"],"skills":["osapi","osapi-sdk"]}
{"type":"system","subtype":"thinking_tokens"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":""}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Skill","input":{"skill":"osapi","args":"Read vm.swappiness on web-01"}}]}}
{"type":"rate_limit_event"}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"Launching skill: osapi"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"osapi client node sysctl get --target web-01 --key vm.swappiness --json"}}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":4,"total_cost_usd":0.0123}
`

func (s *TriggerPublicTestSuite) TestParse() {
	tests := []struct {
		name         string
		output       string
		validateFunc func(eval.Session, error)
	}{
		{
			name:   "when a session loads a skill, it gives the skill and the cost",
			output: session,
			validateFunc: func(got eval.Session, err error) {
				s.Require().NoError(err)
				s.Equal(eval.Session{Skills: []string{"osapi"}, Cost: 0.0123}, got)
			},
		},
		{
			name: "when a session loads two skills, it gives each in order",
			output: `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"osapi-operations"}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"plugin:other"}}]}}
{"type":"result","total_cost_usd":0.02}`,
			validateFunc: func(got eval.Session, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-operations", "plugin:other"}, got.Skills)
			},
		},
		{
			name:   "when a session loads no skill, it gives none",
			output: `{"type":"assistant","message":{"content":[{"type":"text","text":"wc -l"}]}}{"type":"result","total_cost_usd":0.01}`,
			validateFunc: func(got eval.Session, err error) {
				s.Require().NoError(err)
				s.Equal(eval.Session{Cost: 0.01}, got)
			},
		},
		{
			name:   "when the output is not JSON, it fails",
			output: "Error: not logged in\n",
			validateFunc: func(_ eval.Session, err error) {
				s.ErrorContains(err, "the output of the session:")
			},
		},
		{
			name:   "when a message has no list of content, it fails",
			output: `{"type":"assistant","message":{"content":"text"}}`,
			validateFunc: func(_ eval.Session, err error) {
				s.ErrorContains(err, "a message of the session:")
			},
		},
		{
			name: "when the session has no result, it fails",
			output: strings.TrimSuffix(
				session[:strings.LastIndex(session, `{"type":"result"`)],
				"\n",
			),
			validateFunc: func(_ eval.Session, err error) {
				s.EqualError(err, "the output of the session has no result")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(eval.Parse(strings.NewReader(tc.output)))
		})
	}
}

// twoSkills is a directory of the skills osapi and osapi-sdk.
var twoSkills = fstest.MapFS{
	"osapi/SKILL.md":     {Data: []byte("osapi\n")},
	"osapi-sdk/SKILL.md": {Data: []byte("sdk\n")},
	"stray.txt":          {Data: []byte("not a skill\n")},
}

// prompts is the text of the prompts of twoSkills. The prompt "read" is of
// the two skills.
const prompts = `osapi:
  load: [read, change]
  skip: [program]
osapi-sdk:
  load: [program]
  skip: [read]
`

func (s *TriggerPublicTestSuite) TestTrigger() {
	// loads is the skills that each prompt loads, for run.
	loads := map[string][]string{
		"read":    {"osapi"},
		"change":  {"osapi-sdk"},
		"program": {"osapi-sdk", "osapi"},
	}
	tests := []struct {
		name         string
		src          fs.FS
		prompts      []byte
		validateFunc func(results []eval.Result, runs []string, err error)
	}{
		{
			name:    "when a prompt loads what it must, it passes, and each prompt runs one time",
			src:     twoSkills,
			prompts: []byte(prompts),
			validateFunc: func(results []eval.Result, runs []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"read", "change", "program"}, runs)
				s.Equal([]eval.Result{
					{
						Skill:   "osapi",
						Prompt:  "read",
						Load:    true,
						Session: eval.Session{Skills: []string{"osapi"}},
						Pass:    true,
					},
					{
						Skill:   "osapi",
						Prompt:  "change",
						Load:    true,
						Session: eval.Session{Skills: []string{"osapi-sdk"}},
					},
					{
						Skill:   "osapi",
						Prompt:  "program",
						Session: eval.Session{Skills: []string{"osapi-sdk", "osapi"}},
					},
					{
						Skill:   "osapi-sdk",
						Prompt:  "program",
						Load:    true,
						Session: eval.Session{Skills: []string{"osapi-sdk", "osapi"}},
						Pass:    true,
					},
					{
						Skill:   "osapi-sdk",
						Prompt:  "read",
						Session: eval.Session{Skills: []string{"osapi"}},
						Pass:    true,
					},
				}, results)
			},
		},
		{
			name:    "when the prompts of the build cover each skill that osapi skill install writes, it runs them",
			src:     skills.Installed(),
			prompts: eval.PromptsFile,
			validateFunc: func(results []eval.Result, _ []string, err error) {
				s.Require().NoError(err)
				s.NotEmpty(results)
			},
		},
		{
			name:    "when the prompts do not parse, it fails",
			src:     twoSkills,
			prompts: []byte("osapi: ["),
			validateFunc: func(_ []eval.Result, _ []string, err error) {
				s.ErrorContains(err, "prompts:")
			},
		},
		{
			name:    "when the skills cannot be listed, it fails",
			src:     brokenFS{twoSkills, "."},
			prompts: []byte(prompts),
			validateFunc: func(_ []eval.Result, _ []string, err error) {
				s.ErrorIs(err, fs.ErrPermission)
			},
		},
		{
			name: "when a skill has no prompt that must not load it, it fails",
			src:  twoSkills,
			prompts: []byte(
				"osapi:\n  load: [read]\nosapi-sdk:\n  load: [program]\n  skip: [read]\n",
			),
			validateFunc: func(_ []eval.Result, runs []string, err error) {
				s.EqualError(err, "skill osapi needs a prompt that loads it and one that does not")
				s.Empty(runs)
			},
		},
		{
			name:    "when the prompts name a skill that does not exist, it fails",
			src:     twoSkills,
			prompts: []byte(prompts + "osapi-x:\n  load: [x]\n  skip: [y]\n"),
			validateFunc: func(_ []eval.Result, runs []string, err error) {
				s.EqualError(err, "prompts of osapi-x: no such skill")
				s.Empty(runs)
			},
		},
		{
			name: "when a session fails, it fails with the results before it",
			src:  twoSkills,
			prompts: []byte(
				"osapi:\n  load: [read, fail]\n  skip: [program]\nosapi-sdk:\n  load: [program]\n  skip: [read]\n",
			),
			validateFunc: func(results []eval.Result, _ []string, err error) {
				s.EqualError(err, `skill osapi, prompt "fail": claude: exit 1`)
				s.Len(results, 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var runs []string
			results, err := eval.Trigger(
				tc.src,
				tc.prompts,
				func(prompt string) (eval.Session, error) {
					runs = append(runs, prompt)
					if prompt == "fail" {
						return eval.Session{}, errors.New("claude: exit 1")
					}

					return eval.Session{Skills: loads[prompt]}, nil
				},
			)
			tc.validateFunc(results, runs, err)
		})
	}
}

func (s *TriggerPublicTestSuite) TestReport() {
	tests := []struct {
		name    string
		results []eval.Result
		want    []string
	}{
		{
			name: "when there are results, it gives each prompt, the pass rate of each skill and the cost of each session one time",
			results: []eval.Result{
				{
					Skill:   "osapi",
					Prompt:  "read",
					Load:    true,
					Session: eval.Session{Skills: []string{"osapi"}, Cost: 0.25},
					Pass:    true,
				},
				{
					Skill:   "osapi",
					Prompt:  "program",
					Session: eval.Session{Skills: []string{"osapi-sdk", "osapi"}, Cost: 0.5},
				},
				{
					Skill:   "osapi-sdk",
					Prompt:  "program",
					Load:    true,
					Session: eval.Session{Skills: []string{"osapi-sdk", "osapi"}, Cost: 0.5},
					Pass:    true,
				},
				{Skill: "osapi-sdk", Prompt: "bash", Session: eval.Session{Cost: 0.25}, Pass: true},
			},
			want: []string{
				"PASS osapi load: read (loaded: osapi)",
				"FAIL osapi skip: program (loaded: osapi-sdk, osapi)",
				"PASS osapi-sdk load: program (loaded: osapi-sdk, osapi)",
				"PASS osapi-sdk skip: bash (loaded: none)",
				"osapi: 1 of 2 passed (50%)",
				"osapi-sdk: 2 of 2 passed (100%)",
				"cost: 1.00 US dollars",
			},
		},
		{
			name: "when there is no result, it gives no cost",
			want: []string{"cost: 0.00 US dollars"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, eval.Report(tc.results))
		})
	}
}

func TestTriggerPublicTestSuite(t *testing.T) { suite.Run(t, new(TriggerPublicTestSuite)) }
