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
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/command"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
)

// CommandSmokeSuite runs each CLI command that is not a behavior from its
// definition, as BehaviorSmokeSuite runs the behaviors: each refusal of a
// method's Fails must fail, and each Example must succeed, with the value
// that it names replaced by a thing that the suite made. cliPolicies, which
// the unit gate checks, says which examples cannot run and why.
type CommandSmokeSuite struct {
	suite.Suite
	fx *fixtures
	// host is the fixture server of the host commands against a
	// deployment.
	host *fixtureServer
	// t is the suite's own T, which outlives each subtest.
	t *testing.T
}

func (s *CommandSmokeSuite) SetupSuite() {
	s.t = s.T()
	s.fx = &fixtures{s: s, dir: s.T().TempDir(), made: map[string]string{}}
}

// hostFixture is the fixture server that the host commands run against
// when the suite runs against a deployment: started at the first one.
func (s *CommandSmokeSuite) hostFixture() *fixtureServer {
	if s.host == nil {
		s.host = startFixture(s.t, true)
		// The pki commands read the keys of the host's agent, not the
		// agent: pki key create makes them, also on a host that cannot run
		// an agent, such as the lab's macOS hub.
		_, _, code := s.host.cli("pki", "key", "create", "--name", "agent")
		s.Require().Zero(code)
	}

	return s.host
}

func (s *CommandSmokeSuite) TearDownSuite() {
	s.fx.cleanup()
	s.fx.settled()
}

// deployment is whether the suite runs against a deployment, such as the
// lab, whose component files are not on this host.
func deployment() bool {
	return os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") != ""
}

// TestRefusals runs each input of each Fails of each command through the
// binary, with --json: it must fail, and for its input, as refusalProblem
// tells from its error document, not for its connection or its words. A
// refusal that the CLI does not catch, such as a path parameter, reaches
// the API: it goes to the controller, not through the spec proxy, which
// fails the suite for each request that breaks the spec.
func (s *CommandSmokeSuite) TestRefusals() {
	count := 0
	for _, c := range cliCases() {
		for i, r := range c.refusals {
			count++
			s.Run(fmt.Sprintf("%s %d", c.path, i+1), func() {
				args := append(strings.Fields(c.path), refusalArgs(r)...)
				if !slices.Contains(args, "--json") {
					args = append(args, "--json")
				}
				stdout, stderr, code := runDirect(s.fx.dir, command.Stdin(r), args...)
				s.T().Logf("%s: a refusal succeeded: %s", clip(strings.Join(args, " ")), stdout)
				s.NotZero(code)
				s.T().
					Logf("%s: it failed for its connection, not its input", clip(strings.Join(args, " ")))
				s.NotRegexp(connectionError, stderr)
				s.T().Logf("%s: it did not fail for its input", clip(strings.Join(args, " ")))
				s.Empty(refusalProblem(code, stderr))
			})
		}
	}
	s.NotZero(count)
}

// TestCollectors runs the commands of gohai's collectors, which the agent
// has from gohai and no definition of osapi has. Each reads the build, not
// a host.
func (s *CommandSmokeSuite) TestCollectors() {
	tests := []struct {
		name         string
		args         []string
		code         int
		validateFunc func(doc map[string]any)
	}{
		{
			name: "list gives each collector of the build",
			args: []string{"agent", "collector", "list"},
			validateFunc: func(doc map[string]any) {
				items, _ := doc["items"].([]any)
				names := map[string]bool{}
				for _, it := range items {
					if m, ok := it.(map[string]any); ok {
						names[fmt.Sprint(m["name"])] = true
					}
				}
				s.True(names["services"])
				s.True(names["cgroup"])
			},
		},
		{
			name: "get gives the collector by its name",
			args: []string{"agent", "collector", "get", "--name", "services"},
			validateFunc: func(doc map[string]any) {
				s.Equal("services", doc["name"])
				s.Equal("software", doc["category"])
			},
		},
		{
			name: "get refuses a collector that the build does not have",
			args: []string{"agent", "collector", "get", "--name", "nosuch"},
			code: 1,
			validateFunc: func(doc map[string]any) {
				s.Contains(doc["error"], `no collector named "nosuch"`)
			},
		},
		{
			name: "spec get gives the kinds of the contract",
			args: []string{"agent", "collector", "spec", "get"},
			validateFunc: func(doc map[string]any) {
				kinds, _ := doc["kinds"].([]any)
				s.Require().NotEmpty(kinds)
				first, _ := kinds[0].(map[string]any)
				s.Equal("contract", first["kind"])
			},
		},
		{
			name: "validate finds each collector of the build valid",
			args: []string{"agent", "collector", "validate"},
			validateFunc: func(doc map[string]any) {
				s.Equal(true, doc["valid"])
				s.NotZero(doc["collectors"])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			stdout, stderr, code := runDirect(s.fx.dir, "", append(tc.args, "--json")...)
			s.T().Logf("%s: %s%s", strings.Join(tc.args, " "), stderr, stdout)
			s.Require().Equal(tc.code, code)
			out := stdout
			if tc.code != 0 {
				out = stderr
			}
			var doc map[string]any
			s.Require().NoError(json.Unmarshal([]byte(out), &doc))
			tc.validateFunc(doc)
		})
	}
}

