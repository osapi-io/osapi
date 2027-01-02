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

// This file has no build tag: TestEachCommandHasACase runs with the unit
// tests, as the gate of osapi-io/osapi#1449, and CommandSmokeSuite, in
// cli_test.go, runs the cases against a live controller.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/cmd"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// cliCase is one CLI command from its definition: its words, its examples
// and its refusals, and whether it is a process or calls the API.
type cliCase struct {
	// path is the command without the binary, such as client job get.
	path  string
	group string
	name  string
	api   bool
	// verb is the HTTP method of an API command, such as GET.
	verb     string
	process  bool
	examples []clicommand.Example
	refusals []any
	// noCheck is why no read shows the result of the examples, as NoCheck
	// says it.
	noCheck string
	// output is the type of the output of the method, which the --json
	// output of a read has, or nil.
	output reflect.Type
}

// groupPrefix is the words of the commands of g: with client before them
// for the group of an endpoint, whose commands call the API.
func groupPrefix(
	g clicommand.Group,
	api bool,
) []string {
	prefix := g.CommandPath()
	if api {
		prefix = append([]string{"client"}, prefix...)
	}

	return prefix
}

// commandPath is the words of c, a command of a group with prefix.
func commandPath(
	prefix []string,
	c clicommand.Command,
) string {
	words := append([]string{}, prefix...)
	// A sub-path that is the command's name is one word, as the command
	// generator makes it.
	if sub := c.SubPath(); sub != "" && sub != c.CommandName() {
		words = append(words, strings.Fields(strings.ReplaceAll(sub, "/", " "))...)
	}

	return strings.Join(append(words, c.CommandName()), " ")
}

// behaviorCommands are the commands of the served behaviors, whose methods
// TestEachMethodRunsOnEachPlatform covers.
func behaviorCommands() map[string]bool {
	out := map[string]bool{}
	for _, b := range behavior.All() {
		g := behavior.GroupOf(b)
		if g == nil {
			continue
		}
		for _, c := range g.Commands() {
			out[commandPath(groupPrefix(g, true), c)] = true
		}
	}

	return out
}

// treeCommands are the words of each command of the tree of root that
// runs, hidden ones too, but help and completion, which cobra adds.
func treeCommands(
	root *cobra.Command,
) []string {
	var out []string
	var walk func(c *cobra.Command, words []string)
	walk = func(c *cobra.Command, words []string) {
		if c.Runnable() && len(words) > 0 {
			out = append(out, strings.Join(words, " "))
		}
		for _, sub := range c.Commands() {
			if sub.Name() != "help" && sub.Name() != "completion" {
				walk(sub, append(append([]string{}, words...), sub.Name()))
			}
		}
	}
	walk(root, nil)

	return out
}

// treeCases are the commands of the tree of cmd that no endpoint group, no
// local group and no behavior defines, with the checks that run each.
var treeCases = map[string][]by{
	// gohai's own collector command, which reads the build, not a host.
	"agent collector get":      {goTests("test/integration", "TestCollectors")},
	"agent collector list":     {goTests("test/integration", "TestCollectors")},
	"agent collector spec get": {goTests("test/integration", "TestCollectors")},
	"agent collector validate": {goTests("test/integration", "TestCollectors")},
	// The root broker: systemd starts serve for each connection to its
	// socket, and serve runs each privileged step with run, as each write of
	// the run server does.
	"agent privileged serve": {goTests("test/integration", "TestWrites"), inRun("server")},
	"agent privileged run":   {goTests("test/integration", "TestWrites"), inRun("server")},
	// The install runs it in the unit of a migration of an extension: the
	// install of the run extensions runs the migration of the sample.
	"agent privileged migrate": {
		goTests("cmd", "TestAgentTestSuite"),
		goTests("test/integration", "TestExtensionSuite"), inRun("extensions"),
	},
}

// writes reports whether the command changes what a later read shows: an
// API call other than GET, or a local command whose policy is write.
func (c cliCase) writes() bool {
	return c.api && c.verb != "GET" || cliPolicies[c.path].write
}

