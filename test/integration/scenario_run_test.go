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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/verify"
)

// ScenarioSuite runs each scenario of scenarios_test.go against a live
// controller: each scenario is a subtest, and each of its steps one under
// it. A step that fails stops its scenario, since the later steps read what
// it made.
type ScenarioSuite struct {
	suite.Suite
}

// run is one scenario as it runs: its fixture, the values its steps
// captured, and the fixture's agents it started.
type run struct {
	s     *ScenarioSuite
	f     *fixtureServer
	base  string
	stamp string
	vars  map[string]string
	procs map[string]*fixtureProc
	// bin is the binary of an onFixtureHost step.
	bin string
	// bg is each command of a background step, which the end stops.
	bg []*exec.Cmd
}

func (s *ScenarioSuite) TestScenarios() {
	for _, sc := range scenarios() {
		s.Run(sc.name, func() {
			s.runScenario(sc)
		})
	}
}

func (s *ScenarioSuite) runScenario(
	sc scenario,
) {
	t := s.T()
	if why := sc.skipIn(place{
		deployment: deployment(),
		rootLinux:  runtime.GOOS == "linux" && os.Geteuid() == 0,
		cluster:    natsCluster,
		writes:     runWrites,
		services:   servicesRun,
	}); why != "" {
		t.Skip(why)
	}
	if sc.rootLinux {
		if _, err := exec.LookPath("systemctl"); err != nil {
			t.Skip("needs systemd: this host has no systemctl")
		}
	}
	if sc.target && len(hostShell()) == 0 {
		t.Skip("changes the target as root: set OSAPI_INTEGRATION_HOST_SHELL to the command " +
			"that reaches it, as just int of osapi-lab does")
	}
	if sc.writeOp == "CONTROLLER_KEY_ROTATE" {
		defer lockControllerKey(t)()
	}
	r := &run{
		s: s, vars: map[string]string{}, procs: map[string]*fixtureProc{},
		stamp: fmt.Sprintf("%08d", time.Now().UnixNano()%100000000),
		bin:   binaryPath,
	}
	if sc.rootLinux {
		// The units of an install run the binary as their own users, and the
		// suite's temporary directory is root's alone.
		s.Require().NoError(copyFile(binaryPath, serviceBinary, 0o755))
		//nolint:errcheck // a cleanup at the end of the run has nothing to tell
		defer func() { _ = os.Remove(serviceBinary) }()
		r.bin = serviceBinary
	}
	r.base = t.TempDir()
	if sc.fixture {
		// In the cluster mode a scenario in operator mode, such as the
		// revocation, runs on a cluster of its own.
		start := startFixture
		if natsCluster && sc.fixtureOperator {
			start = startClusterFixture
		}
		r.f = start(t, sc.fixtureAutoAdmit, func(cfg map[string]any) {
			agent, _ := cfg["agent"].(map[string]any)
			consumer, _ := agent["consumer"].(map[string]any)
			for k, v := range sc.fixtureConsumer {
				if v == nil {
					delete(consumer, k)
				} else {
					consumer[k] = v
				}
			}
			for k, v := range sc.fixtureAgent {
				agent[k] = v
			}
			controller, _ := cfg["controller"].(map[string]any)
			for k, v := range sc.fixtureController {
				controller[k] = v
			}
			if sc.fixtureOperator {
				// With no auth of their own, the controller and the
				// fixture's host agent connect with the credentials that the
				// server makes, as on a host where osapi runs its NATS.
				nats, _ := cfg["nats"].(map[string]any)
				server, _ := nats["server"].(map[string]any)
				server["auth"] = map[string]any{"type": "operator"}
				for _, c := range []map[string]any{cfg["controller"].(map[string]any), agent} {
					n, _ := c["nats"].(map[string]any)
					n["auth"] = map[string]any{"type": "none"}
				}
			}
		})
		r.base = r.f.dir
	}
	defer r.cleanup(sc.cleanup)

	for _, st := range sc.steps {
		var skip string
		ok := s.Run(st.name, func() {
			skip = r.step(st)
		})
		if skip != "" {
			t.Skip(skip)
		}
		if !ok {
			return
		}
	}
}

