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

// Package cluster is osapi cluster apply, which installs osapi on the hosts
// of a cluster file over SSH.
package cluster

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the cluster group's definition: osapi cluster apply.
var Group = command.Register(command.Define(
	"cluster", "Install osapi on the hosts of a cluster file over SSH",
	command.Uses[Deps](),
	command.Method[ApplyInput, ApplyOutput]("apply").
		Short("Install osapi on each host of a cluster file that has no agent").
		Long("Run this on your computer. It reads the cluster file, checks it, and\n"+
			"connects to each host over SSH as the user of the file, with its key.\n"+
			"The key of each host must be in ~/.ssh/known_hosts, and the user needs\n"+
			"sudo with no password. It copies this binary to a host that does not\n"+
			"have this build. On the host of the controller it runs osapi install\n"+
			"--url, and makes an admin token. On each other host it runs osapi\n"+
			"install --agent with a join token of one use, which goes on the\n"+
			"standard input of the session, never in a file or an argument. A host\n"+
			"that has the config of an agent is skipped, so a second run installs\n"+
			"only a new host. It prints the URL and the admin token.").
		Example("--file osapi-cluster.yaml").
		Prints(sampleApply).
		Fails("no cluster file", ApplyInput{}).
		NoAudit("installs osapi over SSH before the controller of the cluster runs or knows the "+
			"host; the controller records each new host in the admission entries when its "+
			"agent joins").
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Apply),
))
