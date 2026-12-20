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

// Package reconcilerdsl is the reconciler group under osapi dsl: the
// commands that list, describe, scaffold, teach and check the reconcilers
// of the controller. The package is not named reconciler, which is the DSL
// itself.
package reconcilerdsl

import (
	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/reconciler"
	// Each reconciler registers itself, so these commands read them.
	_ "github.com/osapi-io/osapi/internal/reconcilers/all"
)

// Group is the reconciler group's definition.
var Group = command.Register(command.Define(
	"reconciler",
	"List, describe and validate the reconcilers of osapi, and print their DSL",
	command.Under(command.ParentDSL),
	command.Long("A reconciler is a loop of the controller, of an agent or of the NATS server\n"+
		"that makes the observed state of osapi equal to a desired state, such as\n"+
		"the record of each agent's hostname. These commands read the definitions in\n"+
		"the binary. Thus they need no config file and no controller. `osapi client\n"+
		"reconciler` shows the reconcilers that run, and changes those of a\n"+
		"controller."),
	command.Uses[Deps](),
	command.SubDoc(
		"spec",
		"Print the reconciler DSL: each option, the handler, a fix and the checks",
	),
	command.Method[ListInput, ListOutput]("list").
		Short("List the reconcilers this binary has").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Describe one reconciler: what it owns, its sources, its mode and its permissions").
		Example("--name hostname").
		Prints(sampleGet).
		Example("--name hostname --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[CreateInput, CreateOutput]("create").
		Short("Write a new reconciler that builds and passes its tests").
		Long("It writes `internal/reconcilers/<name>/` in the osapi checkout in the\n"+
			"current directory, and adds its import to `internal/reconcilers/all`. The\n"+
			"reconciler has an Every source, an empty `Deps` and the test of its\n"+
			"handler. Then run the steps that it prints. While its `Deps` is empty, the\n"+
			"controller needs no wiring. `osapi dsl reconciler spec get` lists each part\n"+
			"of the DSL."+
			"\n\nThe current directory must be an osapi checkout: a directory with a `go.mod`\n"+
			"whose first line is `"+checkout.Marker+"`.").
		Example(`--name stale --description "Deletes each machine that is offline for too long."`).
		Prints(sampleCreate).
		Fails("no name", CreateInput{Description: "x"}).
		Fails("no description", CreateInput{Name: "x"}).
		NoAudit("writes the source of a new reconciler into a checkout, which is not a state of osapi").
		Handle(Create),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print the reconciler DSL: each option, the handler, a fix and the checks").
		Long("Print each part of the reconciler DSL, what it makes osapi do and when to\n"+
			"use it. The list comes from this binary. Thus it agrees with the build that\n"+
			"you run. Read it before you write a reconciler, then check the result with\n"+
			"`osapi dsl reconciler validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every reconciler against the rules of a definition").
		Long("It prints each problem with its reconciler, rule and message, then the fix\n"+
			"of each rule, and exits 1 when a rule fails.\n\n"+
			"The rules:\n\n"+reconciler.Checks.Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
))
