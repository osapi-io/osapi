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
			Kind: guide.KindNotYet,
			Name: "The extensions of a fleet",
			Does: "The extensions that each agent and the controller have, in the API, the CLI and the UI, and a job of an extension that goes only to an agent that has it.",
			When: guide.StopWhen,
		},
	},
}
