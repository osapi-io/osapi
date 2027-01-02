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

// Package snapshot is osapi snapshot save and restore, which copy the
// stores of osapi in NATS to a file, and write them again from it.
package snapshot

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the snapshot group's definition: osapi snapshot save and
// restore.
var Group = command.Register(command.Define(
	"snapshot", "Save the stores of osapi in NATS to a file, and restore them",
	command.Uses[Deps](),
	command.Method[SaveInput, Output]("save").
		Short("Save the stores of osapi in NATS to a file").
		Long("Run it on a host of the controller, with the config of the controller:\n"+
			"`sudo osapi -f /etc/osapi/controller.yaml snapshot save --file <file>`. It\n"+
			"connects as the controller does, with `controller.nats`.\n\n"+
			"It copies each message of each store of osapi to the file, in order. The\n"+
			"stores are the audit log, each KV bucket and the Object Store of the files.\n"+
			"The file records the release of this osapi.\n\n"+
			"It does not copy these keys, because they are stale after a restore, and a\n"+
			"controller or an agent writes them again:\n\n"+
			"- the leases, the run requests, the markers and the records of dead letters\n"+
			"  of the reconcile bucket\n"+
			"- the markers of a pending change and of a cut job in the jobs bucket\n\n"+
			"It does not copy the jobs stream and its dead letters. A job message that a\n"+
			"restore writes runs its job again.\n\n"+
			"The file has mode 0600. It holds the audit log and the admissions. Keep it\n"+
			"off the hosts of NATS. It holds no key file of a host. Keep the key files\n"+
			"of the hosts of NATS and of the controller in a different backup: a\n"+
			"restore needs them.").
		Example("--file osapi.snapshot").
		Prints(sampleSave).
		NoCheck("it writes a file, which no osapi command reads but osapi snapshot restore").
		Audits("snapshot.save").
		Fails("no file", SaveInput{}).
		Handle(Save),
	command.Method[RestoreInput, Output]("restore").
		Short("Write the stores of osapi in NATS again from a snapshot").
		Long("Run it on a host of the controller, with the config of the controller:\n"+
			"`sudo osapi -f /etc/osapi/controller.yaml snapshot restore --file <file>`.\n"+
			"Start osapi on the cluster first, so that it makes each store.\n\n"+
			"It reads a file of osapi snapshot save, and writes each message again to\n"+
			"its store, in order. A key of a KV bucket gets its value of the snapshot.\n"+
			"A store keeps its other messages. Thus the audit log has its new entries\n"+
			"and the entries of the snapshot. A sink of the audit log can send the\n"+
			"entries of the snapshot again.\n\n"+
			"It reads the whole file before it writes. It refuses:\n\n"+
			"- a snapshot of a newer release of osapi\n"+
			"- a store that is not there\n"+
			"- a store or a subject that is not of osapi in the config\n"+
			"- a line that is not a message, such as the last line of a copy that stopped\n"+
			"- a message out of the order of the stores").
		Example("--file osapi.snapshot").
		Prints(sampleSave).
		NoCheck("it writes the stores of osapi again, which would replace the state that the suite made").
		Audits("snapshot.restore").
		Fails("no file", RestoreInput{}).
		Handle(Restore),
))
