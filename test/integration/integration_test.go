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
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// signingKey is the key of controller.api.security.signing_keys in
// osapi.yaml here.
var signingKey = authtoken.Key{
	ID:     "integration",
	Secret: "1dcf49fb9ad538f8b70fdb4ccb73c78692022e3191dba86f63308f0c3ee0e3c3",
}

var (
	binaryPath string
	apiPort    int
	natsPort   int
	token      string
	configPath string
	tempDir    string
	storeDir   string
	runWrites  bool
	// controllerURL is the controller the suite calls: its own, or the one
	// that OSAPI_INTEGRATION_OSAPIFILE names, such as the lab's.
	controllerURL string
	// target is where a test that names one host sends its job:
	// OSAPI_INTEGRATION_TARGET, or _any. Against several agents, such as the
	// lab's, it must be one host, so a read and the write after it reach the
	// same agent.
	target string
	// proxyPort is the port of the spec proxy, which the CLI calls.
	proxyPort int
	proxy     *specProxy
)

func TestMain(m *testing.M) {
	os.Exit(runSuite(m))
}

// runSuite starts the suite's server, or reads the deployment that
// OSAPI_INTEGRATION_OSAPIFILE names, runs the tests, and returns the exit
// code. Its defers remove the temporary directory, stop the server and
// close the spec proxy, also when a step before the tests fails.
func runSuite(
	m *testing.M,
) int {
	var err error

	runWrites = os.Getenv("OSAPI_INTEGRATION_WRITES") == "1"
	target = os.Getenv("OSAPI_INTEGRATION_TARGET")
	if target == "" {
		target = "_any"
	}

	tempDir, err = os.MkdirTemp("", "osapi-integration-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		return 1
	}
	//nolint:errcheck // a cleanup at the end of the run has nothing to tell
	defer func() { _ = os.RemoveAll(tempDir) }()

	storeDir = filepath.Join(tempDir, "jetstream")

	ports, err := freePorts(2)
	if err != nil {
		fmt.Fprintf(os.Stderr, "get free ports: %v\n", err)
		return 1
	}
	apiPort, natsPort = ports[0], ports[1]

	rootDir, err = findRepoRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "find the repository: %v\n", err)
		return 1
	}

	binaryPath = filepath.Join(tempDir, "osapi")
	buildCmd := exec.Command("go", "build", "-o", binaryPath, ".")
	buildCmd.Dir = repoRoot()
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "build binary: %v\n", err)
		return 1
	}

	configPath, err = filepath.Abs(filepath.Join(repoRoot(), "test", "integration", "osapi.yaml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve config path: %v\n", err)
		return 1
	}

	if file := os.Getenv("OSAPI_INTEGRATION_OSAPIFILE"); file != "" {
		return runAgainst(m, file)
	}

	// In the cluster mode the suite's server connects to a NATS cluster
	// that the suite runs, in place of osapi's own NATS.
	var edits []func(cfg map[string]any)
	if natsCluster {
		edit, err := startCluster()
		defer cluster.stopAll()
		if err != nil {
			fmt.Fprintf(os.Stderr, "start the NATS cluster: %v\n", err)
			cluster.printLogs()

			return 1
		}
		edits = append(edits, edit)
	}

	// The suite's own server keeps its vault key in its directory, so a
	// user that is not root runs it too.
	configPath, err = writeConfig(tempDir, false, edits...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}

	t := authtoken.New()
	token, err = t.Generate(signingKey, []types.Role{types.RoleAdmin}, "integration@test", nil, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate token: %v\n", err)
		return 1
	}

	// The API serves TLS by default, with its self-signed api.crt in the
	// controller's key directory (osapi-io/osapi#1413).
	controllerURL = fmt.Sprintf("https://127.0.0.1:%d", apiPort)
	fmt.Fprintf(
		os.Stderr,
		"integration: api=%d nats=%d dir=%s client=%s\n",
		apiPort,
		natsPort,
		tempDir,
		clientName(),
	)

	err = startServer()
	defer stopServer()
	if err != nil {
		fmt.Fprintf(os.Stderr, "start server: %v\n", err)
		printAgentJournal()

		return 1
	}

	if err := waitForReady(30 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "wait for ready: %v\n", err)
		printAgentJournal()
		if natsCluster {
			cluster.printLogs()
		}

		return 1
	}

	proxy, proxyPort, err = startSpecProxy(controllerURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start the spec proxy: %v\n", err)
		return 1
	}
	defer proxy.Close()

	// As root, the agent that osapi install started gets the suite's
	// agent settings.
	if err := startServiceAgent(); err != nil {
		fmt.Fprintf(os.Stderr, "configure the agent: %v\n", err)
		printAgentJournal()

		return 1
	}

	// The controller is ready before the agent's first heartbeat. A suite
	// that runs first then finds no agent (#806). A failed first heartbeat
	// is written again after the 10s heartbeat interval.
	if err := waitForAgent(30 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "wait for agent: %v\n", err)
		printAgentJournal()

		return 1
	}

	code := finish(runPrepared(m))
	if code != 0 {
		printAgentJournal()
	}

	return code
}

