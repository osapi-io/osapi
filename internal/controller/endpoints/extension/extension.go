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
	endpoint.SubDoc("approval", "Approve or deny the extensions that the fleet signs into a build"),
	endpoint.Doc[types.ExtensionApprovalState](
		"The state of an entry of the approval list of the extensions: pending, approved or denied.",
	),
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
	endpoint.Get[ApprovalListInput, ApprovalList]("approvals").
		Fails("a state that is not one of the three", ApprovalListInput{State: "admitted"}).
		Handle(ListApprovals).
		Sub("approval").
		Use("list").
		ID("ListExtensionApprovals").
		Describe("List the approval list of the extensions").
		Explain("Returns each entry of the approval list: each module of an extension that a "+
			"signature of a build asked for, at its version with its go.sum hash, pending, "+
			"approved or denied, and each extension that a person disabled in the fleet. "+
			"state_counts counts each state of the whole list. The controller signs a build "+
			"only when an admin approved each of its modules.").
		Returns("The approval list.").
		Command("List the approval list of the extensions",
			"Each module that a signature of a build asked for, pending, approved or\n"+
				"denied, and each extension that osapi client extension disable denied. A\n"+
				"pending entry waits for osapi client extension approval approve or deny.\n"+
				"get shows the powers that each extension of an entry declares.").
		Example("").
		Prints(sampleApprovals).
		Example("--state pending --json"),
	endpoint.Get[ApprovalInput, types.ExtensionApproval]("approval").
		Fails("an ID over 64 characters", ApprovalInput{ID: strings.Repeat("a", 65)}).
		Handle(GetApproval).
		Sub("approval").
		Use("get").
		Key("id").
		ID("GetExtensionApproval").
		Describe("Get an entry of the approval list").
		Explain("Returns the entry of the ID: the module, its version and its go.sum hash, "+
			"who asked and when, the decision, and each extension of the module with the "+
			"powers that its definition declares, as the request gave them: the files that "+
			"it reads and writes, the programs that it runs as the agent and as root, the "+
			"capabilities, the settings of the sandbox that it turns off, the groups, the "+
			"privileged steps, the calls and the steps that are root-equivalent, and its "+
			"routes and permissions. These include the steps, the calls, the groups and the "+
			"settings that a part gets from the behaviors that it requires. An approval "+
			"covers the module at the version with the hash, and these powers. It does not "+
			"cover the code: on a host, the policy of the "+
			"agent holds the code of a part to its declarations. A relaxed sandbox or a "+
			"root-equivalent call or step lets the code do more than its lists of files and "+
			"programs. An endpoint or a reconciler runs in the controller, where its routes "+
			"and permissions hold it.").
		Returns("The entry.").
		Command("Get an entry of the approval list, with its declared powers",
			"Read the powers before an approval: the files, the programs, the\n"+
				"capabilities, the relaxed settings of the sandbox, the groups, the\n"+
				"privileged steps, the root-equivalent calls and steps, the routes and the\n"+
				"permissions that each extension of the module declares. These include the\n"+
				"steps, the calls, the groups and the settings that a part gets from the\n"+
				"behaviors that it requires. On a host, the policy of the agent lets the\n"+
				"code of a part do only these things, and the approval does not vouch for\n"+
				"the code. A relaxed setting or a root-equivalent call or step lets it do\n"+
				"more than its files and programs.").
		Example("--id "+sampleApproval).
		NoCheck("the example reads an entry that only a signature of a build with an "+
			"extension writes, and the builds of the lab have none").
		Prints(samplePending).
		Errors(endpoint.NotFound(ErrNoApproval, "The approval list has no entry with the ID.")),
	endpoint.Post[ApproveInput, struct{}]("approve").
		Permission(types.PermExtensionApprove).
		AdminOnly().
		Fails("an ID over 64 characters", ApproveInput{ID: strings.Repeat("a", 65)}).
		Status(http.StatusNoContent).
		Handle(Approve).
		Sub("approval").
		Key("id").
		Action("approve").
		Says("approved").
		ID("ApproveExtension").
		Describe("Approve a module of an extension").
		Explain("Approves the pending entry: the controller signs a build with the module at "+
			"its version with its go.sum hash from then on. It needs extension:approve, which "+
			"only the admin role has. Sign the build again after the approval: run osapi "+
			"xbuild --sign or osapi cluster apply again. With controller.extensions.separate_approver, "+
			"an approval by the subject that asked for the signature of the build is a 400: "+
			"another admin approves it.").
		Returns("The module is approved.").
		Command("Approve a module of an extension",
			"Read the powers of the entry with osapi client extension approval get first.\n"+
				"The controller then signs a build with the module at its version with its\n"+
				"hash. Run osapi xbuild --sign or osapi cluster apply again to sign the build.\n\n"+
				"With controller.extensions.separate_approver on, the command refuses an\n"+
				"approval by the person who asked for the signature of the build: another\n"+
				"admin approves it.").
		Example("--id "+sampleApproval).
		NoCheck("the example decides on a request that only a signature of a build with an "+
			"extension writes, and the builds of the lab have none").
		Errors(endpoint.NotFound(ErrNotPending, "The approval list has no pending entry "+
			"with the ID.")),
	endpoint.Post[DenyInput, struct{}]("deny").
		Permission(types.PermExtensionApprove).
		AdminOnly().
		Fails("an ID over 64 characters", DenyInput{
			ID: strings.Repeat("a", 65), Body: DenyRequest{Reason: sampleReason},
		}).
		Fails("no reason", DenyInput{ID: sampleApproval}).
		Fails("a reason over 1024 characters", DenyInput{
			ID: sampleApproval, Body: DenyRequest{Reason: strings.Repeat("a", 1025)},
		}).
		Status(http.StatusNoContent).
		Handle(Deny).
		Sub("approval").
		Key("id").
		Action("deny").
		Says("denied").
		ID("DenyExtension").
		Describe("Deny a module of an extension").
		Explain("Denies the pending entry, with the reason: the controller refuses a build "+
			"with the module at the version, and the routes, the jobs, the reconcilers and "+
			"the agents disable its extensions at the version, as osapi client extension "+
			"disable does. osapi client extension enable takes the denial off. It needs "+
			"extension:approve, which only the admin role has.").
		Returns("The module is denied.").
		Command("Deny a module of an extension",
			"The controller refuses a build with the module at the version, and the\n"+
				"fleet disables its extensions at the version, as osapi client extension\n"+
				"disable does. osapi client extension enable takes the denial off, and the\n"+
				"next signature asks again.").
		Example("--id "+sampleApproval+" --reason \"it reads the keys of the agent\"").
		NoCheck("the example decides on a request that only a signature of a build with an "+
			"extension writes, and the builds of the lab have none").
		Errors(endpoint.NotFound(ErrNotPending, "The approval list has no pending entry "+
			"with the ID.")),
))
