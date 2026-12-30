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

// This file has no build tag: TestCoverageTestSuite runs with the unit
// tests, as the gate of osapi-io/osapi#2405: each run of CI is a line of
// runs.txt.

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"
)

// suiteRun is one line of runs.txt: a run of the integration suite.
type suiteRun struct {
	name string
	// host is root or deployment, as runs.txt tells.
	host  string
	where []string
	// switches are the variables that the run exports, by name.
	switches map[string]string
	// flags are the flags of go test that the run adds, such as -run=X.
	flags []string
}

// readRuns is each run of runs.txt.
func readRuns() ([]suiteRun, error) {
	f, err := os.Open(filepath.Join(repoRootDir(), "test", "integration", "runs.txt"))
	if err != nil {
		return nil, err
	}
	//nolint:errcheck // a close of a file that was only read has nothing to tell
	defer func() { _ = f.Close() }()
	var out []suiteRun
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		words := strings.Fields(sc.Text())
		if len(words) < 3 || strings.HasPrefix(words[0], "#") {
			continue
		}
		r := suiteRun{
			name: words[0], host: words[1], where: strings.Split(words[2], ","),
			switches: map[string]string{},
		}
		for _, w := range words[3:] {
			if k, v, ok := strings.Cut(w, "="); ok && strings.HasPrefix(k, "OSAPI_INTEGRATION_") {
				r.switches[k] = v
			} else {
				r.flags = append(r.flags, w)
			}
		}
		out = append(out, r)
	}

	return out, sc.Err()
}

// placeSwitches are the switches that the caller of a run gives, which no
// line of runs.txt has: where the suite runs, and its client.
var placeSwitches = map[string]string{
	"OSAPI_INTEGRATION_OSAPIFILE":  "the client config of the deployment",
	"OSAPI_INTEGRATION_TARGET":     "the host of the deployment that a job goes to",
	"OSAPI_INTEGRATION_HOST_SHELL": "the command that reaches the host of the deployment",
	"OSAPI_INTEGRATION_CLIENT": "the client: CI runs each in a job of its own, and the lab " +
		"gives each VM one in turn",
}

// ciFlags are the flags of go test that the workflow gives a run besides
// -timeout, with the reason that the lab does not need them.
var ciFlags = map[string]string{
	"-skip=TestCommandSmokeSuite/TestExamples/client_telemetry_trace_get": "reads a trace " +
		"from a tracing backend, which the hub of the lab has and a VM of CI does not",
}

// workflow is the part of go-int.yml that the gate reads.
type workflow struct {
	Jobs map[string]struct {
		Strategy struct {
			Matrix map[string]any `yaml:"matrix"`
		} `yaml:"strategy"`
		Steps []struct {
			Run string            `yaml:"run"`
			Env map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

// matrixValues is each value of key in the matrix m: its list, and each
// include.
func matrixValues(
	m map[string]any,
	key string,
) []string {
	var out []string
	if list, ok := m[key].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	}
	include, _ := m["include"].([]any)
	for _, in := range include {
		if row, ok := in.(map[string]any); ok {
			if s, ok := row[key].(string); ok {
				out = append(out, s)
			}
		}
	}

	return out
}

var (
	intRun    = regexp.MustCompile(`just int-run (\S+)`)
	goflags   = regexp.MustCompile(`GOFLAGS[=:] *"?([^"\n]+)`)
	switchRef = regexp.MustCompile(`OSAPI_INTEGRATION_[A-Z_]+`)
)

// CoverageTestSuite is the gate of full coverage: each run of CI is a line of
// runs.txt.
type CoverageTestSuite struct {
	suite.Suite

	runs []suiteRun
}

func (s *CoverageTestSuite) SetupSuite() {
	runs, err := readRuns()
	s.Require().NoError(err)
	s.Require().NotEmpty(runs)
	s.runs = runs
}

// TestTheWorkflowRunsEachRun fails a step of go-int.yml that sets a switch,
// runs the suite but through just int-run, or names a run that runs.txt
// does not have for ci, and a run for ci that no step runs.
func (s *CoverageTestSuite) TestTheWorkflowRunsEachRun() {
	data, err := os.ReadFile(
		filepath.Join(repoRootDir(), ".github", "workflows", "go-int.yml"),
	)
	s.Require().NoError(err)
	text := string(data)
	for _, name := range switchRef.FindAllString(text, -1) {
		_, place := placeSwitches[name]
		s.T().Logf("go-int.yml names %s: put it in a run of runs.txt", name)
		s.True(place)
	}
	s.T().Log("go-int.yml runs the suite only through just int-run")
	s.NotContains(text, "go-unit-int")
	for _, m := range goflags.FindAllStringSubmatch(text, -1) {
		for _, f := range strings.Fields(m[1]) {
			_, known := ciFlags[f]
			s.T().Logf("go-int.yml gives go test %s: put it in a run of runs.txt, or give "+
				"its reason in ciFlags", f)
			s.True(strings.HasPrefix(f, "-timeout=") || known)
		}
	}
	var wf workflow
	s.Require().NoError(yaml.Unmarshal(data, &wf))
	named := map[string]bool{}
	for _, job := range wf.Jobs {
		for _, st := range job.Steps {
			for _, m := range intRun.FindAllStringSubmatch(st.Run, -1) {
				if m[1] == "${{" {
					for _, v := range matrixValues(job.Strategy.Matrix, "run") {
						named[v] = true
					}
				} else {
					named[m[1]] = true
				}
			}
		}
	}
	s.Require().NotEmpty(named)
	ci := map[string]bool{}
	for _, r := range s.runs {
		if slices.Contains(r.where, "ci") {
			ci[r.name] = true
			s.T().Logf("no step of go-int.yml runs the run %s", r.name)
			s.True(named[r.name])
		}
	}
	for name := range named {
		s.T().Logf("go-int.yml runs %s, which runs.txt does not have for ci", name)
		s.True(ci[name])
	}
}

func TestCoverageTestSuite(t *testing.T) {
	suite.Run(t, new(CoverageTestSuite))
}
