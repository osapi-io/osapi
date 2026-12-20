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
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// BehaviorSmokeSuite runs every registered behavior's generated commands
// against the live server and agent, from its definition, so a new behavior
// is exercised on a real host without a test written for it.
//
// Every read method with no key in its path runs always. Writes change the host, so
// they run only with OSAPI_INTEGRATION_WRITES=1 or
// OSAPI_INTEGRATION_WRITE_BEHAVIORS=1: each write example runs after the calls
// its example names with behavior.After, must report the example's changed,
// and run again must report changed: false.
//
// OSAPI_INTEGRATION_BEHAVIOR=<name> verifies one behavior: the suite runs
// its reads, refusals and examples only. At the end, the suite prints the
// report of verify, each example that failed or that the agent's policy
// recorded, with the declaration that the evidence points to
// (verify_test.go).
type BehaviorSmokeSuite struct {
	suite.Suite
	// family is the platform of the target, which platform reads once.
	family behavior.PlatformName
	// tally counts, by behavior, the rows of the write examples that ran
	// and that the host skipped, such as docker on a host with no runtime.
	tally map[string]*rowTally
	// prefix starts the name of each object that the write examples store,
	// which is the run's own: see ownObjects.
	prefix string
	// started is when the suite started: the report of verify reads the
	// records of the agent's policy since then.
	started time.Time
	// findings is the evidence of each read and write example, for the
	// report of verify, and current is the one of the subtest that runs.
	findings []*finding
	current  *finding
}

// rowTally is the rows of one behavior's write examples, by status.
type rowTally struct {
	ok      int
	skipped int
}

// call is a command line and what it reads from standard input.
type call struct {
	args  []string
	stdin string
}

// commandLine is the generated command line for one method, with input's flags:
// the docs pages' command without the binary's name. A secret of input with a
// value is the flag -, and the value is the call's standard input.
func commandLine(
	b *behavior.Behavior,
	m *behavior.Method,
	input any,
) call {
	args := append(strings.Fields(b.Command(m))[1:], "--target", target, "--json")

	return call{args: append(args, command.Args(input)...), stdin: command.Stdin(input)}
}

// count adds a row of b's write example to the tally.
func (s *BehaviorSmokeSuite) count(
	b string,
	r map[string]any,
) {
	t := s.tally[b]
	if t == nil {
		t = &rowTally{}
		s.tally[b] = t
	}
	switch r["status"] {
	case "ok":
		t.ok++
	case "skipped":
		t.skipped++
	}
}

// logTally says, for the target, which behaviors' write examples ran and
// which the host skipped. A skipped row passes, so this is the record of
// what the run covered on this host.
func (s *BehaviorSmokeSuite) logTally() {
	var ran, skipped []string
	for _, name := range slices.Sorted(maps.Keys(s.tally)) {
		t := s.tally[name]
		if t.ok > 0 {
			ran = append(ran, fmt.Sprintf("%s %d", name, t.ok))
		}
		if t.skipped > 0 {
			skipped = append(skipped, fmt.Sprintf("%s %d", name, t.skipped))
		}
	}
	s.T().Logf("on %s, write example rows that ran: %s", target, strings.Join(ran, ", "))
	s.T().Logf("on %s, rows that the host skipped: %s", target, strings.Join(skipped, ", "))
}

// results runs one command and returns its result rows.
func (s *BehaviorSmokeSuite) results(
	c call,
) []map[string]any {
	rows, _ := s.output(c)

	return rows
}

