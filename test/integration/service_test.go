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
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// As root, the suite runs each component as a real host runs it: osapi
// nats service install and osapi controller service install make the
// users osapi-nats and osapi-controller and their units, and osapi agent
// service install makes the user osapi, the agent's unit and the root
// broker's units. The agent joins the suite's controller with a join
// string. As a user that is not root, osapi start runs each component in
// one process, as before.
const (
	// serviceBinary is where the suite installs its binary for the
	// agent's units: the user osapi must read and run it, and the suite's
	// temporary directory is root's alone.
	serviceBinary = "/usr/local/bin/osapi"
	// serviceConfig is the config file that the install writes.
	serviceConfig = "/etc/osapi/osapi.yaml"
	// serviceKeyDir is the key directory of the installed agent.
	serviceKeyDir = "/var/lib/osapi/agent/pki"
	// serviceUser is the user that the installed agent runs as.
	serviceUser = "osapi"
	// natsConfig and controllerConfig are the config files that the
	// installs of NATS and the controller write.
	natsConfig       = "/etc/osapi/nats.yaml"
	controllerConfig = "/etc/osapi/controller.yaml"
)

var (
	// installed is whether the suite installed the agent's service, which
	// it then removes.
	installed bool
	// serversInstalled is whether the suite installed the services of NATS
	// and the controller, which it then removes.
	serversInstalled bool
)

// serviceUnits are the units of the components under their real units, and
// the user that each runs as.
var serviceUnits = map[string]string{
	"osapi-nats":       "osapi-nats",
	"osapi-controller": "osapi-controller",
	"osapi-agent":      serviceUser,
}

// serviceAgent is whether the suite's own agent runs under its real units:
// the suite runs as root and against its own server, as in CI.
func serviceAgent() bool {
	return os.Geteuid() == 0 && os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") == ""
}

// keyDirOf is the key directory of component, such as nats, of the server
// in dir: the directory of its real unit for the suite's own server as root,
// else pki/<component> in dir.
func keyDirOf(
	dir string,
	component string,
) string {
	if dir == tempDir && serviceAgent() {
		return filepath.Join("/var/lib/osapi", component, "pki")
	}

	return filepath.Join(dir, "pki", component)
}

// agentKeyDir is the key directory of the suite's own agent.
func agentKeyDir() string {
	if serviceAgent() {
		return serviceKeyDir
	}

	return filepath.Join(tempDir, "pki", "agent")
}

// startServer starts the suite's server: osapi start as a user that is not
// root, or, as root, NATS and the controller under their real units, whose
// agent startServiceAgent installs after the controller is ready.
func startServer() error {
	if !serviceAgent() {
		serverCmd = exec.Command(binaryPath, "start", "-f", configPath)
		serverCmd.Env = serverEnv()
		serverCmd.Stdout = os.Stdout
		serverCmd.Stderr = os.Stderr

		return serverCmd.Start()
	}
	if err := copyFile(binaryPath, serviceBinary, 0o755); err != nil {
		return err
	}
	serversInstalled = true
	servers := []struct {
		group, unit, config, user string
	}{
		{"nats", "osapi-nats", natsConfig, "osapi-nats"},
		{"controller", "osapi-controller", controllerConfig, "osapi-controller"},
	}
	// Each install runs as on a real host, with the defaults: the
	// controller connects to NATS with the credentials that its install
	// copied. Then the suite gives each config its own settings, and
	// restarts NATS before the controller.
	for _, c := range servers {
		if err := installServer(c.group); err != nil {
			return err
		}
	}
	for _, c := range servers {
		if err := writeServerConfig(c.config, c.user); err != nil {
			return err
		}
		if out, err := exec.Command("systemctl", "restart", c.unit).CombinedOutput(); err != nil {
			return fmt.Errorf("restart %s: %v: %s", c.unit, err, out)
		}
	}

	return nil
}

// installServer installs the service of a server, NATS or the controller,
// with the install of osapi, and checks that it is ready. The install writes
// the paths of the component, and the suite keeps them.
func installServer(
	group string,
) error {
	stdout, stderr, code := runService(group, "service", "install", "--force", "--json")
	if code != 0 {
		return fmt.Errorf("install the service of %s: %s%s", group, stdout, redact(stderr))
	}
	var out struct {
		Ready bool `json:"ready"`
	}
	if err := parseJSON(stdout, &out); err != nil || !out.Ready {
		return fmt.Errorf("the service of %s is not ready: %s", group, redact(stdout))
	}

	return nil
}

