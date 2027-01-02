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

// The URLs of the examples.
const (
	exampleURL  = "https://ops.example.com"
	exampleNATS = "tls://192.0.2.10:4222"
)

// exampleNATSAuth is a valid --nats-auth, so that a row that breaks a
// different rule does not also break nats_files.
const exampleNATSAuth = `{"controller.creds":"x"}`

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
			"https URL keeps the TLS of the controller, with a certificate that\n"+
			"names its host. An http URL turns TLS off. With\n"+
			"--url, NATS listens on each interface on port 4222, so that the agents\n"+
			"of other hosts join it. With no --url, it listens on loopback. With\n"+
			"--agent it installs only the agent, with the join string that --join -\n"+
			"reads from standard input, so ps does not show it. To run NATS and the\n"+
			"controller on two hosts, run it with --nats on the one, and then with\n"+
			"--controller on the other, each with the same --nats-url. --nats-auth -\n"+
			"reads the files that the controller takes from the host of NATS, as one\n"+
			"JSON object. The install writes them in\n"+
			"/var/lib/osapi/controller/nats-auth, and the certificate of NATS as\n"+
			"nats-ca.pem in the key directory of the controller. osapi cluster apply\n"+
			"runs both for you. The install\n"+
			"writes the content of the config of NATS and of the controller only\n"+
			"when the host does not have it. In the config of the agent that the\n"+
			"host has, it sets the labels of --labels and removes each other label.\n"+
			"It sets the owner and the mode of each config on each run. A second run\n"+
			"changes only what drifted, and restarts a component only when its\n"+
			"unit, its config or this binary changed. To upgrade, replace the binary\n"+
			"and run it again. The first install trusts this binary. When the host\n"+
			"has an install of a different binary, this binary must be a release\n"+
			"whose attestation verifies, as osapi cluster apply checks a release, or\n"+
			"have the signature of the fleet beside it as <binary>.sig, which a\n"+
			"controller key of the host endorsed: osapi xbuild --sign writes it, and\n"+
			"osapi cluster apply copies it. --allow-unsigned installs a development\n"+
			"build with neither, and writes /etc/osapi/privileged/allow-unsigned, so\n"+
			"the agent also takes a later upgrade with no signature. An install with\n"+
			"no --allow-unsigned removes that file. --tracing is the OTLP endpoint,\n"+
			"host:port, that NATS, the controller and the agent send their traces\n"+
			"to, and --tracing-tls, --tracing-server-name and --tracing-ca-file are\n"+
			"the TLS of that connection, as telemetry.tracing.tls of the config of\n"+
			"each component has them. --dry-run prints each step that it would\n"+
			"change, and changes nothing. With --tls-credentials, the steps have the\n"+
			"change of the TLS keys of each config that the host has.").
		Example("--url https://ops.example.com").
		Prints(sampleInstall).
		Example("--agent --join - --privileged sysctl,hostname").
		Example("--nats --nats-url tls://192.0.2.10:4222").
		Example("--controller --url https://ops.example.com --nats-url tls://192.0.2.10:4222 "+
			"--nats-auth -").
		Example("--url https://ops.example.com --dry-run").
		Example("--url https://ops.example.com --allow-unsigned").
		Fails("no --url, no --agent and no --nats", InstallInput{}).
		Fails("a --url that is not of HTTP", InstallInput{URL: "ops.example.com"}).
		Fails("a --url with --agent", InstallInput{
			Agent: true, Join: "nats://hub:4222", URL: exampleURL,
		}).
		Fails("a join string with no --agent", InstallInput{
			Join: "nats://hub:4222", URL: exampleURL,
		}).
		Fails("--nats with --controller", InstallInput{
			NATS: true, Controller: true, URL: exampleURL,
			NATSURL: exampleNATS, NATSAuth: exampleNATSAuth,
		}).
		Fails("--controller with --agent", InstallInput{
			Agent: true, Controller: true, NATSURL: exampleNATS, NATSAuth: exampleNATSAuth,
		}).
		Fails("--nats with no --nats-url", InstallInput{NATS: true}).
		Fails("a --tls-credentials that is not api or nats", InstallInput{
			URL: exampleURL, TLSCredentials: []string{"broker"},
		}).
		Fails("a --tls-credentials with api and an http --url", InstallInput{
			URL: "http://ops.example.com", TLSCredentials: []string{"api"},
		}).
		Fails("a --nats-url with no --nats and no --controller", InstallInput{
			URL: exampleURL, NATSURL: exampleNATS,
		}).
		Fails("a --nats-url that is not a URL", InstallInput{NATS: true, NATSURL: "192.0.2.10"}).
		Fails("a --nats-url with no TLS", InstallInput{
			NATS: true, NATSURL: "nats://192.0.2.10:4222",
		}).
		Fails("a --nats-url of more than 2048 characters", InstallInput{
			NATS: true, NATSURL: "tls://192.0.2.10:4222/" + strings.Repeat("a", 2048),
		}).
		Fails("--controller with no --nats-auth", InstallInput{
			Controller: true, URL: exampleURL, NATSURL: exampleNATS,
		}).
		Fails("a --nats-auth with no --controller", InstallInput{
			URL: exampleURL, NATSAuth: exampleNATSAuth,
		}).
		Fails("a --nats-auth of more than 65536 characters", InstallInput{
			Controller: true, URL: exampleURL, NATSURL: exampleNATS,
			NATSAuth: secret.Value(`{"controller.creds":"` + strings.Repeat("a", 65536) + `"}`),
		}).
		Fails("a --nats-auth with a file that the controller does not take", InstallInput{
			Controller: true, URL: exampleURL, NATSURL: exampleNATS,
			NATSAuth: `{"controller.creds":"x","other.creds":"x"}`,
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
		Audits(auditCopy, auditLimits, auditMigrate, auditUnsigned).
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
			"users and the groups. Before it stops a unit, it writes the audit\n"+
			"entry osapi.uninstall, with the user that ran it and the hostname, to\n"+
			"the audit log of the controller of this host. A host with no controller\n"+
			"has no audit log, and the log of the command has a warning. When the\n"+
			"removal fails, it writes a second osapi.uninstall, with the code 500\n"+
			"and the error.").
		Example("--purge").
		Prints(sampleUninstall).
		Audits(auditUninstall).
		Handle(Uninstall),
))