// output runs one command and returns its result rows and its output.
func (s *BehaviorSmokeSuite) output(
	c call,
) ([]map[string]any, string) {
	args := c.args
	stdout, stderr, code := runCLIStdin(c.stdin, args...)
	s.T().Logf("%s: %s", strings.Join(args, " "), stderr)
	s.Require().Equal(0, code)

	var body struct {
		Results []map[string]any `json:"results"`
	}
	s.T().Log(stdout)
	s.Require().NoError(parseJSON(stdout, &body))
	confirmed(stdout, body.Results)
	for _, r := range body.Results {
		s.T().Logf("%s: %v", strings.Join(args, " "), r)
		s.Contains([]any{"ok", "skipped"}, r["status"])
		// A read that finds nothing is not_found, which names no
		// declaration.
		if !slices.Contains([]any{"ok", "skipped", "not_found"}, r["status"]) {
			s.note(fmt.Sprintf("%v: %v: %v", r["hostname"], r["status"], r["error"]))
		}
	}

	return body.Results, stdout
}

// stepsMayFail are the steps of the job of a write example that may fail,
// by the behavior and the method of the example, then by the behavior and
// the method of the step, each with why. A step that is not here and has
// an error fails the example: a behavior that only logs the failure of a
// step still reports ok (osapi-io/osapi#1969).
var stepsMayFail = map[string]map[string]string{}