// cliCases is each command that an endpoint group or a local group defines,
// in the order of their registration.
func cliCases() []cliCase {
	var out []cliCase
	add := func(g clicommand.Group, api bool) {
		prefix := groupPrefix(g, api)
		for _, c := range g.Commands() {
			cc := cliCase{
				path: commandPath(prefix, c), group: strings.Join(prefix, " "),
				name: c.CommandName(), api: api,
			}
			cc.examples = c.Examples()
			switch m := c.(type) {
			case *endpoint.Method:
				cc.verb = m.HTTPMethod()
				cc.output = m.Output()
				cc.noCheck = m.Unchecked()
				for _, r := range m.Refusals() {
					cc.refusals = append(cc.refusals, r.Input)
				}
			case *clicommand.LocalMethod:
				cc.process = m.IsProcess()
				cc.output = m.Output()
				cc.noCheck = m.Unchecked()
				for _, r := range m.Refusals() {
					cc.refusals = append(cc.refusals, r.Input)
				}
			}
			out = append(out, cc)
		}
	}
	for _, g := range endpoint.All() {
		add(g, true)
	}
	for _, g := range clicommand.All() {
		add(g, false)
	}

	return out
}

// cliPolicy is how CommandSmokeSuite runs the examples of a command that is
// not run as its kind would be. With none, an API read runs always, an API
// write runs with OSAPI_INTEGRATION_WRITES=1, and a local command runs
// always. The refusals of each command run always: they change nothing.
type cliPolicy struct {
	// skip is why the suite does not run the examples, which the gate
	// requires of a process and of each command that the suite cannot run.
	skip string
	// issue is the open issue that makes a skipped command run, such as
	// osapi-io/osapi#1536 for the commands that need a second agent, and
	// elsewhere is the check that runs it in place of the suite, such as a
	// recipe of the justfile. The gate requires one of them of each skip, so
	// a new skip is a choice with a record (osapi-io/osapi#1535).
	issue     string
	elsewhere []by
	// host is a command that reads or writes the files of a component on
	// its host: it runs against the suite's own server, not a deployment
	// such as the lab, whose files are not where the suite runs.
	host bool
	// write is a local command that changes the server's state, which runs
	// with OSAPI_INTEGRATION_WRITES=1.
	write bool
	// madeByWrite is a read whose item only a write example of the same run
	// makes, such as the file that file upload stores. It runs with
	// OSAPI_INTEGRATION_WRITES=1, as that write does (osapi-io/osapi#1612).
	madeByWrite bool
	// env is what the command runs with besides the client's environment,
	// such as the NATS user that it connects as.
	env []string
}

const (
	skipProcess = "a process that runs until it stops: the join suite's fixture server runs " +
		"it, with a short life"
	skipAdmission = "changes the admission of a machine, and each other test needs the suite's " +
		"agent: the join suite runs it against a fixture server of its own"
	skipScaffold = "writes the source of a definition into a checkout: the scaffold checks of the " +
		"justfile run it in a copy"
	skipService = "installs or removes the services of osapi on the host: as root, TestMain " +
		"installs the suite's server with it and removes it at the end, and the agent service " +
		"scenario installs an agent with a fixture's join string"
	skipRescue = "rolls back a pending change of a host, and checks a request that an agent " +
		"wrote for a netplan change: with none pending it has nothing to check, and the " +
		"netplan scenario runs it"
	skipCluster = "connects over SSH to the hosts of a cluster file, which the suite does not " +
		"have: the run cluster-hosts has two"
	skipDenyList = "changes the deny list of the extensions of the fleet, which the controller " +
		"and each agent of each other test read, and an enable of an entry that no disable " +
		"wrote is a 404"
	skipPrivileged = "writes the enabled list of the root broker, which only root writes: the " +
		"install of the host sets the list, and a change to it changes what each other " +
		"test can do"
	skipApproval = "reads or decides on an entry of the approval list, which only a sign of a " +
		"build with the module of an extension writes: the example names a request that the " +
		"suite does not have"
	skipRollout = "names the gate 7-2 or the revision 7 of a rollout of the Cluster spec: the spec " +
		"of the suite's own server has no rollout, and a decision on the rollout of a deployment " +
		"changes its hosts"
	skipDeadLetter = "reads a dead letter by its sequence, which only a job that NATS gives up " +
		"on makes: the examples of the suite make none"
	skipClusterStatus = "its --watch waits for each host of the Cluster spec, and the Cluster " +
		"reconciler of the suite's own server is paused after the example of cluster update"
)

// rolloutScenario is the scenario of a spec with no rollout, whose steps
// refuse each decision and read the status, and gatedScenario the scenario
// that denies, resumes and approves the gate of a spec with a host that has
// only an agent.
const (
	rolloutScenario = "a spec with no rollout has no gate to decide and nothing to resume"
	gatedScenario   = "a gate of a rollout with a host that has only an agent is decided"
)

