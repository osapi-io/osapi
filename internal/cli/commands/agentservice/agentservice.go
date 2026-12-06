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

// Package agentservice installs the agent of this host as a service that
// starts at boot: a systemd unit on Linux, a launch daemon on macOS, with a
// config that has the join string.
package agentservice

import (
	"strings"

	"github.com/osapi-io/osapi/internal/cli/command"
)

// Group is osapi agent service.
var Group = command.Register(command.Define(
	"service", "Run the agent of this host as a service that starts at boot",
	command.Under(command.ParentAgent),
	command.Uses[Deps](),
	command.Method[InstallInput, InstallOutput]("install").
		Short("Install the agent as a service, with a join string, and start it").
		Long("Run this as root on the host. It makes the osapi user and the osapi-admin\n"+
			"group when they are not there (_osapi and _osapi-admin on macOS). It\n"+
			"writes the config file with the join string and agent.pki.key_dir, the\n"+
			"key directory, the unit (Linux) or the launch daemon (macOS) that runs\n"+
			"this binary as osapi agent start as the osapi user, and the socket and\n"+
			"the service of the root broker. Then it starts them, and waits up to a\n"+
			"minute for the join. After the join, the host keeps its keys and its NATS\n"+
			"user in agent.pki.key_dir, and each start at boot reads them: the join\n"+
			"string is used one time. --privileged writes the enabled list of the\n"+
			"broker, as osapi agent privileged enable does. On Linux, when\n"+
			"net.ipv4.ping_group_range does not hold the group of osapi, it writes\n"+
			"/etc/sysctl.d/60-osapi-ping.conf with the smallest range that holds the\n"+
			"range and the group, and applies it: the agent pings on an ICMP datagram\n"+
			"socket, with no root. It never makes the range smaller.").
		Example("--join 'tls://nats.example.com:4222?creds=...&fp=SHA256%3A...&ns=osapi&token=osapi_jt_...'").
		Example("--join 'tls://nats.example.com:4222?creds=...' --privileged sysctl,hostname").
		Prints(sampleInstall).
		Fails("no join string", InstallInput{}).
		Fails("a join string of more than 8192 characters", InstallInput{
			Join: "tls://" + strings.Repeat("a", 8193),
		}).
		Fails("an empty behavior name", InstallInput{
			Join: "tls://nats.example.com:4222", Privileged: []string{""},
		}).
		NoAudit("runs on an agent host, which keeps no audit log and has no controller.nats to write one with (osapi-io/osapi#1552)").
		Handle(Install),
	command.Method[UninstallInput, UninstallOutput]("uninstall").
		Short("Stop the agent's service and remove it").
		Long("Run this as root on the host. It stops the service and removes its unit\n"+
			"or launch daemon. On Linux it removes /etc/sysctl.d/60-osapi-ping.conf\n"+
			"and puts back the range of ping from before the install with sysctl -w.\n"+
			"When that fails, it still removes the unit, and then reports the error.\n"+
			"With --purge it also removes the config file and the\n"+
			"keys in agent.pki.key_dir: then the host is new to osapi. To join it\n"+
			"again, delete its admission with osapi client admission delete, then\n"+
			"give it a new join string. The controller refuses a join that replaces\n"+
			"the keys of an admitted machine.").
		Example("--purge").
		Prints(sampleUninstall).
		NoAudit("runs on an agent host, which keeps no audit log and has no controller.nats to write one with (osapi-io/osapi#1552)").
		Handle(Uninstall),
))