// TestExamples runs each example of each command whose policy lets it run
// here, in an order that makes a thing before it reads or removes it.
func (s *CommandSmokeSuite) TestExamples() {
	for _, c := range byGroup(cliCases()) {
		p := cliPolicies[c.path]
		for i, e := range c.examples {
			flags := e.Flags
			s.Run(fmt.Sprintf("%s %d", c.path, i+1), func() {
				switch {
				case p.skip != "":
					s.T().Skip(p.skip)
				case (p.write || c.api && c.verb != "GET") && !runWrites:
					s.T().Skip("a write: set OSAPI_INTEGRATION_WRITES=1")
				case p.madeByWrite && !runWrites:
					s.T().Skip("reads what a write makes: set OSAPI_INTEGRATION_WRITES=1")
				case natsCluster && strings.HasPrefix(c.path, "client pki nats"):
					s.T().
						Skip("reads the certificate of osapi's NATS server: the cluster mode has none")
				case natsCluster && c.path == "client cluster update",
					natsCluster && c.path == "client cluster delete":
					s.T().
						Skip("names the host of osapi's NATS server: the cluster mode has none")
				case deployment() && c.path == "client cluster delete":
					s.T().Skip("deletes the Cluster spec of the deployment")
				case deployment() && (c.path == "client build key rotate" ||
					c.path == "client build key revoke"):
					s.T().Skip("changes the build key that signs the builds of the deployment")
				}
				// A command that reads the files of a component on its host
				// runs against a fixture server of the suite's own when the
				// suite runs against a deployment, whose files are elsewhere.
				// As root, the agent's files belong to its real units, so
				// such a command runs against a fixture server there too.
				if p.host && (deployment() || serviceAgent()) {
					hostTarget = s.hostFixture()
					defer func() { hostTarget = nil }()
				}
				if c.path == "client pki key rotate" {
					defer lockControllerKey(s.T())()
				}
				words, stdin := s.fx.example(c, flags)
				args := append(strings.Fields(c.path), words...)
				if usesOut(e) && !slices.Contains(args, "--json") {
					args = append(args, "--json")
				}
				s.fx.before(c, i, args)
				stdout, stderr, code := runRetried(s.fx.dir, stdin, p.env, args...)
				s.T().Logf("%s: %s%s", strings.Join(args, " "), stderr, stdout)
				s.Require().Zero(code)
				var out any
				if slices.Contains(args, "--json") {
					s.True(jsonDocuments(stdout, &out))
				}
				// A read checks its result: its --json output has the
				// fields of the output of its method. An example of a
				// table runs again with --json for it.
				if !c.writes() && c.output != nil {
					doc := out
					if !slices.Contains(args, "--json") {
						jsonOut, jsonErr, jsonCode := runRetried(s.fx.dir, stdin, p.env,
							append(args, "--json")...)
						s.T().Logf("%s --json: %s", strings.Join(args, " "), jsonErr)
						s.Require().Zero(jsonCode)
						s.True(jsonDocuments(jsonOut, &doc))
					}
					s.T().
						Logf("%s: its --json output lacks of %v", strings.Join(args, " "), c.output)
					s.Empty(outputMisses(c.output, doc))
				}
				s.fx.after(c)
				for _, rb := range e.Checks {
					s.fx.readBack(c, rb, out)
				}
			})
		}
	}
}