// lockControllerKey waits for the lock of the rotations of the controller's
// key, and returns its release. The runs of the lab share one controller, and
// a rotation that a different run starts right after a switch moves the key
// before the run reads the switch.
// shortcut: a lock file holds only the runs of one host, as the lab's on its
// hub; runs from two hosts against one controller need a lock on it.
func lockControllerKey(
	t *testing.T,
) func() {
	t.Helper()

	path := filepath.Join(os.TempDir(), "osapi-integration-controller-key.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("open the lock of the controller's key: %v", err)
	}
	fd := int(f.Fd())
	if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		t.Logf("waits for %s: a different run rotates the controller's key", path)
		if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
			//nolint:errcheck // the lock failed, and its error tells why
			_ = f.Close()
			t.Fatalf("lock the controller's key: %v", err)
		}
	}

	return func() {
		//nolint:errcheck // the close releases the lock, and the run has ended
		_ = f.Close()
	}
}

// cleanup runs each cleanup step whose placeholders a step captured, and
// stops each agent that the scenario started. Its failures are not the
// scenario's.
func (r *run) cleanup(
	steps []step,
) {
	for _, st := range steps {
		args, err := r.expandAll(append(append([]string{}, st.cli...), st.exec...))
		if err != nil {
			continue
		}
		_, _, _ = r.command(st, args, "")
	}
	for _, p := range r.procs {
		r.f.stopProc(p)
	}
	for _, c := range r.bg {
		//nolint:errcheck // a background command can end before the cleanup
		_ = c.Process.Kill()
		//nolint:errcheck // a command that the cleanup kills ends with an error
		_ = c.Wait()
	}
}

// builtin is the value of the placeholders that each scenario has.
func (r *run) builtin(
	name string,
	arg string,
) (string, bool) {
	switch name {
	case "target":
		return target, true
	case "stamp":
		return r.stamp, true
	case "build":
		return binaryPath, true
	case "subject":
		// The suite holds the token that it runs with, so it does not
		// verify the signature.
		var claims jwt.RegisteredClaims
		_, _, err := jwt.NewParser().ParseUnverified(token, &claims)
		r.s.Require().NoError(err)

		return claims.Subject, true
	case "dir":
		dir := filepath.Join(r.base, "agent-"+arg)
		r.s.Require().NoError(os.MkdirAll(dir, 0o700))

		return dir, true
	case "wrongfp":
		return wrongFingerprint(r.s.T(), r.vars[arg]), true
	case "urlq":
		return url.QueryEscape(r.vars[arg]), true
	}

	return "", false
}

func (r *run) expand(
	s string,
) (string, error) {
	return expand(s, r.vars, r.builtin)
}

func (r *run) expandAll(
	words []string,
) ([]string, error) {
	out := make([]string, 0, len(words))
	for _, w := range words {
		v, err := r.expand(w)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}

	return out, nil
}