// The checks that run a skipped command in place of the suite.
var (
	// joinSuite runs the admission commands and the processes against a
	// fixture server of its own.
	joinSuite = []by{inScenario(scenarioKinds["join"])}
	// pkiScenario makes the keys of a controller in a new directory, and
	// refuses a second create.
	pkiScenario = []by{
		inScenario("the keys and certificates of a controller, from its host and from the API"),
	}
	// pendingSuite changes the netplan config of the host, and the rescue
	// rolls back the change that cuts the agent off.
	pendingSuite = []by{inScenario("a netplan change that cuts NATS is rolled back by the rescue")}
	// serverSuite installs the services of the suite's server, and at its
	// end fails the run when osapi uninstall --purge fails or leaves a unit,
	// a config or the state of a component (stopServers). The agent
	// service scenario installs an agent.
	serverSuite = []by{
		inRun("server"), goTests("test/integration", "TestServiceUsersSuite"),
		inScenario(scenarioKinds["install"]),
	}
	// privilegedTests write the enabled list in a directory of their own,
	// and, as root on the CI runner, the real list in a run of their own.
	privilegedTests = []by{
		goTests("internal/cli/commands/agentprivileged", "TestMethodsPublicTestSuite"),
		goTests("test/integration", "TestPrivileged"), inRun("privileged"),
	}
	// clusterTests run cluster apply, a second apply, an upgrade apply and
	// reset against two hosts of containers, in the run cluster-hosts, and
	// against fake hosts in the unit tests, with the connection of sshexec
	// against an SSH server in the process.
	clusterTests = []by{
		inRun("cluster-hosts"),
		goTests("internal/cli/commands/cluster", "TestMethodsPublicTestSuite"),
		goTests("internal/sshexec", "TestSSHExecPublicTestSuite"),
	}
	// extensionDecisions makes the requests of the approval list over raw
	// HTTP, decides on them, and changes the deny list, on a fixture of its
	// own, whose lists no other test reads.
	extensionDecisions = []by{goTests("test/integration", "TestExtensionDecisions")}
	// buildSignature signs a build over raw HTTP, reads its signature, and
	// makes a key after a revocation, on a fixture of its own.
	buildSignature = []by{goTests("test/integration", "TestBuildSignature")}
	// deadLetterScenario makes a dead letter, and reads it by its sequence
	// while the store has its job and after the job is gone.
	deadLetterScenario = []by{inScenario(
		"a job that its agent never acks becomes a dead letter, which retry runs again")}
	// statusTests read the state once and watch it against the spec of the
	// suite, and the unit tests watch a rollout through its gate.
	statusTests = []by{
		inScenario(rolloutScenario), goTests("internal/cli/commands/cluster", "TestStatus"),
	}
	// rolloutTests deny, resume and approve the gate of a fixture's rollout,
	// refuse each decision with no rollout, run the decisions through the
	// routes and the handlers, and the gates, the batches and the budget in
	// the Cluster reconciler.
	rolloutTests = []by{
		inScenario(gatedScenario), inScenario(rolloutScenario),
		goTests("internal/controller/endpoints/cluster", "TestRoutes", "TestDecide", "TestResume"),
		goTests("internal/reconcilers/cluster", "TestReconcile"),
	}
	// scaffoldChecks are the recipes that run a scaffold in a copy.
	scaffoldChecks = []by{recipes("behavior-scaffold-check", "endpoint-scaffold-check",
		"command-scaffold-check", "reconciler-scaffold-check")}
)