// jsonDocuments reports whether raw is one JSON document or more, and
// decodes the first into out. A command that pages, such as audit export,
// prints one document for each page with --json.
func jsonDocuments(
	raw string,
	out any,
) bool {
	dec := json.NewDecoder(strings.NewReader(raw))
	count := 0
	for {
		var doc json.RawMessage
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return count > 0
		}
		if err != nil {
			return false
		}
		if count == 0 && json.Unmarshal(doc, out) != nil {
			return false
		}
		count++
	}
}

// refusalArgs are the flags of r, a refusal's input. A field that r leaves
// zero and whose flag has a default, such as join token create's
// --expires, is given as its zero value: left out, the flag's default
// fills it, and the refusal is a valid call. A field of the body that has
// a flag, such as reconciler run's --key, is given by that flag.
func refusalArgs(
	r any,
) []string {
	args := append(command.Args(r), bodyArgs(r)...)
	v := reflect.ValueOf(r)
	for _, f := range command.Flags(v.Type()) {
		if v.Type().FieldByIndex(f.Index).Tag.Get("default") == "" ||
			!v.FieldByIndex(f.Index).IsZero() {
			continue
		}
		switch f.Kind {
		case reflect.String:
			args = append(args, "--"+f.Name+"=")
		case reflect.Int, reflect.Int64:
			args = append(args, "--"+f.Name, "0")
		}
	}

	return args
}

// bodyArgs are the flags that set the non-zero fields of r's body that
// have a flag tag, as the command of an endpoint takes them.
func bodyArgs(
	r any,
) []string {
	var args []string
	v := reflect.ValueOf(r)
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if f.Tag.Get("in") != "body" || f.Type.Kind() != reflect.Struct {
			continue
		}
		for j := range f.Type.NumField() {
			name, fv := f.Type.Field(j).Tag.Get("flag"), v.Field(i).Field(j)
			if name == "" || fv.IsZero() {
				continue
			}
			args = append(args, "--"+name, fmt.Sprint(fv.Interface()))
		}
	}

	return args
}

// connectionError is an error of the connection, not of the input. It does
// not match a URL in the help, such as tls://nats.example.com:4222.
var connectionError = regexp.MustCompile(
	`(?i)connection refused|no such host|x509: |tls: (handshake|bad|failed)|remote error: tls`,
)

