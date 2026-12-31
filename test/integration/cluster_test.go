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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"
)

// natsCluster is OSAPI_INTEGRATION_NATS=cluster: the suite's own controller
// and agent connect to a cluster of three NATS servers that the suite runs
// with go tool nats-server, as an admin runs a cluster, in place of osapi's
// own NATS server. It works with a user that is not root and as root, with
// the server as processes.
var natsCluster = os.Getenv("OSAPI_INTEGRATION_NATS") == "cluster"

// clusterSize is the number of servers of a cluster.
const clusterSize = 3

// natsClusterRun is a NATS cluster that the suite runs: its directory, the
// URL of each server, and the process, the config and the log of each.
type natsClusterRun struct {
	dir   string
	auth  string
	ca    string
	urls  []string
	confs []string
	procs []*exec.Cmd
	logs  []string
}

// cluster is the cluster of the suite's own server in the cluster mode.
var cluster = &natsClusterRun{}

// natsURLs are the NATS servers of the suite's own server, with commas:
// osapi's own on natsPort, or each server of the cluster.
func natsURLs() string {
	if natsCluster {
		return strings.Join(cluster.urls, ",")
	}

	return fmt.Sprintf("tls://localhost:%d", natsPort)
}

// startCluster starts the cluster of the suite's own server. Its controller,
// its agent and the join have each server of the cluster.
func startCluster() (func(cfg map[string]any), error) {
	c, err := startNATSCluster(filepath.Join(tempDir, "cluster"), configPath)
	// runSuite stops each server that started, and prints the logs.
	cluster = c
	if err != nil {
		return nil, err
	}

	return c.edit(c.urls, c.urls)
}

// startNATSCluster starts a cluster in dir, as the steps of the NATS page
// tell an admin: a CA and a certificate of each server, the auth of osapi
// in operator mode from osapi nats auth operator create with the config
// cfgPath, and three servers with resolver.conf and max_control_line.
func startNATSCluster(
	dir string,
	cfgPath string,
) (*natsClusterRun, error) {
	c := &natsClusterRun{dir: dir, auth: filepath.Join(dir, "auth")}
	var err error
	if c.ca, err = writeClusterCerts(dir); err != nil {
		return c, err
	}
	// The config has the namespace of the subjects of each role.
	if out, err := exec.Command(binaryPath, "-f", cfgPath, "nats", "auth", "operator", "create",
		"--dir", c.auth, "--json").CombinedOutput(); err != nil {
		return c, fmt.Errorf("osapi nats auth operator create: %v: %s", err, redact(string(out)))
	}
	ports, err := freePorts(2 * clusterSize)
	if err != nil {
		return c, err
	}
	routes := make([]string, 0, clusterSize)
	for i := range clusterSize {
		routes = append(routes, fmt.Sprintf("nats-route://127.0.0.1:%d", ports[clusterSize+i]))
	}
	for i := range clusterSize {
		c.urls = append(c.urls, fmt.Sprintf("tls://127.0.0.1:%d", ports[i]))
		conf := filepath.Join(dir, fmt.Sprintf("nats-%d.conf", i+1))
		if err := os.WriteFile(conf, []byte(c.conf(i, ports, routes)), 0o600); err != nil {
			return c, fmt.Errorf("write %s: %w", conf, err)
		}
		c.confs = append(c.confs, conf)
		c.logs = append(c.logs, filepath.Join(dir, fmt.Sprintf("nats-%d.log", i+1)))
		c.procs = append(c.procs, nil)
		if err := c.start(i); err != nil {
			return c, err
		}
	}

	return c, nil
}

