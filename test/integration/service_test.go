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
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behaviors/install"
)

// As root, the suite runs each component as a real host runs it: it
// writes the configs of NATS and of the controller with its own settings,
// then osapi install makes the users, the directories and the units of
// each component and starts them, and keeps the two configs. The install
// makes a join token of one use for its agent, so the agent joins the
// suite's controller. As a user that is not root, the suite starts NATS,
// the controller and the agent as three processes.
const (
	// serviceConfig is the config file of the agent that the install
	// writes.
	serviceConfig = install.AgentConfig
	// serviceKeyDir is the key directory of the installed agent.
	serviceKeyDir = install.AgentKeyDir
	// serviceUser is the user that the installed agent runs as.
	serviceUser = "osapi"
)

// installed is whether the suite installed the services, which it then
// removes.
var installed bool

// installedAt is when the suite installed the services. The journal that
// a failure prints starts there.
var installedAt time.Time

// serviceUnits are the units of the components under their real units, and
// the user that each runs as.
var serviceUnits = map[string]string{
	"osapi-nats":       "osapi-nats",
	"osapi-controller": "osapi-controller",
	"osapi-signer":     "osapi-signer",
	"osapi-agent":      serviceUser,
}

// servicesRun is OSAPI_INTEGRATION_SERVICES=1: the suite runs its server as
// processes, so that a scenario with rootLinux installs the services of
// osapi on this host.
var servicesRun = os.Getenv("OSAPI_INTEGRATION_SERVICES") == "1"

// serviceAgent is whether the suite's own agent runs under its real units:
// the suite runs as root and against its own server, as in CI, and not in
// the run of the services.
func serviceAgent() bool {
	return os.Geteuid() == 0 && os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") == "" && !servicesRun
}

// serviceServer is whether NATS and the controller of the suite's own
// server run under their real units. In the cluster mode the cluster is the
// NATS, the controller runs as a process, and as root only the agent is a
// service, which joins the cluster.
func serviceServer() bool {
	return serviceAgent() && !natsCluster
}

// keyDirOf is the key directory of component, such as nats, of the server
// in dir: the directory of its real unit for the suite's own server as root,
// else pki/<component> in dir.
func keyDirOf(
	dir string,
	component string,
) string {
	if dir == tempDir && (serviceServer() || component == "agent" && serviceAgent()) {
		// The signer keeps its keys at the top of its state.
		if component == signerComponent {
			return install.SignerDir
		}

		return filepath.Join("/var/lib/osapi", component, "pki")
	}

	return filepath.Join(dir, "pki", component)
}

// signerComponent is the key directory of the signer, for keyDirOf.
const signerComponent = "signer"

// signerSocket is the socket of the signer of the server in dir, which a
// process of the suite runs.
func signerSocket(
	dir string,
) string {
	return filepath.Join(dir, "signer.sock")
}

// signerEnv is where the signer of the server in dir keeps its keys and its
// socket, and the user that it answers: the user of the suite, which runs
// the controller too.
func signerEnv(
	dir string,
) []string {
	name := "root"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}

	return []string{
		"OSAPI_SIGNER_KEY_DIR=" + keyDirOf(dir, signerComponent),
		"OSAPI_SIGNER_SOCKET=" + signerSocket(dir),
		"OSAPI_SIGNER_PEER=" + name,
	}
}

// startSigner starts the signer of the server in dir as a process, and
// waits until it listens: the controller asks it for its keys at its start.
// start runs the binary with args as a process of the server.
func startSigner(
	dir string,
	start func(args ...string) error,
) error {
	if err := start("controller", "signer", "start"); err != nil {
		return fmt.Errorf("start the signer: %w", err)
	}
	if !waitFor(30*time.Second, func() bool {
		_, err := os.Stat(signerSocket(dir))

		return err == nil
	}) {
		return fmt.Errorf("the signer made no socket %s", signerSocket(dir))
	}

	return nil
}

// agentKeyDir is the key directory of the suite's own agent.
func agentKeyDir() string {
	if serviceAgent() {
		return serviceKeyDir
	}

	return filepath.Join(tempDir, "pki", "agent")
}

// serverProcesses are the processes of the suite's server as a user that
// is not root, in the order that the suite starts them.
var serverProcesses []*exec.Cmd