// cliPolicies are the commands whose examples do not run as their kind.
var cliPolicies = map[string]cliPolicy{
	"agent start":              {skip: skipProcess, elsewhere: joinSuite},
	"controller start":         {skip: skipProcess, elsewhere: joinSuite},
	"controller signer start":  {skip: skipProcess, elsewhere: joinSuite},
	"nats start":               {skip: skipProcess, elsewhere: joinSuite},
	"client admission admit":   {skip: skipAdmission, elsewhere: joinSuite},
	"client admission reject":  {skip: skipAdmission, elsewhere: joinSuite},
	"client admission revoke":  {skip: skipAdmission, elsewhere: joinSuite},
	"client admission delete":  {skip: skipAdmission, elsewhere: joinSuite},
	"agent rescue":             {skip: skipRescue, elsewhere: pendingSuite},
	"install":                  {skip: skipService, elsewhere: serverSuite},
	"uninstall":                {skip: skipService, elsewhere: serverSuite},
	"agent privileged enable":  {skip: skipPrivileged, elsewhere: privilegedTests},
	"agent privileged disable": {skip: skipPrivileged, elsewhere: privilegedTests},
	"cluster apply":            {skip: skipCluster, elsewhere: clusterTests},
	"cluster migration status": {
		skip: "the deprecated form of client cluster migration list, which v0.6.0 removes: " +
			"the suite runs the example of the new command",
		elsewhere: []by{
			goTests("internal/cli/commands/cluster", "TestDeprecatedPublicTestSuite"),
		},
	},
	"cluster migration get": {
		skip: "the deprecated form of client cluster migration get, which v0.6.0 removes, and " +
			"osapi has no migration yet",
		elsewhere: []by{
			goTests("internal/cli/commands/cluster", "TestDeprecatedPublicTestSuite"),
		},
	},
	"client cluster migration get": {
		skip: "osapi has no migration yet, so the example names the one of ADR 0068, which this " +
			"build does not have",
		elsewhere: []by{
			goTests("internal/controller/endpoints/cluster", "TestMigrationPublicTestSuite"),
		},
	},
	"dsl migration get": {
		skip: "osapi has no migration yet, so the example names the one of ADR 0068, which this " +
			"build does not have",
		elsewhere: []by{
			goTests("internal/cli/commands/migrationdsl", "TestMethodsPublicTestSuite"),
		},
	},
	"cluster reset":                  {skip: skipCluster, elsewhere: clusterTests},
	"cluster status":                 {skip: skipClusterStatus, elsewhere: statusTests},
	"client job deadletter get":      {skip: skipDeadLetter, elsewhere: deadLetterScenario},
	"client cluster rollout approve": {skip: skipRollout, elsewhere: rolloutTests},
	"client cluster rollout deny":    {skip: skipRollout, elsewhere: rolloutTests},
	"client cluster rollout resume":  {skip: skipRollout, elsewhere: rolloutTests},
	"dsl behavior create":            {skip: skipScaffold, elsewhere: scaffoldChecks},
	"dsl endpoint create":            {skip: skipScaffold, elsewhere: scaffoldChecks},
	"dsl command create":             {skip: skipScaffold, elsewhere: scaffoldChecks},
	"dsl reconciler create":          {skip: skipScaffold, elsewhere: scaffoldChecks},
	"dsl behavior verify": {
		skip: "runs each write example of a behavior on the agent of the host that runs it, " +
			"which the hub of the lab does not have",
		// BehaviorSmokeSuite runs the same runner of internal/behavior/verify
		// on each behavior, and prints the same report.
		elsewhere: []by{goTests("test/integration", "TestBehaviorSmokeSuite")},
	},
	"dsl docs generate": {
		skip:      "writes the docs of a checkout: a copy of the checkout runs it",
		elsewhere: []by{recipes("docs-gen-check", "cli-docs-gen-check")},
	},
	"client extension disable":      {skip: skipDenyList, elsewhere: extensionDecisions},
	"client extension enable":       {skip: skipDenyList, elsewhere: extensionDecisions},
	"client extension approval get": {skip: skipApproval, elsewhere: extensionDecisions},
	"client extension approval approve": {
		skip: skipApproval, elsewhere: extensionDecisions,
	},
	"client extension approval deny": {skip: skipApproval, elsewhere: extensionDecisions},
	"extension generate": {
		skip: "runs the generators in an extension module, with the go command, and the " +
			"suite runs in a temporary directory that is no module",
		// On the sample module of internal/cli/commands/extensioncmd/testdata.
		elsewhere: []by{recipes("extension-generate-check")},
	},
	"extension create": {
		skip: "writes a module and runs the go command, and the build of the suite is a " +
			"development build, which create refuses without --osapi-path",
		// The recipe creates a module of each kind.
		elsewhere: []by{
			recipes("extension-generate-check"),
			goTests("internal/cli/commands/extensioncmd", "TestCreatePublicTestSuite"),
		},
	},
	"extension get": {
		skip: "reads a part of an extension, and the build of the suite has no extension",
		elsewhere: []by{
			goTests("internal/cli/commands/extensioncmd", "TestMethodsPublicTestSuite"),
		},
	},
	"client build key create": {
		skip: "makes a key only when the controller has no key that signs, and the " +
			"controller of the suite makes key 1 at its start, so create is a 409",
		elsewhere: buildSignature,
	},
	"client build signature get": {
		skip: "reads the signature of the SHA-256 of the example, and only the sign route, " +
			"which has no command, writes one: osapi xbuild --sign and cluster apply call it " +
			"with the SHA-256 of a build",
		elsewhere: buildSignature,
	},
	"xbuild": {
		skip: "builds a binary with the go command and fetches the modules of its --with, " +
			"and the build of the suite is a development build, which xbuild refuses " +
			"without a checkout of osapi",
		// With a fake go command.
		elsewhere: []by{goTests("internal/cli/commands/xbuildcmd", "TestMethodsPublicTestSuite",
			"TestRunnerPublicTestSuite")},
	},
	"pki key create": {
		skip: "makes a key on the host, and refuses one that is there: the suite's server made " +
			"each key that it uses, and sets no JetStream key_file; its unit tests make each kind",
		elsewhere: pkiScenario,
	},
	// A rotation of the API's certificate reaches the running server, and
	// each later call of the suite reads the new api.crt (#1569).
	"pki cert rotate": {host: true, write: true},
	// A rotation needs a NATS server that serves its self-signed nats.crt, as
	// the suite's own server does: the lab's serves a cert_file, which a
	// rotation refuses with 409.
	"client pki nats rotate":       {host: true, write: true},
	"controller join token create": {host: true, write: true},
	"controller join token list":   {host: true},
	"controller join token revoke": {host: true, write: true},
	"controller token generate":    {host: true},
	"controller token validate":    {host: true},
	// An operator runs nats setup as the setup user, which may create and
	// update the streams; the controller's user may not (#1415).
	"nats setup": {host: true, write: true, env: []string{
		"OSAPI_CONTROLLER_NATS_AUTH_USERNAME=setup",
		"OSAPI_CONTROLLER_NATS_AUTH_PASSWORD=integration-setup",
	}},
	"pki cert list":  {host: true},
	"pki key list":   {host: true},
	"pki key get":    {host: true},
	"pki key rotate": {host: true, write: true},
	"pki list":       {host: true},
	"pki cert get":   {host: true},
	// The file that file upload stores, and the secret that secret set
	// stores.
	"client file get":      {madeByWrite: true},
	"client secret get":    {madeByWrite: true},
	"client secret reveal": {madeByWrite: true},
}

