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

// This file has no build tag: a scenario is data, and TestEachStepIsACommand
// checks each step against the command tree with the unit tests. The runner
// is in scenario_run_test.go, which runs against a live controller.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/cmd"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/pki"
)

// scenario is a flow of osapi commands, each step with the checks of its
// result, that the runner runs as subtests: a join, a rotation, a secret
// that a job opens.
type scenario struct {
	name string
	// writeOp is the kind of write of a scenario that writes, such as JOIN:
	// it runs with OSAPI_INTEGRATION_WRITES=1. A scenario that only reads
	// has none.
	writeOp string
	// fixture runs the steps against a fixture server of the scenario's
	// own, with controller.pki.auto_admit as fixtureAutoAdmit.
	fixture          bool
	fixtureAutoAdmit bool
	// fixtureConsumer replaces keys of the fixture's agent.consumer, such
	// as a short ack_wait; a key whose value is nil is removed.
	fixtureConsumer map[string]any
	// fixtureAgent replaces keys of the fixture's agent config, such as
	// command: {enabled: false}.
	fixtureAgent map[string]any
	// fixtureController replaces keys of the fixture's controller config,
	// such as audit: {sinks: [...]}.
	fixtureController map[string]any
	// fixtureOperator runs the fixture's NATS server in operator mode, with
	// the credentials that it makes at its first start: each agent that
	// joins gets a NATS user of its own.
	fixtureOperator bool
	// ownServer is a scenario that changes the host that runs the suite,
	// such as the keys of its agent: it skips against a deployment.
	ownServer bool
	// rootLinux is a scenario that installs the services of osapi, as root
	// on Linux with systemd: it runs only with OSAPI_INTEGRATION_SERVICES=1.
	rootLinux bool
	// ownNATS is a scenario that reads osapi's NATS server of the suite's
	// own server, which the cluster mode does not have.
	ownNATS bool
	// labOnly is a scenario that runs only against a deployment, such as a
	// reboot of a lab VM: the CI runner and the suite's own host are not
	// for it to lose.
	labOnly bool
	// target is a scenario whose steps onTarget change the target of a
	// deployment as root: it runs only against a deployment.
	target bool
	steps  []step
	// cleanup runs after the steps, also when one fails. Its failures are
	// not the scenario's.
	cleanup []step
}

// place is where a run of the suite runs: the runner reads it from the
// environment, and the gate of the runs from a line of runs.txt.
type place struct {
	// deployment is a run against the deployment that
	// OSAPI_INTEGRATION_OSAPIFILE names, such as the lab.
	deployment bool
	// rootLinux is a run as root on Linux, as on the CI runner.
	rootLinux bool
	// cluster is OSAPI_INTEGRATION_NATS=cluster.
	cluster bool
	// writes is OSAPI_INTEGRATION_WRITES=1.
	writes bool
	// services is OSAPI_INTEGRATION_SERVICES=1.
	services bool
}

// skipIn is why sc does not run in p, or "" when it runs.
func (sc scenario) skipIn(
	p place,
) string {
	switch {
	case sc.ownServer && p.deployment:
		return "changes the host that runs the suite: runs against the suite's own server"
	case sc.labOnly && !p.deployment:
		return "runs only against a deployment such as the lab: it takes the target down"
	case sc.target && !p.deployment:
		return "changes the target of a deployment as root: runs only against a deployment"
	case sc.rootLinux && !p.rootLinux:
		return "needs root on Linux, as on the CI runner"
	case sc.ownNATS && p.cluster:
		return "reads osapi's NATS server: the cluster mode has none"
	case sc.rootLinux && !p.services:
		return "installs the services of osapi on this host: set OSAPI_INTEGRATION_SERVICES=1, " +
			"as the run services of runs.txt does"
	case !sc.rootLinux && p.services:
		return "the run services runs only the scenarios that install the services of osapi"
	// The join of an agent to a cluster of NATS is what the cluster mode
	// tests, so a join runs there with no writes of the host.
	case sc.writeOp != "" && !p.writes && (!p.cluster || sc.writeOp != "JOIN"):
		return "a write: set OSAPI_INTEGRATION_WRITES=1"
	}

	return ""
}

// on is where a step's command runs.
type on int

