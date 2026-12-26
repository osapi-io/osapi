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

package natsauth

// The roles of the files of the samples, and the config of osapi.
const (
	roleOSAPI      = "osapi"
	roleServer     = "server"
	roleController = "controller"
	sampleConfig   = "/etc/osapi/nats/osapi-nats.yaml"
)

// The sample outputs of the examples, which the docs pages show as the CLI
// prints them.
var (
	samplePassword = CreateOutput{Files: []Written{
		{Role: roleOSAPI, Path: sampleConfig},
		{Role: roleServer, Path: "/etc/osapi/nats/nats-server.conf"},
	}, Next: passwordNext}
	sampleNKey = CreateOutput{Files: []Written{
		{Role: "setup", Path: "/etc/osapi/nats/setup.nk"},
		{Role: roleController, Path: "/etc/osapi/nats/controller.nk"},
		{Role: "agent", Path: "/etc/osapi/nats/agent.nk"},
		{Role: roleOSAPI, Path: sampleConfig},
		{Role: roleServer, Path: "/etc/osapi/nats/nats-server.conf"},
	}, Next: nkeyNext}
	sampleOperator = CreateOutput{Files: []Written{
		{Role: roleController, Path: "/etc/osapi/nats/account.jwt"},
		{Role: nameOperator, Path: "/etc/osapi/nats/account.nk"},
		{Role: roleController, Path: "/etc/osapi/nats/account.pub"},
		{Role: roleController, Path: "/etc/osapi/nats/agent-signing.nk"},
		{Role: "agent", Path: "/etc/osapi/nats/agent.creds"},
		{Role: roleController, Path: "/etc/osapi/nats/controller.creds"},
		{Role: roleController, Path: "/etc/osapi/nats/join-signing.nk"},
		{Role: roleController, Path: "/etc/osapi/nats/operator-signing.nk"},
		{Role: nameOperator, Path: "/etc/osapi/nats/operator.nk"},
		{Role: roleOSAPI, Path: sampleConfig},
		{Role: roleServer, Path: "/etc/osapi/nats/resolver.conf"},
		{Role: "setup", Path: "/etc/osapi/nats/setup.creds"},
		{Role: nameOperator, Path: "/etc/osapi/nats/system-signing.nk"},
		{Role: roleController, Path: "/etc/osapi/nats/system.creds"},
	}, Next: operatorNext}
	sampleUpdate = CreateOutput{Files: sampleOperator.Files, Next: updateNext}
)