// undo is a command that undoes an example on the agent that the other
// tests use, and the error that says it has nothing to undo.
type undo struct {
	args    []string
	nothing string
}

// undoes are the undo of each example that changes the agent that the
// other tests use, by the command of the example. A config update with no
// labels removes each label that the controller gave; undrain has nothing to
// undo once undrain's own example ran.
var undoes = map[string]undo{
	"client agent drain": {
		args:    []string{"client", "agent", "undrain"},
		nothing: "not in draining",
	},
	"client agent config update": {args: []string{"client", "agent", "config", "update"}},
}

// requiredFields are the JSON names of the fields of t, a struct, that its
// JSON always has: each exported field whose tag has no omitempty and no
// omitzero, with those of an embedded struct with no name.
func requiredFields(
	t reflect.Type,
) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch {
		case name == "-" && opts == "":
			continue
		case f.Anonymous && name == "" && ft.Kind() == reflect.Struct:
			out = append(out, requiredFields(ft)...)

			continue
		case !f.IsExported() || slices.ContainsFunc(strings.Split(opts, ","), func(o string) bool {
			return o == "omitempty" || o == "omitzero"
		}):
			continue
		case name == "":
			name = f.Name
		}
		out = append(out, name)
	}

	return out
}

// outputMisses is what doc, the first document of the --json output of a
// read, lacks of out, the type of the output of its method: each field of
// a struct that its JSON always has, or the kind of the document, such as
// an object, not null.
func outputMisses(
	out reflect.Type,
	doc any,
) []string {
	for out.Kind() == reflect.Pointer {
		out = out.Elem()
	}
	var misses []string
	switch out.Kind() {
	case reflect.Struct:
		m, ok := doc.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("an object, not %T", doc)}
		}
		for _, name := range requiredFields(out) {
			if _, ok := m[name]; !ok {
				misses = append(misses, name)
			}
		}
	case reflect.Map:
		if _, ok := doc.(map[string]any); !ok {
			misses = append(misses, fmt.Sprintf("an object, not %T", doc))
		}
	case reflect.Slice, reflect.Array:
		if _, ok := doc.([]any); !ok {
			misses = append(misses, fmt.Sprintf("an array, not %T", doc))
		}
	}

	return misses
}