const (
	// onSuite is a command against the suite's controller, or the lab's.
	onSuite on = iota
	// onHost is a command on the agent's host, with the server's config,
	// such as osapi pki key rotate --name agent.
	onHost
	// onFixture is a command against the scenario's fixture server.
	onFixture
	// onFixtureHost is a command on this host with no config file, such as
	// osapi install: the host of a fixture, or of the services that a
	// scenario installs.
	onFixtureHost
	// onTarget is a command as root on the target of a deployment, over
	// OSAPI_INTEGRATION_HOST_SHELL, such as the lab's ssh to a VM: an exec
	// step runs its words, and a cli step runs serviceBinary on the target.
	onTarget
	// onDirect is a command against the suite's controller, as onSuite is,
	// through the proxy with no check of the spec: a refusal whose request
	// breaks the spec, such as an update with an empty body.
	onDirect
)

// shellWords is words as one line of a shell, each word in single quotes:
// the shell of the target parses the line again.
func shellWords(
	words []string,
) string {
	quoted := make([]string, 0, len(words))
	for _, w := range words {
		quoted = append(quoted, "'"+strings.ReplaceAll(w, "'", `'\''`)+"'")
	}

	return strings.Join(quoted, " ")
}

// step is one command, or the start or the stop of a fixture's agent,
// and its checks. A step with wait runs again until its exit and its
// checks pass, or wait ends.
type step struct {
	name string
	// cli is the command and its flags, without osapi. A word in braces
	// is a placeholder: see expand.
	cli   []string
	on    on
	stdin string
	// keyDir, for onHost and onFixture, is the agent's key directory, as
	// OSAPI_AGENT_PKI_KEY_DIR: "{dir:name}" is a directory of the scenario.
	keyDir string
	// start starts the fixture's agent with that name, with keyDir and
	// join. stop stops it.
	start string
	join  string
	stop  string
	// machine joins a second machine to the fixture through its API, with
	// the token of join: the machine ID, with hostname. No agent of it runs,
	// so it is admitted and offline. A refused join exits with 1.
	machine string
	// hostname is the hostname of machine, or with start the agent.hostname
	// of the agent, as after a person renamed its host.
	hostname string
	// kill stops the fixture's agent with that name with SIGKILL, so it
	// acks nothing that it runs.
	kill string
	// logs is the fixture's agent with that name: its output so far is the
	// step's output, for the checks, and the step tries again within wait.
	logs string
	// background, with cli on the fixture, starts the command and goes on
	// at once: a job whose agent the next steps kill. The scenario's end
	// stops it.
	background bool
	// exits, with start, is that the agent must stop with an error within
	// wait: a join that the controller refuses.
	exits bool
	// fails is that the command must exit with an error.
	fails bool
	// direct, with fails on the suite, sends the command to the controller
	// as runDirect does, not through the spec proxy: a refusal of a request
	// that breaks the spec, such as an empty body.
	direct bool
	// anyExit is a command whose exit is not judged, such as a change that
	// cuts the agent off: whether its answer comes back first is a race.
	anyExit bool
	// exec is a program of the host, not osapi, such as systemctl, whose
	// output the checks read.
	exec   []string
	checks []check
	// capture keeps the value of a JSON path of the output under a name,
	// for the placeholders of the later steps.
	capture map[string]string
	// wait is how long the step may try again for its exit and its checks,
	// pause apart. A step with no wait sleeps pause after it runs.
	wait  time.Duration
	pause time.Duration
	// skipIf skips the scenario when it matches the output: the host
	// cannot run it, such as one with no docker.
	skipIf *check
	// ownServer is a step that reads what only the suite's own server
	// makes, such as a join string of its own NATS: it is skipped against
	// a deployment.
	ownServer bool
}

// check is a relation of the values at a JSON path of a step's output.
//
// A path is fields by dots: results[0].status, items[*].fingerprint, and
// items[state=Ready].hostname, the items whose state is Ready;
// items[state!=Ready] are the others. "" is the whole output, "!stderr" the error output, and "!all" both.
//
// ==, !=, <=, prefix, nonempty, empty and encryptionkey hold for each value at the path,
// and the path must have one. <= compares two integers. has and lacks are that the values include
// want, or do not. contains and absent are that each value has want in it,
// or does not. file and nofile are that want names a file, or does not: the
// path is not read.
type check struct {
	path string
	op   string
	want string
}

var checkOps = []string{
	"==", "!=", "<=", "prefix", "nonempty", "empty", "encryptionkey",
	"has", "lacks", "contains", "absent", "file", "nofile",
}

