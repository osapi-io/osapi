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

// Package sinkdsl is the sink group under osapi dsl: the commands that list,
// describe, teach and check the sink types of the audit log. The package is
// not named sink, which is the DSL itself.
package sinkdsl

import (
	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/cli/command"
	// Each built-in sink type registers itself, so these commands read them.
	_ "github.com/osapi-io/osapi/internal/sinks"
)

// Group is the sink group's definition.
var Group = command.Register(command.Define(
	"sink",
	"List, describe and validate the sink types of the audit log, and print their DSL",
	command.Under(command.ParentDSL),
	command.Long("A sink type is a receiver that the controller pushes each audit entry to,\n"+
		"such as a webhook, a syslog server or an OTLP log receiver. A sink of\n"+
		"controller.audit.sinks names its type and has the config block of the type.\n"+
		"These commands read the types in the binary: the built-in types and those of\n"+
		"each extension. Thus they need no config file and no controller. `osapi\n"+
		"client audit sink list` shows the sinks that a controller runs."),
	command.Uses[Deps](),
	command.SubDoc(
		"spec",
		"Print the sink DSL: Define, the config block, open, Env and Send",
	),
	command.Method[ListInput, ListOutput]("list").
		Short("List the sink types this binary has, with what each does").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Describe one sink type: each key of its config block").
		Long("It prints each key of the config block of a sink of the type, under\n"+
			"controller.audit.sinks[].config: its name, its type, whether it is\n"+
			"required, its default, its validate rules and its doc. The keys come from\n"+
			"the struct of the type, as osapi config get describes a key of osapi.").
		Example("--name webhook").
		Prints(sampleGet).
		Example("--name webhook --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print the sink DSL: Define, the config block, open, Env and Send").
		Long("Print each part of the sink DSL, what it makes osapi do and when to use\n"+
			"it. The list comes from this binary. Thus it agrees with the build that you\n"+
			"run. Read it before you write a sink type, then check the result with\n"+
			"`osapi dsl sink validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every sink type against the rules of a definition").
		Long("It prints each problem with its type, rule and message, then the fix of\n"+
			"each rule, and exits 1 when a rule fails.\n\n"+
			"The rules:\n\n"+sink.Checks.Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
))