// startServer starts the suite's server: as a user that is not root, NATS,
// the controller and the agent as three processes, or, as root, each
// component under its real units with osapi install.
func startServer() error {
	if !serviceServer() {
		components := []string{"nats", "controller", "agent"}
		if natsCluster {
			// The cluster is the NATS of the server. An admin makes the
			// streams and the buckets of osapi on it with nats setup. As
			// root the agent is a service, which startServiceAgent installs
			// with a join string of the cluster.
			components = components[1:]
			if serviceAgent() {
				components = components[:1]
			}
			if err := cluster.setup(configPath, serverEnv()); err != nil {
				return err
			}
		}
		for _, c := range components {
			if c == "controller" {
				if err := startSigner(tempDir, func(args ...string) error {
					cmd := exec.Command(binaryPath, append(args, "-f", configPath)...)
					cmd.Env = serverEnv()
					cmd.Stdout = os.Stdout
					cmd.Stderr = os.Stderr
					serverProcesses = append(serverProcesses, cmd)

					return cmd.Start()
				}); err != nil {
					return err
				}
			}
			cmd := exec.Command(binaryPath, c, "start", "-f", configPath)
			cmd.Env = serverEnv()
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Start(); err != nil {
				return fmt.Errorf("start %s: %w", c, err)
			}
			serverProcesses = append(serverProcesses, cmd)
			// The cluster's NATS servers are not osapi's, and have no key
			// directory.
			if c == "controller" && !natsCluster {
				if err := trustController(tempDir); err != nil {
					return err
				}
			}
			// The controller and the agent read the certificate that NATS
			// makes at its first start (osapi-io/osapi#2142).
			cert := filepath.Join(keyDirOf(tempDir, "nats"), "tls", "nats.crt")
			if c == "nats" && !waitFor(30*time.Second, func() bool {
				_, err := os.Stat(cert)

				return err == nil
			}) {
				return fmt.Errorf("NATS made no certificate %s", cert)
			}
		}

		return nil
	}
	if err := copyFile(binaryPath, serviceBinary, 0o755); err != nil {
		return err
	}
	installed = true
	installedAt = time.Now()
	for _, file := range []string{install.NATSConfig, install.ControllerConfig} {
		if err := writeServerConfig(file); err != nil {
			return err
		}
	}
	names, err := behaviorNames()
	if err != nil {
		return err
	}
	stdout, stderr, code := runService(
		// The suite wrote the config of the controller, which the install
		// keeps, so the URL is only the flag that the install requires.
		"install", "--url", "http://localhost", "--privileged", strings.Join(names, ","), "--json",
	)
	if code != 0 {
		return fmt.Errorf("osapi install: %s%s", redact(stdout), redact(stderr))
	}

	return nil
}

// behaviorNames is the name of each behavior, for the enabled list of the
// root broker.
func behaviorNames() ([]string, error) {
	stdout, stderr, code := runCLI("dsl", "behavior", "list", "--json")
	if code != 0 {
		return nil, fmt.Errorf("list the behaviors: %s", stderr)
	}
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := parseJSON(stdout, &list); err != nil {
		return nil, fmt.Errorf("parse the behaviors: %w", err)
	}
	names := make([]string, 0, len(list.Items))
	for _, it := range list.Items {
		names = append(names, it.Name)
	}

	return names, nil
}