// values is each value at path in doc, a decoded JSON document.
func values(
	doc any,
	path string,
) []any {
	cur := []any{doc}
	for _, seg := range splitStepPath(path) {
		name, sel, hasSel := strings.Cut(seg, "[")
		var next []any
		for _, v := range cur {
			if name != "" {
				m, ok := v.(map[string]any)
				if !ok {
					continue
				}
				v, ok = m[name]
				if !ok {
					continue
				}
			}
			if !hasSel {
				next = append(next, v)

				continue
			}
			list, ok := v.([]any)
			if !ok {
				continue
			}
			sel = strings.TrimSuffix(sel, "]")
			switch k, want, isFilter := strings.Cut(sel, "="); {
			case sel == "*":
				next = append(next, list...)
			case isFilter:
				k, not := strings.CutSuffix(k, "!")
				for _, item := range list {
					if m, ok := item.(map[string]any); ok && (text(nested(m, k)) == want) != not {
						next = append(next, item)
					}
				}
			default:
				var i int
				if _, err := fmt.Sscan(sel, &i); err == nil && i >= 0 && i < len(list) {
					next = append(next, list[i])
				}
			}
		}
		cur = next
	}

	return cur
}

// splitStepPath splits a path at each dot that is not in brackets, so a filter
// value such as a hostname can have dots.
func splitStepPath(
	path string,
) []string {
	if path == "" {
		return nil
	}
	var out []string
	depth, start := 0, 0
	for i, r := range path {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case '.':
			if depth == 0 {
				out = append(out, path[start:i])
				start = i + 1
			}
		}
	}

	return append(out, path[start:])
}

// nested is the value at key in m, where key names a field of a field with a
// dot, such as operation.type.
func nested(
	m map[string]any,
	key string,
) any {
	var cur any = m
	for _, part := range strings.Split(key, ".") {
		next, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = next[part]
	}

	return cur
}

// text is a JSON value as the checks compare it.
func text(
	v any,
) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		// A large number is still digits, as the API wrote it, not 6.7e+07.
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return fmt.Sprintf("%t", t)
	default:
		b, _ := json.Marshal(t)

		return string(b)
	}
}

// eval is the reason that c does not hold for vals, or "".
func (c check) eval(
	vals []string,
	exists func(string) bool,
) string {
	// show is a value as the reason prints it. The reason goes to a CI log,
	// so a value at a secret key, such as a join string or a revealed
	// value, and the value that the check wants there, are never printed,
	// and redact takes each secret out of another value.
	key := c.path[strings.LastIndex(c.path, ".")+1:]
	atSecret := slices.ContainsFunc(secretKeys, func(k string) bool {
		return strings.EqualFold(k, key)
	})
	show := func(s string) string {
		if atSecret {
			return "[redacted]"
		}

		return redact(s)
	}
	each := func(ok func(string) bool) string {
		if len(vals) == 0 {
			return fmt.Sprintf("%q has no value", c.path)
		}
		for _, v := range vals {
			if !ok(v) {
				return fmt.Sprintf("%q is %q: not %s %q", c.path, show(v), c.op, show(c.want))
			}
		}

		return ""
	}
	switch c.op {
	case "==":
		return each(func(v string) bool { return v == c.want })
	case "!=":
		return each(func(v string) bool { return v != c.want })
	case "<=":
		return each(func(v string) bool {
			n, err := strconv.Atoi(v)
			want, werr := strconv.Atoi(c.want)

			return err == nil && werr == nil && n <= want
		})
	case "prefix":
		return each(func(v string) bool { return strings.HasPrefix(v, c.want) })
	case "nonempty":
		return each(func(v string) bool { return v != "" })
	case "empty":
		if len(vals) == 0 {
			return ""
		}

		return each(func(v string) bool { return v == "" })
	case "encryptionkey":
		return each(pki.ValidEncryptionKey)
	case "contains":
		return each(func(v string) bool { return strings.Contains(v, c.want) })
	case "absent":
		for _, v := range vals {
			if strings.Contains(v, c.want) {
				return fmt.Sprintf("%q has %q", c.path, show(c.want))
			}
		}

		return ""
	case "has":
		if slices.Contains(vals, c.want) {
			return ""
		}

		shown := make([]string, len(vals))
		for i, v := range vals {
			shown[i] = show(v)
		}

		return fmt.Sprintf("%q is %q: it has no %q", c.path, shown, show(c.want))
	case "lacks":
		if !slices.Contains(vals, c.want) {
			return ""
		}

		return fmt.Sprintf("%q has %q", c.path, show(c.want))
	case "file":
		if exists(c.want) {
			return ""
		}

		return c.want + " is not there"
	case "nofile":
		if !exists(c.want) {
			return ""
		}

		return c.want + " is there"
	}

	return "unknown check " + c.op
}

