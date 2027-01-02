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

package audit

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	auditstore "github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// List is a page of the audit log, newest first, with the counts of the
// entries that match. The store pages by sequence, so it cannot skip or
// count the entries that do not match: List reads the whole log, counts
// each entry that matches, and keeps only the ones of the page. A scoped
// token sees only the entries whose target is in its scope, so its scope
// filters the log as a filter of the caller does.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListAuditResponse, error) {
	if d.Store == nil {
		return ListAuditResponse{}, notConfigured()
	}
	limit := in.Limit

	// The span of the request says what the audit.scan under it filters on.
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Bool("osapi.audit.writes", in.Writes),
		attribute.String("osapi.audit.user", in.User),
		attribute.String("osapi.audit.operation", in.Operation),
		attribute.Int("osapi.audit.status", in.Status),
		attribute.String("osapi.audit.target", in.Target),
	)
	out := ListAuditResponse{ResultCounts: map[string]int{
		auditstore.ResultOK: 0, auditstore.ResultRefused: 0,
		auditstore.ResultRejected: 0, auditstore.ResultFailed: 0,
	}}
	page := make([]auditstore.Entry, 0, limit)
	err := d.Store.Scan(ctx, 0, func(e auditstore.Entry) bool {
		if !in.matches(e) || !authtoken.Sees(ctx, target(e)) {
			return true
		}
		// writes and reads leave out the writes filter, so the caller
		// gets the count of each.
		read := e.Method == http.MethodGet
		if read {
			out.Reads++
		} else {
			out.Writes++
		}
		if in.Writes && read {
			return true
		}
		out.ResultCounts[e.Result()]++
		if out.TotalItems >= in.Offset && len(page) < limit {
			page = append(page, e)
		}
		out.TotalItems++

		return true
	})
	if err != nil {
		return ListAuditResponse{}, endpoint.Internal("failed to list audit entries", err)
	}
	out.Items = named(ctx, d, toEntries(page))

	return out, nil
}

// matches reports whether e matches each filter of in but writes, which
// List applies after it counts the writes and the reads.
func (in ListInput) matches(
	e auditstore.Entry,
) bool {
	switch {
	case in.User != "" && e.User != in.User:
		return false
	case in.Operation != "" &&
		!strings.Contains(strings.ToLower(e.OperationID), strings.ToLower(in.Operation)) &&
		!strings.Contains(strings.ToLower(e.Path), strings.ToLower(in.Operation)):
		return false
	case in.Status != 0 && e.ResponseCode != in.Status:
		return false
	case in.Target != "" && e.Target != in.Target:
		return false
	default:
		return true
	}
}

// Export is one page of the audit log, newest first: the entries older
// than in.After, at most in.Limit of them. Next is the cursor of the page
// after it, empty on the last page. A page holds only in.Limit entries, so
// an export of a large log does not hold all of it.
func Export(
	ctx context.Context,
	d Deps,
	in ExportInput,
) (ExportAuditResponse, error) {
	if d.Store == nil {
		return ExportAuditResponse{}, notConfigured()
	}
	limit := in.Limit
	after, err := strconv.ParseUint(cmp.Or(in.After, "0"), 10, 64)
	if err != nil {
		return ExportAuditResponse{}, endpoint.Internal("failed to read the after of the page", err)
	}

	entries := make([]auditstore.Entry, 0, limit)
	next := ""
	err = d.Store.Scan(ctx, after, func(e auditstore.Entry) bool {
		if !authtoken.Sees(ctx, target(e)) {
			return true
		}
		if len(entries) == limit {
			// One more entry is in the log: the next page starts below
			// the last entry of this page.
			next = strconv.FormatUint(entries[len(entries)-1].Seq, 10)

			return false
		}
		entries = append(entries, e)

		return true
	})
	if err != nil {
		return ExportAuditResponse{}, endpoint.Internal("failed to list all audit entries", err)
	}

	return ExportAuditResponse{Items: named(ctx, d, toEntries(entries)), Next: next}, nil
}

// Get is one entry of the audit log.
func Get(
	ctx context.Context,
	d Deps,
	in GetInput,
) (EntryResponse, error) {
	if d.Store == nil {
		return EntryResponse{}, notConfigured()
	}

	// An entry outside the scope of the token does not exist for it.
	entry, err := d.Store.Get(ctx, in.ID)
	if errors.Is(err, auditstore.ErrNotFound) ||
		(err == nil && !authtoken.Sees(ctx, target(*entry))) {
		return EntryResponse{}, endpoint.Errorf(ErrNotFound,
			"audit entry %s not found", in.ID)
	}
	if err != nil {
		return EntryResponse{}, endpoint.Internal("failed to get audit entry", err)
	}

	return EntryResponse{Entry: named(ctx, d, []Entry{toEntry(*entry)})[0]}, nil
}

// nodePrefix is the start of the path of each request that acts on a
// target.
const nodePrefix = "/api/node/"

// target is the target of the request that e records: the {hostname} of a
// /api/node/{hostname}/ path, such as group:web.dev or web-01. It is empty
// for a request that has no target, such as a read of the jobs.
func target(
	e auditstore.Entry,
) string {
	rest, ok := strings.CutPrefix(e.Path, nodePrefix)
	if !ok {
		return ""
	}
	t, _, _ := strings.Cut(rest, "/")

	return t
}