// edit is the edit of a config that connects to the cluster: the auth that
// osapi nats auth operator create wrote, the CA, nats.replicas: 3, the
// controller and the agent on controller, and the join on join.
func (c *natsClusterRun) edit(
	controller []string,
	join []string,
) (func(cfg map[string]any), error) {
	fragment, err := os.ReadFile(filepath.Join(c.auth, "osapi-nats.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read the auth of osapi: %w", err)
	}
	var merge map[string]any
	if err := yaml.Unmarshal(fragment, &merge); err != nil {
		return nil, fmt.Errorf("parse the auth of osapi: %w", err)
	}

	return func(cfg map[string]any) {
		deepMerge(cfg, merge)
		// Each stream and bucket takes nats.replicas: its own replicas, 1
		// in the suite's config, would win.
		for _, v := range section(cfg, "nats") {
			if m, ok := v.(map[string]any); ok {
				delete(m, "replicas")
			}
		}
		section(cfg, "nats")["replicas"] = clusterSize
		tls := map[string]any{"enabled": true, "ca_file": c.ca}
		for _, name := range []string{"controller", "agent"} {
			n := section(section(cfg, name), "nats")
			n["urls"], n["tls"] = controller, tls
		}
		section(section(cfg, "controller"), "join")["urls"] = join
	}, nil
}

// conf is the config of server i of the cluster: its port, its route, the
// certificate of the CA, the files of osapi's auth, JetStream, and the
// max_control_line that operator mode needs. nats-server reads an include
// from the directory of the config, also an absolute path.
func (c *natsClusterRun) conf(
	i int,
	ports []int,
	routes []string,
) string {
	return fmt.Sprintf(`server_name: "nats-%[1]d"
host: "127.0.0.1"
port: %[2]d
max_control_line: 32KB
include %[3]q
jetstream { store_dir: %[4]q }
tls { cert_file: %[5]q, key_file: %[6]q }
cluster {
  name: "osapi-integration"
  host: "127.0.0.1"
  port: %[7]d
  routes: [%[8]s]
}
`, i+1, ports[i], filepath.Join(filepath.Base(c.auth), "resolver.conf"),
		filepath.Join(c.dir, fmt.Sprintf("js-%d", i+1)),
		filepath.Join(c.dir, "server.crt"), filepath.Join(c.dir, "server.key"),
		ports[clusterSize+i], `"`+strings.Join(routes, `", "`)+`"`)
}

// start starts server i of the cluster with go tool nats-server, the
// version of the embedded server, and its output in its log. It waits until
// the server takes a connection.
func (c *natsClusterRun) start(
	i int,
) error {
	log, err := os.OpenFile(c.logs[i], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", c.logs[i], err)
	}
	// The server writes to its own copy of the file.
	//nolint:errcheck // the log of the test is only for the report of a failure
	defer func() { _ = log.Close() }()
	cmd := exec.Command("go", "tool", "nats-server", "-c", c.confs[i])
	cmd.Dir = repoRoot()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start nats-%d: %w", i+1, err)
	}
	c.procs[i] = cmd
	addr := strings.TrimPrefix(c.urls[i], "tls://")
	if !waitFor(60*time.Second, func() bool {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			//nolint:errcheck // a dial that answers is all that the wait needs
			_ = conn.Close()
		}

		return err == nil
	}) {
		return fmt.Errorf("nats-%d does not listen on %s", i+1, addr)
	}

	return nil
}

// setup makes the streams and the buckets of osapi on the cluster with
// osapi nats setup and the config cfgPath, as an admin does. Setup
// connects as the user of the role setup, which may change the streams and
// the buckets: the controller's may not. JetStream of the cluster answers
// once it has a leader, so it runs again for up to a minute.
func (c *natsClusterRun) setup(
	cfgPath string,
	env []string,
) error {
	var out []byte
	var err error
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		cmd := exec.Command(binaryPath, "-f", cfgPath, "nats", "setup", "--json")
		cmd.Env = append(append([]string{}, env...),
			"OSAPI_CONTROLLER_NATS_AUTH_TYPE=creds",
			"OSAPI_CONTROLLER_NATS_AUTH_CREDS_FILE="+filepath.Join(c.auth, "setup.creds"),
		)
		if out, err = cmd.CombinedOutput(); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}

	return fmt.Errorf("osapi nats setup on the cluster: %v: %s", err, redact(string(out)))
}

// stop stops server i of the cluster, as an admin stops one.
func (c *natsClusterRun) stop(
	i int,
) {
	if c.procs[i] != nil {
		stopProcess(c.procs[i])
		c.procs[i] = nil
	}
}