// runDirect is runCLIWith with the controller's URL in place of the spec
// proxy's.
func runDirect(
	dir string,
	stdin string,
	args ...string,
) (string, string, int) {
	cmd := exec.Command(binaryPath, append([]string{"-f", configPath}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(
		clientEnv(),
		fmt.Sprintf("OSAPI_CONTROLLER_CLIENT_URL=http://127.0.0.1:%d", directPort),
	)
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

// runRetried is runCLIWith, again for up to 30 seconds while the command says
// to try again, as a trace does until its spans reach the backend.
func runRetried(
	dir string,
	stdin string,
	env []string,
	args ...string,
) (string, string, int) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		stdout, stderr, code := runCLIWith(dir, stdin, env, args...)
		if code == 0 || !strings.Contains(stderr, "try again") || time.Now().After(deadline) {
			return stdout, stderr, code
		}
		time.Sleep(2 * time.Second)
	}
}

// byGroup keeps the cases of a group together, in the order of the first
// of each group, so the order within a group holds.
func byGroup(
	cases []cliCase,
) []cliCase {
	var order []string
	groups := map[string][]cliCase{}
	for _, c := range cases {
		if _, ok := groups[c.group]; !ok {
			order = append(order, c.group)
		}
		groups[c.group] = append(groups[c.group], c)
	}
	out := make([]cliCase, 0, len(cases))
	for _, g := range order {
		in := groups[g]
		slices.SortStableFunc(in, func(a, b cliCase) int { return weight(a.name) - weight(b.name) })
		out = append(out, in...)
	}

	return out
}

// weight orders the commands of a group: a command that makes a thing,
// then those that read or use it, then one that removes it. An undrain
// comes straight after the drain, before the reads: a read of the agent
// checks that it is Ready, and a drained agent is not (osapi-io/osapi#1833).
func weight(
	name string,
) int {
	switch name {
	case "create", "upload", "update", "generate", "drain":
		return 0
	case "undrain":
		return 1
	case "delete", "revoke":
		return 3
	default:
		return 2
	}
}

// runCLIWith is runCLIEnv with dir as the command's working directory, so
// a command that writes where it runs, such as skill install, writes there.
func runCLIWith(
	dir string,
	stdin string,
	env []string,
	args ...string,
) (string, string, int) {
	prev, err := os.Getwd()
	if err != nil {
		return "", err.Error(), -1
	}
	if err := os.Chdir(dir); err != nil {
		return "", err.Error(), -1
	}
	//nolint:errcheck // prev is the directory that the process was in before
	defer func() { _ = os.Chdir(prev) }()

	return runCLIEnv(stdin, env, args...)
}

// fixtures are the things that the examples name, which the suite makes:
// the agent it targets, a job, a file, a secret, a join token. Each is made
// once, the first time that an example names it, and removed at the end.
type fixtures struct {
	s     *CommandSmokeSuite
	dir   string
	made  map[string]string
	undo  []func()
	stamp string
}

func (f *fixtures) cleanup() {
	for i := len(f.undo) - 1; i >= 0; i-- {
		f.undo[i]()
	}
}

// name is a name that is the suite's own, for a thing that it makes.
func (f *fixtures) name(
	base string,
) string {
	if f.stamp == "" {
		f.stamp = fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)
	}

	return "int-cli-" + f.stamp + "-" + base
}

// once is the value of key, which build makes the first time.
func (f *fixtures) once(
	key string,
	build func() string,
) string {
	if v, ok := f.made[key]; ok {
		return v
	}
	v := build()
	f.made[key] = v

	return v
}

// json runs args with --json and decodes its output into v.
func (f *fixtures) json(
	v any,
	args ...string,
) {
	stdout, stderr, code := runCLI(append(args, "--json")...)
	f.s.T().Logf("%s: %s", strings.Join(args, " "), stderr)
	f.s.Require().Zero(code)
	f.s.T().Log(stdout)
	f.s.Require().NoError(parseJSON(stdout, v))
}

// agent is the hostname and the machine ID of the agent the suite targets.
func (f *fixtures) agent() (string, string) {
	host := f.once("hostname", func() string {
		var resp struct {
			Items []struct {
				Hostname  string `json:"hostname"`
				MachineID string `json:"machine_id"`
			} `json:"items"`
		}
		f.json(&resp, "client", "agent", "list")
		for _, a := range resp.Items {
			if target == "_any" || a.Hostname == target {
				f.made["machine"] = a.MachineID

				return a.Hostname
			}
		}
		f.s.FailNow("no agent matches the target " + target)

		return ""
	})

	return host, f.made["machine"]
}

var traceID = regexp.MustCompile(`trace ([0-9a-f]{32})`)