// Sinks is the state of each sink of the audit log, in the order of the
// config: its position and its backlog in the audit stream, and its last
// delivery and its last error.
func Sinks(
	ctx context.Context,
	d Deps,
	_ SinksInput,
) (SinksResponse, error) {
	if d.Sinks == nil {
		return SinksResponse{}, notConfigured()
	}
	statuses, err := d.Sinks.Status(ctx)
	if err != nil {
		return SinksResponse{}, err
	}
	out := SinksResponse{Items: make([]Sink, 0, len(statuses)), TotalItems: len(statuses)}
	for _, st := range statuses {
		out.Items = append(out.Items, Sink{
			Name: st.Name, Type: st.Type, Destination: st.Destination, Reconciler: st.Reconciler,
			Position: st.Position, Backlog: st.Backlog,
			DeliveredAt: st.DeliveredAt, Error: st.Error, ErrorAt: st.ErrorAt,
		})
	}

	return out, nil
}

// Local writes the entry of a change that osapi cluster made on the
// computer that ran it: of the actor local, in the trace of the request.
// The server sets who and when: the user is the subject of the token, the
// time is the time of the write, and the ID is LocalID of the subject and
// the ID of the run. The user and the time that the run gives are run_user
// and occurred_at. An ID that the log has is not written again, so a run
// that sends an entry two times writes it one time.
func Local(
	ctx context.Context,
	d Deps,
	in LocalInput,
) (struct{}, error) {
	if d.Store == nil {
		return struct{}{}, notConfigured()
	}
	e := in.Body
	subject := authtoken.SubjectFrom(ctx)
	id := LocalID(subject, e.ID)
	_, err := d.Store.Get(ctx, id)
	switch {
	case err == nil:
		return struct{}{}, nil
	case !errors.Is(err, auditstore.ErrNotFound):
		return struct{}{}, endpoint.Internal("failed to read the audit log", err)
	}
	entry := auditstore.Entry{
		ID:             id,
		Timestamp:      time.Now().UTC(),
		User:           subject,
		RunUser:        e.User,
		OccurredAt:     e.Timestamp,
		Actor:          auditstore.ActorLocal,
		Action:         string(e.Action),
		Target:         e.Target,
		ResponseCode:   e.ResponseCode,
		RequestSummary: e.Summary,
	}
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		entry.TraceID = sc.TraceID().String()
	}
	if err := d.Store.Write(ctx, entry); err != nil {
		return struct{}{}, endpoint.Internal("failed to write the audit entry", err)
	}

	return struct{}{}, nil
}

// LocalID is the ID of the entry that Local writes for the run ID id, sent
// with a token of subject. A caller can repeat only the IDs of its own
// subject, so it cannot take the ID of the entry of another caller first.
func LocalID(
	subject string,
	id string,
) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("osapi:audit/local/"+subject+"/"+id)).String()
}

func notConfigured() error {
	return endpoint.Errorf(ErrNotConfigured,
		"the audit log is not configured: set nats.audit.stream on the controller")
}

// named is items, each with the hostname of the machine that it names by its
// machine ID: the user of an agent, else the target.
func named(
	ctx context.Context,
	d Deps,
	items []Entry,
) []Entry {
	if d.Hostnames == nil || len(items) == 0 {
		return items
	}
	names := d.Hostnames(ctx)
	for i, e := range items {
		id := e.Target
		if e.Actor == string(auditstore.ActorAgent) {
			id = e.User
		}
		items[i].Hostname = names[id]
	}

	return items
}

func toEntries(
	entries []auditstore.Entry,
) []Entry {
	items := make([]Entry, 0, len(entries))
	for _, e := range entries {
		items = append(items, toEntry(e))
	}

	return items
}

func toEntry(
	e auditstore.Entry,
) Entry {
	out := Entry{
		ID:             e.ID,
		Timestamp:      e.Timestamp,
		User:           e.User,
		Actor:          string(cmp.Or(e.Actor, auditstore.ActorUser)),
		What:           e.Words(),
		Action:         string(e.Action),
		Target:         e.Target,
		Roles:          rolesOf(e),
		Targets:        e.Targets,
		Method:         e.Method,
		Path:           e.Path,
		OperationID:    e.OperationID,
		SourceIP:       e.SourceIP,
		ResponseCode:   e.ResponseCode,
		Result:         e.Result(),
		DurationMs:     e.DurationMs,
		TraceID:        e.TraceID,
		JobID:          e.JobID,
		RequestSummary: e.RequestSummary,
		Hosts:          e.Hosts,
		RunUser:        e.RunUser,
		OccurredAt:     e.OccurredAt,
	}
	for _, h := range e.Steps {
		out.Steps = append(out.Steps, HostSteps{Hostname: h.Hostname, Steps: h.Steps})
		out.Chain = append(out.Chain, h.Hostname+": "+types.FormatSteps(h.Steps))
	}

	return out
}

// rolesOf is the roles of e, or none: an entry that no token made, such as
// one of a local command or of the system, has no roles, and the spec of
// the response has a list, never null.
func rolesOf(
	e auditstore.Entry,
) []types.Role {
	if e.Roles == nil {
		return []types.Role{}
	}

	return e.Roles
}