// finish deletes the jobs that the suite sent, and is code, or 1 when a
// job stays, or when the SDK's report or the spec proxy found a problem:
// each request and response went through the spec, and one that broke it
// fails the run, even when its own test passed.
func finish(
	code int,
) int {
	if deleteJobs() != 0 {
		code = 1
	}
	if reportSDK() != 0 {
		code = 1
	}
	if v := proxy.Violations(); len(v) > 0 {
		fmt.Fprintf(os.Stderr, "\n%d requests or responses break the full spec:\n", len(v))
		for _, line := range v {
			fmt.Fprintln(os.Stderr, "  "+line)
		}
		code = 1
	}

	return code
}

// freePorts are n ports that no listener has. It holds each listener until
// it has chosen all n, so no two of them are the same port.
func freePorts(
	n int,
) ([]int, error) {
	ports := make([]int, 0, n)
	for range n {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("listen for a free port: %w", err)
		}
		//nolint:errcheck // the test is done with the listener
		defer func() { _ = l.Close() }()
		addr, ok := l.Addr().(*net.TCPAddr)
		if !ok {
			return nil, fmt.Errorf("unexpected addr type: %T", l.Addr())
		}
		ports = append(ports, addr.Port)
	}

	return ports, nil
}

// rootDir is the root of the repository, which runSuite finds.
var rootDir string

// findRepoRoot is the root of the repository: test/integration, where go
// test runs the suite, is two levels below it.
func findRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get the working directory: %w", err)
	}

	return filepath.Join(wd, "..", ".."), nil
}

// repoRoot is the root of the repository.
func repoRoot() string {
	return rootDir
}

func serverEnv() []string {
	return append(
		os.Environ(),
		fmt.Sprintf("OSAPI_NATS_SERVER_PORT=%d", natsPort),
		fmt.Sprintf("OSAPI_NATS_SERVER_STORE_DIR=%s", storeDir),
		fmt.Sprintf("OSAPI_NATS_SERVER_KEY_DIR=%s", keyDirOf(tempDir, "nats")),
		fmt.Sprintf("OSAPI_CONTROLLER_API_PORT=%d", apiPort),
		"OSAPI_CONTROLLER_NATS_URLS="+natsURLs(),
		"OSAPI_AGENT_NATS_URLS="+natsURLs(),
		fmt.Sprintf("OSAPI_CONTROLLER_CLIENT_SECURITY_BEARER_TOKEN=%s", token),
		// PKI is always on: the controller keeps its keys in the suite's
		// directory. The agent keeps its keys there too, or, under its
		// real units as root, in the key directory that the install made.
		fmt.Sprintf("OSAPI_CONTROLLER_PKI_KEY_DIR=%s", keyDirOf(tempDir, "controller")),
		fmt.Sprintf("OSAPI_AGENT_PKI_KEY_DIR=%s", agentKeyDir()),
	)
}

func clientEnv() []string {
	env := append(
		os.Environ(),
		fmt.Sprintf("OSAPI_CONTROLLER_CLIENT_URL=http://127.0.0.1:%d", proxyPort),
		fmt.Sprintf("OSAPI_CONTROLLER_CLIENT_SECURITY_BEARER_TOKEN=%s", token),
	)
	if os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") != "" {
		return env
	}

	return append(env, hostEnv()...)
}