// writeServerConfig writes the config file of a server's unit before the
// install, which keeps it: the suite's settings of the controller and of
// NATS, with the suite's ports and the directories of the install. Each
// component has its own config on a real host; the suite gives both the
// same settings, as the controller reads the names of the streams in nats
// too. The users of the components are not there yet, so each can read
// the file: it has only the suite's passwords.
func writeServerConfig(
	file string,
) error {
	raw, err := os.ReadFile(filepath.Join(repoRoot(), "test", "integration", "osapi.yaml"))
	if err != nil {
		return fmt.Errorf("read the suite's config: %w", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse the suite's config: %w", err)
	}
	// The suite's config as it is, debug: false too: debug turns tracing on,
	// and the suite's server has no tracing backend, as before.
	delete(cfg, "agent")
	nats, _ := cfg["nats"].(map[string]any)
	server, _ := nats["server"].(map[string]any)
	controller, _ := cfg["controller"].(map[string]any)
	ctlNATS, _ := controller["nats"].(map[string]any)
	api, _ := controller["api"].(map[string]any)
	if server == nil || ctlNATS == nil || api == nil {
		return fmt.Errorf(
			"the suite's config has no nats.server, controller.nats or controller.api",
		)
	}
	server["port"], api["port"] = natsPort, apiPort
	ctlNATS["urls"] = []string{fmt.Sprintf("tls://localhost:%d", natsPort)}
	server["store_dir"], server["key_dir"] = install.NATSStoreDir, install.NATSKeyDir
	// The join token that the install makes carries this URL, as the suite's
	// own commands take it from OSAPI_NATS_SERVER_URL; the install runs with
	// no OSAPI_ environment.
	server["url"] = fmt.Sprintf("tls://localhost:%d", natsPort)
	controller["pki"] = mergeMap(controller["pki"],
		map[string]any{"key_dir": install.ControllerKeyDir})
	// The unit of the controller gets a MemoryHigh that its RSS is more than
	// 1 percent of, so the host has the condition LimitsNear, which the
	// scenario of the limit conditions reads. The processes of a fixture read
	// the config of the suite, which sets none of it.
	controller["resources"] = map[string]any{
		"near_percent": 1, "systemd": map[string]any{"MemoryHigh": "1G"},
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("make the directory of %s: %w", file, err)
	}
	//nolint:gosec // the users of the components must read it; see above
	if err := os.WriteFile(file, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}

	return nil
}

// mergeMap is the keys of a with the keys of b over them, for two maps of
// a config.
func mergeMap(
	a any,
	b any,
) map[string]any {
	out := map[string]any{}
	for _, m := range []any{a, b} {
		if m, ok := m.(map[string]any); ok {
			for k, v := range m {
				out[k] = v
			}
		}
	}

	return out
}

// ids are the UID and the GID of a user.
type ids struct {
	uid, gid int
}

// lookupUser is the IDs of the user name.
func lookupUser(
	name string,
) (ids, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return ids{}, fmt.Errorf("look up %s: %w", name, err)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return ids{}, fmt.Errorf("the uid of %s: %w", name, err)
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return ids{}, fmt.Errorf("the gid of %s: %w", name, err)
	}

	return ids{uid, gid}, nil
}

// shutdownTimeout is how long a process of the suite's server has to stop
// after SIGTERM, before the suite kills it.
const shutdownTimeout = 30 * time.Second

// stopProcess stops cmd with SIGTERM, so that it runs its own shutdown, and
// kills it after shutdownTimeout. A process that did not stop, or that
// stopped with an error, is printed: its shutdown has a bug.
func stopProcess(
	cmd *exec.Cmd,
) {
	if cmd.Process == nil {
		return
	}
	var err error
	done := make(chan struct{})
	go func() {
		err = cmd.Wait()
		close(done)
	}()
	//nolint:errcheck // a process that ended refuses the signal, and done tells the end
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s stopped with an error: %v\n",
				strings.Join(cmd.Args[1:3], " "), err)
		}
	case <-time.After(shutdownTimeout):
		fmt.Fprintf(os.Stderr, "%s did not stop %s after SIGTERM: the suite kills it\n",
			strings.Join(cmd.Args[1:3], " "), shutdownTimeout)
		//nolint:errcheck // a process that ended refuses the kill, and done tells the end
		_ = cmd.Process.Kill()
		<-done
	}
}

// stopServers stops what startServer started: the processes, or, as root,
// each component with osapi uninstall --purge, and the binary. It is the
// test of the uninstall of the server: an uninstall that fails, or that
// leaves a unit of osapi, a config or the state of a component, is its
// error, which fails the run.
func stopServers() error {
	for _, cmd := range slices.Backward(serverProcesses) {
		stopProcess(cmd)
	}
	if !installed {
		return nil
	}
	_, stderr, code := runService("uninstall", "--purge", "--json")
	//nolint:errcheck // the suite copied the binary, which no uninstall removes
	_ = os.Remove(serviceBinary)
	if code != 0 {
		return fmt.Errorf("osapi uninstall --purge: %s", redact(stderr))
	}
	var left []string
	for _, p := range []string{
		install.NATSConfig, install.ControllerConfig, install.AgentConfig, install.StateDir,
	} {
		if _, err := os.Stat(p); err == nil {
			left = append(left, p)
		}
	}
	units, err := exec.Command("systemctl", "list-unit-files", "--no-legend", "osapi*").Output()
	if err != nil {
		return fmt.Errorf("list the units of osapi: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(units)), "\n") {
		if unit, _, _ := strings.Cut(line, " "); unit != "" {
			left = append(left, unit)
		}
	}
	if len(left) > 0 {
		return fmt.Errorf("osapi uninstall --purge left %s", strings.Join(left, " "))
	}

	return nil
}

// startServiceAgent gives the installed agent the agent settings of the
// suite's config, and restarts it. It does nothing as a user that is not
// root.
func startServiceAgent() error {
	if !serviceAgent() {
		return nil
	}
	if natsCluster {
		if err := installClusterAgent(); err != nil {
			return err
		}
	}
	if err := addAgentSettings(); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "restart", "osapi-agent").
		CombinedOutput(); err != nil {
		return fmt.Errorf("restart the agent: %v: %s", err, out)
	}

	return nil
}