// secretKeys are the JSON keys whose value a failure's message must not
// print: each name that the audit redacts, which is its denylist and the
// secret.Value fields of each behavior and endpoint group, and the secrets
// that only an output has, a join string, NATS creds, a seed and a JWT.
var secretKeys = func() []string {
	keys := audit.SensitiveFields()
	maps.Copy(keys, endpoint.SecretFields())
	maps.Copy(keys, behavior.SecretFields())
	for _, k := range []string{"join", "creds", "seed", "jwt"} {
		keys[k] = true
	}

	return slices.Sorted(maps.Keys(keys))
}()

// secrets matches each string value of a secret key, also in escaped JSON,
// and the token, pass and creds of a join string. A value in escaped JSON is
// replaced to the end of the string that holds it.
var secrets = regexp.MustCompile(`(?i)(\\*"(?:` + strings.Join(secretKeys, "|") +
	`)\\*"\s*:\s*\\*")(?:[^"\\]|\\.)*|((?:token|pass|creds)=)[^"&\s]*`)

// secretValues matches a secret key and the first character of a value that
// is not a string: an object, an array, a number, a bool or null. Group 1 is
// the backslashes before the key, which escaped JSON has.
var secretValues = regexp.MustCompile(`(?i)(\\*)"(?:` + strings.Join(secretKeys, "|") +
	`)\\*"\s*:\s*[^\s"\\]`)

// redact is s with each secret replaced. A value of a secret key that is not
// a string is replaced whole, not leaf by leaf: the replacement needs no
// knowledge of its shape, so it holds for each JSON type and for a value
// that clip cut.
func redact(
	s string,
) string {
	s = secrets.ReplaceAllString(s, "${1}${2}[redacted]")
	var b strings.Builder
	for {
		m := secretValues.FindStringSubmatchIndex(s)
		if m == nil {
			return b.String() + s
		}
		start := m[1] - 1
		b.WriteString(s[:start] + "[redacted]")
		s = s[start+valueLen(s[start:], m[3] > m[2]):]
	}
}

// valueLen is the length of the JSON value at the start of s that is not a
// string: to its closing bracket, or to the comma or bracket after a number,
// a bool or null. In escaped JSON it is to the end of the string that holds
// it, as for a string value. A value that clip cut goes to the end of s.
func valueLen(
	s string,
	escaped bool,
) int {
	depth, inString := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case escaped && c == '"':
			return i
		case escaped:
		case c == '"':
			inString = !inString
		case inString:
		case c == '{' || c == '[':
			depth++
		case (c == '}' || c == ']') && depth == 0, c == ',' && depth == 0:
			return i
		case c == '}' || c == ']':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}

	return len(s)
}

// clip is the start of s, for a failure's message or a log line: an input
// such as content over 1 MiB would print a line that the CI log cannot take.
func clip(
	s string,
) string {
	if len(s) > 600 {
		return s[:600] + "..."
	}

	return s
}

// noValue is why a capture kept nothing: no value at path, with the start
// of the output, so the failure shows what the command printed.
func noValue(
	path string,
	name string,
	output string,
) string {
	return fmt.Sprintf("no value at %q to keep as %s, in: %s", path, name, redact(clip(output)))
}

// placeholder is a word in braces: a name that a step captured, or one of
// target, stamp, subject, build, dir:<name>, wrongfp:<name> and urlq:<name>,
// the value of name as a URL query escapes it. subject is the subject of the
// suite's token, which each step that is not on a fixture runs with. build is
// the binary of the suite, this build of osapi.
var placeholder = regexp.MustCompile(`\{([a-z][a-zA-Z0-9]*)(?::([a-zA-Z0-9-]+))?\}`)

// builtins are the placeholders that the runner gives each scenario.
var builtins = []string{"target", "stamp", "subject", "build", "dir", "wrongfp", "urlq"}

// expand fills each placeholder of s from vars, and the others with fn.
func expand(
	s string,
	vars map[string]string,
	fn func(name string, arg string) (string, bool),
) (string, error) {
	var err error
	out := placeholder.ReplaceAllStringFunc(s, func(m string) string {
		p := placeholder.FindStringSubmatch(m)
		if v, ok := fn(p[1], p[2]); ok {
			return v
		}
		if v, ok := vars[p[1]]; ok {
			return v
		}
		err = fmt.Errorf("%s: no step captured %s", s, p[1])

		return m
	})

	return out, err
}

// commandOf is the command of a step's words in root, and its flags.
func commandOf(
	root *cobra.Command,
	words []string,
) (*cobra.Command, []string, error) {
	var path, flags []string
	for _, w := range words {
		switch {
		case strings.HasPrefix(w, "--"):
			name, _, _ := strings.Cut(strings.TrimPrefix(w, "--"), "=")
			flags = append(flags, name)
		case len(flags) == 0:
			path = append(path, w)
		}
	}
	c, rest, err := root.Find(path)
	if err != nil {
		return nil, nil, err
	}
	if len(rest) > 0 || !c.Runnable() {
		return nil, nil, fmt.Errorf("%q is not a command", strings.Join(path, " "))
	}

	return c, flags, nil
}

