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
	"fmt"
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
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// suiteRun is one line of runs.txt: a run of the integration suite.
type suiteRun struct {
	name string
	// host is root, deployment or script, as runs.txt tells.
	host  string
	where []string
	// script is the script of a run of a script, which a job of the
	// workflow runs in place of the suite.
	script string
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
		return nil, fmt.Errorf("open the runs: %w", err)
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
		if r.host == "script" && len(words) > 3 {
			r.script = words[3]
			out = append(out, r)

			continue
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

// by is a check that runs a command, a route or a method of a behavior, in
// the suite or in place of it, in a form that TestEachCheckExists finds:
// tests of the Go package of dir, each a test function or a method of a
// suite; a scenario of the suite; a run of runs.txt; or recipes of the
// justfile.
type by struct {
	dir      string
	tests    []string
	scenario string
	run      string
	recipes  []string
}

// goTests is tests of the Go package of dir, such as TestRoutes.
func goTests(
	dir string,
	tests ...string,
) by {
	return by{dir: dir, tests: tests}
}

// inScenario is the scenario of the suite with name.
func inScenario(
	name string,
) by {
	return by{scenario: name}
}

// inRun is the run of runs.txt with name.
func inRun(
	name string,
) by {
	return by{run: name}
}

// recipes is the recipes of the justfile with names.
func recipes(
	names ...string,
) by {
	return by{recipes: names}
}

// String is b for a person, as a log of the gate names it.
func (b by) String() string {
	switch {
	case b.scenario != "":
		return "the scenario \"" + b.scenario + "\""
	case b.run != "":
		return "the run " + b.run + " of runs.txt"
	case len(b.recipes) > 0:
		return "just " + strings.Join(b.recipes, ", ")
	default:
		return strings.Join(b.tests, ", ") + " of " + b.dir
	}
}

// routeCase is how the suite covers an operation of the spec that no
// command and no method of a behavior sends.
type routeCase struct {
	// test is the check that sends it.
	test []by
	// skip is why the suite does not send it: test is then the check that
	// sends it in place of the suite.
	skip string
}

// routeCases are the operations of the spec that no command and no method
// of a behavior sends.
var routeCases = map[string]routeCase{
	"POST /api/agent/join": {test: joinSuite},
	// TestAuditLocal sends it over raw HTTP.
	"POST /api/audit/local": {test: []by{goTests("test/integration", "TestAuditLocal")}},
	"POST /api/build/signature": {test: []by{
		goTests("test/integration", "TestBuildSignature", "TestExtensionDecisions"),
	}},
}

// methodCase is how the suite covers a method of a behavior on a platform
// that the run deployment does not run there.
type methodCase struct {
	// test is the check that runs it.
	test []by
	// skip is why the suite does not run it: test is then the check that
	// runs it in place of the suite.
	skip string
}

// fakeHost is the test of a behavior's package that runs each example on the
// fake host: TestBehaviorPublicTestSuite, with extensiontest.Check.
func fakeHost(
	dir string,
) by {
	return goTests(dir, "TestBehaviorPublicTestSuite")
}

// internalCase is the case of a method of an internal behavior: it has no
// command, so verify has nothing to run, and the write examples of each
// behavior that requires it, requiredBy, call its provider.
func internalCase(
	dir string,
	requiredBy string,
) methodCase {
	return methodCase{
		skip: "an internal behavior has no command, so verify runs none of its methods: the " +
			"write examples of " + requiredBy + " call its provider",
		test: []by{goTests("test/integration", "TestWrites"), fakeHost(dir)},
	}
}

// methodCases are the methods, as "<behavior> <method> <platform>", with the
// platform of the provider, that verify does not run on a VM of CI. A new
// provider of a method needs an entry of its own.
var methodCases = func() map[string]methodCase {
	out := map[string]methodCase{}
	add := func(method string, c methodCase, platforms ...behavior.PlatformName) {
		for _, p := range platforms {
			out[method+" "+string(p)] = c
		}
	}
	debianAndLinux := []behavior.PlatformName{behavior.PlatformDebian, behavior.PlatformLinux}
	managedfile := internalCase("pkg/sdk/extension/behaviors/managedfile",
		"file, certificate, sysctl, ntp, service and schedule")
	for _, m := range []string{"get", "status", "update", "delete"} {
		add("managedfile "+m, managedfile, debianAndLinux...)
	}
	netconfig := internalCase("pkg/sdk/extension/behaviors/netconfig", "interface, route and dns")
	for _, m := range []string{"get", "update", "delete"} {
		add("netconfig "+m, netconfig, debianAndLinux...)
	}
	add("object get", internalCase("pkg/sdk/extension/behaviors/object",
		"file, certificate, service and schedule"), debianAndLinux...)
	add("install update", methodCase{
		skip: "a disruptive write: it installs osapi again on the host of the test and restarts " +
			"it, and its live test on a host that runs only the agent waits for the upgrade " +
			"scenario to pass (osapi-io/osapi#2444)",
		// osapi install runs its provider.
		test: []by{
			inRun("server"), inScenario(scenarioKinds["install"]),
			inScenario(scenarioKinds["upgrade"]),
		},
	}, behavior.PlatformLinux)
	add("install delete", methodCase{
		skip: "a disruptive write: it removes osapi from the host of the test, and its live test " +
			"on a host that runs only the agent waits for the upgrade scenario to pass " +
			"(osapi-io/osapi#2444)",
		// osapi uninstall runs its provider.
		test: []by{inScenario(scenarioKinds["install"])},
	}, behavior.PlatformLinux)
	add("power reboot", methodCase{
		test: []by{inScenario("a reboot of a lab VM brings its agent back on a new boot")},
	}, behavior.PlatformLinux)
	add("power shutdown", methodCase{
		skip: "a disruptive write: the host goes down, and nothing starts it again",
		test: []by{fakeHost("internal/behaviors/power")},
	}, behavior.PlatformLinux)
	// The read back of each write example of docker gets the container that
	// the example made.
	add("docker get", methodCase{test: []by{goTests("test/integration", "TestWrites")}},
		behavior.PlatformLinux)
	// The scenario pauses the reconciler pending-confirm while it reads the
	// change.
	add("pending get", methodCase{
		test: []by{inScenario("a good netplan change is pending, then confirmed")},
	}, behavior.PlatformLinux)
	add("process signal", methodCase{
		test: []by{inScenario("a signal stops a process that a command started")},
	}, behavior.PlatformLinux)
	add("updates update", methodCase{
		test: []by{inScenario("a refresh of the package index ends ok")},
	}, behavior.PlatformDebian, behavior.PlatformSUSE, behavior.PlatformLinux)

	return out
}()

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
		s.T().Logf("run %s: host is root, deployment or script", r.name)
		s.Contains([]string{"root", "deployment", "script"}, r.host)
		if r.host == "script" {
			s.T().Logf("run %s: a run of a script names a script of the checkout, and runs in ci",
				r.name)
			s.FileExists(filepath.Join(repoRootDir(), r.script))
			s.Equal([]string{"ci"}, r.where)
		}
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
// does not have for ci, and a run for ci that no step runs: with just
// int-run, or, for a run of a script, with its script.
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
	scripts := map[string]bool{}
	for _, job := range wf.Jobs {
		for _, st := range job.Steps {
			for _, f := range strings.Fields(st.Run) {
				scripts[f] = true
			}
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
		switch {
		case r.script != "":
			s.T().Logf("no step of go-int.yml runs %s, the script of the run %s", r.script, r.name)
			s.True(scripts[r.script])
		case slices.Contains(r.where, "ci"):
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

// verifyRuns reports whether the run deployment runs m of b on a host of
// family f. BehaviorSmokeSuite runs a method only through verify: each read
// of verify.Reads, and each example of verify.KeyedReads and verify.Writes
// that runs on f and is not NotLive.
func verifyRuns(
	b *behavior.Behavior,
	m *behavior.Method,
	f behavior.PlatformName,
) bool {
	if slices.Contains(verify.Reads(b), m) {
		return true
	}
	if !slices.Contains(verify.KeyedReads(b), m) && !slices.Contains(verify.Writes(b), m) {
		return false
	}
	for _, ex := range m.Examples {
		if ex.NotLive == "" && b.ExampleRunsOn(ex, f) {
			return true
		}
	}

	return false
}

// TestEachMethodRunsOnEachPlatform fails a method of a behavior whose
// provider of a platform the run deployment does not run on a VM of CI, and
// that has no entry in methodCases. The run deployment runs on each VM what
// verifyRuns tells.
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
	cased := map[string]bool{}
	for _, b := range behavior.All() {
		for _, m := range b.Methods {
			for _, pp := range b.Platforms {
				if !b.Serves(m, pp.Name) {
					continue
				}
				count++
				runs := false
				for _, f := range families {
					runs = runs || (providerOf(b, f) == pp && verifyRuns(b, m, f))
				}
				if runs {
					continue
				}
				key := b.Name + " " + m.Name + " " + string(pp.Name)
				_, ok := methodCases[key]
				cased[key] = true
				s.T().Logf("%s: no VM of CI runs it with its provider: add a VM of the "+
					"platform to the job vm of go-int.yml, an example that verify runs, or an "+
					"entry in methodCases", key)
				s.True(ok)
			}
		}
	}
	s.NotZero(count)
	for key, mc := range methodCases {
		s.T().Logf("methodCases names %s, which the run deployment runs, or which is no "+
			"provider of a method", key)
		s.True(cased[key])
		s.T().Logf("%s: name the test that runs it", key)
		s.NotEmpty(mc.test)
		if mc.skip != "" {
			s.T().Logf("%s: say why the suite cannot run it", key)
			s.GreaterOrEqual(len(mc.skip), 40)
		}
	}
}

// TestVerifyRuns tells what the run deployment runs of a method on a host of
// Debian.
func (s *CoverageTestSuite) TestVerifyRuns() {
	tests := []struct {
		name     string
		behavior string
		method   string
		want     bool
	}{
		{name: "a read of verify.Reads", behavior: "hostname", method: "get", want: true},
		{name: "a write with an example", behavior: "hostname", method: "update", want: true},
		{name: "a method of an internal behavior", behavior: "managedfile", method: "get"},
		{name: "a disruptive write", behavior: "power", method: "reboot"},
		{name: "a keyed read whose examples are NotLive", behavior: "docker", method: "get"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var b *behavior.Behavior
			var m *behavior.Method
			for _, each := range behavior.All() {
				if each.Name != tc.behavior {
					continue
				}
				for _, em := range each.Methods {
					if em.Name == tc.method {
						b, m = each, em
					}
				}
			}
			s.Require().NotNil(m)
			s.Equal(tc.want, verifyRuns(b, m, family.Debian))
		})
	}
}

// TestEachScenarioRuns fails a scenario that no run of CI runs, and a kind
// of scenarioKinds with no scenario.
func (s *CoverageTestSuite) TestEachScenarioRuns() {
	names := map[string]bool{}
	for _, sc := range scenarios() {
		names[sc.name] = true
		runs := false
		for _, r := range s.runs {
			if slices.Contains(r.where, "ci") && r.script == "" &&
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

// scenarioWaits are the scenarios that pass in no job of CI yet, with the
// open issue that makes them pass.
var scenarioWaits = map[string]string{
	scenarioKinds["upgrade"]: "osapi-io/osapi#2444",
	"upgrade the agent of the target from the newest release to its build": "osapi-io/osapi#2444",
}

// scenarioPass is the line of go test -v of a scenario that passed.
var scenarioPass = regexp.MustCompile(`--- PASS: TestScenarioSuite/TestScenarios/([^/\s]+) \(`)

// passedScenarios are the scenarios that passed in logs, the output of go
// test -v of runs of the suite, by their names as go test gives them: each
// space a _.
func passedScenarios(
	logs ...string,
) map[string]bool {
	out := map[string]bool{}
	for _, l := range logs {
		for _, m := range scenarioPass.FindAllStringSubmatch(l, -1) {
			out[m[1]] = true
		}
	}

	return out
}

// TestPassedScenarios tells the scenarios that passed from the output of
// go test -v.
func (s *CoverageTestSuite) TestPassedScenarios() {
	tests := []struct {
		name string
		logs []string
		want map[string]bool
	}{
		{
			name: "a pass of a scenario in one log of two, with the time of the line",
			logs: []string{
				"2026-12-30T10:00:00Z     --- PASS: TestScenarioSuite/TestScenarios/a_b (1.20s)",
				"--- SKIP: TestScenarioSuite/TestScenarios/c_d (0.00s)",
			},
			want: map[string]bool{"a_b": true},
		},
		{
			name: "a pass of a step is not a pass of its scenario",
			logs: []string{"--- PASS: TestScenarioSuite/TestScenarios/a_b/read (0.10s)"},
			want: map[string]bool{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, passedScenarios(tc.logs...))
		})
	}
}

// TestEachScenarioPassesInALog fails a scenario that passed in no log of
// the jobs of a run of go-int.yml, whose job scenarios gives the logs in
// SCENARIO_LOGS: a scenario that skips in each job, as by a skipIf that
// each host matches, tests nothing. It fails a wait of scenarioWaits whose
// scenario passed, too. With no logs, as in a run of the unit tests, it
// checks only that each wait names a scenario and its issue.
func (s *CoverageTestSuite) TestEachScenarioPassesInALog() {
	names := map[string]bool{}
	for _, sc := range scenarios() {
		names[sc.name] = true
	}
	for name, issue := range scenarioWaits {
		s.T().Logf("scenarioWaits names %q, which is not a scenario", name)
		s.True(names[name])
		s.T().Logf("%s: name the open issue that makes it pass", name)
		s.Regexp(issueRef, issue)
	}
	dir := os.Getenv("SCENARIO_LOGS")
	if dir == "" {
		return
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.log"))
	s.Require().NoError(err)
	s.Require().NotEmpty(files)
	logs := make([]string, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		s.Require().NoError(err)
		logs = append(logs, string(data))
	}
	passed := passedScenarios(logs...)
	for name := range names {
		_, waits := scenarioWaits[name]
		ran := passed[strings.ReplaceAll(name, " ", "_")]
		s.T().Logf("%s passed in no job: make its condition hold on a host of CI", name)
		s.True(ran || waits)
		s.T().Logf("%s passed: remove it from scenarioWaits", name)
		s.False(ran && waits)
	}
}

// checks are each check that a case of the gates names.
func checks() []by {
	var out []by
	for _, p := range cliPolicies {
		out = append(out, p.elsewhere...)
	}
	for _, c := range methodCases {
		out = append(out, c.test...)
	}
	for _, c := range routeCases {
		out = append(out, c.test...)
	}
	for _, c := range treeCases {
		out = append(out, c...)
	}

	return out
}

// missingOf is what b names that is not there: a test that no test file of
// its package declares, as source tells it, a scenario that is not in
// scenarios, a run that is not in runs, and a recipe that justfile does not
// have.
func missingOf(
	b by,
	source func(dir string) string,
	scenarios map[string]bool,
	runs map[string]bool,
	justfile string,
) []string {
	var out []string
	kinds := 0
	for _, set := range []bool{len(b.tests) > 0, b.scenario != "", b.run != "", len(b.recipes) > 0} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		return []string{fmt.Sprintf("%#v names %d kinds of check, not one", b, kinds)}
	}
	for _, t := range b.tests {
		decl := regexp.MustCompile(`(?m)^func (\([^)]*\) )?` + regexp.QuoteMeta(t) + `\(`)
		if !decl.MatchString(source(b.dir)) {
			out = append(out, "the test "+t+" of "+b.dir)
		}
	}
	if b.scenario != "" && !scenarios[b.scenario] {
		out = append(out, "the scenario "+b.scenario)
	}
	if b.run != "" && !runs[b.run] {
		out = append(out, "the run "+b.run)
	}
	for _, r := range b.recipes {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(r) + `( [^:]*)?:`).MatchString(justfile) {
			out = append(out, "the recipe "+r)
		}
	}

	return out
}

// testSource is the text of each test file of the Go package of dir.
func testSource(
	dir string,
) (string, error) {
	//nolint:errcheck // a pattern of a directory and *_test.go is never malformed
	files, _ := filepath.Glob(filepath.Join(repoRootDir(), dir, "*_test.go"))
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		b.Write(data)
	}

	return b.String(), nil
}

// TestMissingOf tells what a check names that is not there.
func (s *CoverageTestSuite) TestMissingOf() {
	source := func(dir string) string {
		return map[string]string{
			"a": "func TestSuite(t *testing.T) {}\nfunc (s *Suite) TestRoutes(\n",
		}[dir]
	}
	scenarios := map[string]bool{"a join": true}
	runs := map[string]bool{"server": true}
	justfile := "docs-gen-check:\nint-run run:\n"
	tests := []struct {
		name string
		b    by
		want []string
	}{
		{
			name: "a test function and a method of a suite",
			b:    goTests("a", "TestSuite", "TestRoutes"),
		},
		{
			name: "a test that the package does not declare",
			b:    goTests("a", "TestRoute"),
			want: []string{"the test TestRoute of a"},
		},
		{name: "a scenario", b: inScenario("a join")},
		{
			name: "a scenario that the suite does not have",
			b:    inScenario("a leave"),
			want: []string{"the scenario a leave"},
		},
		{name: "a run", b: inRun("server")},
		{name: "a run that runs.txt does not have", b: inRun("lab"), want: []string{"the run lab"}},
		{name: "recipes, one with a parameter", b: recipes("docs-gen-check", "int-run")},
		{
			name: "a recipe that the justfile does not have",
			b:    recipes("docs-check"),
			want: []string{"the recipe docs-check"},
		},
		{
			name: "a check of two kinds",
			b:    by{run: "server", scenario: "a join"},
			want: []string{
				`integration_test.by{dir:"", tests:[]string(nil), scenario:"a join", run:"server", ` +
					`recipes:[]string(nil)} names 2 kinds of check, not one`,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, missingOf(tc.b, source, scenarios, runs, justfile))
		})
	}
}

// TestEachCheckExists fails a check that a case of the gates names and that
// is not there, such as a test that was renamed: each case names its checks
// as values that the gate finds, not as text.
func (s *CoverageTestSuite) TestEachCheckExists() {
	names := map[string]bool{}
	for _, sc := range scenarios() {
		names[sc.name] = true
	}
	runs := map[string]bool{}
	for _, r := range s.runs {
		runs[r.name] = true
	}
	justfile, err := os.ReadFile(filepath.Join(repoRootDir(), "justfile"))
	s.Require().NoError(err)
	sources := map[string]string{}
	source := func(dir string) string {
		if _, ok := sources[dir]; !ok {
			text, err := testSource(dir)
			s.Require().NoError(err)
			sources[dir] = text
		}

		return sources[dir]
	}
	all := checks()
	s.Require().NotEmpty(all)
	for _, b := range all {
		s.T().Logf("%v: it names what is not there", b)
		s.Empty(missingOf(b, source, names, runs, string(justfile)))
	}
}

func TestCoverageTestSuite(t *testing.T) {
	suite.Run(t, new(CoverageTestSuite))
}
