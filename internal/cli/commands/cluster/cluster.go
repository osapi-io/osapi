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

// Package cluster is osapi cluster apply and osapi cluster reset, which
// install osapi on the hosts of a cluster file over SSH, and remove it.
package cluster

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the cluster group's definition: osapi cluster apply and reset.
var Group = command.Register(command.Define(
	"cluster", "Install osapi on the hosts of a cluster file over SSH",
	command.Uses[Deps](),
	command.Method[ApplyInput, ApplyOutput]("apply").
		Short("Install or update osapi on each host of a cluster file").
		Long("Run this on your computer. It reads the cluster file, checks it, and\n"+
			"connects to each host over SSH as the user of the file, with its key\n"+
			"and then the keys of the SSH agent at SSH_AUTH_SOCK. With no key in\n"+
			"the file, it uses only the SSH agent. A key with a passphrase needs\n"+
			"the SSH agent. With ssh.jump, it goes through that jump host to each\n"+
			"host, as ProxyJump of OpenSSH does. The key of each host, and of the\n"+
			"jump host, must be in ~/.ssh/known_hosts, and the user needs sudo with\n"+
			"no password. It copies osapi of this build to a host whose binary does\n"+
			"not have its SHA-256: this binary, or for a host of another OS or CPU\n"+
			"the path of binaries in the file, or else the binary of the release of\n"+
			"this build. The checksums.txt of the same release finds a damaged\n"+
			"download. It does not prove who made the release. A host whose binary\n"+
			"has the SHA-256 of checksums.txt needs no download, and a run downloads\n"+
			"the binary of each platform once. On the host of the controller, a new\n"+
			"build first signs the permissions of the roles of NATS again, with\n"+
			"osapi nats auth operator update, so a new subject or bucket of the\n"+
			"build is not refused. Then it runs osapi install --url, and makes an\n"+
			"admin token. On each other host it\n"+
			"runs osapi install --agent with a join token of one use, with the\n"+
			"labels of the host, which goes on the standard input of the session,\n"+
			"never in a file or an argument. Each\n"+
			"install gets the labels and the privileged behaviors of its host, and\n"+
			"the tracing of the file, with its TLS. On a host that has the config of\n"+
			"an agent, it runs the install again with no join token. Thus a second\n"+
			"run gives each host the build of this run and the labels of the file,\n"+
			"and the install restarts each component whose binary or config\n"+
			"changed. It then reads the config that the controller keeps for the\n"+
			"agent of each such host, and sets the labels of the file there when\n"+
			"they differ: the agent applies them at once, with no restart. Each\n"+
			"host names its agent with hostname: two hosts with one name stop the\n"+
			"run, and so does an agent that has neither the name nor an address of\n"+
			"its host. For an\n"+
			"https URL, it trusts only the certificate whose fingerprint the host\n"+
			"of the controller reports, so a self-signed one works. A host of the\n"+
			"controller with external runs osapi itself on the computer that runs\n"+
			"apply, such as the Mac of a lab under launchd: run apply there. apply\n"+
			"installs nothing there and connects to it with no SSH. It makes the\n"+
			"tokens on this computer, with the binary and the config of external.\n"+
			"Thus the user of ssh is the user of the other hosts only.\n"+
			"Then it enables install on each host with an agent, with osapi agent\n"+
			"privileged enable, and reads the machine ID of the agent with osapi pki\n"+
			"key get. It uploads the binary of each platform to the object store as\n"+
			"osapi-<version>-<os>-<arch>, and writes the Cluster spec to the\n"+
			"controller with the admin token. A host with external is in the spec\n"+
			"as external, with no machine ID. It prints the URL, the admin token\n"+
			"and the revision of the spec.").
		Example("--file osapi-cluster.yaml").
		Prints(sampleApply).
		Fails("no cluster file", ApplyInput{}).
		NoAudit("installs osapi over SSH before the controller of the cluster runs or knows the "+
			"host; the controller records each new host in the admission entries when its "+
			"agent joins, and the routes of the object store and of the Cluster spec audit "+
			"each write").
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Apply),
	command.Method[ResetInput, ResetOutput]("reset").
		Short("Remove osapi from each host of a cluster file").
		Long("Run this on your computer, with the cluster file of osapi cluster\n"+
			"apply. It connects to each host over SSH, as apply does, and runs\n"+
			"osapi uninstall --purge: the agents first, and the host of the\n"+
			"controller last. Each host is then new to osapi: its units, its\n"+
			"configs and /var/lib/osapi are gone, but not its users and its groups.\n"+
			"It needs no controller. A host with no osapi, or with external, is\n"+
			"skipped. To join an agent of the host to a different controller\n"+
			"again, delete its admission there.").
		Example("--file osapi-cluster.yaml").
		Prints(sampleReset).
		Fails("no cluster file", ResetInput{}).
		NoAudit("removes osapi over SSH, with the controller that writes the audit log").
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Reset),
))
