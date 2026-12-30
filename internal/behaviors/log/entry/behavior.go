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

// Package entry is the log behavior: the entries of the systemd journal of
// the host, read with journalctl on each Linux host. The Go package keeps the
// name entry, so it does not hide the standard library's log.
package entry

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The journal of the examples: two entries, as journalctl --output=json
// prints them, one line each.
const (
	nginx = `{"__REALTIME_TIMESTAMP":"1711929045123456","SYSLOG_IDENTIFIER":"nginx",` +
		`"PRIORITY":"6","MESSAGE":"Started nginx","_PID":"1234","_HOSTNAME":"web-01"}`
	sshd = `{"__REALTIME_TIMESTAMP":"1711929046000000","SYSLOG_IDENTIFIER":"sshd",` +
		`"PRIORITY":"5","MESSAGE":"Accepted key","_PID":"5678","_HOSTNAME":"web-01"}`
)

var (
	nginxEntry = Entry{
		Timestamp: "2024-03-31T23:50:45.123456Z", Unit: "nginx", Priority: "info",
		Message: "Started nginx", PID: 1234,
	}
	sshdEntry = Entry{
		Timestamp: "2024-03-31T23:50:46Z", Unit: "sshd", Priority: "notice",
		Message: "Accepted key", PID: 5678,
	}
)

// Behavior is the entries of the systemd journal. They are what journald
// holds now, not a fact of the host, so journalctl reads them, not gohai. It
// runs on each Linux host.
var Behavior = behavior.Register(behavior.Define(
	"log", "The entries of the systemd journal",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaLogs),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// journalctl reads the journal of each unit only as a member of
	// systemd-journal.
	behavior.Groups("systemd-journal"),
	behavior.Read("list", List).
		NotAFact("the entries are what journald holds now, not a fact of the host").
		Runs("journalctl").
		Describe("List the entries of the journal").
		Explain("Runs journalctl --output=json --reverse: the newest 1001 entries, newest "+
			"first, of one unit when unit says, since a time when since says, and at a "+
			"priority or above when priority says. The limit keeps the newest of them, "+
			"100 when it is not set. A priority is its name, such as err or info. For a unit "+
			"of osapi on systemd 245 or later, it also reads the namespace osapi of the "+
			"journal, where the components of osapi log. The "+
			"hand-written log domain read the Debian family only; this reads each Linux "+
			"host that has journald.").
		Example("The newest entries", ListInput{}, []Entry{nginxEntry, sshdEntry},
			behavior.Prints("journalctl --output=json --reverse -n 1001", nginx+"\n"+sshd+"\n"),
		).
		Example("The entries of one unit at info or above",
			ListInput{Unit: "nginx.service", Since: "1 hour ago", Priority: "info"},
			[]Entry{nginxEntry},
			behavior.Prints(
				"journalctl --output=json --unit=nginx.service --since=1 hour ago --priority=info "+
					"--reverse -n 1001",
				nginx+"\n",
			),
		).
		Fails("A priority that journald does not have", ListInput{Priority: "loud"}, "enum").
		Fails("A unit with a space in it", ListInput{Unit: "nginx service"}, "unit_name"),
))