// invocationErrors are cobra's errors of words that do not parse, such as
// an unknown flag: a refusal that fails with one fails for its words, not
// for its input.
var invocationErrors = []string{
	"unknown command", "unknown flag", "unknown shorthand flag", "accepts ", "requires ",
	"flag needs an argument", "invalid argument",
}

// refusalProblem is why a refusal that exited with code and wrote stderr,
// with --json, did not fail for its input, or "": a usage error, exit 2,
// that is not an error of its words, or a refusal of the API,
// invalid_request, of an input that the CLI does not check, such as a path
// parameter. The reasons and the exit are those of the error document of
// the CLI, as a program reads them.
func refusalProblem(
	code int,
	stderr string,
) string {
	var doc struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &doc); err != nil {
		return "no JSON error document, as when the words do not parse: " + clip(stderr)
	}
	switch {
	case doc.Reason == "usage_error" && code != 2:
		return fmt.Sprintf("a usage error that exited %d: %s", code, doc.Error)
	case doc.Reason == "usage_error":
		for _, p := range invocationErrors {
			if strings.HasPrefix(doc.Error, p) {
				return "an error of the words of the refusal: " + doc.Error
			}
		}

		return ""
	case doc.Reason == string(types.ReasonInvalidRequest):
		return ""
	}

	return "the reason " + doc.Reason + " is not a refusal of the input: " + doc.Error
}

// issueRef is an issue as a skip names it, such as osapi-io/osapi#1536.
var issueRef = regexp.MustCompile(`^osapi-io/[a-z0-9.-]+#[0-9]+$`)

// CLICasesTestSuite is the gate: each command has a case that the
// integration suite runs, or a reason that it does not.
type CLICasesTestSuite struct {
	suite.Suite
}

func (s *CLICasesTestSuite) TestEachCommandHasACase() {
	seen := map[string]bool{}
	for _, c := range cliCases() {
		seen[c.path] = true
		p := cliPolicies[c.path]
		if c.process {
			s.T().Logf("%s is a process: give it a skip in cliPolicies", c.path)
			s.NotEmpty(p.skip)
		}
		if p.skip == "" {
			s.T().Logf("%s has no example and no refusal for the integration suite to run: add an "+
				"Example or a Fails to its definition, or a skip with the reason to cliPolicies",
				c.path)
			s.True(len(c.examples) > 0 || len(c.refusals) > 0)
		}
	}
	s.eachWriteIsChecked(seen)
	for path := range undoes {
		s.T().Logf("undoes names %s, which no definition has", path)
		s.True(seen[path])
	}
	for path, p := range cliPolicies {
		s.T().Logf("cliPolicies names %s, which no definition has", path)
		s.True(seen[path])
		if p.skip != "" {
			s.T().Logf("%s: say why the suite cannot run it", path)
			s.GreaterOrEqual(len(p.skip), 40)
			s.T().
				Logf("%s: a skip names the open issue that makes it run, as osapi-io/<repo>#<n>, "+
					"or the check that runs it elsewhere", path)
			s.True(issueRef.MatchString(p.issue) || len(p.elsewhere) > 0)
		}
	}
}

// eachWriteIsChecked is the gate of osapi-io/osapi#1540: each example of a
// write that the suite runs has a read that shows its result, or its
// method says why none can, and each read is a command that reads.
func (s *CLICasesTestSuite) eachWriteIsChecked(
	seen map[string]bool,
) {
	reads := map[string]bool{}
	for _, c := range cliCases() {
		reads[c.path] = !c.writes()
	}
	for _, c := range cliCases() {
		if cliPolicies[c.path].skip != "" {
			continue
		}
		for _, e := range c.examples {
			if c.writes() && c.noCheck == "" {
				s.T().Logf("%s %s: a write with no read of its result: add a Check "+
					"or a CheckFails after the Example, or a NoCheck with the reason", c.path, e.Flags)
				s.NotEmpty(e.Checks)
			}
			for _, rb := range e.Checks {
				s.T().Logf("%s: its Check runs %s, which no definition has",
					c.path,
					rb.Command)
				s.True(
					seen[rb.Command],
				)
				s.T().Logf("%s: its Check runs %s, which is not a read",
					c.path,
					rb.Command)
				s.True(
					reads[rb.Command],
				)
				s.T().Logf("%s: its Check of %s asserts nothing", c.path, rb.Command)
				s.True(len(rb.Fields) > 0 || rb.Fails != "")
			}
		}
		if c.noCheck != "" {
			s.T().Logf("%s: say why no read shows its result", c.path)
			s.GreaterOrEqual(len(c.noCheck), 40)
		}
	}
}