// ScenarioTestSuite checks each scenario's steps with no controller.
type ScenarioTestSuite struct {
	suite.Suite
}

// TestEachStepIsACommand: each step names a command that exists, with
// flags of that command, its checks are known checks, and each placeholder
// is a builtin or a name that an earlier step captured.
func (s *ScenarioTestSuite) TestEachStepIsACommand() {
	root := cmd.Root()
	s.NotEmpty(scenarios())
	for _, sc := range scenarios() {
		s.Run(sc.name, func() {
			s.NotEmpty(sc.steps)
			captured := map[string]bool{}
			for _, st := range append(append([]step{}, sc.steps...), sc.cleanup...) {
				s.checkStep(root, sc, st, captured)
			}
			for _, st := range sc.cleanup {
				// The exit of a cleanup step is not judged.
				s.T().Logf("%s: %s: a direct cleanup step", sc.name, st.name)
				s.False(st.direct)
			}
		})
	}
}

func (s *ScenarioTestSuite) checkStep(
	root *cobra.Command,
	sc scenario,
	st step,
	captured map[string]bool,
) {
	s.T().Logf("%s: each step has a name", sc.name)
	s.NotEmpty(st.name)
	kinds := 0
	for _, set := range []bool{
		len(st.cli) > 0, st.start != "", st.stop != "", st.kill != "", st.logs != "", len(st.exec) > 0,
		st.machine != "",
	} {
		if set {
			kinds++
		}
	}
	s.T().Logf("%s: %s: a step is one of cli, start, stop, kill, logs, exec and machine",
		sc.name,
		st.name)
	s.Equal(
		1,
		kinds,
	)
	if len(st.cli) > 0 {
		c, flags, err := commandOf(root, st.cli)
		s.T().Logf("%s: %s", sc.name, st.name)
		if s.NoError(err) {
			for _, f := range flags {
				s.T().Logf("%s: %s: %s has no flag --%s",
					sc.name,
					st.name,
					c.CommandPath(),
					f)
				s.NotNil(
					c.Flag(f),
				)
			}
		}
	}
	if st.background {
		s.T().Logf("%s: %s: a background step runs on the fixture", sc.name, st.name)
		s.Equal(onFixture, st.on)
	}
	if st.direct {
		s.T().Logf("%s: %s: a direct step is a refusal of a cli step on the suite",
			sc.name, st.name)
		s.True(len(st.cli) > 0 && st.on == onSuite && st.fails && !st.anyExit)
	}
	if st.on == onFixture || st.start != "" || st.stop != "" ||
		st.kill != "" || st.logs != "" || st.machine != "" {
		s.T().Logf("%s: %s: a fixture step in a scenario with no fixture", sc.name, st.name)
		s.True(sc.fixture)
	}
	if st.on == onFixtureHost {
		// A command with no config runs only on a host that the scenario
		// makes: a fixture's, or the services' of the run services.
		s.T().Logf("%s: %s: an onFixtureHost step in a scenario with no fixture and no "+
			"services", sc.name, st.name)
		s.True(sc.fixture || sc.rootLinux)
	}
	if st.on == onTarget {
		s.T().Logf("%s: %s: an onTarget step in a scenario that is not a target scenario",
			sc.name, st.name)
		s.True(sc.target)
	}
	if st.on == onDirect {
		// runDirect reaches the suite's controller, not the fixture's.
		s.T().Logf("%s: %s: an onDirect step in a fixture scenario", sc.name, st.name)
		s.False(sc.fixture)
	}
	if sc.target && len(st.exec) > 0 {
		// The host of the suite is not the target.
		s.T().Logf("%s: %s: an exec step of a target scenario that is not onTarget",
			sc.name, st.name)
		s.Equal(onTarget, st.on)
	}
	if len(st.exec) > 0 {
		// Each Linux host with systemd has both: sh runs the tools of the
		// upgrade, such as curl and sha256sum.
		s.T().Logf("%s: %s: exec runs only known programs",
			sc.name,
			st.name)
		s.Contains(
			[]string{"systemctl", "sh"},
			st.exec[0],
		)
	}
	s.T().Logf("%s: %s: placeholders that are not a builtin, and that no step captured before",
		sc.name,
		st.name)
	s.Empty(unknownPlaceholders(st, captured))
	for _, path := range st.capture {
		// The job list of a shared controller has the jobs of each run and of
		// each other client. Thus a job is found by its own input, not as the
		// newest job of a type. A fixture has a controller of its own.
		if st.on != onFixture && len(st.cli) > 2 &&
			slices.Equal(st.cli[:3], []string{"client", "job", "list"}) {
			s.Contains(path, "[operation.data.")
		}
	}
	all := slices.Clone(st.checks)
	if st.skipIf != nil {
		all = append(all, *st.skipIf)
	}
	for _, c := range all {
		s.T().Logf("%s: %s: an unknown check", sc.name, st.name)
		s.Contains(checkOps, c.op)
	}
}