// value is the value that the suite puts in place of v, a value that an
// example of c names, or v.
func (f *fixtures) value(
	c cliCase,
	v string,
) string {
	switch {
	case v == "web-01":
		h, _ := f.agent()

		return h
	case v == "eccbc87e4b5ce2fe28308fd9f2a7baf3":
		_, m := f.agent()

		return m
	case v == "550e8400-e29b-41d4-a716-446655440000" && c.group == "client job":
		return f.once("job", func() string {
			h, _ := f.agent()
			var resp struct {
				JobID string `json:"job_id"`
			}
			f.json(&resp, "client", "node", "hostname", "get", "--target", h)

			return resp.JobID
		})
	case v == "550e8400-e29b-41d4-a716-446655440000" && c.group == "client audit":
		return f.once("audit", func() string {
			var resp struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			f.json(&resp, "client", "audit", "list", "--limit", "1")
			f.s.Require().NotEmpty(resp.Items)

			return resp.Items[0].ID
		})
	case v == "26e448c9dbe1c4a8d216a98c675079c9":
		return f.once("trace", func() string {
			stdout, stderr, _ := runCLI("client", "agent", "list")
			m := traceID.FindStringSubmatch(stdout + stderr)
			// The CLI prints a trace only when tracing is on, as in the
			// lab, which runs Jaeger. The suite's own server has no backend.
			if m == nil && !deployment() {
				f.s.T().
					Skip("the suite's server has no tracing backend: just int in the lab runs trace get")
			}
			f.s.T().Logf("the CLI printed no trace: %s%s", stdout, stderr)
			f.s.Require().NotNil(m)

			return m[1]
		})
	case v == "app.conf" || v == "app.conf.tmpl":
		return f.once("file "+v, func() string {
			name := f.name(v)
			f.undo = append(
				f.undo,
				func() { _, _, _ = runCLI("client", "file", "delete", "--name", name) },
			)

			return name
		})
	case v == "/tmp/app.conf" || v == "/tmp/app.conf.tmpl":
		return f.once(v, func() string {
			path := filepath.Join(f.dir, filepath.Base(v))
			body := "made by CommandSmokeSuite\n"
			if strings.HasSuffix(v, ".tmpl") {
				body = "host {{ .Hostname }}\n"
			}
			f.s.Require().NoError(os.WriteFile(path, []byte(body), 0o600))

			return path
		})
	case v == "registry-token":
		return f.once("secret", func() string {
			key := f.name("token")
			f.undo = append(f.undo, func() {
				_, _, _ = runCLI("client", "secret", "delete", "--vault", "default", "--key", key)
			})

			return key
		})
	case v == "1a2b3c4d":
		return f.once("join token", func() string {
			var resp struct {
				ID string `json:"id"`
			}
			f.json(&resp, "controller", "join", "token", "create")

			return resp.ID
		})
	case v == "/etc/osapi/osapi.yaml" || v == "./osapi.yaml":
		return configPath
	case c.path == "cluster validate" && v == "osapi-cluster.yaml":
		return f.once("cluster validate "+v, func() string {
			path := filepath.Join(f.dir, "osapi-cluster.yaml")
			f.s.Require().NoError(os.WriteFile(path, []byte(validateFile), 0o600))

			return path
		})
	case c.path == "client cluster update" && v == "cluster.yaml":
		return f.once(v, f.clusterFile)
	case c.path == "client cluster update" && v == "3":
		f.once("cluster.yaml", f.clusterFile)

		return f.made["cluster revision"]
	case c.path == "client cluster delete" && v == "3":
		return f.clusterRevision()
	case v == "/etc/osapi/nats":
		// Each kind of setup, such as operator, has a directory of its own:
		// a create refuses a directory with a setup in it, and the update of
		// a kind reads what its create wrote.
		words := strings.Fields(c.path)
		kind := words[len(words)-2]

		return filepath.Join(f.dir, "nats-"+kind+"-"+f.name("out"))
	case v == "./ops-repo":
		return filepath.Join(f.dir, filepath.Base(v)+"-"+f.name("out"))
	}

	return v
}

// clusterSpec is a Cluster spec of one host, with the machine ID of the host
// of NATS, which the route compares.
// validateFile is the cluster file of the examples of cluster validate: a
// config of the file with a list, and a host whose config replaces a key of
// it. The command reads only the file.
const validateFile = `url: https://ops.example.com
ssh: {user: alice}
config:
  agent:
    agent.max_jobs: 8
    agent.facts.disabled: [docker]
hosts:
  - {address: 192.0.2.10, roles: [nats, controller, agent]}
  - address: 192.0.2.11
    roles: [agent]
    config:
      agent:
        agent.max_jobs: 16
`

const clusterSpec = `url: https://ops.example.com
version: 0.3.0
config:
  agent:
    agent.max_jobs: 8
    agent.facts.disabled: [docker]
hosts:
  - address: 192.0.2.1
    machine_id: %q
    roles: [nats, controller, agent]
    config:
      agent:
        agent.max_jobs: 16
`

