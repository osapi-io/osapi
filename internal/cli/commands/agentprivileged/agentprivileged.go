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

// Package agentprivileged is osapi agent privileged: it enables a behavior
// on this host, so that the root broker runs its declared calls and its
// privileged steps, disables one, and lists them.
package agentprivileged

import (
	"github.com/osapi-io/osapi/internal/cli/command"
)

// Group is osapi agent privileged.
var Group = command.Register(command.Define(
	"privileged", "Enable the behaviors that the root broker runs work for on this host",
	command.Long("The agent runs as the osapi user, with no path to root but the root\n"+
		"broker. The broker runs a declared call or a privileged step only for a\n"+
		"behavior that is in its enabled list, /etc/osapi/privileged/enabled.\n"+
		"Enabling a behavior also enables each behavior that it uses.\n"+
		"[Least privilege](../../../../operate/secure/least-privilege.md) tells more."),
	command.Under(command.ParentAgent),
	command.Uses[Deps](),
	command.Method[NamesInput, ListOutput]("enable").
		Short("Enable behaviors, so that the root broker runs their work").
		Long("Run this as root on the host. It adds each behavior to the enabled list.\n"+
			"The broker reads the list at each request, so the change has an effect\n"+
			"at once. When the behaviors that are enabled now read through a group,\n"+
			"it adds the group to the agent's unit and restarts the agent.\n"+
			"osapi dsl behavior privileges get tells what a behavior gets.").
		Example("--name sysctl,hostname").
		Prints(sampleEnable).
		Fails("no name", NamesInput{}).
		Fails("an empty name", NamesInput{Names: []string{""}}).
		Fails("an empty list", NamesInput{Names: []string{}}).
		NoAudit("runs on an agent host, which keeps no audit log and has no controller.nats to write one with (osapi-io/osapi#1552)").
		Handle(Enable),
	command.Method[NamesInput, ListOutput]("disable").
		Short("Disable behaviors, so that the root broker refuses their work").
		Long("Run this as root on the host. It removes each behavior from the enabled\n"+
			"list. A behavior that a different enabled behavior uses stays granted.").
		Example("--name sysctl").
		Prints(sampleDisable).
		Fails("no name", NamesInput{}).
		Fails("an empty name", NamesInput{Names: []string{""}}).
		Fails("an empty list", NamesInput{Names: []string{}}).
		NoAudit("runs on an agent host, which keeps no audit log and has no controller.nats to write one with (osapi-io/osapi#1552)").
		Handle(Disable),
	command.Method[ListInput, ListOutput]("list").
		Short("List the enabled behaviors, and each behavior that they grant").
		Example("").
		Prints(sampleEnable).
		Example("--json").
		Handle(List),
))