// unknownPlaceholders is each placeholder of st that is not a builtin and
// that no step before it captured. It adds the captures of st to captured.
// A check of st can read them, but its command and its capture paths
// cannot: the runner keeps them after the command, in no fixed order.
func unknownPlaceholders(
	st step,
	captured map[string]bool,
) []string {
	var unknown []string
	known := func(words ...string) {
		for _, w := range words {
			for _, m := range placeholder.FindAllStringSubmatch(w, -1) {
				if !slices.Contains(builtins, m[1]) && !captured[m[1]] {
					unknown = append(unknown, m[0])
				}
			}
		}
	}
	known(
		append(append(append([]string{}, st.cli...), st.exec...),
			st.keyDir, st.join, st.stdin, st.machine, st.hostname)...)
	for _, path := range st.capture {
		known(path)
	}
	for name := range st.capture {
		captured[name] = true
	}
	all := slices.Clone(st.checks)
	if st.skipIf != nil {
		all = append(all, *st.skipIf)
	}
	for _, c := range all {
		known(c.path, c.want)
	}

	return unknown
}

// TestUnknownPlaceholders: a placeholder of a step is a builtin, or a name
// that a step before it captured.
func (s *ScenarioTestSuite) TestUnknownPlaceholders() {
	tests := []struct {
		name     string
		captured map[string]bool
		st       step
		want     []string
	}{
		{
			name: "a builtin in a command",
			st:   step{cli: []string{"client", "agent", "get", "--hostname", "{target}"}},
		},
		{
			name:     "a name that a step before captured, in a command",
			captured: map[string]bool{"job": true},
			st:       step{cli: []string{"client", "job", "get", "--id", "{job}"}},
		},
		{
			name: "a name that no step captured, in a command",
			st:   step{cli: []string{"client", "job", "get", "--id", "{nosuch}"}},
			want: []string{"{nosuch}"},
		},
		{
			name: "a builtin in a capture path",
			st: step{
				capture: map[string]string{"job": "items[operation.data.name=osapi{stamp}].id"},
			},
		},
		{
			name: "a name that no step captured, in a capture path",
			st:   step{capture: map[string]string{"job": "items[operation.data.name={nosuch}].id"}},
			want: []string{"{nosuch}"},
		},
		{
			name: "a capture path that names a capture of its own step",
			st:   step{capture: map[string]string{"job": "items[id={job}].id"}},
			want: []string{"{job}"},
		},
		{
			name: "a check that reads a capture of its own step",
			st: step{
				capture: map[string]string{"job": "id"},
				checks:  []check{{path: "id", op: "==", want: "{job}"}},
			},
		},
		{
			name: "a name that no step captured, in a check",
			st:   step{checks: []check{{path: "items[id={nosuch}].id", op: "nonempty"}}},
			want: []string{"{nosuch}"},
		},
		{
			name: "a name that no step captured, in a skip",
			st:   step{skipIf: &check{path: "id", op: "==", want: "{nosuch}"}},
			want: []string{"{nosuch}"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			captured := map[string]bool{}
			maps.Copy(captured, tt.captured)
			s.Equal(tt.want, unknownPlaceholders(tt.st, captured))
		})
	}
}

