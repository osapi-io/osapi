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

// Package behaviordsl is the behavior group: the commands that list,
// describe, scaffold, teach and check the behaviors of this binary. The
// package is not named behavior, which is the DSL itself.
package behaviordsl

import (
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	// Each behavior registers itself, so these commands read them.
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/cli/command"
)

// Group is the behavior group's definition.
var Group = command.Register(command.Define(
	"behavior",
	"List, describe and validate the behaviors this binary has",
	command.Long("A behavior is one thing that osapi manages on a host, for example kernel\n"+
		"parameters. [Behaviors](../../../../architecture/behaviors.md) tells more.\n"+
		"These commands read the definitions in the binary. Thus they need no config\n"+
		"file and no controller, except verify, which runs the examples through the\n"+
		"controller. What they print always agrees with the build that you run."),
	command.Under(command.ParentDSL),
	command.Uses[Deps](),
	command.SubDoc("method", "Show one method of a behavior in full"),
	command.SubDoc("openapi", "Print a served behavior's part of the OpenAPI spec"),
	command.SubDoc("privileges", "Show what a behavior can do as root"),
	command.SubDoc(
		"spec",
		"Print the behavior DSL: each option, method, example part and field tag",
	),
	command.Method[ListInput, ListOutput](methodList).
		Short("List the behaviors this binary has").
		Long("An internal behavior has no API or CLI of its own. Only other behaviors\n"+
			"use it.").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput](methodGet).
		Short("Show a behavior: its surfaces, chain, methods, types and telemetry").
		Long("It shows where osapi serves the behavior, its platforms, the programs that\n"+
			"it runs as root, the behaviors that it uses and that use it, its methods\n"+
			"with their routes and permissions, its types, its settings and its\n"+
			"telemetry.\n\n"+
			"**Uses** lists the behaviors this one is built on. The agent builds their\n"+
			"providers first, and the methods of this behavior call theirs on the same\n"+
			"host, in the same job. If a behavior that it uses cannot run on a\n"+
			"platform, this one reports `skipped` there too. **Used by** lists the\n"+
			"behaviors built on this one. A behavior with `Internal: yes` has no route,\n"+
			"no command and no permission. Only the behaviors under **Used by** call\n"+
			"it. `osapi dsl behavior method get` shows one method in full: its fields with\n"+
			"their constraints, its output and its examples.").
		Example("--name sysctl").
		Prints(sampleGet).
		Example("--name sysctl --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[MethodInput, MethodOutput](methodGet).
		Sub("method").
		Short("Show one method of a behavior: its fields, constraints, output and examples").
		Long("Each input field is a flag of its command and a field of its request.\n"+
			"`--json` has the JSON Schema of the input and the output, with each\n"+
			"constraint that osapi checks before it queues the job.").
		Example("--name sysctl --method update").
		Prints(sampleMethod).
		Example("--name sysctl --method update --json").
		Fails("no name", MethodInput{Method: methodGet}).
		Fails("no method", MethodInput{Name: sampleBehavior}).
		Handle(MethodGet),
	command.Method[GetInput, OpenAPIOutput](methodGet).
		Sub("openapi").
		Short("Print a served behavior's part of the OpenAPI spec, as YAML").
		Long("It prints the spec as the definition makes it: the part that go generate\n"+
			"writes to the behavior's gen/api.yaml, and puts in the full spec of the\n"+
			"API. An internal behavior serves no route, so it has none.").
		Example("--name sysctl").
		Prints(sampleOpenAPI).
		Fails("no name", GetInput{}).
		Handle(OpenAPIGet),
	command.Method[PrivilegesInput, PrivilegesOutput](methodGet).
		Sub("privileges").
		Short("Show what a behavior can do as root: its calls, steps, groups and sandbox").
		Long("It shows what enabling the behavior grants: each program that the root\n"+
			"broker runs for it and the shape of its arguments, each privileged step\n"+
			"with what root checks, writes, runs and refuses in it, and the properties\n"+
			"of the transient unit that each runs in. It also shows the groups that\n"+
			"the agent joins for it and the settings of the sandbox that it turns off.\n"+
			"Enabling a behavior also enables each behavior that it uses, so their\n"+
			"calls and steps are here too. It renders for the platform of this host.\n"+
			"--platform names a different one.\n"+
			"[Least privilege](../../../../../operate/secure/least-privilege.md) tells\n"+
			"how to enable a behavior.").
		Example("--name sysctl").
		Prints(samplePrivileges).
		Example("--name sysctl --platform debian --json").
		Fails("no name", PrivilegesInput{}).
		Handle(PrivilegesGet),
	command.Method[CreateInput, CreateOutput](methodCreate).
		Short("Write a new behavior's standard layout in an osapi checkout").
		Long("Before you change anything, the result builds, validates and passes every\n"+
			"test. Then change the types, the provider and the examples to what the\n"+
			"behavior manages. Writes nothing when the name is taken. The behavior is\n"+
			"directly under node: its routes are `/api/node/{hostname}/<name>` and its\n"+
			"commands `osapi client node <name>`. To nest it under a parent, add\n"+
			"`behavior.Of` or `behavior.Under` to its definition.\n"+
			"[Your first behavior](../../../../development/your-first-behavior.md) walks\n"+
			"through the rest.\n\n"+
			"A new behavior is one an operator calls, with an API and commands. Work\n"+
			"that two behaviors share, such as writing a file, becomes an internal\n"+
			"behavior that the two require: add `behavior.Internal` to it then, and\n"+
			"`behavior.Requires` to each user. `osapi dsl behavior validate` fails an\n"+
			"internal behavior that no behavior requires.\n\n"+
			"`--requires` names the behaviors that the new one is built on. For each,\n"+
			"it writes `behavior.Requires`, the `behavior.Require` in the builder and a\n"+
			"field of the provider. You write each `behavior.Call`: until an example\n"+
			"calls a required behavior, the tests fail the rule `used`.\n\n"+
			"`--path` is an osapi checkout: a directory with a `go.mod` whose first line is\n"+
			"`"+checkout.Marker+"`, such as a clone of osapi-io/osapi. It\n"+
			"refuses a different directory with `is not an osapi checkout`. A behavior of\n"+
			"an extension is in a module of its own: `osapi extension create --kind\n"+
			"behavior` writes one with the binary alone.").
		Example(`--name motd --description "The message shown at login"`).
		Prints(sampleCreate).
		Example(`--name motd --description "The message shown at login" --path ~/src/osapi`).
		Example(`--name ntpconf --description "The NTP config" --requires managedfile`).
		Fails("no name", CreateInput{Description: "x"}).
		Fails("no description", CreateInput{Name: "x"}).
		NoAudit("writes the source of a new behavior into a checkout, which is not a state of osapi").
		Handle(Create),
	command.Method[SpecInput, SpecOutput](methodGet).
		Sub("spec").
		Short("Print the behavior DSL: each option, method, example part and field tag").
		Long("Print each part of the behavior DSL, what it makes osapi do and when to use\n"+
			"it. The list comes from this binary. Thus it agrees with the build that you\n"+
			"run. Read it before you write a behavior, then check the result with\n"+
			"`osapi dsl behavior validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every behavior against the rules the platform relies on").
		Long("It prints each problem with its behavior, method, rule and message, then\n"+
			"the fix of each rule, and exits 1 when a rule fails. `osapi dsl behavior spec\n"+
			"get` describes each part of a behavior.\n\n"+
			"It checks the behaviors that are in this binary, and the policy of the agent\n"+
			"that they and the gohai collectors of the binary make, the reads that a gohai\n"+
			"extension declares too. A new behavior is in a build\n"+
			"of its checkout: run `go run . dsl behavior validate` there, not the\n"+
			"installed osapi.\n\n"+
			"The rules:\n\n"+behavior.Checks.Help()+"\n"+
			"`go test` runs the examples and refusals of each behavior on a fake host,\n"+
			"and checks these. Each failure ends with its fix:\n\n"+behavior.TestChecks.Help()+
			"\n`go test` also checks the chain rules that need a run of the examples.\n"+
			"`osapi dsl chain validate` checks them too:\n\n"+behavior.RunChainChecks().Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
	command.Method[VerifyInput, verify.Report]("verify").
		Short("Run a behavior's reads and write examples on this host, and report what failed").
		Long("It runs each read of the behavior, and each write example with the calls\n"+
			"before it, its second run and its reads back, on the agent of this host.\n"+
			"It runs the commands of this binary through the controller that the config\n"+
			"names, as a person runs them. Then it removes what each example made, and\n"+
			"puts back what each example changed. Each command is a request of the API,\n"+
			"with its audit entry.\n\n"+
			"It reads the records of the agent's policy on this host as root, with sudo\n"+
			"when you are not root. It reports each example that failed or that the\n"+
			"policy recorded, with its rule and the declaration that its evidence\n"+
			"points to, and exits 1 when one did. `osapi dsl behavior privileges get`\n"+
			"shows what the behavior declares.\n\n"+
			"`go test` runs the same examples on a fake host. Only a real host shows the\n"+
			"sandbox of the agent's unit, the units of the broker and the security\n"+
			"module. The integration suite of osapi gives the same report with\n"+
			"`OSAPI_INTEGRATION_BEHAVIOR`.").
		Example("--name sysctl").
		Prints(sampleVerify).
		Example("--name sysctl --json").
		Fails("no name", VerifyInput{}).
		NoAudit("each command that it runs is a request of the API, which writes its own audit entry").
		Handle(Verify),
))
