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

// Package agentpolicy is osapi agent policy: it prints the SELinux module of
// osapi, and tells whether this host has it loaded.
package agentpolicy

import (
	"github.com/osapi-io/osapi/internal/cli/command"
)

// Group is osapi agent policy.
var Group = command.Register(command.Define(
	"policy",
	"Show the SELinux module and the AppArmor profile of osapi, and whether this host loads the module",
	command.Long("The root broker runs each declared call in a transient unit that sees\n"+
		"only some files of /etc. On a host where SELinux enforces, systemd needs\n"+
		"the module of osapi to make those files in the unit. osapi install loads\n"+
		"the module with the agent, and osapi uninstall removes it. osapi writes the\n"+
		"module from its behaviors. Thus a behavior that reads a new path of /etc\n"+
		"changes the module in the same release.\n\n"+
		"The module also has the domain of the agent, and the AppArmor profile of\n"+
		"the agent lets it do the same things. osapi writes both from the reads of\n"+
		"its collectors and the programs of its behaviors. Both are in enforce\n"+
		"mode: the kernel refuses each access that they do not allow, and\n"+
		"records it.\n\n"+
		"The module and the file of the profile also have a domain and a profile\n"+
		"for the unit of each declared call and each privileged step, such as\n"+
		"osapi_call_timezone_timedatectl_t and osapi-call-timezone-timedatectl.\n"+
		"osapi writes them from what the call or the step declares: the files\n"+
		"that it writes, the programs that it runs and its capabilities. The\n"+
		"broker starts the unit in them. A call or a step that is equal to root\n"+
		"gets a broad domain, which denies the files of the trust of osapi.\n"+
		"[The SELinux module](../../../../operate/secure/least-privilege.md#the-selinux-module-of-osapi) tells more."),
	command.Under(command.ParentAgent),
	command.Uses[Deps](),
	command.Method[GetInput, GetOutput]("get").
		Short("Print the SELinux module that osapi install loads, or the AppArmor profiles of osapi").
		Long("It prints the module in CIL, as install writes it. semodule -i loads it\n"+
			"with no compiler. With --kind apparmor, it prints the profile of the agent\n"+
			"and the profile of each call and step, which apparmor_parser loads.").
		Example("").
		Prints(sampleGet).
		Example("--kind apparmor").
		Prints(sampleGetAppArmor).
		Fails("no kind", GetInput{}).
		Fails("a kind that is not a policy", GetInput{Kind: "smack"}).
		Handle(Get),
	command.Method[StatusInput, StatusOutput]("status").
		Short("Tell whether SELinux enforces on this host and whether the module is loaded").
		Long("Run this as root on the host: only root reads the store of the policy.").
		Example("").
		Prints(sampleStatus).
		Example("--json").
		Handle(Status),
))
