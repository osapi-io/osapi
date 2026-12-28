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

// Package extension is the endpoint group of the extensions of the fleet:
// each extension that an agent or a controller reports, with its source,
// each version that the fleet has, and the hosts at each.
package extension

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the extension group's definition.
var Group = endpoint.Register(endpoint.Define(
	"extension", "The extensions of the fleet",
	endpoint.Area(types.AreaFleet),
	endpoint.Title("Extension API"),
	endpoint.Tag("extension", "Extension",
		"The extensions of the fleet: each extension of each agent and of each controller, "+
			"with its source and each version that the fleet has."),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Handle(List).
		ID("GetExtensions").
		Describe("List the extensions of the fleet").
		Explain("Returns one item for each module version of each extension that an agent "+
			"or a controller reports: its kind, its source as the vendor of its name and "+
			"its module, the go.sum hash of the module with what the Go checksum database "+
			"says of it, and the hostname of each agent and each controller that has it. "+
			"osapi client agent get says how the extensions of one agent differ from "+
			"those of the controller. A token with a target scope gets only the agents "+
			"of its hosts, and no controller.").
		Returns("The extensions of the fleet.").
		Command("List the extensions of the fleet",
			"The list has one row for each version of each extension that an agent or a\n"+
				"controller reports, with the hosts that have it. Two versions of one\n"+
				"extension are two rows. osapi client agent get shows how the extensions of\n"+
				"one agent differ from the extensions of the controller.").
		Example("").
		Prints(sampleList).
		Example("--json"),
))
