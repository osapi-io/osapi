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

package vault

import "github.com/osapi-io/osapi/internal/guide"

// The kinds of term in DSL, in the order that a vault type is written.
const (
	KindDefinition = "definition"
	KindConfig     = "config"
	KindOpen       = "open"
	KindVault      = "vault"
	KindRun        = "run"
	KindCheck      = "check"
)

// DSL is every term of the vault DSL. osapi dsl vault spec get prints it,
// so an author, or an agent, learns the DSL from the binary. A test fails on
// an exported function of the kit, pkg/sdk/extension/vault, without a term.
var DSL = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindConfig, Title: "The config block"},
		{Kind: KindOpen, Title: "The check and the open of a vault"},
		{Kind: KindVault, Title: "The Vault interface"},
		{Kind: KindRun, Title: "How the controller runs it"},
		{Kind: KindCheck, Title: "What holds a vault type to its spec"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: "Register(Define[Config](name, does, check, open))",
			Does: "Declares a vault type: a backend that keeps the secrets of the fleet, which the controller resolves a secret://<vault>/<key> reference from. The name is what the type of a vault names. does is one sentence that names the backend: the approval of an extension shows it. Config is the struct of the config block, check gives each problem of a block, and open makes one vault. Two types with one name stop the start of osapi, with the two packages.",
			When: "One time, in the package of the type: var Type = vault.Register(vault.Define(...)) of pkg/sdk/extension/vault. A built-in type has a name with no dot, such as nats. The type of an extension is <vendor>.<name>, and osapi extension create --kind vault writes its module.",
		},
		{
			Kind: KindConfig,
			Name: "Config struct",
			Does: "Is the config block of a vault of the type, under controller.secrets.vaults[].config. Each exported field has a mapstructure name, a doc tag and its validate rules. A key that the struct does not have is an error. osapi config validate and osapi cluster validate check a block with the rules, and osapi dsl vault get shows each key.",
			When: "For each setting of the backend, such as its address, its mount or its TLS. A key that the block does not set is the zero value of its field.",
		},
		{
			Kind: KindOpen,
			Name: "check(cfg Config) error",
			Does: "Gives each problem of a config block that the struct rules cannot give, joined with errors.Join, such as an address with a user. osapi config validate reports each one with the key of the vault, and the controller does not start with one. nil gives Define no check.",
			When: "For a rule across two keys, or a rule that no validate tag has.",
		},
		{
			Kind: KindOpen,
			Name: "open(ctx, cfg Config, env Env) (Vault, error)",
			Does: "Makes one vault from its config block, when the controller starts. It does not wait for the backend: a backend that does not answer is the condition VaultUnreachable of the controller, not a stop. An error stops the start, with the name of the vault.",
			When: "For each type. Parse the block here, and keep what the Vault needs.",
		},
		{
			Kind: KindOpen,
			Name: "Env{Name, Store}",
			Does: "Is what osapi gives open: Name, the name of the vault in controller.secrets.vaults, and Store, the store of osapi on the bus: the NATS connection, the bucket of nats.secrets and the signer of the vault keys. Only a built-in type gets Store. A type of an extension gets nil: it keeps each secret in its own backend, and reads only its own config block.",
			When: "In open. Name a vault in an error with Name.",
		},
		{
			Kind: KindVault,
			Name: "Vault{Get, Meta, Put, Delete, List}",
			Does: "Is one open vault: Get is the value of a key and its Meta; Meta is the metadata of a key with no value; Put writes the next version of a key; Delete deletes a key; List is the Meta of each key, sorted by key, with no value. osapi checks each key before the call: 1 to 128 letters, digits, - or _. osapi makes the span of each call, with the vault, its type and the key, and the API writes the audit entry of each call of the secret group. Put no value in an error: osapi drops an error that has the value of the call.",
			When: "As the result of open.",
		},
		{
			Kind: KindVault,
			Name: "Meta{Key, Version, Changed, By}",
			Does: "Is what the vault tells about a key, without its value: its name, its version (1 for the first value, one more for each Put after it), the time of the last Put, and who did it.",
			When: "In each result of the Vault.",
		},
		{
			Kind: KindVault,
			Name: "ErrNotFound",
			Does: "Is the error of a key that the vault does not have, from Get, Meta and Delete. The route of a reference gives a 400 for it. At each heartbeat, the controller reads the Meta of the key osapi-probe: ErrNotFound is a vault that answers.",
			When: "For a key that is not there. Wrap it with fmt.Errorf and %w, or return it as it is.",
		},
		{
			Kind: KindVault,
			Name: "Actor(ctx)",
			Does: "Is who asked for the change of ctx, such as the subject of a token, or empty when osapi does not know.",
			When: "In Put: keep it as the By of the key.",
		},
		{
			Kind: KindRun,
			Name: "controller.secrets.vaults",
			Does: "Is the list of the vaults of the controller. Each vault has a name, a type, the targets that its secrets can go to and the config block of its type. A reference names the vault, not the type, so the keys of a vault can move to a different type. osapi client secret vault list shows each vault and whether it answers, and the condition VaultUnreachable of the controller names each vault that does not answer for controller.secrets.timeout.",
			When: "osapi client secret list --vault <name> shows the keys of a vault, and osapi client health status shows the condition.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl vault validate",
			Does: "Checks each registered type against Checks. Its test runs it on each built-in type, and osapi extension validate runs it on the type of an extension.",
			When: "After each change to a type.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "Deps of a vault type",
			Does: "A vault type that needs more than its config block and Env, such as a secret of a different vault to sign in to its backend. The controller gives a type of an extension only its block and the name of its vault.",
			When: guide.StopWhen,
		},
	},
}
