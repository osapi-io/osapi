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

// Package natsservice installs the NATS server of this host as a service
// that starts at boot: a systemd unit that runs it as osapi-nats, with a
// config of its own.
package natsservice

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is osapi nats service.
var Group = command.Register(command.Define(
	"service", "Run the NATS server of this host as a service that starts at boot",
	command.Under(command.ParentNATS),
	command.Uses[Deps](),
	command.Method[InstallInput, InstallOutput]("install").
		Short("Install the NATS server as a service, and start it").
		Long("Run this as root on a Linux host, before osapi controller service\n"+
			"install. It makes the osapi-nats user and the osapi-admin group when\n"+
			"they are not there. It writes /etc/osapi/nats.yaml, which osapi-nats\n"+
			"owns, and the state directory /var/lib/osapi/nats, with the store in\n"+
			"jetstream and the keys in pki. The certificate of the server is in\n"+
			"pki/tls, with the group osapi-nats and mode 2770: the controller rotates\n"+
			"it. Then it writes the systemd unit, which runs this binary as osapi nats\n"+
			"start as osapi-nats with no capability, starts it, and waits up to a\n"+
			"minute for the certificate. At its first start the server makes the\n"+
			"operator and the credentials of each role in pki/nats-auth.").
		Example("").
		Prints(sampleInstall).
		NoAudit("installs the server that keeps the audit log, before it runs, as root on its host").
		Handle(Install),
	command.Method[UninstallInput, UninstallOutput]("uninstall").
		Short("Stop the NATS server's service and remove it").
		Long("Run this as root on the host. It stops the service and removes its\n"+
			"unit. With --purge it also removes /etc/osapi/nats.yaml and\n"+
			"/var/lib/osapi/nats, with the store and each key and credential that\n"+
			"the server made: then the controller and each agent need new ones.").
		Example("--purge").
		Prints(sampleUninstall).
		NoAudit("removes the server that keeps the audit log, as root on its host").
		Handle(Uninstall),
))