// TestNoValue: the reason of a capture that kept nothing shows the start of
// the output, with each secret replaced.
func (s *ScenarioTestSuite) TestNoValue() {
	const reason = `no value at "items[0].id" to keep as job, in: `
	type row struct {
		name   string
		output string
		want   string
	}
	// Each name that the audit redacts is a row: its denylist, and the
	// secret.Value fields of each behavior and endpoint group.
	names := audit.SensitiveFields()
	maps.Copy(names, endpoint.SecretFields())
	maps.Copy(names, behavior.SecretFields())
	keyed := make([]row, 0, len(names))
	for _, k := range slices.Sorted(maps.Keys(names)) {
		keyed = append(keyed, row{
			name:   "the secret key " + k,
			output: `{"` + k + `":"s3cret"}`,
			want:   reason + `{"` + k + `":"[redacted]"}`,
		})
	}
	tests := append([]row{
		{
			name:   "the output",
			output: `{"items":[]}`,
			want:   `no value at "items[0].id" to keep as job, in: {"items":[]}`,
		},
		{
			name:   "a token in the output",
			output: `{"token":"eyJhbGciOi"}`,
			want:   `no value at "items[0].id" to keep as job, in: {"token":"[redacted]"}`,
		},
		{
			name:   "a password with a space and a quote",
			output: `{"password":"a b\"c","id":""}`,
			want:   reason + `{"password":"[redacted]","id":""}`,
		},
		{
			name:   "a seed, a jwt and creds",
			output: `{"seed":"SUACSSL3","jwt":"eyJ0eXAi","creds":"LS0tLS1C"}`,
			want:   reason + `{"seed":"[redacted]","jwt":"[redacted]","creds":"[redacted]"}`,
		},
		{
			name:   "a token in escaped JSON",
			output: `{"stdout":"{\"token\":\"eyJhbGciOi\"}"}`,
			want:   reason + `{"stdout":"{\"token\":\"[redacted]"}`,
		},
		{
			name:   "a join string in escaped JSON",
			output: `{"stdout":"{\"join\":\"tls://nats.example.com:4222?user=u&pass=p\"}"}`,
			want:   reason + `{"stdout":"{\"join\":\"[redacted]"}`,
		},
		{
			name:   "a secret key with an object",
			output: `{"env":{"K":"v,}","L":{"M":"w"}},"id":"x"}`,
			want:   reason + `{"env":[redacted],"id":"x"}`,
		},
		{
			name:   "a secret key with an array",
			output: `{"env":["v",["w"]],"id":"x"}`,
			want:   reason + `{"env":[redacted],"id":"x"}`,
		},
		{
			name:   "a secret key with a number and a bool",
			output: `{"password":1234,"token":true}`,
			want:   reason + `{"password":[redacted],"token":[redacted]}`,
		},
		{
			name:   "a secret key with an object in escaped JSON",
			output: `{"stdout":"{\"env\":{\"K\":\"v\"},\"id\":\"x\"}","id":"y"}`,
			want:   reason + `{"stdout":"{\"env\":[redacted]","id":"y"}`,
		},
		{
			name:   "a secret key with an object that the clip cut",
			output: `{"env":{"K":"v"`,
			want:   reason + `{"env":[redacted]`,
		},
		{
			name:   "an output longer than a message takes",
			output: strings.Repeat("a", 700),
			want: `no value at "items[0].id" to keep as job, in: ` +
				strings.Repeat("a", 600) + "...",
		},
	}, keyed...)
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, noValue("items[0].id", "job", tt.output))
		})
	}
}

