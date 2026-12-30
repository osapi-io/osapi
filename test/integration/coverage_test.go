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
// tests, as the gate of osapi-io/osapi#2405. CLICasesTestSuite is the gate of
// the commands. This gate is the gate of the runs of runs.txt, the routes,
// the methods of the behaviors on each platform, and the scenarios.

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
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

// place is where r runs, for the scenarios.
func (r suiteRun) place() place {
	return place{
		deployment: r.host == "deployment",
		rootLinux:  r.host == "root",
		cluster:    r.switches["OSAPI_INTEGRATION_NATS"] == "cluster",
		writes:     r.switches["OSAPI_INTEGRATION_WRITES"] == "1",
		services:   r.switches["OSAPI_INTEGRATION_SERVICES"] == "1",
	}
}

// runsTest reports whether the -run of r selects the test at path, such as
// TestScenarioSuite/TestScenarios/<name>, as go test matches it: each level
// of the pattern matches the same level of the name. A run with no -run
// runs each test.
func (r suiteRun) runsTest(
	path ...string,
) bool {
	for _, f := range r.flags {
		pattern, ok := strings.CutPrefix(f, "-run=")
		if !ok {
			continue
		}
		for i, level := range strings.Split(pattern, "/") {
			if i < len(path) && !regexp.MustCompile(level).MatchString(path[i]) {
				return false
			}
		}
	}

	return true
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

// vmFamilies is the platform of each VM of the job vm of go-int.yml, as
// gohai's family.Detect names it.
var vmFamilies = map[string]behavior.PlatformName{
	"fedora":   family.Fedora,
	"opensuse": family.SUSE,
	"ubuntu":   family.Debian,
	"debian":   family.Debian,
}

// routeCase is how the suite covers an operation of the spec that no
// command and no method of a behavior sends.
type routeCase struct {
	// test is the test that sends it.
	test string
	// skip is why the suite does not send it: test is then the check that
	// sends it in place of the suite.
	skip string
}

// routeCases are the operations of the spec that no command and no method
// of a behavior sends.
var routeCases = map[string]routeCase{
	"POST /api/agent/join": {test: joinSuite},
	"POST /api/audit/local": {
		test: "TestAuditLocal in audit_local_test.go, which sends it over raw HTTP",
	},
	"POST /api/build/signature": {
		skip: "signs the SHA-256 of a build with the controller's key, which only osapi xbuild " +
			"--sign and cluster apply send, and the suite runs neither",
		test: "TestRoutes and TestSign of internal/controller/endpoints/build, and TestBuild " +
			"of internal/cli/commands/xbuildcmd, which signs a build",
	},
}

// scenarioKinds are the scenarios that full coverage names, by kind: the
// scenario of each kind. The install of the whole server is TestMain's, in
// the run server.
var scenarioKinds = map[string]string{
	"install": "install and uninstall the agent's service",
	"join":    "join with a token, then each refusal and each admission change",
	"upgrade": "upgrade from the newest release to this build",
	"drain":   "a job's life: a job that ended not_found, its retry and delete, and a drained agent",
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
	readsEnv  = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\("(OSAPI_INTEGRATION_[A-Z_]+)"\)`)
)

// CoverageTestSuite is the gate of full coverage: each run of CI is a line of
// runs.txt, and each route, each method of a behavior on each platform and
// each scenario has a case that a run runs, or a skip with its reason.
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

// TestEachSwitchIsRead fails a switch of a run that the suite does not
// read, and a switch that the suite reads and that no run sets.
func (s *CoverageTestSuite) TestEachSwitchIsRead() {
	files, err := filepath.Glob(filepath.Join(repoRootDir(), "test", "integration", "*.go"))
	s.Require().NoError(err)
	read := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		s.Require().NoError(err)
		for _, m := range readsEnv.FindAllStringSubmatch(string(data), -1) {
			read[m[1]] = true
		}
	}
	set := map[string]bool{}
	for _, r := range s.runs {
		for k := range r.switches {
			set[k] = true
			s.T().Logf("run %s sets %s, which the suite does not read", r.name, k)
			s.True(read[k])
		}
		s.T().Logf("run %s: host is root or deployment", r.name)
		s.Contains([]string{"root", "deployment"}, r.host)
		for _, w := range r.where {
			s.T().Logf("run %s: where is ci or lab", r.name)
			s.Contains([]string{"ci", "lab"}, w)
		}
	}
	for k := range read {
		_, place := placeSwitches[k]
		s.T().Logf("the suite reads %s, which no run of runs.txt sets: set it in a run, or "+
			"remove it", k)
		s.True(set[k] || place)
	}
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

// TestEachRouteHasACase fails an operation of the spec that no command, no
// method of a behavior and no entry of routeCases covers.
func (s *CoverageTestSuite) TestEachRouteHasACase() {
	calls, err := sdkCalls()
	s.Require().NoError(err)
	sent := map[string]bool{}
	for _, g := range endpoint.All() {
		for _, c := range g.Commands() {
			if m, ok := c.(*endpoint.Method); ok {
				sent[m.HTTPMethod()+" "+g.Path(m)] = true
			}
		}
	}
	for _, b := range behavior.All() {
		g := behavior.GroupOf(b)
		if g == nil {
			continue
		}
		for _, c := range g.Commands() {
			if m, ok := c.(*endpoint.Method); ok {
				sent[m.HTTPMethod()+" "+g.Path(m)] = true
			}
		}
	}
	for op := range calls {
		_, ok := routeCases[op]
		s.T().Logf("%s: no command and no behavior sends it: add it to routeCases with the "+
			"test that sends it, or a skip with its reason", op)
		s.True(sent[op] || ok)
	}
	for op, rc := range routeCases {
		s.T().Logf("routeCases names %s, which the spec does not have", op)
		s.Contains(calls, op)
		s.T().Logf("routeCases names %s, which a command or a behavior sends", op)
		s.False(sent[op])
		s.T().Logf("%s: name the test that sends it", op)
		s.NotEmpty(rc.test)
		if rc.skip != "" {
			s.T().Logf("%s: say why the suite cannot send it", op)
			s.GreaterOrEqual(len(rc.skip), 40)
		}
	}
}

// providerOf is the provider that a host of platform gets of b, as the
// agent picks it: the provider of platform, or else that of PlatformLinux.
func providerOf(
	b *behavior.Behavior,
	platform behavior.PlatformName,
) *behavior.PlatformProvider {
	var linux *behavior.PlatformProvider
	for _, pp := range b.Platforms {
		switch pp.Name {
		case platform:
			return pp
		case behavior.PlatformLinux:
			linux = pp
		}
	}

	return linux
}

// TestEachMethodRunsOnEachPlatform fails a method of a behavior whose
// provider of a platform no VM of CI gets, or that has no example that runs
// on such a VM. The run deployment runs each example on each VM.
func (s *CoverageTestSuite) TestEachMethodRunsOnEachPlatform() {
	data, err := os.ReadFile(
		filepath.Join(repoRootDir(), ".github", "workflows", "go-int.yml"),
	)
	s.Require().NoError(err)
	var wf workflow
	s.Require().NoError(yaml.Unmarshal(data, &wf))
	vms := matrixValues(wf.Jobs["vm"].Strategy.Matrix, "vm")
	s.Require().NotEmpty(vms)
	families := make([]behavior.PlatformName, 0, len(vms))
	for _, vm := range vms {
		f, ok := vmFamilies[vm]
		s.T().Logf("the VM %s of go-int.yml has no family in vmFamilies", vm)
		s.True(ok)
		families = append(families, f)
	}
	count := 0
	for _, b := range behavior.All() {
		for _, m := range b.Methods {
			for _, pp := range b.Platforms {
				if !b.Serves(m, pp.Name) {
					continue
				}
				count++
				runs := false
				for _, f := range families {
					if providerOf(b, f) != pp {
						continue
					}
					for _, ex := range m.Examples {
						runs = runs || b.ExampleRunsOn(ex, f)
					}
				}
				s.T().Logf("%s %s: no VM of CI runs an example of its provider of %s: add a VM "+
					"of the platform to the job vm of go-int.yml, or an example", b.Name, m.Name,
					pp.Name)
				s.True(runs)
			}
		}
	}
	s.NotZero(count)
}

// TestEachScenarioRuns fails a scenario that no run of CI runs, and a kind
// of scenarioKinds with no scenario.
func (s *CoverageTestSuite) TestEachScenarioRuns() {
	names := map[string]bool{}
	for _, sc := range scenarios() {
		names[sc.name] = true
		runs := false
		for _, r := range s.runs {
			if slices.Contains(r.where, "ci") &&
				r.runsTest(
					"TestScenarioSuite",
					"TestScenarios",
					strings.ReplaceAll(sc.name, " ", "_"),
				) &&
				sc.skipIn(r.place()) == "" {
				runs = true
			}
		}
		s.T().Logf("%s: no run of CI runs it: give it a run in runs.txt", sc.name)
		s.True(runs)
	}
	for kind, name := range scenarioKinds {
		s.T().Logf("the %s scenario %q is not a scenario", kind, name)
		s.True(names[name])
	}
}

func TestCoverageTestSuite(t *testing.T) {
	suite.Run(t, new(CoverageTestSuite))
}
