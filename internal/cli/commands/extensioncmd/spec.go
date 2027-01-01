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

package extensioncmd

import "github.com/osapi-io/osapi/internal/guide"

// The kinds of the terms of Spec.
const (
	specPart  = "part"
	specName  = "name"
	specStep  = "step"
	specCheck = "check"
)

// extensionSpec is each part of an extension of osapi: the parts that it can have,
// its name, the steps from a new module to a build, and the checks. osapi
// extension spec get prints it.
var extensionSpec = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: specPart, Title: "Parts"},
		{Kind: specName, Title: "Names"},
		{Kind: specStep, Title: "Steps"},
		{Kind: specCheck, Title: "Checks"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: specPart,
			Name: kindBehavior,
			Does: "One thing that osapi manages on a host, written on pkg/sdk/extension/behavior as a built-in is. Its definition gives its routes, its commands, its permissions, its part of the API spec and its audit entries. osapi dsl behavior spec get has each part of the DSL.",
			When: "To read or change a thing on a host that no built-in behavior has.",
		},
		{
			Kind: specPart,
			Name: kindEndpoint,
			Does: "A group of endpoints of the controller, written on pkg/sdk/extension/endpoint as a built-in is. osapi dsl endpoint spec get has each part of the DSL.",
			When: "For a request that the controller answers itself, with no job on a host.",
		},
		{
			Kind: specPart,
			Name: kindReconciler,
			Does: "A loop of the controller that makes an observed state equal to a desired state, written on pkg/sdk/extension/reconciler as a built-in is. osapi dsl reconciler spec get has each part of the DSL.",
			When: "For work that runs again and again, such as a check each minute.",
		},
		{
			Kind: specPart,
			Name: kindSink,
			Does: "A sink type of the audit log: a receiver that the controller pushes each audit entry to, written on pkg/sdk/extension/sink as the built-in webhook, syslog and otlp are. Its definition has a name, the struct of its config block, a check of the block and the function that opens a sink. A sink of controller.audit.sinks names the type, and osapi config validate checks its block. osapi dsl sink spec get has each part of the DSL.",
			When: "To push the audit log to a receiver that no built-in type reaches, such as the intake of a log store.",
		},
		{
			Kind: specPart,
			Name: kindVault,
			Does: "A vault type: a backend that keeps the secrets of the fleet, which the controller resolves a secret://<vault>/<key> reference from, written on pkg/sdk/extension/vault as the built-in nats is. Its definition has a name, a sentence that names its backend, the struct of its config block, a check of the block and the function that opens a vault. A vault of controller.secrets.vaults names the type, and osapi config validate checks its block. osapi gives each vault its spans, its audit entries and its health condition. osapi dsl vault spec get has each part of the DSL.",
			When: "To keep the secrets of the fleet in a backend that no built-in type reaches, such as HashiCorp Vault, a cloud secrets manager or 1Password.",
		},
		{
			Kind: specPart,
			Name: kindMigration,
			Does: "A migration of a state of the module on a host, written on pkg/sdk/extension/migration as a migration of osapi is: its number, its name, its release, a sentence, its plan and its apply, the units that it stops and the files that it reads and writes. osapi install runs each pending one one time, as root, in a transient unit of its own SELinux domain and AppArmor profile, which write only what it declares. osapi dsl migration spec get has each part of the DSL.",
			When: "When a new release of the module keeps a state of a host in a new place, such as a file that moves to its own directory.",
		},
		{
			Kind: specPart,
			Name: kindCollector,
			Does: "A gohai extension: a collector whose fact the agent keeps next to its built-in facts. Its module pins gohai, and go tool gohai extension spec get has each part of it.",
			When: "To read a fact of a host that no collector of gohai has.",
		},
		{
			Kind: specName,
			Name: "<vendor>.<name>",
			Does: "The name of each part of an extension: two words of lowercase letters and digits, with one dot. A built-in name has no dot, so the two cannot clash, and validate refuses a vendor with the name of a built-in. The name of a reconciler can also have a hyphen after the dot.",
			When: "For each part. Use the name of your team or your company as the vendor, such as acme.hello.",
		},
		{
			Kind: specName,
			Name: "The names that a name makes",
			Does: "The dot stays in each name that can hold it: the route /api/node/{hostname}/acme.hello, the permission acme.hello:read, the command osapi client node acme.hello, the setting behaviors.acme.hello.<key> with OSAPI_BEHAVIORS_ACME_HELLO_<KEY>, and the run name acme.hello.get of a plan. A Go name drops it: AcmeHello. A key of the reconcile bucket of NATS has _ for it, which no name has: acme_tick.",
			When: "To find the route, the permission or the setting of a part.",
		},
		{
			Kind: specName,
			Name: "privileged",
			Does: "The part needs the privileges of root: a behavior that reaches root, or a collector with a read that only root can do. osapi extension get gives it. The word has this one meaning in gohai and in osapi.",
			When: "To know whether a part needs root on the host, and the enabled list of the privileged behaviors of the agent.",
		},
		{
			Kind: specStep,
			Name: "osapi extension create --name <vendor>.<name> --kind <kind>",
			Does: "Writes a module of one part: the definition, its test, a tool directive that pins osapi, a package that imports the part, and a CI workflow. For a collector, gohai writes the module, which pins gohai.",
			When: "To start an extension.",
		},
		{
			Kind: specStep,
			Name: "go tool osapi extension generate",
			Does: "Runs the generators of osapi in the module: the gen package of each behavior and group. Commit what it writes. A reconciler has no generated code.",
			When: "After each change to a behavior or a group.",
		},
		{
			Kind: specStep,
			Name: "osapi xbuild --with <module>=<dir>",
			Does: "Builds an osapi binary with the extension, for each platform of the hosts. The person who builds the binary selects each extension, so a part of an extension is on the API as a built-in is.",
			When: "To put the extension on the hosts and the controller.",
		},
		{
			Kind: specCheck,
			Name: goTest,
			Does: "Runs the test of each part: extensiontest.Check runs each rule, example and refusal of a behavior on a fake host, and the generated tests send a request to each route and run each command.",
			When: "After each change, and in CI.",
		},
		{
			Kind: specCheck,
			Name: "osapi extension validate",
			Does: "Checks each extension of the binary against the rules of its kind, as osapi dsl behavior|endpoint|reconciler validate and gohai extension validate check them.",
			When: "After osapi xbuild, on the binary that it built.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "Deps of a group or a reconciler",
			Does: "A group or a reconciler of an extension whose Deps has a field, or a reconciler of an extension that runs in an agent or in the NATS server. The controller gives deps only to the built-ins.",
			When: guide.StopWhen,
		},
		{
			Kind: specCheck,
			Name: "osapi client extension list",
			Does: "Each extension of the fleet, one item for each module version, with its hosts, its go.sum hash and what the Go checksum database says of it. osapi client agent get says how the extensions of one agent differ from those of the controller.",
			When: "After the build is on the hosts: each host has each extension at the version of the controller.",
		},
		{
			Kind: specCheck,
			Name: "has_extension",
			Does: "The rule of the target of each method of a behavior of an extension: the controller sends the job only to the agents that have the extension at its module version, and refuses a target with another one, with each such agent.",
			When: "When a request is refused on its target: put the build on the hosts that the error names, or target the agents that have it.",
		},
		{
			Kind: specCheck,
			Name: "osapi client extension disable --name <vendor>.<name> --reason <text>",
			Does: "The kill switch: the controller refuses the routes and the jobs of the extension and stops its reconcilers, and the agents do not run its behaviors and skip its collector. The code is still in the binary, and its init runs at the start: it is not a defence against a malicious extension.",
			When: "When an extension does harm in the fleet, before a build without it is on the hosts. osapi client extension enable turns it on.",
		},
	},
}
