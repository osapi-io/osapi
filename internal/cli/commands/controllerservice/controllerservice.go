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

// Package controllerservice installs the controller of this host as a
// service that starts at boot: a systemd unit that runs it as
// osapi-controller, with a config of its own and a copy of the NATS
// credentials that it uses.
package controllerservice

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is osapi controller service.
var Group = command.Register(command.Define(
	"service", "Run the controller of this host as a service that starts at boot",
	command.Under(command.ParentController),
	command.Uses[Deps](),
	command.Method[InstallInput, InstallOutput]("install").
		Short("Install the controller as a service, and start it").
		Long("Run this as root on a Linux host, after osapi nats service install.\n"+
			"It makes the osapi-controller user and the osapi-admin group when they\n"+
			"are not there, and the state directory /var/lib/osapi/controller, with\n"+
			"the keys in pki. When the NATS server of this host made its operator, it\n"+
			"copies the credentials and the signing keys that the controller uses\n"+
			"into /var/lib/osapi/controller/nats-auth, which osapi-controller owns:\n"+
			"the controller cannot read the directory of NATS. It writes\n"+
			"/etc/osapi/controller.yaml, which names them. The systemd unit runs this\n"+
			"binary as osapi controller start as osapi-controller with no capability.\n"+
			"With NATS on this host, the unit joins the group osapi-nats and may\n"+
			"write the directory of the certificate of NATS, which the controller\n"+
			"rotates. Then it starts the unit, and waits up to a minute for the\n"+
			"certificate of the API. Run it again after the operator of NATS changes,\n"+
			"to copy the credentials again.").
		Example("").
		Prints(sampleInstall).
		NoAudit("installs the controller, which writes the audit log, before it runs, as root on its host").
		Handle(Install),
	command.Method[UninstallInput, UninstallOutput]("uninstall").
		Short("Stop the controller's service and remove it").
		Long("Run this as root on the host. It stops the service and removes its\n"+
			"unit. With --purge it also removes /etc/osapi/controller.yaml and\n"+
			"/var/lib/osapi/controller, with the keys of the controller, the key of\n"+
			"the default vault and its copy of the NATS credentials. Without the\n"+
			"vault key, no value of the vault decrypts.").
		Example("--purge").
		Prints(sampleUninstall).
		NoAudit("removes the controller, which writes the audit log, as root on its host").
		Handle(Uninstall),
))