// step runs st until its exit and its checks hold, or its wait ends, and
// returns the reason to skip the scenario, when its skipIf matched.
func (r *run) step(
	st step,
) string {
	s := r.s
	if st.ownServer && deployment() {
		s.T().Skip("reads what only the suite's own server makes")
	}
	keyDir, err := r.expand(st.keyDir)
	s.Require().NoError(err)
	switch {
	case st.start != "":
		if reason := noLocalAgent(); reason != "" {
			return reason
		}
		join, err := r.expand(st.join)
		s.Require().NoError(err)
		hostname, err := r.expand(st.hostname)
		s.Require().NoError(err)
		p := r.f.startAgent(keyDir, join, hostname)
		r.procs[st.start] = p
		if !st.exits && st.pause > 0 {
			time.Sleep(st.pause)
		}
		if st.exits {
			code := p.exited(st.wait)
			s.T().Logf("the agent still runs after %s: the controller admitted it",
				st.wait)
			s.NotEqual(
				-1,
				code,
			)
			s.T().Logf("the agent stopped with no error:\n%s",
				redact(tail(p.out.String(), 20)))
			s.NotZero(
				code,
			)
			r.f.stopProc(p)
			delete(r.procs, st.start)
		}

		return ""
	case st.stop != "":
		r.f.stopProc(r.procs[st.stop])
		delete(r.procs, st.stop)

		return ""
	case st.kill != "":
		p := r.procs[st.kill]
		s.T().Logf("no agent %s to kill", st.kill)
		s.Require().NotNil(p)
		//nolint:errcheck // an agent that ended refuses the kill, and done tells the end
		_ = p.cmd.Process.Kill()
		<-p.done
		delete(r.procs, st.kill)

		return ""
	case st.background:
		args, err := r.expandAll(st.cli)
		s.Require().NoError(err)
		cmd := exec.Command(binaryPath, append([]string{"-f", r.f.cfg}, args...)...)
		cmd.Env = r.f.env
		s.Require().NoError(cmd.Start())
		r.bg = append(r.bg, cmd)
		if st.pause > 0 {
			time.Sleep(st.pause)
		}

		return ""
	}

	words := append(append([]string{}, st.cli...), st.exec...)
	if st.machine != "" {
		words = []string{st.machine, st.hostname, st.join}
	}
	args, err := r.expandAll(words)
	s.Require().NoError(err)
	stdin, err := r.expand(st.stdin)
	s.Require().NoError(err)

	deadline := time.Now().Add(st.wait)
	var why string
	for {
		var stdout, stderr string
		var code int
		switch {
		case st.logs != "":
			p := r.procs[st.logs]
			s.T().Logf("no agent %s to read", st.logs)
			s.Require().NotNil(p)
			stdout = p.out.String()
		case st.machine != "":
			if err := r.f.joinMachine(args[0], args[1], args[2]); err != nil {
				stderr, code = err.Error(), 1
			}
		default:
			stdout, stderr, code = r.command(st, args, keyDir, stdin)
		}
		why = r.judge(st, stdout, stderr, code)
		if why == "" && st.skipIf != nil {
			if skip := r.holds(*st.skipIf, stdout, stderr) == ""; skip {
				return fmt.Sprintf("%s: the host cannot run it (%s %s %s)",
					st.name, st.skipIf.path, st.skipIf.op, st.skipIf.want)
			}
		}
		if why == "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(max(st.pause, 500*time.Millisecond))
	}
	s.T().Logf("%s", redact(strings.Join(args, " ")))
	s.Require().Empty(why)
	if st.wait == 0 && st.pause > 0 {
		time.Sleep(st.pause)
	}

	return ""
}

// judge is the reason that one run of st did not hold, or "". It keeps the
// step's captures first, so a check can read them.
func (r *run) judge(
	st step,
	stdout string,
	stderr string,
	code int,
) string {
	if len(st.exec) == 0 && !st.anyExit {
		switch {
		case st.fails && code == 0:
			return "the command succeeded, but it must fail: " + redact(clip(stdout))
		case !st.fails && code != 0:
			return fmt.Sprintf(
				"the command exited %d: %s%s",
				code,
				redact(clip(stderr)),
				redact(clip(stdout)),
			)
		}
	}
	for name, path := range st.capture {
		p, err := r.expand(path)
		if err != nil {
			return err.Error()
		}
		vals := r.values(p, stdout, stderr)
		if len(vals) == 0 {
			return noValue(p, name, stdout+stderr)
		}
		r.vars[name] = vals[0]
	}
	for _, c := range st.checks {
		if why := r.holds(c, stdout, stderr); why != "" {
			return why
		}
	}

	return ""
}

// holds is the reason that c does not hold for a step's output, or "".
func (r *run) holds(
	c check,
	stdout string,
	stderr string,
) string {
	path, err := r.expand(c.path)
	if err != nil {
		return err.Error()
	}
	want, err := r.expand(c.want)
	if err != nil {
		return err.Error()
	}
	c.path, c.want = path, want

	return c.eval(r.values(path, stdout, stderr), func(p string) bool {
		_, err := os.Stat(p)

		return err == nil
	})
}

// values is each value at path in a step's output.
func (r *run) values(
	path string,
	stdout string,
	stderr string,
) []string {
	switch path {
	case "":
		return []string{strings.TrimSpace(stdout)}
	case "!stderr":
		return []string{strings.TrimSpace(stderr)}
	case "!all":
		return []string{strings.TrimSpace(stdout + stderr)}
	}
	// A command with a live view prints one object for each event, then its
	// result: the path is of the last document.
	var doc any
	dec := json.NewDecoder(strings.NewReader(stdout))
	for {
		var next any
		if dec.Decode(&next) != nil {
			break
		}
		doc = next
	}
	if doc == nil {
		return nil
	}
	var out []string
	for _, v := range values(doc, path) {
		out = append(out, text(v))
	}

	return out
}