// hostEnv is what a command that runs on the host of the suite's server
// reads besides the client's settings, such as join token create and nats
// setup: the key directories of the server, its NATS port, and the addresses
// that a join string names. Without them such a command reads
// /etc/osapi/pki, which the runner does not have.
func hostEnv() []string {
	return []string{
		fmt.Sprintf("OSAPI_NATS_SERVER_PORT=%d", natsPort),
		fmt.Sprintf("OSAPI_NATS_SERVER_KEY_DIR=%s", keyDirOf(tempDir, "nats")),
		fmt.Sprintf("OSAPI_NATS_SERVER_URL=tls://localhost:%d", natsPort),
		"OSAPI_CONTROLLER_NATS_URLS=" + natsURLs(),
		fmt.Sprintf("OSAPI_CONTROLLER_API_URL=https://127.0.0.1:%d", apiPort),
		fmt.Sprintf("OSAPI_CONTROLLER_PKI_KEY_DIR=%s", keyDirOf(tempDir, "controller")),
		fmt.Sprintf("OSAPI_AGENT_PKI_KEY_DIR=%s", agentKeyDir()),
	}
}

// apiClient is an HTTP client that trusts the API of the suite: its
// self-signed api.crt, once the controller made it, besides the system's
// roots.
func apiClient() *http.Client {
	return apiClientFor(filepath.Join(keyDirOf(tempDir, "controller"), "api.crt"))
}

// certTransport is a transport that trusts the certificate in file as it
// is now: a rotation writes a new api.crt, which the running controller
// serves at once, so a client that the suite keeps, such as the spec
// proxy's, reads the file again when it changed (osapi-io/osapi#1569).
type certTransport struct {
	file string

	mu  sync.Mutex
	pem []byte
	t   http.RoundTripper
}

func (c *certTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	//nolint:errcheck // before a controller makes the file, apiClientFor trusts the system roots
	pem, _ := os.ReadFile(c.file)
	c.mu.Lock()
	if c.t == nil || !bytes.Equal(pem, c.pem) {
		c.t, c.pem = apiClientFor(c.file).Transport, pem
	}
	t := c.t
	c.mu.Unlock()

	return t.RoundTrip(req)
}

// apiClientFor is an HTTP client that trusts the certificate in certFile,
// once a controller made it, besides the system's roots.
func apiClientFor(
	certFile string,
) *http.Client {
	//nolint:errcheck // with no system pool, the pool below starts empty
	pool, _ := x509.SystemCertPool()
	if pool == nil {
		pool = x509.NewCertPool()
	}
	if pem, err := os.ReadFile(certFile); err == nil {
		pool.AppendCertsFromPEM(pem)
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}

	return &http.Client{Transport: t, Timeout: 10 * time.Second}
}