// writeServerConfig writes the config file of a server's unit: the suite's
// settings of the controller and of NATS, with the suite's ports, and the
// paths that the install wrote. Each component has its own config on a real
// host; the suite gives both the same settings, as the controller reads the
// names of the streams in nats too.
func writeServerConfig(
	file string,
	user string,
) error {
	raw, err := os.ReadFile(filepath.Join(repoRoot(), "test", "integration", "osapi.yaml"))
	if err != nil {
		return fmt.Errorf("read the suite's config: %w", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse the suite's config: %w", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	var installed map[string]any
	if err := yaml.Unmarshal(data, &installed); err != nil {
		return fmt.Errorf("parse %s: %w", file, err)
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
	server["port"], ctlNATS["port"], api["port"] = natsPort, natsPort, apiPort
	// The store and the keys of the unit: the install wrote them, or the
	// defaults are them.
	delete(server, "store_dir")
	if n, ok := installed["nats"].(map[string]any); ok {
		if s, ok := n["server"].(map[string]any); ok {
			for k, v := range s {
				server[k] = v
			}
		}
	}
	if c, ok := installed["controller"].(map[string]any); ok {
		controller["pki"] = mergeMap(controller["pki"], c["pki"])
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	if err := os.WriteFile(file, out, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	u, err := lookupUser(user)
	if err != nil {
		return err
	}

	return os.Chown(file, u.uid, u.gid)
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
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	return ids{uid, gid}, nil
}

// stopServers removes what startServer installed as root: the services of
// the controller and of NATS, with their configs and their state, and the
// binary.
func stopServers() {
	if !serversInstalled {
		return
	}
	for _, group := range []string{"controller", "nats"} {
		if _, stderr, code := runService(
			group,
			"service",
			"uninstall",
			"--purge",
			"--json",
		); code != 0 {
			fmt.Fprintf(os.Stderr, "uninstall the service of %s: %s\n", group, stderr)
		}
	}
	_ = os.Remove(serviceBinary)
}

// startServiceAgent installs the suite's agent as a service with each
// behavior enabled in the root broker, with a join string of the suite's
// controller, and gives it the agent settings of the suite's config. It
// does nothing as a user that is not root.
func startServiceAgent() error {
	if !serviceAgent() {
		return nil
	}
	stdout, stderr, code := runCLI("dsl", "behavior", "list", "--json")
	if code != 0 {
		return fmt.Errorf("list the behaviors: %s", stderr)
	}
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := parseJSON(stdout, &list); err != nil {
		return fmt.Errorf("parse the behaviors: %w", err)
	}
	names := make([]string, 0, len(list.Items))
	for _, it := range list.Items {
		names = append(names, it.Name)
	}
	stdout, stderr, code = runCLI("controller", "join", "token", "create", "--json")
	if code != 0 {
		return fmt.Errorf("create a join token: %s", stderr)
	}
	var tok struct {
		Join string `json:"join"`
	}
	if err := parseJSON(stdout, &tok); err != nil || tok.Join == "" {
		return fmt.Errorf("the join token has no join string: %v", err)
	}
	installed = true
	stdout, stderr, code = runService(
		"agent", "service", "install", "--join", tok.Join,
		"--privileged", strings.Join(names, ","), "--force", "--json",
	)
	if code != 0 {
		return fmt.Errorf("install the agent's service: %s%s", stdout, redact(stderr))
	}
	var out struct {
		Joined bool `json:"joined"`
	}
	if err := parseJSON(stdout, &out); err != nil || !out.Joined {
		return fmt.Errorf("the installed agent did not join: %s", redact(stdout))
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
// suite's config, such as agent.command.enabled, which the tests of
// command exec need. The join keeps the NATS settings and the key
// directory, so those stay as the install wrote them.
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

// stopServiceAgent removes what startServiceAgent installed: the units, the
// config, the key directory and the enabled list. stopServers removes the
// binary.
func stopServiceAgent() {
	if !installed {
		return
	}
	if _, stderr, code := runService(
		"agent",
		"service",
		"uninstall",
		"--purge",
		"--json",
	); code != 0 {
		fmt.Fprintf(os.Stderr, "uninstall the agent's service: %s\n", stderr)
	}
}

// printAgentJournal prints the journal of NATS, the controller, the agent
// and the root broker, so a failure in CI shows what the services did.
func printAgentJournal() {
	if !serversInstalled {
		return
	}
	out, _ := exec.Command("journalctl", "-u", "osapi-nats", "-u", "osapi-controller",
		"-u", "osapi-agent", "-u", "osapi-privileged@*",
		"--no-pager", "-n", "400").CombinedOutput()
	fmt.Fprintf(os.Stderr, "\nthe journal of the services:\n%s\n", redact(string(out)))
}

// runService runs the installed binary as root with no config file and no
// OSAPI_ environment, as a person runs osapi agent service on a host.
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
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()

		return fmt.Errorf("copy to %s: %w", dst, err)
	}

	return out.Close()
}