// TestChecks: the checks of a step read the output as their doc says.
func (s *ScenarioTestSuite) TestChecks() {
	var doc any
	s.Require().NoError(json.Unmarshal([]byte(`{"items":[
		{"hostname":"a.local","state":"Ready","n":2,"ok":true,"op":{"type":"node.x.create"}},
		{"hostname":"b","state":"Pending","n":3,"ok":false,"op":{"type":"node.y.create"}}],
		"join":"tls://nats.example.com:4222?token=SECRET-TOKEN&user=u&pass=SECRET-PASS&fp=old",
		"value":"glpat-SECRET",
		"note":"token=SECRET-TOKEN",
		"size":67108864}`), &doc))
	none := func(string) bool { return false }
	tests := []struct {
		name   string
		path   string
		c      check
		fail   bool
		reason string
	}{
		{
			name: "a large number is its digits, not e-notation",
			path: "size",
			c:    check{op: "==", want: "67108864"},
		},
		{
			name: "a filter, a value with a dot",
			path: "items[state=Ready].hostname",
			c:    check{op: "==", want: "a.local"},
		},
		{
			name: "a filter for the items that do not have the value",
			path: "items[state!=Ready].hostname",
			c:    check{op: "lacks", want: "a.local"},
		},
		{
			name: "a filter on a field of a field",
			path: "items[op.type=node.y.create].hostname",
			c:    check{op: "==", want: "b"},
		},
		{
			name: "a filter on a field that is not a map",
			path: "items[state.type=Ready].hostname",
			c:    check{op: "nonempty"},
			fail: true,
		},
		{name: "an index", path: "items[1].n", c: check{op: "==", want: "3"}},
		{name: "each value", path: "items[*].state", c: check{op: "==", want: "Ready"}, fail: true},
		{name: "has", path: "items[*].hostname", c: check{op: "has", want: "b"}},
		{name: "lacks", path: "items[*].hostname", c: check{op: "lacks", want: "c"}},
		{
			name: "lacks a value that is there",
			path: "items[*].hostname",
			c:    check{op: "lacks", want: "b"},
			fail: true,
		},
		{name: "at most a number", path: "items[*].n", c: check{op: "<=", want: "3"}},
		{
			name: "more than a number",
			path: "items[*].n",
			c:    check{op: "<=", want: "2"},
			fail: true,
		},
		{
			name: "at most a number, with a value that is not one",
			path: "items[0].hostname",
			c:    check{op: "<=", want: "3"},
			fail: true,
		},
		{name: "a bool", path: "items[0].ok", c: check{op: "==", want: "true"}},
		{name: "a path with no value", path: "items[9].n", c: check{op: "nonempty"}, fail: true},
		{name: "empty, with no value", path: "nothing", c: check{op: "empty"}},
		{name: "a prefix", path: "items[0].hostname", c: check{op: "prefix", want: "a."}},
		{name: "contains", path: "items[*].state", c: check{op: "contains", want: "e"}},
		{name: "absent", path: "items[*].state", c: check{op: "absent", want: "Ready"}, fail: true},
		{name: "nofile", c: check{op: "nofile", want: "/nothing/here"}},
		{name: "file", c: check{op: "file", want: "/nothing/here"}, fail: true},
		{
			name:   "a join string that fails a check is not printed",
			path:   "join",
			c:      check{op: "contains", want: "fp=new"},
			reason: `"join" is "[redacted]": not contains "[redacted]"`,
		},
		{
			name:   "a revealed value that fails a check is not printed, nor the value it wants",
			path:   "value",
			c:      check{op: "==", want: "glpat-OTHER"},
			reason: `"value" is "[redacted]": not == "[redacted]"`,
		},
		{
			name:   "a secret in a value of another key is redacted",
			path:   "note",
			c:      check{op: "==", want: "x"},
			reason: `"note" is "token=[redacted]": not == "x"`,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var vals []string
			for _, v := range values(doc, tt.path) {
				vals = append(vals, text(v))
			}
			tt.c.path = tt.path
			got := tt.c.eval(vals, none)
			switch {
			case tt.reason != "":
				s.Equal(tt.reason, got)
			case tt.fail:
				s.NotEmpty(got)
			default:
				s.Empty(got)
			}
		})
	}
}

// TestExpand: a placeholder is a builtin, or a captured value.
func (s *ScenarioTestSuite) TestExpand() {
	fn := func(name, arg string) (string, bool) {
		if name == "dir" {
			return "/tmp/" + arg, true
		}

		return "", false
	}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a placeholder is a builtin, or a captured value",
			validateFunc: func() {
				got, err := expand(
					"--key-dir={dir:token} --id {id}",
					map[string]string{"id": "7"},
					fn,
				)
				s.NoError(err)
				s.Equal("--key-dir=/tmp/token --id 7", got)
			},
		},
		{
			name: "when a placeholder is neither, it is an error",
			validateFunc: func() {
				_, err := expand("{missing}", nil, fn)
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ScenarioTestSuite) TestShellWords() {
	tests := []struct {
		name  string
		words []string
	}{
		{name: "plain words", words: []string{"install", "--agent", "--json"}},
		{name: "a word with spaces", words: []string{"a b", "c"}},
		{name: "a word with a quote", words: []string{"it's", "''"}},
		{name: "a script and its arguments", words: []string{"x=\"$1\"; echo $x", "/var/tmp"}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// The shell of the target parses the line, as ssh makes it do.
			out, err := exec.Command("sh", "-c", `printf '%s\n' `+shellWords(tc.words)).Output()
			s.Require().NoError(err)
			s.Equal(strings.Join(tc.words, "\n")+"\n", string(out))
		})
	}
}

func (s *ScenarioTestSuite) TestTargetRunsOnlyAgainstADeployment() {
	sc := targetUpgradeScenario()
	tests := []struct {
		name string
		p    place
		runs bool
	}{
		{name: "a deployment with writes", p: place{deployment: true, writes: true}, runs: true},
		{name: "a deployment with no writes", p: place{deployment: true}},
		{name: "the run server", p: place{rootLinux: true, writes: true}},
		{name: "the run services", p: place{rootLinux: true, services: true}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.runs, sc.skipIn(tc.p) == "")
		})
	}
}

func TestScenarioTestSuite(t *testing.T) {
	suite.Run(t, new(ScenarioTestSuite))
}
