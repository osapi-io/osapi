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

// Package installcmd is osapi install and osapi uninstall, which put osapi
// on this host as services, and take it away. Each runs the install
// behavior in its own process.
package installcmd

import (
	"strings"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/secret"
)

// Group is the install group's definition. It is flat, so its methods are
// commands of the root: osapi install and osapi uninstall.
var Group = command.Register(command.Define(
	"install", "Install osapi on this host as services, and remove it",
	command.Flat(),
	command.Uses[Deps](),
	command.Method[InstallInput, InstallOutput]("install").
		Short("Install NATS, the controller and the agent on this host as services").
		Long("Run this as root on a Linux host with systemd. It runs the install\n"+
			"behavior in this process: the groups, the users, the directories, the\n"+
			"configs and the units of each component, then it starts them. With no\n"+
			"flag but --url it installs NATS, the controller and the agent, and the\n"+
			"agent joins the controller of this host with a join token of one use.\n"+
			"--url is where a person reaches the controller: its API and its UI. An\n"+
			"https URL turns on TLS, with a certificate that names its host. With\n"+
			"--url, NATS listens on each interface on port 4222, so that the agents\n"+
			"of other hosts join it. With no --url, it listens on loopback. With\n"+
			"--agent it installs only the agent, with the join string that --join -\n"+
			"reads from standard input, so ps does not show it. It\n"+
			"writes the content of the config of NATS and of the controller only\n"+
			"when the host does not have it. In the config of the agent that the\n"+
			"host has, it sets the labels of --labels and removes each other label.\n"+
			"It sets the owner and the mode of each config on each run. A second run\n"+
			"changes only what drifted, and restarts a component only when its\n"+
			"unit, its config or this binary changed. To upgrade, replace the binary\n"+
			"and run it again. --tracing is the OTLP endpoint, host:port, that NATS,\n"+
			"the controller and the agent send their traces to, and --tracing-tls,\n"+
			"--tracing-server-name and --tracing-ca-file are the TLS of that\n"+
			"connection, as telemetry.tracing.tls of the config of each component\n"+
			"has them. --dry-run prints each step that it would\n"+
			"change, and changes nothing.").
		Example("--url https://ops.example.com").
		Prints(sampleInstall).
		Example("--agent --join - --privileged sysctl,hostname").
		Example("--url https://ops.example.com --dry-run").
		Fails("no --url and no --agent", InstallInput{}).
		Fails("a --url that is not of HTTP", InstallInput{URL: "ops.example.com"}).
		Fails("a --url with --agent", InstallInput{
			Agent: true, Join: "nats://hub:4222", URL: "https://ops.example.com",
		}).
		Fails("a join string with no --agent", InstallInput{
			Join: "nats://hub:4222", URL: "https://ops.example.com",
		}).
		Fails("a join string of more than 8192 characters", InstallInput{
			Agent: true, Join: secret.Value("tls://" + strings.Repeat("a", 8193)),
		}).
		// A name with a space: the CLI drops an empty name, so it cannot
		// send one, and the rule refuses both.
		Fails("a behavior name that is not one", InstallInput{
			Agent: true, Privileged: []string{"no such"},
		}).
		Fails("a behavior name of more than 64 characters", InstallInput{
			Agent: true, Privileged: []string{strings.Repeat("a", 65)},
		}).
		Fails("a --tracing of more than 255 characters", InstallInput{
			Agent: true, Tracing: strings.Repeat("a", 256),
		}).
		Fails("a --tracing on two lines", InstallInput{
			Agent: true, Tracing: "collector.example.com:4317\nx",
		}).
		Fails("a --tracing-server-name of more than 255 characters", InstallInput{
			Agent: true, TracingServerName: strings.Repeat("a", 256),
		}).
		Fails("a --tracing-server-name on two lines", InstallInput{
			Agent: true, TracingServerName: "collector.example.com\nx",
		}).
		Fails("a relative --tracing-ca-file", InstallInput{
			Agent: true, TracingCAFile: "ca.pem",
		}).
		Fails("a --tracing-ca-file of more than 4096 characters", InstallInput{
			Agent: true, TracingCAFile: "/" + strings.Repeat("a", 4096),
		}).
		Fails("a --tracing-ca-file on two lines", InstallInput{
			Agent: true, TracingCAFile: "/etc/ssl/ca.pem\nx",
		}).
		Fails("six labels, more than the agent takes", InstallInput{
			Agent: true, Labels: map[string]string{
				"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6",
			},
		}).
		NoAudit("installs the controller, which writes the audit log, before it runs, as root on its host").
		Handle(Install),
	command.Method[UninstallInput, UninstallOutput]("uninstall").
		Short("Stop each component of osapi on this host, and remove it").
		Long("Run this as root on the host. It stops and removes the units of the\n"+
			"agent, the controller and NATS, and the range of ping that the install\n"+
			"set. With --purge it also removes the configs and all of /var/lib/osapi:\n"+
			"the keys, the store of NATS, the key of the default vault, the state of\n"+
			"the broker and the local state of the install. Then the host is new to\n"+
			"osapi. To join an agent again, delete its\n"+
			"admission with osapi client admission delete. It does not remove the\n"+
			"users and the groups.").
		Example("--purge").
		Prints(sampleUninstall).
		NoAudit("removes the controller, which writes the audit log, as root on its host").
		Handle(Uninstall),
))
