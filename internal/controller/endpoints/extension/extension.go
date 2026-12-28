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
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The values of the examples and of the inputs that fail.
const (
	sampleName   = "acme.backup"
	sampleReason = "it deletes the wrong backups"
)

// disableWith is a valid disable, with change.
func disableWith(
	change func(*DisableInput),
) DisableInput {
	in := DisableInput{Name: sampleName, Body: DisableRequest{Reason: sampleReason}}
	change(&in)

	return in
}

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
	endpoint.Post[DisableInput, struct{}]("disable").
		AdminOnly().
		Fails("no name", disableWith(func(in *DisableInput) { in.Name = "" })).
		Fails("a name over 129 characters", disableWith(func(in *DisableInput) {
			in.Name = "acme." + strings.Repeat("a", 125)
		})).
		Fails("a name with no dot", disableWith(func(in *DisableInput) { in.Name = "sysctl" })).
		Fails("a version over 128 characters", disableWith(func(in *DisableInput) {
			in.Body.Version = strings.Repeat("v", 129)
		})).
		Fails("no reason", disableWith(func(in *DisableInput) { in.Body.Reason = "" })).
		Fails("a reason over 1024 characters", disableWith(func(in *DisableInput) {
			in.Body.Reason = strings.Repeat("a", 1025)
		})).
		Status(http.StatusNoContent).
		Command("Disable an extension in the fleet",
			"The kill switch of an extension. The controller keeps the deny list. It\n"+
				"refuses the routes and the jobs of the extension and stops its reconcilers,\n"+
				"and the agents do not run its behaviors and skip its gohai collector.\n"+
				"--version disables only one module version. agent get, extension list and\n"+
				"health status show who disabled it, when and why. The code of the extension\n"+
				"is still in each binary, and its init runs at the start, so the switch is\n"+
				"not a defence against a malicious extension: build a binary without it.").
		Example("--name acme.backup --reason \"it deletes the wrong backups\"").
		Example("--name acme.backup --version v0.4.0 --reason \"it deletes the wrong backups\"").
		NoCheck("the example disables an extension that the lab does not have, and a list "+
			"shows the entry only on the extensions that a host reports").
		Handle(Disable).
		Key("name").
		Action("disable").
		Says("disabled").
		ID("DisableExtension").
		Describe("Disable an extension in the fleet").
		Explain("Puts the extension on the deny list of the fleet, with the subject of the "+
			"token, the time and the reason. The controller refuses the routes and the jobs "+
			"of the extension and stops its reconcilers, and the agents do not run its "+
			"behaviors and skip its gohai collector. A version disables only that module "+
			"version. The code is still in each binary, and its init runs at the start: "+
			"the switch stops osapi from calling the extension, and it is not a defence "+
			"against a malicious one.").
		Returns("The extension is disabled."),
	endpoint.Post[EnableInput, struct{}]("enable").
		AdminOnly().
		Fails("no name", EnableInput{}).
		Fails("a name over 129 characters", EnableInput{Name: "acme." + strings.Repeat("a", 125)}).
		Fails("a name with no dot", EnableInput{Name: "sysctl"}).
		Fails("a version over 128 characters", EnableInput{
			Name: sampleName, Body: EnableRequest{Version: strings.Repeat("v", 129)},
		}).
		Status(http.StatusNoContent).
		Command("Enable an extension in the fleet again",
			"Takes the entry of the extension off the deny list: --version names the\n"+
				"entry of one module version, as disable wrote it. The routes, the jobs and\n"+
				"the reconcilers of the extension run again, and the agents run its\n"+
				"behaviors and its gohai collector at their next read of the list.").
		Example("--name acme.backup").
		Example("--name acme.backup --version v0.4.0").
		NoCheck("the example enables an extension that the lab does not have, and a list "+
			"shows the entry only on the extensions that a host reports").
		Handle(Enable).
		Key("name").
		Action("enable").
		Says("enabled").
		ID("EnableExtension").
		Describe("Enable an extension in the fleet again").
		Explain("Takes the entry of the extension, and of the version when it is given, off "+
			"the deny list of the fleet.").
		Returns("The extension is enabled.").
		Errors(endpoint.NotFound(ErrNotFound, "The deny list has no entry of the extension "+
			"at the version.")),
))