// clusterFile writes the file of the example of cluster update, and is its
// path: the spec that the controller has, so the example changes nothing, or
// clusterSpec when it has none. It makes the revision that it read as
// "cluster revision", which the example names. A deployment with no spec
// skips the example: its Cluster reconciler would make the spec true on the
// hosts. The suite's own server goes at the end, and its Cluster reconciler is
// paused, so clusterSpec changes no host.
func (f *fixtures) clusterFile() string {
	var resp struct {
		Revision int             `json:"revision"`
		Spec     json.RawMessage `json:"spec"`
	}
	f.json(&resp, "client", "cluster", "get")
	if resp.Revision == 0 && deployment() {
		f.s.T().
			Skip("the deployment has no Cluster spec, and one that the suite writes changes its hosts")
	}
	data := []byte(resp.Spec)
	if resp.Revision == 0 {
		_, stderr, code := runCLI("client", "reconciler", "pause", "--name", "cluster")
		f.s.T().Log(stderr)
		f.s.Require().Zero(code)
		_, machine := f.agent()
		data = fmt.Appendf(nil, clusterSpec, machine)
	}
	path := filepath.Join(f.dir, "cluster.yaml")
	f.s.Require().NoError(os.WriteFile(path, data, 0o600))
	f.made["cluster revision"] = strconv.Itoa(resp.Revision)

	return path
}

// clusterRevision is the revision of the spec that the example of cluster update
// wrote, which the example of cluster delete names.
func (f *fixtures) clusterRevision() string {
	var resp struct {
		Revision int `json:"revision"`
	}
	f.json(&resp, "client", "cluster", "get")

	return strconv.Itoa(resp.Revision)
}

// example is the words of an example of c with the suite's values, and what
// it reads from standard input.
func (f *fixtures) example(
	c cliCase,
	flags string,
) ([]string, string) {
	split := splitWords(flags)
	words := make([]string, 0, len(split))
	stdin := ""
	for _, w := range split {
		if w == "-" {
			stdin = f.stdin(c)
		}
		words = append(words, f.value(c, w))
	}

	return words, stdin
}

// stdin is what an example of c that reads a value from standard input
// reads.
func (f *fixtures) stdin(
	c cliCase,
) string {
	if c.group == "controller token" {
		// A host command against a deployment runs against a fixture,
		// which signs with the suite's key, not the deployment's.
		if hostTarget != nil {
			return hostTarget.token
		}

		return token
	}

	return "int-cli-value"
}

// before makes again what an earlier example of c removed: each example of
// a delete after the first removes a thing that the first already removed.
func (f *fixtures) before(
	c cliCase,
	i int,
	args []string,
) {
	if i == 0 || c.path != "client file delete" {
		return
	}
	name := args[slices.Index(args, "--name")+1]
	_, stderr, code := runCLI("client", "file", "upload", "--name", name,
		"--file", f.value(c, "/tmp/app.conf"))
	f.s.T().Logf("upload %s again: %s", name, stderr)
	f.s.Require().Zero(code)
}

// settled waits until the agent that the suite targets applied its newest
// config, so a later suite does not send a job while the agent restarts its
// consumers on new labels (osapi-io/osapi#1487).
func (f *fixtures) settled() {
	if _, ok := f.made["hostname"]; !ok {
		return
	}
	host, _ := f.agent()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		var resp struct {
			Items []struct {
				Hostname     string `json:"hostname"`
				ConfigBehind bool   `json:"config_behind"`
			} `json:"items"`
		}
		f.json(&resp, "client", "agent", "list")
		behind := false
		for _, a := range resp.Items {
			behind = behind || a.Hostname == host && a.ConfigBehind
		}
		if !behind {
			return
		}
		time.Sleep(2 * time.Second)
	}
	f.s.Fail(host + " did not apply its config in 45 seconds")
}