// TestOutputMisses tells what the --json output of a read lacks of the
// output of its method.
func (s *CLICasesTestSuite) TestOutputMisses() {
	type inner struct {
		Count int `json:"count"`
	}
	type out struct {
		_ struct{} `schema:"Out"`
		inner
		Items  []string `             json:"items"`
		Next   string   `             json:"next,omitempty"`
		At     string   `             json:"at,omitzero"`
		Hidden string   `             json:"-"`
		Plain  string
	}
	tests := []struct {
		name string
		out  reflect.Type
		doc  any
		want []string
	}{
		{
			name: "an object with each field that the JSON always has",
			out:  reflect.TypeFor[out](),
			doc:  map[string]any{"count": 1.0, "items": nil, "Plain": ""},
		},
		{
			name: "an object that lacks a field, and a field of the embedded struct",
			out:  reflect.TypeFor[*out](),
			doc:  map[string]any{"Plain": ""},
			want: []string{"count", "items"},
		},
		{
			name: "null for a struct",
			out:  reflect.TypeFor[out](),
			want: []string{"an object, not <nil>"},
		},
		{
			name: "an object for a list",
			out:  reflect.TypeFor[[]out](),
			doc:  map[string]any{},
			want: []string{"an array, not map[string]interface {}"},
		},
		{name: "an array for a list", out: reflect.TypeFor[[]out](), doc: []any{}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, outputMisses(tc.out, tc.doc))
		})
	}
}

// TestRefusalProblem tells a refusal of the input from a failure for
// another reason.
func (s *CLICasesTestSuite) TestRefusalProblem() {
	tests := []struct {
		name   string
		code   int
		stderr string
		want   string
	}{
		{
			name:   "a usage error of a rule of the input",
			code:   2,
			stderr: `{"error":"--name: is required","reason":"usage_error"}`,
		},
		{
			name: "a refusal of the API, after a line of a log",
			code: 1,
			stderr: "a warning\n" +
				`{"error":"id: must be a UUID","reason":"invalid_request","status":400}`,
		},
		{
			name:   "an unknown flag",
			code:   2,
			stderr: `{"error":"unknown flag: --nmae","reason":"usage_error"}`,
			want:   "an error of the words of the refusal: unknown flag: --nmae",
		},
		{
			name:   "a usage error that exits 1",
			code:   1,
			stderr: `{"error":"--name: is required","reason":"usage_error"}`,
			want:   "a usage error that exited 1: --name: is required",
		},
		{
			name:   "an error of the API that is not a refusal",
			code:   1,
			stderr: `{"error":"no such job","reason":"not_found","status":404}`,
			want:   "the reason not_found is not a refusal of the input: no such job",
		},
		{
			name:   "text, not a JSON document",
			code:   2,
			stderr: "Error: unknown flag: --nmae",
			want: "no JSON error document, as when the words do not parse: " +
				"Error: unknown flag: --nmae",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, refusalProblem(tc.code, tc.stderr))
		})
	}
}