// noFailedSteps reads the job of a write's output and fails for each step
// of its chain, at each depth, that has an error, except the steps that
// stepsMayFail gives for example, such as "ntp create".
func (s *BehaviorSmokeSuite) noFailedSteps(
	example string,
	stdout string,
) {
	var body struct {
		JobID string `json:"job_id"`
	}
	if parseJSON(stdout, &body) != nil || body.JobID == "" {
		return
	}
	var job struct {
		Responses []struct {
			Hostname string       `json:"hostname"`
			Steps    []types.Step `json:"steps"`
		} `json:"responses"`
	}
	// The write answered, but the controller can write the agent's
	// response to the job a moment after.
	deadline := time.Now().Add(15 * time.Second)
	for {
		out, stderr, code := runCLI("client", "job", "get", "--id", body.JobID, "--json")
		s.Require().NoError(exitError(code, stderr))
		s.Require().NoError(parseJSON(out, &job))
		if len(job.Responses) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	var failed []string
	for _, r := range job.Responses {
		failed = append(failed, failedSteps(r.Hostname, r.Steps, stepsMayFail[example])...)
	}
	s.note(failed...)
	s.Empty(failed)
}

// failedSteps are the steps, at each depth, that have an error and that
// allowed does not have, each as "web-01: netconfig update: the error".
func failedSteps(
	host string,
	steps []types.Step,
	allowed map[string]string,
) []string {
	var out []string
	for _, st := range steps {
		name := st.Behavior + " " + st.Method
		if _, ok := allowed[name]; st.Error != "" && !ok {
			out = append(out, host+": "+name+": "+st.Error)
		}
		out = append(out, failedSteps(host, st.Steps, allowed)...)
	}

	return out
}

// TestPrograms: each host the suite targets has every program a behavior
// declares for its platform, so a behavior's examples fail for what it does,
// not for what is missing. The agent finds its missing programs at start and
// reports them, so this checks the host the behaviors run on: the CI runner,
// or each lab VM.
func (s *BehaviorSmokeSuite) TestPrograms() {
	// The agent finds its missing programs again on each heartbeat, so a
	// program that TestMain's prepare installed, such as chrony, leaves the
	// list at the next one. Wait for it, for up to two heartbeats.
	var missing map[string][]string
	deadline := time.Now().Add(25 * time.Second)
	for {
		missing = s.missingPrograms()
		if len(missing) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	for host, programs := range missing {
		s.T().Logf("%s lacks programs that its behaviors run: install their packages in the "+
			"suite's prepare in test/integration/prepare_test.go", host)
		s.Empty(programs)
	}
}

// missingPrograms is the missing programs of each agent that the suite
// targets that lacks one.
func (s *BehaviorSmokeSuite) missingPrograms() map[string][]string {
	out, stderr, code := runCLI("client", "agent", "list", "--json")
	s.T().Log(stderr)
	s.Require().Zero(code)
	var resp struct {
		Items []struct {
			Hostname        string   `json:"hostname"`
			MissingPrograms []string `json:"missing_programs"`
		} `json:"items"`
	}
	s.Require().NoError(parseJSON(out, &resp))

	checked := 0
	missing := map[string][]string{}
	for _, a := range resp.Items {
		if target != "_any" && a.Hostname != target {
			continue
		}
		checked++
		if len(a.MissingPrograms) > 0 {
			missing[a.Hostname] = a.MissingPrograms
		}
	}
	s.T().Logf("no agent matches the target %s", target)
	s.Require().NotZero(checked)

	return missing
}

func (s *BehaviorSmokeSuite) TestReads() {
	for _, b := range behavior.All() {
		if !b.CLI || !verifies(b) {
			continue
		}
		for _, m := range b.Methods {
			// A read that names an item, or the item of a parent such as an
			// interface's routes, has no input that every host has.
			if m.Verb != types.VerbRead || len(m.PathKeys()) > 0 || needsInput(m) {
				continue
			}
			s.Run(b.Name+" "+m.Name, func() {
				defer s.track(b.Name + " " + m.Name)()
				s.results(commandLine(b, m, nil))
			})
		}
	}
}

// needsInput reports whether a read has a required field, such as the path
// of a file's status: no input names it on every host, and its examples run
// with the writes.
func needsInput(
	m *behavior.Method,
) bool {
	if m.In == nil {
		return false
	}
	for i := range m.In.NumField() {
		if strings.Contains(m.In.Field(i).Tag.Get("validate"), "required") {
			return true
		}
	}

	return false
}

func (s *BehaviorSmokeSuite) TestWrites() {
	if os.Getenv("OSAPI_INTEGRATION_WRITE_BEHAVIORS") != "1" {
		skipWrite(s.T())
	}

	s.refreshIndex()
	s.tally = map[string]*rowTally{}
	defer s.logTally()
	var examples []made
	defer func() { s.leftNothing(examples) }()
	// Before leftNothing, which requires that the interface examples left
	// no config of dummy. TestMain's prepare made it.
	defer func() { s.NoError(dropDummy()) }()

	for _, b := range behavior.All() {
		if !b.CLI || !verifies(b) {
			continue
		}
		for _, m := range b.Methods {
			// A method that takes the host down, such as a reboot, never runs
			// on the host the test runs on.
			if m.Verb != types.VerbWrite || m.Disruptive {
				continue
			}
			if !s.served(b, m) {
				continue
			}
			for _, ex := range m.Examples {
				ex := s.ownObjects(ex)
				s.Run(b.Name+" "+m.Name+" "+ex.Doc, func() {
					defer s.track(b.Name + " " + m.Name + " " + ex.Doc)()
					if ex.NotLive != "" {
						s.T().Skip("runs on the fake host only: " + ex.NotLive)
					}
					// An example of another platform sets up a host that
					// this one is not (osapi-io/osapi#1545).
					if platform := s.platform(); !b.ExampleRunsOn(ex, platform) {
						s.T().
							Skipf("an example of %v, and the target is %s", ex.Platforms, platform)
					}
					// An interface example deletes dummy, which the
					// examples after it need. This runs last, after the
					// example's own remove.
					if b.Name == "interface" {
						defer func() { s.NoError(makeDummy()) }()
					}
					// The controller gives no work to a host that takes the name
					// of another, and runs on two hosts at the same time rename
					// both. So each run has its own names. The target is the
					// machine ID, until the host has its own name again.
					// Registered first, so it runs last.
					if b.Name == "hostname" && target != "_any" {
						ex = s.ownHostnames(ex)
						named := target
						machineID := s.agentHostname("", named)
						s.Require().NotEmpty(machineID)
						target = machineID
						defer func() {
							s.follow(machineID, named)
							target = named
						}()
					}
					defer s.restore(b)()
					s.reset(b, ex.Input)
					// The example's items go again after it, also when it
					// fails, so the target is as the suite found it.
					examples = append(examples, madeBy(b, ex))
					defer s.remove(examples[len(examples)-1])
					s.store(ex.Given)
					for _, g := range ex.Given {
						if g.Kind != behavior.GivenCall {
							continue
						}
						on, before := methodFor(b, g.Input)
						s.Require().NotNil(before)
						s.results(commandLine(on, before, g.Input))
					}

					want, _ := behavior.Changed(ex.Output)
					ran := false
					defer func() {
						if ran {
							s.readBack(b, ex)
						}
					}()
					rows, out := s.output(commandLine(b, m, ex.Input))
					s.noFailedSteps(b.Name+" "+m.Name, out)
					for _, r := range rows {
						s.count(b.Name, r)
						ran = ran || r["status"] == "ok"
						if r["status"] == "ok" {
							s.Equal(want, r["changed"])
						}
					}
					if m.AlwaysChanges {
						return
					}
					rows, out = s.output(commandLine(b, m, ex.Input))
					s.noFailedSteps(b.Name+" "+m.Name, out)
					for _, r := range rows {
						if r["status"] == "ok" {
							s.Equal(false, r["changed"])
						}
					}
				})
			}
		}
	}
}

// readBack runs each read back of ex on the target after ex ran there, and
// asserts that a row answers its want, or for ReadsNone that none does. A
// read can lag the write, as a container's state does, so it runs again
// for up to 15 seconds.
func (s *BehaviorSmokeSuite) readBack(
	b *behavior.Behavior,
	ex behavior.Example,
) {
	for _, rb := range ex.ReadBacks {
		on, read := behavior.ReadMethod(b, rb.Input)
		s.T().Logf("no read takes %T", rb.Input)
		s.Require().NotNil(read)
		c := commandLine(on, read, rb.Input)
		want := readBackWant(rb)
		var problem string
		deadline := time.Now().Add(15 * time.Second)
		for {
			problem = s.readBackProblem(c, rb, want)
			if problem == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(time.Second)
		}
		s.T().Logf("%s: the read of the example's result", strings.Join(c.args, " "))
		s.Empty(problem)
	}
}

// readBackProblem is why the rows of c do not show rb, or "".
func (s *BehaviorSmokeSuite) readBackProblem(
	c call,
	rb behavior.ReadBack,
	want map[string]any,
) string {
	stdout, stderr, code := runCLIStdin(c.stdin, c.args...)
	switch {
	case code != 0 && rb.None && strings.Contains(stderr+stdout, "not_found"):
		return ""
	case code != 0:
		return "the read failed: " + stderr + stdout
	}
	var body struct {
		Results []map[string]any `json:"results"`
	}
	if err := parseJSON(stdout, &body); err != nil {
		return "no JSON: " + stdout
	}
	matched := false
	for _, r := range body.Results {
		switch {
		case r["status"] == "ok" && rowHas(r, want):
			matched = true
		case r["status"] == "ok", r["status"] == "skipped":
		case rb.None && strings.Contains(fmt.Sprint(r["error"]), "not found"):
		default:
			return fmt.Sprintf("a row failed: %v", r)
		}
	}
	switch {
	case rb.None && matched:
		return fmt.Sprintf("a row still has %v: %s", want, stdout)
	case !rb.None && !matched:
		return fmt.Sprintf("no row has %v: %s", want, stdout)
	}

	return ""
}

// readBackWant is the fields of rb's want to compare, by JSON name, as
// JSON decodes them: the fields that rb names, or each that is not zero.
func readBackWant(
	rb behavior.ReadBack,
) map[string]any {
	// The want of a read back is JSON data, which marshals and unmarshals
	// again.
	//nolint:errcheck // see above
	raw, _ := json.Marshal(rb.Want)
	var all map[string]any
	//nolint:errcheck // see above
	_ = json.Unmarshal(raw, &all)
	names := rb.Fields
	if len(names) == 0 {
		v := reflect.ValueOf(rb.Want)
		for i := range v.NumField() {
			if !v.Field(i).IsZero() {
				names = append(names, jsontag.Name(v.Type().Field(i)))
			}
		}
	}
	want := make(map[string]any, len(names))
	for _, n := range names {
		want[n] = all[n]
	}

	return want
}

// rowHas reports whether row has each field of want, compared as JSON: a
// field that the row leaves out matches the zero value of its want, and a
// list matches a list that has each of its values, as an interface's
// addresses have its link-local address too.
func rowHas(
	row map[string]any,
	want map[string]any,
) bool {
	for name, w := range want {
		got, ok := row[name]
		if !ok && (w == nil || w == false || w == "" || w == float64(0)) {
			continue
		}
		if list, isList := w.([]any); isList {
			if !hasEach(got, list) {
				return false
			}

			continue
		}
		if !reflect.DeepEqual(got, w) {
			return false
		}
	}

	return true
}

// hasEach reports whether got is a list that has each value of want.
func hasEach(
	got any,
	want []any,
) bool {
	have, ok := got.([]any)
	if !ok {
		return len(want) == 0
	}
	for _, w := range want {
		found := false
		for _, h := range have {
			found = found || reflect.DeepEqual(h, w)
		}
		if !found {
			return false
		}
	}

	return true
}

// platform is the platform of the target, as gohai's family.Detect names
// it, such as debian or suse: the os_info.family of the agent that the
// suite targets.
func (s *BehaviorSmokeSuite) platform() behavior.PlatformName {
	if s.family != "" {
		return s.family
	}
	out, stderr, code := runCLI("client", "agent", "list", "--json")
	s.T().Log(stderr)
	s.Require().Zero(code)
	var resp struct {
		Items []struct {
			Hostname string `json:"hostname"`
			OSInfo   struct {
				Family string `json:"family"`
			} `json:"os_info"`
		} `json:"items"`
	}
	s.Require().NoError(parseJSON(out, &resp))
	for _, a := range resp.Items {
		if target == "_any" || a.Hostname == target {
			s.family = behavior.PlatformName(a.OSInfo.Family)

			return s.family
		}
	}
	s.FailNow("no agent matches the target " + target)

	return ""
}

// served reports whether m of b runs on the target. osapi runs each
// behavior on each Linux family (osapi-io/osapi#2000), so a method that does
// not run there fails the run, unless it gives the reason with Limited. A
// method that runs there fails when none of its examples runs there,
// because then nothing tests it on the target.
func (s *BehaviorSmokeSuite) served(
	b *behavior.Behavior,
	m *behavior.Method,
) bool {
	platform := s.platform()
	if !b.RunsOnHost(m, platform) {
		s.Run(b.Name+" "+m.Name+" on "+string(platform), func() {
			if m.LimitReason == "" {
				s.Failf("it does not run on the target", "%s %s gives no reason: "+
					"give it a provider for %s, or a reason with Limited", b.Name, m.Name, platform)

				return
			}
			s.T().Skip("limited: " + m.LimitReason)
		})

		return false
	}
	for _, ex := range m.Examples {
		if b.ExampleRunsOn(ex, platform) {
			return true
		}
	}
	s.Run(b.Name+" "+m.Name+" on "+string(platform), func() {
		s.Failf("no example runs on the target", "%s %s runs on %s, and none of its "+
			"examples does: add one with no OnPlatform, or one for %s", b.Name, m.Name,
			platform, platform)
	})

	return false
}

// refreshIndex refreshes the package index of the target, as a person does
// before an install. The runner's lists are recent, but a lab VM's can be
// weeks old, and an install of a version that the mirror no longer serves
// fails with exit status 100. The refresh's own example can run after the
// package examples, so the suite runs it first.
func (s *BehaviorSmokeSuite) refreshIndex() {
	b := behavior.Lookup("updates")
	if b == nil || b.Method("update") == nil {
		return
	}
	m := b.Method("update")
	s.results(commandLine(b, m, reflect.New(m.In).Elem().Interface()))
}

// methodFor is the method whose input type is input's, and its behavior:
// one of b, or of b's parent, as After can name.
func methodFor(
	b *behavior.Behavior,
	input any,
) (*behavior.Behavior, *behavior.Method) {
	for _, on := range []*behavior.Behavior{b, b.Parent} {
		if on == nil {
			continue
		}
		for _, m := range on.Methods {
			if m.In == reflect.TypeOf(input) {
				return on, m
			}
		}
	}

	return nil, nil
}

// item is an input that names an item, and the behavior whose delete
// removes it.
type item struct {
	b     *behavior.Behavior
	input any
}

// made is what a write example can leave on the target: the items that its
// input and its Given calls name, which their behavior's delete removes, and
// the objects that it uploaded. The example's own item is first, so a key
// goes before the user that it is under.
type made struct {
	items   []item
	objects []string
}

// madeBy is what ex can leave.
func madeBy(
	b *behavior.Behavior,
	ex behavior.Example,
) made {
	m := made{items: []item{{b, ex.Input}}}
	for _, g := range ex.Given {
		switch g.Kind {
		case behavior.GivenCall:
			on, _ := methodFor(b, g.Input)
			if on == nil {
				on = b
			}
			m.items = append(m.items, item{on, g.Input})
		case behavior.GivenObject:
			m.objects = append(m.objects, g.Path)
		}
	}

	return m
}

// ownHostnames is ex, an example of hostname, with the prefix of this run on
// each name: of its input, its Given calls and its read backs.
func (s *BehaviorSmokeSuite) ownHostnames(
	ex behavior.Example,
) behavior.Example {
	own := func(v any) any {
		if v == nil || reflect.TypeOf(v).Kind() != reflect.Struct {
			return v
		}
		c := reflect.New(reflect.TypeOf(v)).Elem()
		c.Set(reflect.ValueOf(v))
		if f := c.FieldByName("Name"); f.IsValid() && f.Kind() == reflect.String && f.Len() > 0 {
			f.SetString(s.prefix + f.String())
		}

		return c.Interface()
	}
	ex.Input = own(ex.Input)
	ex.Given = slices.Clone(ex.Given)
	for i := range ex.Given {
		ex.Given[i].Input = own(ex.Given[i].Input)
	}
	ex.ReadBacks = slices.Clone(ex.ReadBacks)
	for i := range ex.ReadBacks {
		ex.ReadBacks[i].Input = own(ex.ReadBacks[i].Input)
		ex.ReadBacks[i].Want = own(ex.ReadBacks[i].Want)
	}

	return ex
}

// ownObjects is ex with each object that it stores renamed to a name of
// this run, for TestWrites and TestKeyedReads: in the Given that stores it,
// and in each object field of its input, its other Given calls and its read
// backs. The runs on the targets of one controller share its Object Store.
// With one name, the remove of a run deletes an object that a different run
// deploys (osapi-io/osapi#1950).
func (s *BehaviorSmokeSuite) ownObjects(
	ex behavior.Example,
) behavior.Example {
	if s.prefix == "" {
		// The process ID makes two runs that start at once differ.
		s.prefix = fmt.Sprintf("int-%d-%06d-", os.Getpid(), time.Now().UnixNano()%1_000_000)
	}
	names := map[string]string{}
	for _, g := range ex.Given {
		if g.Kind == behavior.GivenObject {
			names[g.Path] = s.prefix + g.Path
		}
	}
	if len(names) == 0 {
		return ex
	}
	ex.Input = renameObjects(ex.Input, names)
	ex.Given = slices.Clone(ex.Given)
	for i, g := range ex.Given {
		if g.Kind == behavior.GivenObject {
			ex.Given[i].Path = names[g.Path]
		} else {
			ex.Given[i].Input = renameObjects(g.Input, names)
		}
	}
	ex.ReadBacks = slices.Clone(ex.ReadBacks)
	for i, rb := range ex.ReadBacks {
		ex.ReadBacks[i].Input = renameObjects(rb.Input, names)
		ex.ReadBacks[i].Want = renameObjects(rb.Want, names)
	}

	return ex
}

// renameObjects is a copy of v, a struct, with each string field whose JSON
// name is object or object_name, and whose value names has, renamed to
// names' value. The other fields keep their values: a unit or a CA has a
// name of its own, apart from its object. The name of an object get keeps
// its value too: no example that runs live reads an object that it stored,
// because TestWrites runs only writes, and TestKeyedReads stores objects
// only for an example with a call.
func renameObjects(
	v any,
	names map[string]string,
) any {
	if v == nil || reflect.TypeOf(v).Kind() != reflect.Struct {
		return v
	}
	c := reflect.New(reflect.TypeOf(v)).Elem()
	c.Set(reflect.ValueOf(v))
	for i := range c.NumField() {
		f := c.Type().Field(i)
		name := jsontag.Name(f)
		if f.Type.Kind() != reflect.String || (name != "object" && name != "object_name") {
			continue
		}
		if to, ok := names[c.Field(i).String()]; ok {
			c.Field(i).SetString(to)
		}
	}

	return c.Interface()
}

// remove deletes what m names: each item, with the behavior's delete, and
// each object, with osapi client file delete. An object that is not there
// is not an error.
func (s *BehaviorSmokeSuite) remove(
	m made,
) {
	for _, it := range m.items {
		s.reset(it.b, it.input)
	}
	for _, name := range m.objects {
		_, stderr, code := runCLI("client", "file", "delete", "--name", name)
		s.T().Logf("delete object %s: %s", name, stderr)
		s.True(code == 0 || strings.Contains(stderr, "not found"))
	}
}

// leftNothing runs each delete of the write examples again, at the end of
// the suite, and requires that none changes the target: each example's
// remove left nothing behind.
func (s *BehaviorSmokeSuite) leftNothing(
	all []made,
) {
	for _, m := range all {
		for _, it := range m.items {
			for _, r := range s.deleteResults(it.b, it.input) {
				if r["status"] == "ok" {
					s.T().Logf("%s %v was left on the target", it.b.Name, it.input)
					s.Equal(false, r["changed"])
				}
			}
		}
	}
}

// store uploads each object that the example stores with behavior.Stored,
// with osapi client file upload, as a person does before a deploy. An object
// that has the content already is unchanged.
func (s *BehaviorSmokeSuite) store(
	given []behavior.Given,
) {
	for _, g := range given {
		if g.Kind != behavior.GivenObject {
			continue
		}
		path := filepath.Join(s.T().TempDir(), "object")
		s.Require().NoError(os.WriteFile(path, []byte(g.Content), 0o600))
		_, stderr, code := runCLI("client", "file", "upload", "--name", g.Path,
			"--file", path, "--content-type", string(g.ContentType))
		s.T().Logf("upload %s: %s", g.Path, stderr)
		s.Require().Equal(0, code)
	}
}

// reset starts a write example from the state the fake host gives it, with
// the item the example names absent. Each example on the fake host gets a
// new host, but here every example shares one: an earlier example can leave
// the item managed, and this one then changes nothing. Thus reset runs the
// behavior's delete with the fields of its input that the example's input
// carries: its key, the key of a parent, or a route's destination.
func (s *BehaviorSmokeSuite) reset(
	b *behavior.Behavior,
	input any,
) {
	s.deleteResults(b, input)
}

// deleteResults runs the behavior's delete with the fields of input that it
// takes, and returns its rows; none when the behavior has no delete or input
// cannot name the item.
func (s *BehaviorSmokeSuite) deleteResults(
	b *behavior.Behavior,
	input any,
) []map[string]any {
	del := b.Method("delete")
	if del == nil {
		return nil
	}
	data, err := json.Marshal(input)
	s.Require().NoError(err)
	var fields map[string]any
	s.Require().NoError(json.Unmarshal(data, &fields))
	keep := map[string]any{}
	for i := range del.In.NumField() {
		name := jsontag.Name(del.In.Field(i))
		v, ok := fields[name]
		if !ok || v == nil || v == "" {
			// A delete that the example's input cannot name has nothing
			// to reset.
			if strings.Contains(del.In.Field(i).Tag.Get("validate"), "required") {
				return nil
			}

			continue
		}
		keep[name] = v
	}
	// A delete with no field, such as ntp's, removes the host's one item.
	if len(keep) == 0 && del.In.NumField() > 0 {
		return nil
	}
	key, err := json.Marshal(keep)
	s.Require().NoError(err)
	in := reflect.New(del.In)
	s.Require().NoError(json.Unmarshal(key, in.Interface()))
	return s.results(commandLine(b, del, in.Elem().Interface()))
}

// restore reads the item of a behavior that has no delete, such as the
// host's name, and returns a func that writes it back with update. Thus a
// write example on a live host, which renames the runner or a lab VM, leaves
// it as it found it. A behavior with a delete is reset with it instead.
func (s *BehaviorSmokeSuite) restore(
	b *behavior.Behavior,
) func() {
	var get, update *behavior.Method
	for _, m := range b.Methods {
		switch {
		case m.Name == "delete":
			return func() {}
		case m.Name == "get" && m.KeyField == "":
			get = m
		case m.Name == "update" && m.KeyField == "":
			update = m
		}
	}
	if get == nil || update == nil {
		return func() {}
	}

	// read is each host's item, as the input that would write it back.
	read := func() []any {
		var inputs []any
		for _, r := range s.results(commandLine(b, get, nil)) {
			if r["status"] != "ok" {
				continue
			}
			data, err := json.Marshal(r)
			s.Require().NoError(err)
			in := reflect.New(update.In)
			s.Require().NoError(json.Unmarshal(data, in.Interface()))
			inputs = append(inputs, in.Elem().Interface())
		}

		return inputs
	}
	before := read()
	return func() {
		for _, in := range before {
			s.results(commandLine(b, update, in))
		}
		s.T().Logf("%s is back as the example found it", b.Name)
		s.Equal(before, read())
	}
}

// agentHostname is, with a machine ID, the hostname that the agent reports;
// with "" and a hostname, the machine ID of that agent. Each is "" when no
// agent matches.
func (s *BehaviorSmokeSuite) agentHostname(
	machineID string,
	hostname string,
) string {
	out, stderr, code := runCLI("client", "agent", "list", "--json")
	s.T().Log(stderr)
	s.Require().Zero(code)
	var resp struct {
		Items []struct {
			Hostname  string `json:"hostname"`
			MachineID string `json:"machine_id"`
		} `json:"items"`
	}
	s.T().Log(out)
	s.Require().NoError(parseJSON(out, &resp))
	for _, a := range resp.Items {
		switch {
		case machineID != "" && a.MachineID == machineID:
			return a.Hostname
		case machineID == "" && a.Hostname == hostname:
			return a.MachineID
		}
	}

	return ""
}

// follow waits until the agent with machineID reports the hostname name, for
// at most 5 seconds.
func (s *BehaviorSmokeSuite) follow(
	machineID string,
	name string,
) {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if s.agentHostname(machineID, "") == name {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	s.Failf("the agent did not take its name back", "machine %s is not %s", machineID, name)
}

func TestBehaviorSmokeSuite(t *testing.T) {
	suite.Run(t, new(BehaviorSmokeSuite))
}