// after undoes what an example changed on the agent that other tests use.
func (f *fixtures) after(
	c cliCase,
) {
	u, ok := undoes[c.path]
	if !ok {
		return
	}
	host, _ := f.agent()
	f.undo = append(f.undo, func() {
		args := append(slices.Clone(u.args), "--hostname", host)
		_, stderr, code := runCLI(args...)
		if u.nothing == "" || !strings.Contains(stderr, u.nothing) {
			f.s.T().Logf("%s: %s", strings.Join(args, " "), stderr)
			f.s.Zero(code)
		}
	})
}

// readBack runs rb, a read that shows the result of an example of c, and
// asserts its fields, again for up to 30 seconds while they do not match: an
// agent reads its config each 10 seconds. out is the example's own
// decoded --json output, for the {out.<path>} of rb.
func (f *fixtures) readBack(
	c cliCase,
	rb clicommand.ReadBack,
	out any,
) {
	fill := func(v string) string {
		filled, err := fillOut(v, out)
		f.s.T().Logf("%s: %s", rb.Command, v)
		f.s.Require().NoError(err)
		if strings.Contains(filled, "[") {
			return selectorValue.ReplaceAllStringFunc(filled, func(sel string) string {
				m := selectorValue.FindStringSubmatch(sel)

				return "[" + m[1] + "=" + f.value(c, m[2]) + "]"
			})
		}

		return f.value(c, filled)
	}
	flags, err := fillOut(rb.Flags, out)
	f.s.T().Logf("%s: %s", rb.Command, rb.Flags)
	f.s.Require().NoError(err)
	words, _ := f.example(c, flags)
	args := append(append(strings.Fields(rb.Command), words...), "--json")
	fields := make([]clicommand.Field, 0, len(rb.Fields))
	for _, fl := range rb.Fields {
		fields = append(fields, clicommand.Field{Path: fl.Path, Want: wholeOut(fl.Want, out)})
	}

	var problems []string
	deadline := time.Now().Add(30 * time.Second)
	for {
		problems = problems[:0]
		stdout, stderr, code := runCLIWith(f.dir, "", nil, args...)
		switch {
		case rb.Fails != "" && code == 0:
			problems = append(problems, "the read succeeded: "+stdout)
		case rb.Fails != "" && !strings.Contains(stderr+stdout, rb.Fails):
			problems = append(
				problems,
				fmt.Sprintf("it failed without %q: %s%s", rb.Fails, stderr, stdout),
			)
		case rb.Fails == "" && code != 0:
			problems = append(problems, "the read failed: "+stderr+stdout)
		case rb.Fails == "":
			var doc any
			if err := parseJSON(stdout, &doc); err != nil {
				problems = append(problems, "no JSON: "+stdout)

				break
			}
			for _, fl := range fields {
				if p := match(doc, fl, fill); p != "" {
					problems = append(problems, p)
				}
			}
		}
		if len(problems) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	f.s.T().Logf("%s: the read of the example's result: %s", c.path, strings.Join(args, " "))
	f.s.Empty(problems)
}

// selectorValue is the value of a selector in a path, which the suite
// fills as a word of the example's flags, such as [id=1a2b3c4d].
var selectorValue = regexp.MustCompile(`\[([^=\]]+)=([^\]]*)\]`)

// wholeOut is want, or the field of out that want names when want is one
// {out.<path>} and nothing else, so a number in the output stays a number.
func wholeOut(
	want any,
	out any,
) any {
	s, ok := want.(string)
	if !ok {
		return want
	}
	m := outRef.FindStringSubmatch(s)
	if m == nil || m[0] != s {
		return want
	}
	if v, found, err := lookup(out, m[1]); err == nil && found {
		return v
	}

	return want
}

// splitWords splits flags into words as a shell does: quotes group words,
// a backslash at the end of a line continues it, and a redirect ends the
// command, as in "> osapi.yaml".
func splitWords(
	flags string,
) []string {
	flags = strings.ReplaceAll(flags, "\\\n", " ")
	var words []string
	var cur strings.Builder
	quote := rune(0)
	in := false
	for _, r := range flags {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	if i := slices.Index(words, ">"); i >= 0 {
		words = words[:i]
	}

	return words
}

func TestCommandSmokeSuite(t *testing.T) {
	suite.Run(t, new(CommandSmokeSuite))
}
