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

// Package migrationdsl is the migration group under osapi dsl: the commands
// that list, describe, teach and check the migrations of this build. The
// package is not named migration, which is the kit itself.
package migrationdsl

import (
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// Group is the migration group's definition.
var Group = command.Register(command.Define(
	"migration",
	"List, describe and validate the migrations of this build, and print their DSL",
	command.Under(command.ParentDSL),
	command.Long("A migration is a numbered step of a release that moves a state of a host,\n"+
		"such as a file of a component, from where one build keeps it to where the\n"+
		"next build keeps it. osapi install runs each pending one before it starts\n"+
		"the services. These commands read the migrations in the binary: those of\n"+
		"osapi and those of each extension. Thus they need no config file and no\n"+
		"host. osapi install --dry-run shows the state of each one on this host,\n"+
		"and osapi client cluster migration list on each host of the fleet."),
	command.Uses[Deps](),
	command.SubDoc(
		"spec",
		"Print the migration DSL: Define, Move, Stops, the ledger and the checks",
	),
	command.Method[ListInput, ListOutput]("list").
		Short("List the migrations this build has, in the order that the install runs them").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Describe one migration: its units, the files it reads and writes").
		Long("It prints the number, the module, the release that adds it, what it\n"+
			"does, the units that it stops, and the files that it reads and writes. The\n"+
			"approval of an extension names the same.").
		Example("--name move-audit-log").
		Prints(sampleGet).
		Example("--name move-audit-log --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print the migration DSL: Define, Move, Stops, the ledger and the checks").
		Long("Print each part of the migration DSL, what it makes osapi do and when to\n"+
			"use it. The list comes from this binary. Thus it agrees with the build that\n"+
			"you run. Read it before you write a migration, then check the result with\n"+
			"`osapi dsl migration validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every migration and retired migration against the rules").
		Long("It prints each problem with its migration, rule and message, then the fix\n"+
			"of each rule, and exits 1 when a rule fails.\n\n"+
			"The rules:\n\n"+checks().Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
))

// checks are the rules of a migration, as the help of validate and the docs
// print the rules of each DSL.
func checks() guide.Checks {
	out := make(guide.Checks, 0, len(migration.Rules))
	for _, r := range migration.Rules {
		out = append(out, guide.Check{Rule: r.Name, Requires: r.Requires, Fix: r.Fix})
	}

	return out
}
