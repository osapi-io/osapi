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

// Package extensioncmd is the extension group: the commands that list,
// describe, check and start the extensions of this binary, and osapi
// extension generate, which runs the generators of osapi in an extension
// module.
package extensioncmd

import (
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the extension group's definition.
var Group = command.Register(command.Define(
	"extension", "List, describe, validate, start and generate the extensions this binary has",
	command.Long("An extension is code from outside osapi that a build of osapi xbuild\n"+
		"compiles in: a behavior, an endpoint group, a reconciler, a sink type of the\n"+
		"audit log, a vault type or a migration of osapi, or a collector of gohai.\n"+
		"Its name is <vendor>.<name>, with a dot, which no built-in has. list, get\n"+
		"and validate read the extensions of the binary.\n"+
		"Thus what they print always agrees with the build that you run. create\n"+
		"writes a new extension module, and generate writes its generated code."),
	command.Uses[Deps](),
	command.SubDoc("spec", "Print the parts of an extension"),
	command.Method[ListInput, ListOutput]("list").
		Short("List the extensions: kind, module and module version").
		Long("Each extension that the binary has: each collector of gohai, then each\n"+
			"behavior, endpoint group and reconciler of osapi, with the module and the\n"+
			"version of the module that it comes from, from the build information of\n"+
			"the binary. A module of a directory, such as a --with <package>=<dir> of\n"+
			"osapi xbuild, has the version (devel). osapi version lists the same\n"+
			"extensions.").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Show an extension: its kind, its module, whether it needs root, its powers and its fact").
		Long("Privileged is whether the extension needs the privileges of root: a\n"+
			"behavior that reaches root, or a collector with a read that only root can\n"+
			"do. A collector has the fields of its fact and what it reads on each\n"+
			"platform. Powers are what the definition declares: the files that it reads\n"+
			"and writes, the programs that it runs as the agent and as root, the\n"+
			"capabilities, the settings of the sandbox that it turns off, the groups\n"+
			"that the agent joins for it, the privileged steps, the calls and the steps\n"+
			"that are root-equivalent, and the route and the permission of each\n"+
			"method. The steps, the calls and the groups include those that a\n"+
			"behavior gets from the behaviors that it requires. Such a step has the\n"+
			"name of its owner, such as managedfile/write. The settings include those\n"+
			"that a required behavior turns off for the steps and the calls that it\n"+
			"grants. osapi xbuild reads the powers, and the request for the approval\n"+
			"of the module shows them to an admin. More are the commands that show the\n"+
			"rest of a part of osapi.").
		Example("--name acme.hello").
		Prints(sampleGet).
		Example("--name acme.raid --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print each part of an extension, what it does and when to use it").
		Long("Each part, by kind: the parts that an extension can have, its name, the\n"+
			"steps from a new module to a build, and the checks. The last kind is what\n"+
			"osapi does not support yet: stop there, and tell the person. --json has\n"+
			"the kinds, each with its terms.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every extension of this binary against the rules of its kind").
		Long("It checks each behavior, endpoint group and reconciler of an extension\n"+
			"with the rules of osapi dsl behavior, endpoint and reconciler validate,\n"+
			"each sink type, vault type and migration with the rules of its kind, and\n"+
			"each collector with the rules of gohai extension validate. It prints\n"+
			"each problem with its extension, its kind and its rule, then the fix of\n"+
			"each rule, and exits 1 when a rule fails.").
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
	command.Method[CreateInput, CreateOutput]("create").
		Short("Write an extension module: the part, its test, a tool directive and CI").
		Long("It writes a module with one part of the kind: go.mod, with a tool\n"+
			"directive that pins osapi, the definition of the part and its test, a\n"+
			"package that imports the part, for osapi xbuild --with, and a CI workflow\n"+
			"that fails on stale generated code. Then it runs go mod tidy, so the go\n"+
			"command must be on PATH. It refuses a directory that has one of the\n"+
			"files. Then run go tool osapi extension generate, and go test ./...\n"+
			"passes with no change.\n\n"+
			"The module requires the version of this osapi. go get cannot fetch the\n"+
			"version of a development build of osapi: give --osapi-path for a\n"+
			"checkout of osapi, or --osapi-version for a release.\n\n"+
			"A collector is a gohai extension, so gohai extension create writes its\n"+
			"module, which pins gohai. A sink is a sink type of the audit log, which\n"+
			"a sink of controller.audit.sinks names. A vault is a vault type, a\n"+
			"backend of the secrets of the fleet, which a vault of\n"+
			"controller.secrets.vaults names. A migration moves a state of the\n"+
			"module on a host, in the file of its number: osapi install runs it in\n"+
			"a unit of its own domain.").
		Example("--name acme.hello --kind behavior").
		Prints(sampleCreate).
		Example("--name acme.tick --kind reconciler --module github.com/acme/osapi-tick --dir ./osapi-tick --json").
		Example("--name acme.relay --kind sink --dir ./osapi-relay --json").
		Example("--name acme.store --kind vault --dir ./osapi-store --json").
		Example("--name acme.shift --kind migration --dir ./osapi-shift --json").
		Fails("no name", CreateInput{Kind: types.ExtensionBehavior}).
		Fails("no kind", CreateInput{Name: sampleName}).
		Fails("a kind that is not one", CreateInput{Name: sampleName, Kind: "loop"}).
		NoAudit("writes a new extension module that the author names, which is not a state of osapi").
		Handle(Create),
	command.Method[GenerateInput, GenerateOutput]("generate").
		Short("Run the generators of osapi in an extension module").
		Long("An extension module defines its behaviors and its endpoint groups on\n"+
			"pkg/sdk/extension, as osapi defines its own. The generators of osapi\n"+
			"write the gen package of each: the endpoint group of a behavior, its\n"+
			"spec, its routes, its decoders, its commands and their tests. Run it in\n"+
			"the directory of the go.mod of the module, and commit what it writes,\n"+
			"as osapi commits its own generated code.\n\n"+
			"The first pass also writes the package gen/step of the module. It has\n"+
			"a typed step of osapi-orchestrator for each method of each behavior\n"+
			"with an API, such as AcmeHelloGet for the method get of acme.hello. A\n"+
			"plan calls it as it calls a built-in step. The package imports\n"+
			"osapi-orchestrator, thus after the passes the command runs go mod\n"+
			"tidy in the module. Sometimes go mod tidy cannot get a module that the\n"+
			"code imports, such as osapi-orchestrator with no module proxy. Then the\n"+
			"command exits 1 with the error of go mod tidy.\n\n"+
			"A generator sees only the parts that its own program links. Thus the\n"+
			"command builds a program of the generators that links each package of\n"+
			"the module, with the builder of osapi xbuild, and runs it. It runs two\n"+
			"passes, because the second reads the endpoint group of each behavior,\n"+
			"which the gen package of the first registers. The program links the\n"+
			"osapi that the module requires: its version, or the directory of a\n"+
			"replace. Thus the module pins osapi with a tool directive, and runs\n"+
			"go tool osapi extension generate. The go command must be on PATH.\n\n"+
			"The first pass links each package of the module that imports no gen\n"+
			"package of the module, such as the package of a behavior. The second\n"+
			"pass also links the gen packages that the first wrote. Neither links a\n"+
			"package that imports a gen package, such as the package that osapi\n"+
			"xbuild --with names.\n\n"+
			"It refuses a module that registers no part. A module whose parts have\n"+
			"no generated code, such as one with only a reconciler, has nothing to\n"+
			"generate, and gets only the step of osapi xbuild.\n\n"+
			"It prints the module, the osapi that it generated with, the parts of\n"+
			"the module, each gen package, and the steps after it. It writes no\n"+
			"audit entry: it changes no host and no store of osapi. With tracing on,\n"+
			"the run is a span extension.generate, with a span for each run of the\n"+
			"go command and each pass.").
		Example("").
		Prints(sampleGenerate).
		Example("--dir ../osapi-hello --json").
		Fails("an empty --dir", GenerateInput{}).
		NoAudit("writes the generated files of an extension module that the author names, which is not a state of osapi").
		Handle(Generate),
))