// command runs a step's command where the step says.
func (r *run) command(
	st step,
	args []string,
	keyDir string,
	stdin ...string,
) (string, string, int) {
	in := ""
	if len(stdin) > 0 {
		in = stdin[0]
	}
	if st.on == onTarget {
		return runOnTarget(st, args)
	}
	if len(st.exec) > 0 {
		// The checks read the output of an exec step, not its exit: systemctl
		// is-active exits with 3 for a unit that is not active.
		//nolint:errcheck // see above
		out, _ := exec.Command(args[0], args[1:]...).Output()

		return string(out), "", 0
	}
	switch st.on {
	case onHost:
		if keyDir == "" && serviceAgent() {
			// The keys of the agent under its real units: its own user
			// changes them, so the agent still reads them.
			return runAsAgent(args...)
		}

		return runAgentCLI(keyDir, args...)
	case onFixture:
		var extra []string
		if keyDir != "" {
			extra = []string{"OSAPI_AGENT_PKI_KEY_DIR=" + keyDir}
		}

		return r.f.cliWith(in, extra, args...)
	case onFixtureHost:
		return runFixtureHost(r.bin, in, args...)
	case onSuite:
	}

	return runCLIStdin(in, args...)
}

// hostShell is the command that reaches the target of a deployment as a
// user with passwordless sudo, such as the lab's ssh to a VM, or nil.
func hostShell() []string {
	return strings.Fields(os.Getenv("OSAPI_INTEGRATION_HOST_SHELL"))
}

// runOnTarget runs args of st as root on the target, over hostShell: the
// words of an exec step, or serviceBinary with the words of a cli step. As
// on this host, the checks of an exec step read its output, not its exit.
func runOnTarget(
	st step,
	args []string,
) (string, string, int) {
	if len(st.exec) == 0 {
		args = append([]string{serviceBinary}, args...)
	}
	argv, _ := verify.RootCommand(hostShell(), os.Geteuid(), shellWords(args))
	cmd := exec.Command(argv[0], argv[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := runTimed(cmd)
	var exitErr *exec.ExitError
	switch {
	case len(st.exec) > 0:
		return stdout.String(), "", 0
	case err == nil:
		return stdout.String(), stderr.String(), 0
	case errors.As(err, &exitErr):
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	default:
		return stdout.String(), err.Error(), -1
	}
}

// runFixtureHost runs bin on the fixture's host with no config file and no
// OSAPI_ environment, as osapi install runs.
func runFixtureHost(
	bin string,
	stdin string,
	args ...string,
) (string, string, int) {
	cmd := exec.Command(bin, args...)
	cmd.Env = fixtureBaseEnv()
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := runTimed(cmd)
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stdout.String(), stderr.String(), 0
	case errors.As(err, &exitErr):
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	default:
		return stdout.String(), err.Error(), -1
	}
}

// runAgentCLI runs the binary as a command on the agent's host: with the
// config and the environment of the suite's server, so it finds the agent's
// key directory and its NATS user. keyDir, when it is set, is the key
// directory in place of the agent's.
func runAgentCLI(
	keyDir string,
	args ...string,
) (string, string, int) {
	cmd := exec.Command(binaryPath, append([]string{"-f", configPath}, args...)...)
	cmd.Env = serverEnv()
	if keyDir != "" {
		cmd.Env = append(cmd.Env, "OSAPI_AGENT_PKI_KEY_DIR="+keyDir)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	return exitOf(runTimed(cmd), &stdout, &stderr)
}

// wrongFingerprint is a join string with a certificate fingerprint that is
// not the server's.
func wrongFingerprint(
	t *testing.T,
	join string,
) string {
	t.Helper()

	u, err := url.Parse(join)
	if err != nil {
		t.Fatalf("parse the join string: %v", err)
	}
	q := u.Query()
	q.Set("fp", "SHA256:"+strings.Repeat("0", 64))
	u.RawQuery = q.Encode()

	return u.String()
}

func TestScenarioSuite(t *testing.T) {
	suite.Run(t, new(ScenarioSuite))
}

// noLocalAgent is why the host that runs the suite cannot start an agent
// of a fixture, or empty when it can. The agent runs only on Linux, and the
// lab runs the suite on its macOS hub. A step that starts such an agent
// skips the rest of its scenario: the scenario changes the agent, its
// keys or its admission, which only a fixture of the suite's own may do,
// so it cannot use an agent of the deployment in place of it.
func noLocalAgent() string {
	if runtime.GOOS == "linux" {
		return ""
	}

	return "starts an agent on the host that runs the suite, and the agent runs " +
		"only on Linux: this host is " + runtime.GOOS
}
