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
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
)

// BehaviorSmokeSuite runs every registered behavior's generated commands
// against the live server and agent, from its definition, so a new behavior
// is exercised on a real host without a test written for it.
//
// Every read method with no key in its path runs always. Writes change the host, so
// they run only with OSAPI_INTEGRATION_WRITES=1 or
// OSAPI_INTEGRATION_WRITE_BEHAVIORS=1. internal/behavior/verify runs each
// read and each write example, as osapi dsl behavior verify does.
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
	// and of each host that an example of hostname names, which are the
	// run's own: see verify.Runner.
	prefix string
	// started is when the suite started: the report of verify reads the
	// records of the agent's policy since then.
	started time.Time
	// findings is the evidence of each read and write example, for the
	// report of verify.
	findings []*verify.Finding
}

// commandLine is the generated command line of m of b, with input's flags,
// against the target.
func commandLine(
	b *behavior.Behavior,
	m *behavior.Method,
	input any,
) verify.Call {
	return verify.CommandLine(b, m, target, input)
}

// rowTally is the rows of one behavior's write examples, by status.
type rowTally struct {
	ok      int
	skipped int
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
	c verify.Call,
) []map[string]any {
	stdout, stderr, code := runCLIStdin(c.Stdin, c.Args...)
	s.T().Logf("%s: %s", c, stderr)
	s.Require().Equal(0, code)

	var body struct {
		Results []map[string]any `json:"results"`
	}
	s.T().Log(stdout)
	s.Require().NoError(parseJSON(stdout, &body))
	confirmed(stdout, body.Results)
	for _, r := range body.Results {
		s.T().Logf("%s: %v", c, r)
		s.Contains([]any{"ok", "skipped"}, r["status"])
	}

	return body.Results
}

// reset runs the delete of b with the fields of input that it takes, as
// verify.Runner.Delete does: the item that input names is absent after it.
func (s *BehaviorSmokeSuite) reset(
	b *behavior.Behavior,
	input any,
) {
	f := &verify.Finding{}
	s.runner().Delete(s.T().Context(), f, b, input)
	s.Empty(f.Problems)
}

func (s *BehaviorSmokeSuite) TestReads() {
	for _, b := range behavior.All() {
		if !verifies(b) {
			continue
		}
		for _, m := range verify.Reads(b) {
			s.Run(b.Name+" "+m.Name, func() {
				s.check(s.runner().Read(s.T().Context(), b, m))
			})
		}
	}
}

func (s *BehaviorSmokeSuite) TestWrites() {
	if os.Getenv("OSAPI_INTEGRATION_WRITE_BEHAVIORS") != "1" {
		skipWrite(s.T())
	}

	s.refreshIndex()
	s.tally = map[string]*rowTally{}
	defer s.logTally()
	var examples []verify.Made
	defer func() { s.leftNothing(examples) }()
	// Before leftNothing, which requires that the interface examples left
	// no config of dummy. TestMain's prepare made it.
	defer func() { s.NoError(dropDummy()) }()

	for _, b := range behavior.All() {
		if !verifies(b) {
			continue
		}
		for _, m := range verify.Writes(b) {
			if !s.served(b, m) {
				continue
			}
			for _, ex := range m.Examples {
				s.Run(b.Name+" "+m.Name+" "+ex.Doc, func() {
					// An interface example deletes dummy, which the
					// examples after it need. This runs last, after the
					// example's own remove.
					if b.Name == "interface" {
						defer func() { s.NoError(makeDummy()) }()
					}
					// An example of hostname renames the host, and the
					// controller then knows the host by its new name. The
					// target is the machine ID, until the host has its own
					// name again.
					if b.Name == "hostname" && target != "_any" {
						named := target
						machineID := s.agentHostname("", named)
						s.Require().NotEmpty(machineID)
						target = machineID
						defer func() {
							s.follow(machineID, named)
							target = named
						}()
					}
					f := s.runner().Example(s.T().Context(), b, m, ex)
					for _, r := range f.Rows {
						s.count(b.Name, r)
					}
					examples = append(examples, f.Made)
					s.check(f)
				})
			}
		}
	}
}

// leftNothing runs each delete of the write examples again, at the end of
// the suite, and requires that none changes the target: each example's
// remove left nothing behind.
func (s *BehaviorSmokeSuite) leftNothing(
	all []verify.Made,
) {
	for _, m := range all {
		for _, it := range m.Items {
			f := &verify.Finding{}
			for _, r := range s.runner().Delete(s.T().Context(), f, it.Behavior, it.Input) {
				if r["status"] == "ok" {
					s.T().Logf("%s %v was left on the target", it.Behavior.Name, it.Input)
					s.Equal(false, r["changed"])
				}
			}
			s.Empty(f.Problems)
		}
	}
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