func waitForReady(
	timeout time.Duration,
) error {
	deadline := time.Now().Add(timeout)
	url := controllerURL + "/api/health/ready"
	last := errors.New("no request")

	for time.Now().Before(deadline) {
		resp, err := apiClient().Get(url)
		switch {
		case err != nil:
			last = err
		default:
			//nolint:errcheck // a close of a body that was read has nothing to tell
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = fmt.Errorf("status %d", resp.StatusCode)
		}
		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf("server not ready after %s: %w", timeout, last)
}

// waitForAgent waits until agent list has at least one agent that the
// controller admitted: an agent takes no job while it is Pending.
func waitForAgent(
	timeout time.Duration,
) error {
	deadline := time.Now().Add(timeout)
	last := "no request"

	for time.Now().Before(deadline) {
		last = admittedAgent()
		if last == "" {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf("no admitted agent after %s: %s", timeout, last)
}

// admittedAgent is empty when agent list has an agent that is not
// Pending, or why it has none.
func admittedAgent() string {
	stdout, stderr, exitCode := runCLI("client", "agent", "list", "--json")
	if exitCode != 0 {
		return fmt.Sprintf("agent list: exit %d: %s", exitCode, strings.TrimSpace(stderr))
	}
	var resp struct {
		Items []struct {
			State string `json:"state"`
		} `json:"items"`
	}
	if err := parseJSON(stdout, &resp); err != nil {
		return fmt.Sprintf("agent list: %v", err)
	}
	for _, a := range resp.Items {
		if a.State != "Pending" {
			return ""
		}
	}

	return fmt.Sprintf("agent list has %d agents, each Pending", len(resp.Items))
}

func stopServer() {
	stopServers()
}

func runCLI(
	args ...string,
) (string, string, int) {
	return runCLIStdin("", args...)
}

// runCLIStdin is runCLI with stdin as the command's standard input, which a
// secret flag of - reads.
func runCLIStdin(
	stdin string,
	args ...string,
) (string, string, int) {
	return runCLIEnv(stdin, nil, args...)
}

// runCLIEnv is runCLIStdin with env added to the client's environment,
// such as the NATS user that a command connects as.
func runCLIEnv(
	stdin string,
	env []string,
	args ...string,
) (string, string, int) {
	fullArgs := append([]string{"-f", configPath}, args...)
	cmd := exec.Command(binaryPath, fullArgs...)
	cmd.Env = append(clientEnv(), env...)
	if hostTarget != nil {
		cmd = exec.Command(binaryPath, append([]string{"-f", hostTarget.cfg}, args...)...)
		cmd.Env = append(append([]string{}, hostTarget.env...), env...)
	}
	cmd.Stdin = strings.NewReader(stdin)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	return exitOf(runTimed(cmd), &stdout, &stderr)
}

// exitError is an error with stderr for a command that exited with code,
// or nil for exit 0, so that an assertion of it prints why the command
// failed.
func exitError(
	code int,
	stderr string,
) error {
	if code == 0 {
		return nil
	}

	return fmt.Errorf("exit %d: %s", code, strings.TrimSpace(stderr))
}

// exitOf is the output and the exit code of a command that ran with err.
// A command that did not start, such as a binary that is not there, is
// exit -1 with the error on its standard error.
func exitOf(
	err error,
	stdout *bytes.Buffer,
	stderr *bytes.Buffer,
) (string, string, int) {
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stdout.String(), stderr.String(), 0
	case errors.As(err, &exitErr):
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	default:
		return stdout.String(), stderr.String() + err.Error(), -1
	}
}

// commandTimeout is the longest time that one command of the suite runs.
// The suite kills a command that runs longer, so that a hang fails its own
// test, with the name of the test, and not the whole run at the -timeout
// of go test.
const commandTimeout = 5 * time.Minute

// runTimed runs cmd, and kills it after commandTimeout. A command that the
// suite killed has a note on its standard error that names the command.
func runTimed(
	cmd *exec.Cmd,
) error {
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	//nolint:errcheck // Wait below tells the end of the command
	timer := time.AfterFunc(commandTimeout, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	if !timer.Stop() && cmd.Stderr != nil {
		//nolint:errcheck // a write to stderr that fails has nothing to tell
		_, _ = fmt.Fprintf(cmd.Stderr, "\nthe suite killed the command after %v: %s\n",
			commandTimeout, redact(strings.Join(cmd.Args, " ")))
	}

	return err
}

func parseJSON(
	raw string,
	target any,
) error {
	return json.Unmarshal([]byte(strings.TrimSpace(raw)), target)
}

func skipWrite(
	t *testing.T,
) {
	t.Helper()
	if !runWrites {
		t.Skip("skipping write test (set OSAPI_INTEGRATION_WRITES=1 to enable)")
	}
}

// skipWriteOp skips a mutating test unless the global OSAPI_INTEGRATION_WRITES=1
// or the operation-specific override is set (e.g., OSAPI_INTEGRATION_WRITE_HOSTNAME_UPDATE=1).
func skipWriteOp(
	t *testing.T,
	op string,
) {
	t.Helper()

	envVar := "OSAPI_INTEGRATION_WRITE_" + op
	if !runWrites && os.Getenv(envVar) != "1" {
		t.Skipf(
			"skipping write test (set OSAPI_INTEGRATION_WRITES=1 or %s=1)",
			envVar,
		)
	}
}

// runPrepared runs the tests on a target that prepare made ready, when the
// write examples run, and puts back what prepare changed after them. A
// prepare that fails stops the run: each test would fail for what is
// missing, not for what it tests. The target is put back on each way that
// the run ends: the end of the tests, SIGINT or SIGTERM, and a minute before
// the -timeout of go test, which ends the process with no defer.
func runPrepared(
	m *testing.M,
) int {
	if !prepareWrites() {
		return m.Run()
	}
	var once sync.Once
	var putErr error
	putBack := func() { once.Do(func() { putErr = unprepare() }) }
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		if sig, ok := <-signals; ok {
			fmt.Fprintf(os.Stderr, "%v: put back the target\n", sig)
			putBack()
			deleteJobs()
			os.Exit(1)
		}
	}()
	if f := flag.Lookup("test.timeout"); f != nil {
		if d, err := time.ParseDuration(f.Value.String()); err == nil && d > 2*time.Minute {
			t := time.AfterFunc(d-time.Minute, func() {
				fmt.Fprintln(os.Stderr, "the -timeout is near: put back the target")
				putBack()
				deleteJobs()
			})
			defer t.Stop()
		}
	}
	if err := prepare(); err != nil {
		fmt.Fprintf(os.Stderr, "prepare the target: %v\n", err)
		putBack()

		return 1
	}
	code := m.Run()
	putBack()
	if putErr != nil {
		fmt.Fprintf(os.Stderr, "put back the target: %v\n", putErr)
		code = 1
	}

	return code
}

// runAgainst runs the suite against a controller that is already running,
// such as the lab's, and returns its exit code. file is an osapi client
// config: its controller.client URL and bearer token are the controller and
// the token. Nothing starts here, and nothing stops: the controller and its
// agents are the ones the file names. The spec proxy still checks every
// request and response.
func runAgainst(
	m *testing.M,
	file string,
) int {
	var cfg struct {
		Controller struct {
			Client struct {
				URL      string `yaml:"url"`
				Security struct {
					BearerToken string `yaml:"bearer_token"`
				} `yaml:"security"`
			} `yaml:"client"`
		} `yaml:"controller"`
	}
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", file, err)
		return 1
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "parse %s: %v\n", file, err)
		return 1
	}
	controllerURL = strings.TrimSuffix(cfg.Controller.Client.URL, "/")
	token = cfg.Controller.Client.Security.BearerToken
	if controllerURL == "" || token == "" {
		fmt.Fprintf(os.Stderr, "%s has no controller.client url or bearer_token\n", file)
		return 1
	}
	fmt.Fprintf(
		os.Stderr,
		"integration: against %s, target %s, client %s\n",
		controllerURL,
		target,
		clientName(),
	)

	if err := waitForReady(15 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "wait for ready: %v\n", err)
		return 1
	}
	proxy, proxyPort, err = startSpecProxy(controllerURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start the spec proxy: %v\n", err)
		return 1
	}
	defer proxy.Close()
	if err := waitForAgent(30 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "wait for agent: %v\n", err)
		return 1
	}

	return finish(runPrepared(m))
}

// confirmed waits for the controller's confirm of a write whose rows are
// pending: a netplan change is pending until the controller confirms it, in
// a few seconds. Each pending row then gets the final status of its job, ok
// when it was confirmed and failed when the rescue rolled it back, so the
// next call finds the change managed.
func confirmed(
	stdout string,
	rows []map[string]any,
) {
	pending := false
	for _, r := range rows {
		pending = pending || r["status"] == "pending"
	}
	if !pending {
		return
	}
	var body struct {
		JobID string `json:"job_id"`
	}
	if parseJSON(stdout, &body) != nil || body.JobID == "" {
		return
	}
	final := "failed"
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		out, _, code := runCLI("client", "job", "get", "--id", body.JobID, "--json")
		var job struct {
			Status string `json:"status"`
		}
		if code == 0 && parseJSON(out, &job) == nil &&
			(job.Status == "completed" || job.Status == "failed") {
			final = map[string]string{"completed": "ok", "failed": "failed"}[job.Status]

			break
		}
		time.Sleep(time.Second)
	}
	for _, r := range rows {
		if r["status"] == "pending" {
			r["status"] = final
			if final == "ok" {
				delete(r, "error")
			}
		}
	}
}