// addAgentSettings gives the installed config the agent settings of the
// suite's config, such as the metrics server. The join keeps the NATS
// settings and the key directory, so those stay as the install wrote them.
func addAgentSettings() error {
	raw, err := os.ReadFile(filepath.Join(repoRoot(), "test", "integration", "osapi.yaml"))
	if err != nil {
		return fmt.Errorf("read the suite's config: %w", err)
	}
	var suite map[string]any
	if err := yaml.Unmarshal(raw, &suite); err != nil {
		return fmt.Errorf("parse the suite's config: %w", err)
	}
	data, err := os.ReadFile(serviceConfig)
	if err != nil {
		return fmt.Errorf("read %s: %w", serviceConfig, err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse %s: %w", serviceConfig, err)
	}
	agent, _ := cfg["agent"].(map[string]any)
	if agent == nil {
		return fmt.Errorf("%s has no agent", serviceConfig)
	}
	settings, _ := suite["agent"].(map[string]any)
	for k, v := range settings {
		if k == "nats" || k == "pki" {
			continue
		}
		agent[k] = v
	}
	// The join string sets the server and the user. The namespace is the
	// suite's: the agent's default is osapi, and the suite's controller
	// sends each job without a namespace.
	suiteNATS, _ := settings["nats"].(map[string]any)
	agentNATS, _ := agent["nats"].(map[string]any)
	if agentNATS == nil {
		agentNATS = map[string]any{}
		agent["nats"] = agentNATS
	}
	agentNATS["namespace"] = suiteNATS["namespace"]
	// The journal of a failed run then shows each fetch and each job.
	cfg["debug"] = true
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("write %s: %w", serviceConfig, err)
	}
	if err := os.WriteFile(serviceConfig, out, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", serviceConfig, err)
	}
	u, err := lookupUser(serviceUser)
	if err != nil {
		return err
	}

	return os.Chown(serviceConfig, u.uid, u.gid)
}

// printAgentJournal prints the journal of NATS, the controller, the agent
// and the root broker since the install, so a failure in CI shows what the
// services did for each job of the run, not only at its end
// (osapi-io/osapi#2112).
func printAgentJournal() {
	if !installed {
		return
	}
	//nolint:errcheck // this report of a failure prints what the journal gives
	// The components log into the namespace of osapi, and the broker into
	// the default one: --namespace=+osapi reads the two.
	out, _ := exec.Command("journalctl", "--namespace=+osapi", "-u", "osapi-nats", "-u", "osapi-controller",
		"-u", "osapi-signer", "-u", "osapi-agent", "-u", "osapi-privileged@*",
		"--no-pager", "--since", fmt.Sprintf("@%d", installedAt.Unix())).
		CombinedOutput()
	fmt.Fprintf(os.Stderr, "\nthe journal of the services:\n%s\n", redact(string(out)))
}

// runService runs the installed binary as root with no config file and no
// OSAPI_ environment, as a person runs osapi install on a host.
func runService(
	args ...string,
) (string, string, int) {
	return runAs(exec.Command(serviceBinary, args...))
}

// runAsAgent runs the installed binary as the agent's user, with the
// agent's config, as a person runs a command on the agent's keys: a file
// that root writes in the key directory, the agent could not read.
func runAsAgent(
	args ...string,
) (string, string, int) {
	return runAs(exec.Command("runuser", append([]string{
		"-u", serviceUser, "--", serviceBinary, "-f", serviceConfig,
	}, args...)...))
}

// runAs runs cmd with the environment of a host that has no OSAPI_
// settings, and returns its output and its exit code.
func runAs(
	cmd *exec.Cmd,
) (string, string, int) {
	cmd.Env = fixtureBaseEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := runTimed(cmd)
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	}

	return stdout.String(), err.Error(), -1
}

// copyFile copies src to dst with mode.
func copyFile(
	src string,
	dst string,
	mode os.FileMode,
) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	//nolint:errcheck // a close of a file that was only read has nothing to tell
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		//nolint:errcheck // best effort: the error of the copy is returned
		_ = out.Close()

		return fmt.Errorf("copy to %s: %w", dst, err)
	}

	return out.Close()
}
