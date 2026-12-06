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
	"time"

	"gopkg.in/yaml.v3"
)

// As root, the suite runs its agent as a real host runs it: osapi agent
// service install makes the user osapi, the agent's unit and the root
// broker's units, and the agent joins the suite's controller with a join
// string. NATS and the controller run as their own processes of the
// suite. As a user that is not root, osapi start runs each component in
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
)

var (
	natsCmd       *exec.Cmd
	controllerCmd *exec.Cmd
	// installed is whether the suite installed the agent's service, which
	// it then removes.
	installed bool
)

// serviceAgent is whether the suite's own agent runs under its real units:
// the suite runs as root and against its own server, as in CI.
func serviceAgent() bool {
	return os.Geteuid() == 0 && os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") == ""
}

// agentKeyDir is the key directory of the suite's own agent.
func agentKeyDir() string {
	if serviceAgent() {
		return serviceKeyDir
	}

	return filepath.Join(tempDir, "pki", "agent")
}

// startServer starts the suite's server: osapi start as a user that is not
// root, or NATS and the controller as root, whose agent startServiceAgent
// installs after the controller is ready.
func startServer() error {
	if !serviceAgent() {
		serverCmd = exec.Command(binaryPath, "start", "-f", configPath)
		serverCmd.Env = serverEnv()
		serverCmd.Stdout = os.Stdout
		serverCmd.Stderr = os.Stderr

		return serverCmd.Start()
	}
	natsCmd = exec.Command(binaryPath, "-f", configPath, "nats", "start")
	natsCmd.Env = serverEnv()
	natsCmd.Stdout, natsCmd.Stderr = os.Stdout, os.Stderr
	if err := natsCmd.Start(); err != nil {
		return fmt.Errorf("start nats: %w", err)
	}
	// The controller reads the certificate that the NATS server makes at
	// its first start.
	cert := filepath.Join(tempDir, "pki", "nats", "nats.crt")
	if !waitFor(30*time.Second, func() bool {
		_, err := os.Stat(cert)

		return err == nil
	}) {
		return fmt.Errorf("the NATS server made no certificate at %s", cert)
	}
	controllerCmd = exec.Command(binaryPath, "-f", configPath, "controller", "start")
	controllerCmd.Env = serverEnv()
	controllerCmd.Stdout, controllerCmd.Stderr = os.Stdout, os.Stderr
	if err := controllerCmd.Start(); err != nil {
		return fmt.Errorf("start the controller: %w", err)
	}

	return nil
}

// startServiceAgent installs the suite's agent as a service with each
// behavior enabled in the root broker, with a join string of the suite's
// controller, and gives it the agent settings of the suite's config. It
// does nothing as a user that is not root.
func startServiceAgent() error {
	if !serviceAgent() {
		return nil
	}
	if err := copyFile(binaryPath, serviceBinary, 0o755); err != nil {
		return err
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
	u, err := user.Lookup(serviceUser)
	if err != nil {
		return fmt.Errorf("look up %s: %w", serviceUser, err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	return os.Chown(serviceConfig, uid, gid)
}

// stopServiceAgent removes what startServiceAgent installed: the units, the
// config, the key directory, the enabled list and the binary.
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
	_ = os.Remove(serviceBinary)
}

// printAgentJournal prints the journal of the agent and of the root
// broker, so a failure in CI shows what the service did.
func printAgentJournal() {
	if !installed {
		return
	}
	out, _ := exec.Command("journalctl", "-u", "osapi-agent", "-u", "osapi-privileged@*",
		"--no-pager", "-n", "300").CombinedOutput()
	fmt.Fprintf(os.Stderr, "\nthe journal of the agent and the broker:\n%s\n", redact(string(out)))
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
