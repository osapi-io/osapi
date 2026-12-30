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

// Package pkikey is the key group under osapi pki: osapi pki key list, get,
// create and rotate, which read, make and rotate the keys of osapi on this
// host.
package pkikey

import (
	"strings"

	"github.com/osapi-io/osapi/internal/cli/command"
)

// Group is the key group's definition.
var Group = command.Register(command.Define(
	"key", "List, make and rotate the keys of osapi on this host",
	command.Under(command.ParentPKI),
	command.Uses[Deps](),
	command.Config("crypto", Defaults),
	command.Method[ListInput, ListOutput]("list").
		Short("List the keys, with their state, algorithm and fingerprint or ID").
		Long("Run this on the host. It reads each key of osapi that the config names:\n"+
			"the controller's signing key in controller.pki.key_dir, the agent's\n"+
			"signing key and encryption key in agent.pki.key_dir, the key\n"+
			"of the JetStream store in nats.server.jetstream.key_file, and the key of each\n"+
			"vault of type nats. A public key shows its fingerprint, and a secret key\n"+
			"shows its ID: never the key. A component that has not started on this host\n"+
			"made no key: its state is not made. A file that you cannot read is in the\n"+
			"list with the state no access. The agent's fingerprint and its public\n"+
			"encryption key come from agent.pub and agent.epub, so a person in the group\n"+
			"of the key directory sees them without the private keys.").
		Example("").
		Prints(sampleList).
		Handle(List),
	command.Method[GetInput, Key]("get").
		Short("Show one key in full; the agent's key has the machine ID and the command that admits it").
		Long("It reads one key, as list does. The agent's signing key also has the\n"+
			"machine ID of this machine, and the command that admits it, with the\n"+
			"machine ID and the fingerprint that covers the agent's two keys. A key\n"+
			"that is not on this host is an error that names osapi pki key create,\n"+
			"or for the JetStream key the first start of NATS.").
		Example("--name agent").
		Prints(sampleAgent).
		Fails("no name", GetInput{}).
		Fails("a name of more than 64 characters", GetInput{Name: strings.Repeat("a", 65)}).
		Handle(Get),
	command.Method[CreateInput, CreateOutput]("create").
		Short("Make a key of the agent that is not on this host").
		Long("It makes the two keys of the agent: the signing key and the encryption\n"+
			"key, with mode 0600. It refuses a key that is there, because a new key in\n"+
			"its place is a rotation, and an admission does not match it. The agent\n"+
			"makes its keys at its first start, so run this to make them before then.\n"+
			"It refuses the JetStream key: NATS makes it at its first start, when\n"+
			"nats.server.jetstream.key_file names a file that does not exist. It\n"+
			"refuses the controller key and each vault key: the signer holds them,\n"+
			"and makes them at the first start of the controller.").
		Example("--name agent").
		Prints(sampleCreate).
		Fails("no name", CreateInput{}).
		Fails("a name of more than 64 characters", CreateInput{Name: strings.Repeat("a", 65)}).
		Audits("key.create").
		Handle(Create),
	command.Method[RotateInput, RotateOutput]("rotate").
		Short("Rotate the agent's keys, the key of a vault or the JetStream key").
		Long("For the agent, it makes two new keys beside the old ones and sends them to\n"+
			"the controller over NATS, as the agent connects, signed with the old\n"+
			"signing key and the new one. The controller takes them in place of the\n"+
			"admitted keys, with no new admission, and keeps the old signing key valid\n"+
			"for controller.pki.rotation_grace_period. Then it moves the new keys in\n"+
			"place, and a running agent reads them in 10 seconds. A refusal\n"+
			"removes the new keys. When the controller does not answer, the new keys\n"+
			"stay, and a second rotation sends them again.\n\n"+
			"For a vault of type nats, run it as root on the host of the controller. It\n"+
			"adds a new key to the key file of the vault in signer.key_dir, encrypts\n"+
			"each value of the vault again with it, then drops the old key. It\n"+
			"connects to NATS as the controller does. The signer reads the new key at\n"+
			"its next call. A rotation that stops leaves the old key in the file, and\n"+
			"a second rotation completes it.\n\n"+
			"It refuses the controller key: the signer holds it, and answers only the\n"+
			"controller. osapi client pki key rotate rotates it through the API.\n\n"+
			"For the JetStream key, on the host of the embedded NATS server, write the\n"+
			"new key to a file first, then give the file with --key-file and run it\n"+
			"with sudo:\n\n"+
			"- `umask 077 && openssl rand -hex 32 > jetstream.new`\n"+
			"- `sudo osapi pki key rotate --name jetstream --key-file jetstream.new`\n\n"+
			"It stops osapi-nats, copies each stream and KV bucket with its consumers\n"+
			"to a new store with the new key, and compares the counts of messages and\n"+
			"consumers. Then it writes the new key to nats.server.jetstream.key_file\n"+
			"and starts osapi-nats. The old store stays in rotate/ of store_dir until\n"+
			"NATS runs on the new store. When a step fails, it puts back the old key\n"+
			"and the old store. Each connection to NATS stops until NATS starts again,\n"+
			"and the file system of store_dir needs free space for a second copy of\n"+
			"the store. Keep a copy of the new key apart from the backup of the store.").
		Example("--name vault:default").
		Prints(sampleRotate).
		Check("pki key get", "--name vault:default",
			"state", "ok", "key_id", "{out.key.key_id}", "keys", "{out.key.keys}").
		Fails("no name", RotateInput{}).
		Fails("a name of more than 64 characters", RotateInput{Name: strings.Repeat("a", 65)}).
		Audits("key.rotate").
		Handle(Rotate),
))
