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

// Package commanddsl is the command group under osapi cli: the commands
// that list, describe, scaffold, teach and check the local groups of the
// command DSL. The package is not named for the DSL's own package,
// command, which the generated code imports.
package commanddsl

import (
	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/cli/command"
)

// notAParent is a word that no group goes under, for the Fails of create.
const notAParent = "client"

// Group is the command group's definition.
var Group = command.Register(command.Define(
	"command",
	"List, describe and validate the local commands, and print their DSL",
	command.Under(command.ParentDSL),
	command.Long("A local command runs in the CLI process and calls no API, such as\n"+
		"`osapi controller token generate`. Its group is a definition in\n"+
		"`internal/cli/commands/<group>`, and its commands, flags, help and pages\n"+
		"come from it. A command that calls the API is an endpoint\n"+
		"(`osapi dsl endpoint`) or a behavior (`osapi dsl behavior`). These\n"+
		"commands read the definitions in the binary. Thus they need no config file\n"+
		"and no running controller."),
	command.Uses[Deps](),
	command.SubDoc(
		"spec",
		"Print the command DSL: each option, method, refinement, field tag and check",
	),
	command.SubDoc("method", "Show one method of a local group in full"),
	command.Method[ListInput, ListOutput]("list").
		Short("List each command of this binary, and the layer that made it").
		Long("The layer is `command` for a command of a local group, `endpoint` for a\n"+
			"command of an endpoint group, `behavior` for a command of a behavior, and\n"+
			"`hand-written` for a command in `cmd/` that no definition makes yet.").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Describe one group: its commands, and the flags and refusals of a local group").
		Long("`--name` is the command path of the group, such as `controller token` or `agent`: a\n"+
			"local group, or the group of an endpoint or a behavior. A command of a\n"+
			"local group also has its flags, each with the validate tag of its field,\n"+
			"and the inputs that its `.Fails` declares, which `TestRefusals` runs.").
		Example(`--name "controller token"`).
		Prints(sampleGet).
		Example("--name agent --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[MethodInput, MethodOutput]("get").
		Sub("method").
		Short("Show one method of a local group: its command, flags, output, examples and refusals").
		Long("Each flag has the validate tag of its field. `--json` has the JSON Schema of\n"+
			"the output. `osapi dsl behavior method get` and `osapi dsl endpoint\n"+
			"method get` show a method of a behavior and of an endpoint group the same\n"+
			"way.").
		Example(`--name "controller token" --method generate`).
		Prints(sampleMethod).
		Example(`--name "controller token" --method generate --json`).
		Fails("no name", MethodInput{Method: "list"}).
		Fails("no method", MethodInput{Name: "controller token"}).
		Handle(MethodGet),
	command.Method[CreateInput, CreateOutput]("create").
		Short("Write a new local group that builds and passes its tests").
		Long("A local group runs in the CLI and calls no API. For an operation on a\n"+
			"host, use `osapi dsl behavior create`.\n\n"+
			"It writes `internal/cli/commands/<name>/` in the osapi checkout in the\n"+
			"current directory, under the word of the root that `--under` names, and adds\n"+
			"its import to `internal/cli/commands/all`. A local group goes where it runs:\n"+
			"`controller`, `agent` or `nats` for the process or the files of that\n"+
			"component, or `dsl` for a command for authors. The\n"+
			"group has a list and a get, an empty `Deps` and the tests of its methods.\n"+
			"Then run the steps that it prints. While its `Deps` is empty, the CLI\n"+
			"needs no wiring. `osapi dsl command spec get` lists each part of the DSL."+
			"\n\nThe current directory must be an osapi checkout: a directory with a `go.mod`\n"+
			"whose first line is `"+checkout.Marker+"`.").
		Example(`--name widget --description "The widgets of this host" --under controller`).
		Prints(sampleCreate).
		Fails("no name", CreateInput{Description: "x", Under: command.ParentDSL}).
		Fails("no description", CreateInput{Name: "x", Under: command.ParentDSL}).
		Fails("no under", CreateInput{Name: "x", Description: "x"}).
		Fails("an under that is not a parent", CreateInput{
			Name: "x", Description: "x", Under: notAParent,
		}).
		NoAudit("writes the source of a new group into a checkout, which is not a state of osapi").
		Handle(Create),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print the command DSL: each option, method, refinement, field tag and check").
		Long("Print each part of the command DSL, what it makes osapi do and when to use\n"+
			"it. The list comes from this binary. Thus it agrees with the build that\n"+
			"you run. Read it before you write a local group, then check the result\n"+
			"with `osapi dsl command validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every local group against the rules of a definition, and the output of every group").
		Long("It prints each problem with its group, method, rule and message, then the\n"+
			"fix of each rule, and exits 1 when a rule fails. `osapi dsl command spec\n"+
			"get` describes each part of a group.\n\n"+
			"The rules:\n\n"+command.Checks.Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
))
