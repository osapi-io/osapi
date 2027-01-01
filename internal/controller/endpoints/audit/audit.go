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

// Package audit is the endpoint group for the audit log: the record of each
// request the controller served.
package audit

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var (
	// ErrNotFound is an audit entry that is not there.
	ErrNotFound = errors.New("audit entry not found")
	// ErrNotConfigured is a controller with no audit stream configured.
	ErrNotConfigured = errors.New("the audit log is not configured")
)

// notConfigured is the 503 of each method, when the controller keeps no
// audit log.
var notConfigured503 = endpoint.Unavailable(ErrNotConfigured,
	"The audit log is not configured on the controller.")

// localWith is the input of a valid entry of a run of osapi cluster, with
// change applied.
func localWith(
	change func(e *LocalEntry),
) LocalInput {
	e := LocalEntry{
		ID:           "550e8400-e29b-41d4-a716-446655440000",
		Timestamp:    time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC),
		User:         "ops",
		Action:       types.LocalActionClusterApply,
		Target:       "https://controller.example.com:8080",
		ResponseCode: http.StatusOK,
		Summary:      "machine=laptop version=v1.0.0 hosts=controller.example.com",
	}
	change(&e)

	return LocalInput{Body: e}
}

// Group is the audit group's definition.
var Group = endpoint.Register(endpoint.Define(
	"audit", "Read the audit log",
	endpoint.Area(types.AreaAudit),
	endpoint.Title("Audit Log API"),
	endpoint.Tag("audit", "Audit", "Audit log endpoints for viewing API activity."),
	endpoint.Uses[Deps](),
	endpoint.SubDoc("sink", "Read the sinks of the audit log"),
	endpoint.Example[Entry](
		"request_summary",
		`{"command":"systemctl","args":["restart","nginx"]}`,
	),
	endpoint.Example[ListAuditResponse](
		"result_counts",
		`{"ok":140,"refused":6,"rejected":3,"failed":1}`,
	),
	endpoint.Get[ListInput, ListAuditResponse]("list").
		AdminOnly().
		Fails("a limit below 1", ListInput{Limit: -1}).
		Fails("a limit over 100", ListInput{Limit: 101}).
		Fails("a negative offset", ListInput{Offset: -1}).
		Fails("a user over 256 characters", ListInput{User: strings.Repeat("u", 257)}).
		Fails("an operation over 256 characters", ListInput{Operation: strings.Repeat("o", 257)}).
		Fails("a status below 100", ListInput{Status: 99}).
		Fails("a status over 599", ListInput{Status: 600}).
		Fails("a target over 256 characters", ListInput{Target: strings.Repeat("t", 257)}).
		Handle(List).
		ID("GetAuditLogs").
		Describe("List audit log entries").
		Explain("Returns a paginated list of audit log entries, newest first, with the counts "+
			"of the entries that match the filters: the writes and the reads, and each result. "+
			"The list reads the whole log to count them. A token with a target scope gets only "+
			"the entries of requests to a target in its scope, and the total and the counts "+
			"include only those entries. The arguments of command exec, the command line of "+
			"command shell and the command of docker exec and docker create are only their "+
			"length and their SHA-256.").
		Returns("List of audit entries.").
		Command("List audit log entries",
			"The list shows recent API activity: the user, the HTTP method, the path,\n"+
				"the response status and the duration. The filters narrow it: --writes\n"+
				"for the requests that change something, --user, --operation for text of\n"+
				"the operation ID or the path, --status, and --target for the exact target\n"+
				"of an entry, such as the name of a certificate. Under the table, the\n"+
				"command prints the counts of the entries that match: the writes, the\n"+
				"reads and each result (ok, refused, rejected and failed). The arguments\n"+
				"of command exec, the command line of command shell and the command of\n"+
				"docker exec and docker create are only their length and their SHA-256.").
		Example("").
		Prints(sampleList).
		Example("--limit 10 --offset 20").
		Example("--writes --user ops@example.com").
		Example("--operation hostname --status 403").
		Example("--target api").
		Example("--json").
		Errors(notConfigured503),
	endpoint.Get[ExportInput, ExportAuditResponse]("export").
		AdminOnly().
		Pages("after", "next").
		Fails("an after that is not a number", ExportInput{After: "abc"}).
		Fails("an after over 20 digits", ExportInput{After: strings.Repeat("9", 21)}).
		Fails("a limit below 1", ExportInput{Limit: -1}).
		Fails("a limit over 1000", ExportInput{Limit: 1001}).
		Handle(Export).
		Sub("export").
		ID("GetAuditExport").
		Describe("Export the audit log, a page at a time").
		Explain("Returns a page of the audit log, newest first: at most limit entries, 1000 "+
			"when the request names none. next is the after of the page that follows, and "+
			"it is empty on the last page. A page holds only its own entries, so an export "+
			"of a large log does not hold all of it. A token with a target scope gets only "+
			"the entries of requests to a target in its scope. The arguments of command exec, "+
			"the command line of command shell and the command of docker exec and docker "+
			"create are only their length and their SHA-256.").
		Returns("A page of the audit entries.").
		Command("Show each audit log entry, a page at a time",
			"The command reads each page, and prints each page as it reads it. With\n"+
				"--json, each page is one JSON document. The arguments of command exec,\n"+
				"the command line of command shell and the command of docker exec and\n"+
				"docker create are only their length and their SHA-256. To save the\n"+
				"pages, send the JSON to a file:\n"+
				"osapi client audit export --json > audit.json").
		Example("").
		Prints(sampleExport).
		Example("--json").
		Example("--limit 100").
		Errors(notConfigured503),
	endpoint.Get[SinksInput, SinksResponse]("sinks").
		AdminOnly().
		Handle(Sinks).
		Sub("sinks").
		CommandSub("sink").
		Use("list").
		ID("GetAuditSinks").
		Describe("List the sinks of the audit log").
		Explain("Returns each sink of controller.audit.sinks, in the order of the config, "+
			"with its position in the audit stream, its backlog, its last delivery and "+
			"its last error. The position and the backlog come from the consumer of the "+
			"sink, so each controller answers the same state.").
		Returns("The sinks of the audit log.").
		Command("List the sinks of the audit log",
			"The list shows each sink of controller.audit.sinks: its type, where it\n"+
				"sends, the seq of the last entry that it took, the entries that it did\n"+
				"not take yet, and its last delivery and its last error. A sink with a\n"+
				"backlog of controller.audit.behind or more sets the condition\n"+
				"AuditSinkBehind of the controller.").
		Example("").
		Prints(sampleSinks).
		Example("--json").
		Errors(notConfigured503),
	endpoint.Post[LocalInput, struct{}]("local").
		AdminOnly().
		Status(http.StatusNoContent).
		Handle(Local).
		Sub("local").
		ID("PostAuditLocal").
		NoCommand().
		Describe("Write the entry of a run of osapi cluster").
		Explain("osapi cluster apply and osapi cluster reset run on the computer of a person, "+
			"not on a host of the cluster, and keep the entry of each run until the controller "+
			"takes it. They call this method with it: the user of the operating system, the "+
			"action cluster.apply or cluster.reset, the URL of the cluster, the result and the "+
			"summary. The entry has the actor local and the ID of the run. osapi cluster apply "+
			"also gives install.migrate, the entry of each migration that the install of a "+
			"host ran, with the name of the migration as the target. An ID that the log "+
			"has is not written again. The audit log also has the entry of the request, with "+
			"the subject of the token.").
		Returns("The audit log has the entry.").
		Fails("no ID", localWith(func(e *LocalEntry) { e.ID = "" })).
		Fails("an ID that is not a UUID", localWith(func(e *LocalEntry) { e.ID = "not-a-uuid" })).
		Fails("no time", localWith(func(e *LocalEntry) { e.Timestamp = time.Time{} })).
		Fails("no user", localWith(func(e *LocalEntry) { e.User = "" })).
		Fails("a user over 256 characters", localWith(func(e *LocalEntry) { e.User = strings.Repeat("u", 257) })).
		Fails("an action of no run of osapi cluster", localWith(func(e *LocalEntry) { e.Action = types.LocalAction("token.generate") })).
		Fails("no target", localWith(func(e *LocalEntry) { e.Target = "" })).
		Fails("a target over 256 characters", localWith(func(e *LocalEntry) { e.Target = strings.Repeat("t", 257) })).
		Fails("a code below 100", localWith(func(e *LocalEntry) { e.ResponseCode = 99 })).
		Fails("a code over 599", localWith(func(e *LocalEntry) { e.ResponseCode = 600 })).
		Fails("a summary over 2048 characters", localWith(func(e *LocalEntry) { e.Summary = strings.Repeat("s", 2049) })).
		Errors(notConfigured503),
	endpoint.Get[GetInput, EntryResponse]("get").
		AdminOnly().
		Fails("an ID that is not a UUID", GetInput{ID: "not-a-uuid"}).
		Handle(Get).
		ID("GetAuditLogByID").
		Describe("Get a single audit log entry").
		Explain("Returns a single audit log entry by ID. An entry of a request to a target "+
			"outside the target scope of the token is not found. The arguments of command "+
			"exec, the command line of command shell and the command of docker exec and "+
			"docker create are only their length and their SHA-256.").
		Returns("Audit entry found.").
		Command("Get a single audit log entry", "").
		Example("--id 550e8400-e29b-41d4-a716-446655440000").
		Prints(sampleGet).
		Example("--id 550e8400-e29b-41d4-a716-446655440000 --json").
		Check("client audit get", "--id 550e8400-e29b-41d4-a716-446655440000",
			"entry.id", "550e8400-e29b-41d4-a716-446655440000").
		Errors(endpoint.NotFound(
			ErrNotFound,
			"Audit entry not found, or its target is outside the token's target scope.",
		), notConfigured503),
))
