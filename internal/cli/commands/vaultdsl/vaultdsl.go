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

// Package vaultdsl is the vault group under osapi dsl: the commands that
// list, describe, teach and check the vault types. The package is not named
// vault, which is the DSL itself.
package vaultdsl

import (
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/secret/vault"
	// The built-in vault type registers itself, so these commands read it.
	_ "github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

// Group is the vault group's definition.
var Group = command.Register(command.Define(
	"vault",
	"List, describe and validate the vault types, and print their DSL",
	command.Under(command.ParentDSL),
	command.Long("A vault type is a backend that keeps the secrets of the fleet, such as the\n"+
		"built-in nats, HashiCorp Vault, a cloud secrets manager or 1Password. A vault\n"+
		"of controller.secrets.vaults names its type and has the config block of the\n"+
		"type. These commands read the types in the binary: the built-in types and\n"+
		"those of each extension. Thus they need no config file and no controller.\n"+
		"`osapi client secret vault list` shows the vaults that a controller has."),
	command.Uses[Deps](),
	command.SubDoc(
		"spec",
		"Print the vault DSL: Define, the config block, open, Env and the Vault",
	),
	command.Method[ListInput, ListOutput]("list").
		Short("List the vault types this binary has, with the backend of each").
		Example("").
		Prints(sampleList).
		Example("--json").
		Handle(List),
	command.Method[GetInput, GetOutput]("get").
		Short("Describe one vault type: each key of its config block").
		Long("It prints each key of the config block of a vault of the type, under\n"+
			"controller.secrets.vaults[].config: its name, its type, whether it is\n"+
			"required, its default, its validate rules and its doc. The keys come from\n"+
			"the struct of the type, as osapi config get describes a key of osapi.").
		Example("--name nats").
		Prints(sampleGet).
		Example("--name nats --json").
		Fails("no name", GetInput{}).
		Handle(Get),
	command.Method[SpecInput, SpecOutput]("get").
		Sub("spec").
		Short("Print the vault DSL: Define, the config block, open, Env and the Vault").
		Long("Print each part of the vault DSL, what it makes osapi do and when to use\n"+
			"it. The list comes from this binary. Thus it agrees with the build that you\n"+
			"run. Read it before you write a vault type, then check the result with\n"+
			"`osapi dsl vault validate`.").
		Example("").
		Prints(sampleSpec).
		Example("--json").
		Handle(Spec),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check every vault type against the rules of a definition").
		Long("It prints each problem with its type, rule and message, then the fix of\n"+
			"each rule, and exits 1 when a rule fails.\n\n"+
			"The rules:\n\n"+vault.Checks.Help()).
		Example("").
		Prints(sampleValidate).
		Example("--json").
		Handle(Validate),
))