// stopAll stops each server of the cluster.
func (c *natsClusterRun) stopAll() {
	for i := range c.procs {
		c.stop(i)
	}
}

// printLogs prints the end of the log of each server, for a failure.
func (c *natsClusterRun) printLogs() {
	for i, file := range c.logs {
		//nolint:errcheck // a log that does not read prints empty, in this report of a failure
		out, _ := os.ReadFile(file)
		fmt.Fprintf(os.Stderr, "\nthe log of nats-%d:\n%s\n", i+1, tail(string(out), 40))
	}
}

// installClusterAgent installs the suite's agent as a service with osapi
// install --agent, as root, as an admin installs a host of a cluster: the
// join string of a token of the controller names each server of the
// cluster and its CA, and the agent joins over it.
func installClusterAgent() error {
	if err := copyFile(binaryPath, serviceBinary, 0o755); err != nil {
		return err
	}
	installed = true
	installedAt = time.Now()
	cmd := exec.Command(binaryPath, "-f", configPath, "controller", "join", "token", "create",
		"--uses", "1", "--expires", "10m", "--json")
	cmd.Env = append(os.Environ(), hostEnv()...)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("make a join token: %v: %s", err, redact(string(out)))
	}
	var token struct {
		Join string `json:"join"`
	}
	if err := parseJSON(string(out), &token); err != nil {
		return fmt.Errorf("parse the join token: %w", err)
	}
	names, err := behaviorNames()
	if err != nil {
		return err
	}
	install := exec.Command(serviceBinary, "install", "--agent", "--join", "-",
		"--privileged", strings.Join(names, ","), "--json")
	install.Stdin = strings.NewReader(token.Join)
	stdout, stderr, code := runAs(install)
	if code != 0 {
		return fmt.Errorf("osapi install --agent: %s%s", redact(stdout), redact(stderr))
	}

	return nil
}

// writeClusterCerts writes a CA, ca.crt, and the certificate of the servers,
// server.crt and server.key, for 127.0.0.1 and localhost, in dir. It returns
// the file of the CA.
func writeClusterCerts(
	dir string,
) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("make %s: %w", dir, err)
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "osapi integration CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return "", err
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return "", err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", err
	}
	for name, block := range map[string]*pem.Block{
		"ca.crt":     {Type: "CERTIFICATE", Bytes: caDER},
		"server.crt": {Type: "CERTIFICATE", Bytes: der},
		"server.key": {Type: "EC PRIVATE KEY", Bytes: keyDER},
	} {
		if err := os.WriteFile(
			filepath.Join(dir, name),
			pem.EncodeToMemory(block),
			0o600,
		); err != nil {
			return "", fmt.Errorf("write %s: %w", name, err)
		}
	}

	return filepath.Join(dir, "ca.crt"), nil
}

// section is the map under key of cfg, which it makes when cfg has none.
func section(
	cfg map[string]any,
	key string,
) map[string]any {
	m, _ := cfg[key].(map[string]any)
	if m == nil {
		m = map[string]any{}
		cfg[key] = m
	}

	return m
}

// deepMerge puts each key of from into into, and merges a map into a map.
func deepMerge(
	into map[string]any,
	from map[string]any,
) {
	for k, v := range from {
		if m, ok := v.(map[string]any); ok {
			deepMerge(section(into, k), m)

			continue
		}
		into[k] = v
	}
}

// ClusterSuite tests what a cluster gives that one server does not, in the
// cluster mode: the jobs continue when a server stops.
type ClusterSuite struct {
	suite.Suite
}

func (s *ClusterSuite) SetupSuite() {
	if !natsCluster {
		s.T().Skip("runs on a NATS cluster: set OSAPI_INTEGRATION_NATS=cluster")
	}
}

