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

// Package secret is the endpoint group of the secrets in the vaults of the
// controller: the vaults, the metadata of each key, and a write of a value.
// No method gives a value.
package secret

import (
	"errors"
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var (
	// ErrNoVault is a vault that controller.secrets.vaults does not name.
	ErrNoVault = errors.New("vault not found")
	// ErrNoKey is a key that is not in its vault.
	ErrNoKey = errors.New("key not found")
	// ErrExists is a key that exists.
	ErrExists = errors.New("key exists")
)

// noVault404 is the 404 of each method that names a vault.
var noVault404 = endpoint.NotFound(ErrNoVault, "The controller has no vault with that name.")

// Group is the secret group's definition.
var Group = endpoint.Register(endpoint.Define(
	"secret", "Manage the secrets in the vaults of the controller",
	endpoint.Area(area.Secrets),
	endpoint.Title("Secret Management API"),
	endpoint.Tag("secret_operations", "Secret",
		"The vaults of the controller and the metadata of their keys. No operation gives a value."),
	endpoint.CommandLong("A secret is a key in a vault of the controller. A request uses it as a\n"+
		"reference, secret://<vault>/<key>. These commands write a value and read the\n"+
		"metadata of each key. Only reveal shows a value, with secret:reveal, which\n"+
		"only the admin role has."),
	endpoint.SubDoc("vault", "Read the vaults of the controller"),
	endpoint.Uses[Deps](),
	endpoint.Get[VaultListInput, VaultListResponse]("vaults").
		Handle(VaultList).
		CommandSub("vault").
		Use("list").
		ID("GetSecretVaults").
		Describe("List the vaults").
		Explain("List each vault of controller.secrets.vaults, with its type, its targets "+
			"and whether it answers.").
		Returns("The vaults of the controller.").
		Command("List the vaults of the controller",
			"The list shows each vault of controller.secrets.vaults. A vault that does\n"+
				"not answer is a backend that the controller cannot reach now.").
		Example("").
		Prints(sampleVaults).
		Example("--json"),
	endpoint.Get[ListInput, ListResponse]("list").
		Handle(List).
		Key("vault").
		ID("GetSecrets").
		Describe("List the keys of a vault").
		Explain("List the metadata of each key of a vault: its version, when it changed "+
			"and who changed it. The list has no value.").
		Returns("The keys of the vault.").
		Command("List the keys of a vault",
			"The list shows the metadata of each key, and no value. A request uses a\n"+
				"key as secret://<vault>/<key>.").
		Example("--vault default").
		Prints(sampleList).
		Example("--vault default --json").
		Fails("a vault name that is not letters, digits, - or _", ListInput{Vault: invalidName}).
		Fails("a vault name over 64 characters", ListInput{Vault: long(65)}).
		Errors(noVault404),
	endpoint.Get[GetInput, Info]("get").
		Handle(Get).
		Key("vault", "key").
		ID("GetSecret").
		Describe("Get the metadata of a key").
		Explain("Get the version of a key, when it changed and who changed it. "+
			"The answer has no value.").
		Returns("The metadata of the key.").
		Command("Get the metadata of a key", "The command shows the metadata of the key, and never its value.").
		Example("--vault default --key registry-token").
		Prints(sampleInfo).
		Example("--vault default --key registry-token --json").
		Fails("a vault name that is not letters, digits, - or _", GetInput{Vault: invalidName, Key: "k"}).
		Fails("a vault name over 64 characters", GetInput{Vault: long(65), Key: "k"}).
		Fails("a key that is not letters, digits, - or _", GetInput{Vault: sampleVault, Key: invalidName}).
		Fails("a key over 128 characters", GetInput{Vault: sampleVault, Key: long(129)}).
		Errors(noVault404, endpoint.NotFound(ErrNoKey, "The vault has no key with that name.")),
	endpoint.Get[RevealInput, Value]("reveal").
		Handle(Reveal).
		Key("vault", "key").
		Action("value").
		Permission(types.PermSecretReveal).
		AdminOnly().
		ID("GetSecretValue").
		Describe("Reveal the value of a key").
		Explain("Get the value of a key, for a tool that needs the value itself. It is the "+
			"one method that gives a value, and it needs secret:reveal, which only the "+
			"admin role has. The audit log records each call, with the vault, the key "+
			"and the caller, and never the value.").
		Returns("The value of the key.").
		Command("Print the value of a key",
			"The command prints only the value, with no heading and no trace line, so a\n"+
				"pipe gets the value. --json prints {\"value\": \"...\"}. The audit log\n"+
				"records each call. A request that uses the secret gives its reference,\n"+
				"secret://<vault>/<key>, not the value.").
		Example("--vault default --key registry-token").
		Prints(sampleValue).
		Example("--vault default --key registry-token --json").
		Fails("a vault name that is not letters, digits, - or _", RevealInput{Vault: invalidName, Key: "k"}).
		Fails("a vault name over 64 characters", RevealInput{Vault: long(65), Key: "k"}).
		Fails("a key that is not letters, digits, - or _", RevealInput{Vault: sampleVault, Key: invalidName}).
		Fails("a key over 128 characters", RevealInput{Vault: sampleVault, Key: long(129)}).
		Errors(noVault404, endpoint.NotFound(ErrNoKey, "The vault has no key with that name.")),
	endpoint.Post[CreateInput, Info]("create").
		Handle(Create).
		Key("vault").
		ID("PostSecret").
		Describe("Create a key").
		Explain("Write a value as version 1 of a new key. A key that exists is 409, whatever its "+
			"value: update changes it. The answer is the metadata of the key. The API never "+
			"gives the value back.").
		Returns("The key is new.").
		Status(http.StatusCreated).
		Location("vault", "key").
		Command("Create a key in a vault",
			"The command reads the value from standard input with --value -, so the\n"+
				"value is not in the shell history. A key that exists is refused with 409\n"+
				"Conflict: secret update changes it. A request then uses the key as\n"+
				"secret://<vault>/<key>.").
		Example("--vault default --key registry-token --value -",
			"Read the value from standard input").
		Prints(sampleCreate).
		Check("client secret get", "--vault default --key registry-token",
			"vault", sampleVault, "key", sampleKey, "version", "{out.version}", "value", command.Absent).
		Check("client secret reveal", "--vault default --key registry-token", "value", "int-cli-value").
		Fails("no key", CreateInput{Vault: sampleVault, Body: CreateRequest{Value: "v"}}).
		Fails("no value", CreateInput{Vault: sampleVault, Body: CreateRequest{Key: "k"}}).
		Fails("a value over 64 KiB", CreateInput{Vault: sampleVault, Body: create("k", 65537)}).
		Fails("a vault name that is not letters, digits, - or _", CreateInput{Vault: invalidName, Body: create("k", 1)}).
		Fails("a vault name over 64 characters", CreateInput{Vault: long(65), Body: create("k", 1)}).
		Fails("a key that is not letters, digits, - or _", CreateInput{Vault: sampleVault, Body: create(invalidName, 1)}).
		Fails("a key over 128 characters", CreateInput{Vault: sampleVault, Body: create(long(129), 1)}).
		Errors(
			noVault404,
			endpoint.Conflict(ErrExists,
				"The key exists. Change it with PUT /api/secret/{vault}/{key}."),
		),
	endpoint.Put[UpdateInput, Info]("update").
		Handle(Update).
		Key("vault", "key").
		ID("PutSecret").
		Describe("Change the value of a key").
		Explain("Write a value as the next version of a key that exists. A key that is not "+
			"there is 404: create makes it. The answer is the metadata of the key. The "+
			"API never gives the value back.").
		Returns("The metadata of the key after the write.").
		Command("Change the value of a key",
			"The command reads the value from standard input with --value -, so the\n"+
				"value is not in the shell history. A key that is not there is refused\n"+
				"with 404: secret create makes it.").
		Example("--vault default --key registry-token --value -",
			"Read the value from standard input").
		Prints(sampleUpdate).
		Check("client secret get", "--vault default --key registry-token",
			"vault", sampleVault, "key", sampleKey, "version", "{out.version}", "value", command.Absent).
		Check("client secret reveal", "--vault default --key registry-token", "value", "int-cli-value").
		Fails("no value", UpdateInput{Vault: sampleVault, Key: "k"}).
		Fails("a value over 64 KiB", UpdateInput{Vault: sampleVault, Key: "k", Body: body(65537)}).
		Fails("a vault name that is not letters, digits, - or _", UpdateInput{Vault: invalidName, Key: "k", Body: body(1)}).
		Fails("a vault name over 64 characters", UpdateInput{Vault: long(65), Key: "k", Body: body(1)}).
		Fails("a key that is not letters, digits, - or _", UpdateInput{Vault: sampleVault, Key: invalidName, Body: body(1)}).
		Fails("a key over 128 characters", UpdateInput{Vault: sampleVault, Key: long(129), Body: body(1)}).
		Errors(noVault404, endpoint.NotFound(ErrNoKey, "The vault has no key with that name. Create it with POST.")),
	endpoint.Delete[DeleteInput, struct{}]("delete").
		Handle(Delete).
		Key("vault", "key").
		ID("DeleteSecret").
		Describe("Delete a key").
		Explain("Delete a key from its vault. A request that uses its reference after "+
			"that fails.").
		Returns("The key is deleted.").
		Status(http.StatusNoContent).
		Command("Delete a key from a vault", "").
		Example("--vault default --key registry-token").
		CheckFails("client secret get", "--vault default --key registry-token", "not_found").
		Fails("a vault name that is not letters, digits, - or _", DeleteInput{Vault: invalidName, Key: "k"}).
		Fails("a vault name over 64 characters", DeleteInput{Vault: long(65), Key: "k"}).
		Fails("a key that is not letters, digits, - or _", DeleteInput{Vault: sampleVault, Key: invalidName}).
		Fails("a key over 128 characters", DeleteInput{Vault: sampleVault, Key: long(129)}).
		Errors(noVault404, endpoint.NotFound(ErrNoKey, "The vault has no key with that name.")),
))

// long is a name of n characters, for the inputs that Fails declares.
func long(
	n int,
) string {
	return strings.Repeat("a", n)
}