// refusalArgs are the flags of r, a refusal's input. A field that r leaves
// zero and whose flag has a default, such as join token create's
// --expires, is given as its zero value: left out, the flag's default
// fills it, and the refusal is a valid call. A field of the body is given
// by the flag of its command, as bodyArgs tells. command.Args names it
// body-<name>, which no command has.
func refusalArgs(
	r any,
) []string {
	v := reflect.ValueOf(r)
	own := reflect.New(v.Type()).Elem()
	own.Set(v)
	var body []string
	for i := range v.NumField() {
		if isBody(v.Type().Field(i)) {
			own.Field(i).SetZero()
			body = append(body, bodyArgs(v.Field(i))...)
		}
	}
	args := append(command.Args(own.Interface()), body...)
	for _, f := range command.Flags(v.Type()) {
		if isBody(v.Type().Field(f.Index[0])) ||
			v.Type().FieldByIndex(f.Index).Tag.Get("default") == "" ||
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

// isBody is whether f is the whole body of an input: a struct tagged
// in:"body".
func isBody(
	f reflect.StructField,
) bool {
	return f.Tag.Get("in") == "body" && f.Type.Kind() == reflect.Struct
}

// bodyArgs are the flags that set the non-zero fields of body, as the
// command of an endpoint takes them: by its flag tag, such as reconciler
// run's --key, else by its name, as clicommand.InputFlags names them.
func bodyArgs(
	body reflect.Value,
) []string {
	names := map[string]string{}
	for _, f := range jsontag.Fields(body.Type()) {
		if tag := f.Tag.Get("flag"); tag != "" {
			names["--"+clicommand.FlagName(f)] = "--" + tag
		}
	}
	args := command.Args(body.Interface())
	for i, a := range args {
		if name, ok := names[a]; ok {
			args[i] = name
		}
	}

	return args
}

// TestEachRefusalHasTheFlagsOfItsCommand: each flag that refusalArgs
// gives is a flag of the command, so that a refusal fails for its input,
// not for a flag that cobra does not know.
func (s *CLICasesTestSuite) TestEachRefusalHasTheFlagsOfItsCommand() {
	root := cmd.Root()
	for _, c := range cliCases() {
		for _, r := range c.refusals {
			found, flags, err := commandOf(root, append(strings.Fields(c.path), refusalArgs(r)...))
			s.Require().NoError(err)
			for _, f := range flags {
				s.T().Logf("%s: refusalArgs gives --%s, which the command does not have", c.path, f)
				s.NotNil(found.Flag(f))
			}
		}
	}
}

func (s *CLICasesTestSuite) TestRefusalsAreInputs() {
	for _, c := range cliCases() {
		for _, r := range c.refusals {
			s.T().Logf("%s: a refusal is an input", c.path)
			s.Equal(reflect.Struct, reflect.TypeOf(r).Kind())
		}
	}
}

// TestEachCommandOfTheTreeHasACase is the gate of the CLI from the tree of
// cmd, so a command that no definition has is counted too: each command
// that runs is a case of cliCases, a command of a behavior, or an entry of
// treeCases.
func (s *CLICasesTestSuite) TestEachCommandOfTheTreeHasACase() {
	defined := behaviorCommands()
	for _, c := range cliCases() {
		defined[c.path] = true
	}
	tree := map[string]bool{}
	for _, path := range treeCommands(cmd.Root()) {
		tree[path] = true
		_, cased := treeCases[path]
		s.T().Logf("%s: no definition has it: add it to treeCases with the check that runs it",
			path)
		s.True(defined[path] || cased)
		s.T().Logf("treeCases names %s, which a definition has", path)
		s.False(defined[path] && cased)
	}
	for path := range defined {
		s.T().Logf("%s is a definition that the tree does not have", path)
		s.True(tree[path])
	}
	for path, checks := range treeCases {
		s.T().Logf("treeCases names %s, which the tree does not have", path)
		s.True(tree[path])
		s.T().Logf("%s: name the check that runs it", path)
		s.NotEmpty(checks)
	}
}

func TestCLICasesTestSuite(t *testing.T) {
	suite.Run(t, new(CLICasesTestSuite))
}

// TestEachLiveFieldIsAField is the gate of osapi-io/osapi#1541: each field
// that an example marks Live is a field of its input, by its JSON name, of
// a kind that a fact fills, with a fact that the suite knows.
func (s *CLICasesTestSuite) TestEachLiveFieldIsAField() {
	known := []behavior.Fact{
		behavior.FactInterface, behavior.FactAdminGroup, behavior.FactUser, behavior.FactPID,
		behavior.FactSSHService, behavior.FactSSHUnit,
	}
	count := 0
	for _, b := range behavior.All() {
		for _, m := range b.Methods {
			examples := append([]behavior.Example{}, m.Examples...)
			for _, r := range m.Refusals {
				examples = append(examples, r.Example)
			}
			for _, ex := range examples {
				for _, l := range ex.Live {
					count++
					where := b.Name + " " + m.Name + " " + ex.Doc
					s.T().Logf("%s: no value for the fact %s", where, l.Fact)
					s.Contains(known, l.Fact)
					t := reflect.TypeOf(ex.Input)
					found := false
					for i := range t.NumField() {
						f := t.Field(i)
						if jsontag.Tagged(f) != l.Field {
							continue
						}
						found = true
						s.T().Logf("%s: %s is not a string or an int",
							where,
							l.Field)
						s.Contains(
							[]reflect.Kind{
								reflect.String,
								reflect.Int,
								reflect.Int32,
								reflect.Int64,
							},
							f.Type.Kind(),
						)
					}
					s.T().Logf("%s: %T has no field %s", where, ex.Input, l.Field)
					s.True(found)
				}
			}
		}
	}
	s.NotZero(count)
}