// TestStopClusterServer stops the server that the agent is on, sends a job,
// and expects its result: the agent and the controller move to a different
// server of the cluster, and the streams and the buckets have their other
// replicas. Then it starts the server again.
func (s *ClusterSuite) TestStopClusterServer() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the server of the agent stops, a job still gets its result",
			validateFunc: func() {
				i := s.agentServer()
				s.Require().GreaterOrEqual(i, 0)
				s.T().Logf("the agent is on nats-%d", i+1)
				cluster.stop(i)
				// The agent can leave the registry while its server is down:
				// each later suite needs it Ready again.
				defer func() {
					s.Require().NoError(cluster.start(i))
					s.Require().NoError(waitForAgent(60 * time.Second))
				}()

				var stdout, stderr string
				var code int
				answered := waitFor(90*time.Second, func() bool {
					stdout, stderr, code = runCLI(
						"client", "node", "hostname", "get", "--target", target, "--json",
					)

					return code == 0 && strings.Contains(stdout, `"status":"ok"`)
				})
				s.T().Logf("hostname get: %s %s", stdout, stderr)
				s.True(answered)
				// The heartbeat of the agent names its new server.
				s.True(waitFor(30*time.Second, func() bool {
					n := s.agentServer()

					return n >= 0 && n != i
				}))
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

// agentServer is the index in the cluster of the server that the suite's
// agent is on, from the NATS of its heartbeat, or -1, also while the
// cluster cannot answer.
func (s *ClusterSuite) agentServer() int {
	out, stderr, code := runCLI("client", "agent", "list", "--json")
	if code != 0 {
		s.T().Logf("agent list: %s", stderr)

		return -1
	}
	var list struct {
		Items []struct {
			NATS struct {
				ServerName string `json:"server_name"`
			} `json:"nats"`
		} `json:"items"`
	}
	if parseJSON(out, &list) != nil {
		return -1
	}
	for _, a := range list.Items {
		if n, err := strconv.Atoi(strings.TrimPrefix(a.NATS.ServerName, "nats-")); err == nil {
			return n - 1
		}
	}

	return -1
}

func TestClusterSuite(t *testing.T) {
	suite.Run(t, new(ClusterSuite))
}

// startClusterFixture starts a fixture whose NATS is a cluster of its own,
// for a scenario in operator mode in the cluster mode, such as the
// revocation. Its controller connects to the first server only, and the
// join names the second server only. Thus a revocation that the controller
// sends reaches the agent through the routes of the cluster.
func startClusterFixture(
	t *testing.T,
	autoAdmit bool,
	edits ...func(cfg map[string]any),
) *fixtureServer {
	t.Helper()

	f := newFixture(t, autoAdmit, edits...)
	c, err := startNATSCluster(filepath.Join(f.dir, "cluster"), f.cfg)
	t.Cleanup(c.stopAll)
	if err != nil {
		c.printLogs()
		t.Fatalf("start the fixture's NATS cluster: %v", err)
	}
	edit, err := c.edit(c.urls[:1], c.urls[1:2])
	if err != nil {
		t.Fatal(err)
	}
	if f.cfg, err = writeConfig(f.dir, true, append(edits, edit)...); err != nil {
		t.Fatal(err)
	}
	// The environment names the cluster, not osapi's NATS of a fixture.
	f.env = withEnv(
		f.env,
		"OSAPI_CONTROLLER_NATS_URLS="+c.urls[0],
		"OSAPI_AGENT_NATS_URLS="+c.urls[1],
	)
	if err := c.setup(f.cfg, f.env); err != nil {
		c.printLogs()
		t.Fatal(err)
	}
	if err := startSigner(f.dir, func(args ...string) error {
		f.start("signer", nil, args...)

		return nil
	}); err != nil {
		f.stop()
		t.Fatal(err)
	}
	f.start("controller", nil, "controller", "start")
	if p := f.waitReady(30 * time.Second); p != nil {
		f.stop()
		c.printLogs()
		t.Fatalf("the fixture's %s stopped:\n%s", p.name, tail(p.out.String(), 40))
	}

	return f
}

// withEnv is env with each of set, a key=value, in place of the value of
// its key.
func withEnv(
	env []string,
	set ...string,
) []string {
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(set, func(s string) bool { return strings.HasPrefix(s, key+"=") }) {
			out = append(out, kv)
		}
	}

	return append(out, set...)
}
